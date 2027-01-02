# Only the disposable hosted product job owns this desktop. The application
# still runs under the reduced token used by the other Windows GUI checks.
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted' -or
    $env:GITHUB_WORKFLOW -ne 'Validate' -or $env:RUNNER_OS -ne 'Windows' -or
    $env:YOUYU_VERIFY_TASKBAR -ne '1') { throw 'Requires a dedicated GitHub-hosted Windows desktop' }

Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class Shell {
    [DllImport("user32.dll")] public static extern IntPtr FindWindow(string cls, string title);
    [DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(IntPtr hwnd, out int id);
}
'@
function Get-TaskbarOwner {
    $handle = [Shell]::FindWindow('Shell_TrayWnd', $null)
    if ($handle -eq [IntPtr]::Zero) { return }
    $owner = 0
    [void][Shell]::GetWindowThreadProcessId($handle, [ref]$owner)
    $process = Get-Process -Id $owner -ErrorAction SilentlyContinue
    if ($process -and $process.Path -eq "$env:SystemRoot\explorer.exe" -and
        $process.SessionId -eq (Get-Process -Id $PID).SessionId) { return $process }
}
function Test-TaskButtons([bool]$mainVisible) {
    $bar = [System.Windows.Automation.AutomationElement]::FromHandle([Shell]::FindWindow('Shell_TrayWnd', $null))
    $nodes = $bar.FindAll([System.Windows.Automation.TreeScope]::Descendants, [System.Windows.Automation.Condition]::TrueCondition)
    $items = @($nodes | Where-Object { $_.Current.ClassName -like '*TaskListButton*' })
    if (!$items.Count) {
        $list = $nodes | Where-Object { $_.Current.ClassName -in 'MSTaskListWClass','MSTaskSwWClass','Taskbar.TaskList' } | Select-Object -First 1
        if (!$list) { throw "Task list unavailable ($($nodes.Current.ClassName | Sort-Object -Unique))" }
        $items = $list.FindAll([System.Windows.Automation.TreeScope]::Descendants, [System.Windows.Automation.Condition]::TrueCondition)
    }
    $buttons = @($items | Where-Object { $_.Current.Name -match '^YouYu\b' })
    if ($buttons.Count -ne [int]$mainVisible) {
        $details = $items | ForEach-Object { "$($_.Current.ClassName)=$($_.Current.Name)" }
        throw "Expected $([int]$mainVisible) YouYu task buttons, found $($buttons.Count) ($details)"
    }
    return $true
}

function Start-ProductCheck([string]$arguments) {
    $start = [Diagnostics.ProcessStartInfo]::new('node', $arguments)
    $start.UseShellExecute = $false
    return [Diagnostics.Process]::Start($start)
}
function Wait-ProductCheck([Diagnostics.Process]$child) {
    $child.WaitForExit()
    $code = $child.ExitCode
    $child.Dispose()
    if ($code -ne 0) { throw "Product check failed (exit $code)" }
}

# Exercise the same process handle and failure path as the real product test.
try {
    Wait-ProductCheck (Start-ProductCheck '-e "process.exit(23)"')
    throw 'A failing child was accepted'
} catch {
    if ($_.Exception.Message -ne 'Product check failed (exit 23)') { throw }
    Write-Host 'Verified propagation of product exit 23'
}

# Some runner images start the interactive session without a shell.
if ([Shell]::FindWindow('Shell_TrayWnd', $null) -eq [IntPtr]::Zero) {
    Write-Host 'Starting Explorer for the disposable desktop'
    Start-Process "$env:SystemRoot\explorer.exe"
}
$env:YOUYU_TASKBAR_DIR = Join-Path $env:RUNNER_TEMP ([guid]::NewGuid().ToString())
[void](New-Item -Type Directory -Path $env:YOUYU_TASKBAR_DIR)
$job = Start-ProductCheck 'scripts/desktop.mjs product'
foreach ($prefix in '', 'webview-') {
    foreach ($phase in 'main','pet','reopened','hidden') {
        $signal = Join-Path $env:YOUYU_TASKBAR_DIR "$prefix$phase"
        while (!(Test-Path $signal)) {
            if ($job.WaitForExit(200)) { throw "Product did not reach $phase (exit $($job.ExitCode))" }
        }
        if ($phase -eq 'main') {
            $old = Get-TaskbarOwner
            if (!$old) { throw 'No Explorer taskbar in this session' }
            [void](Test-TaskButtons $true)
            Stop-Process -InputObject $old -ErrorAction Stop
            if (!$old.WaitForExit(5000)) { throw 'Explorer did not exit' }
            Start-Sleep -Seconds 2
            if (!(Get-TaskbarOwner)) { Start-Process "$env:SystemRoot\explorer.exe" }
        }
        $deadline = [DateTime]::UtcNow.AddSeconds(20)
        $stable = 0
        do {
            Start-Sleep -Milliseconds 300
            $shell = Get-TaskbarOwner
            try {
                if ($shell -and $shell.Id -ne $old.Id -and (Test-TaskButtons ($phase -in 'main','reopened'))) {
                    $stable++
                } else { $stable = 0 }
            } catch { $stable = 0; $reason = $_.Exception.Message }
            if ([DateTime]::UtcNow -gt $deadline) { throw "Wrong task buttons for $phase. $reason" }
        } until ($stable -ge 3)
        Write-Host "Explorer $($old.Id) -> $($shell.Id), verified task buttons with $phase visible"
        [void](New-Item -ItemType File -Path "$signal.ok")
    }
}
Wait-ProductCheck $job
