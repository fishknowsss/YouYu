import { spawnSync } from 'node:child_process';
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

export function inspectAuthenticodeTargets(targets) {
  const command = `
$ErrorActionPreference = 'Stop'
$targets = $env:YOUYU_SIGNING_TARGETS_JSON | ConvertFrom-Json
$results = @()
foreach ($target in @($targets)) {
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
  const result = spawnSync(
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
  if (result.error || result.status !== 0) {
    const reason = result.error?.message ?? (result.stderr.trim() || `exit ${result.status}`);
    throw new Error(`Authenticode inspection failed: ${reason}`);
  }
  const parsed = JSON.parse(result.stdout.trim());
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
