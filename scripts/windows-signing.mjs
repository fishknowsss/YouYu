import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import { join, win32 } from 'node:path';

export function createWindowsPowerShellEnvironment(source = process.env) {
  const environment = { ...source };
  for (const key of Object.keys(environment)) {
    const normalizedKey = key.toLowerCase();
    if (normalizedKey === 'psmodulepath' || normalizedKey === 'psmoduleanalysiscachepath') {
      delete environment[key];
    }
  }
  return environment;
}

export function createWindowsSigningTargets(directory, installer) {
  return [
    { role: 'mihomo-core', path: join(directory, 'resources', 'mihomo.exe') },
    { role: 'application', path: join(directory, 'YouYu.exe') },
    { role: 'installer', path: installer }
  ];
}

export async function inspectAuthenticodeTargets(targets, buildInstaller) {
  const command = `
$ErrorActionPreference = 'Stop'
$targets = $env:YOUYU_SIGNING_TARGETS_JSON | ConvertFrom-Json
$results = @()
foreach ($target in @($targets)) {
  if ($target.role -eq 'installer' -and [Console]::ReadLine() -cne 'ready') { throw 'Installer build incomplete' }
  if (-not (Test-Path -LiteralPath $target.path -PathType Leaf)) {
    $results += [pscustomobject]@{ role = $target.role; path = $target.path; status = 'Missing'; subject = $null; thumbprint = $null; timestampSubject = $null }
    continue
  }
  $signature = Get-AuthenticodeSignature -LiteralPath $target.path
  $results += [pscustomobject]@{
    role = $target.role
    path = $target.path
    status = $signature.Status.ToString()
    subject = if ($signature.SignerCertificate) { $signature.SignerCertificate.Subject } else { $null }
    thumbprint = if ($signature.SignerCertificate) { $signature.SignerCertificate.Thumbprint } else { $null }
    timestampSubject = if ($signature.TimeStamperCertificate) { $signature.TimeStamperCertificate.Subject } else { $null }
  }
}
ConvertTo-Json -InputObject @($results) -Compress -Depth 4
`;
  const inspection = promisify(execFile)(
    win32.join(process.env.SystemRoot ?? 'C:\\Windows', 'System32', 'WindowsPowerShell', 'v1.0', 'powershell.exe'),
    ['-NoLogo', '-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass', '-Command', command],
    {
      encoding: 'utf8',
      windowsHide: true,
      timeout: 120_000,
      env: createWindowsPowerShellEnvironment({
        ...process.env,
        YOUYU_SIGNING_TARGETS_JSON: JSON.stringify(targets)
      })
    }
  );
  // The core and app are final. Never inspect a partly written installer.
  const { child } = inspection;
  child.stdin.once('error', () => child.kill());
  try {
    buildInstaller();
  } catch (error) {
    child.stdin.end();
    await inspection.catch(() => {});
    throw error;
  }
  child.stdin.end('ready\n');
  const { stdout } = await inspection;
  const parsed = JSON.parse(stdout.trim());
  return Array.isArray(parsed) ? parsed : [parsed];
}

// A partially signed or damaged binary must not be reported as unsigned.
export function verifyUnsignedTargets(targets, records) {
  if (!targets.length || records.length !== targets.length) throw new Error('Windows 文件数量不符');
  for (const [i, target] of targets.entries()) {
    const entry = records[i];
    if (
      entry?.role !== target.role ||
      entry.path !== target.path ||
      entry.status !== 'NotSigned' ||
      entry.subject ||
      entry.thumbprint ||
      entry.timestampSubject
    )
      throw new Error('Windows 文件签名状态异常 ' + target.role);
  }
}
