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

const runPowerShell = promisify(execFile);

async function inspectTarget(target) {
  const command = `
$ErrorActionPreference = 'Stop'
$target = $env:YOUYU_SIGNING_TARGET_JSON | ConvertFrom-Json
if (-not (Test-Path -LiteralPath $target.path -PathType Leaf)) { throw 'Missing signing target' }
$signature = Get-AuthenticodeSignature -LiteralPath $target.path
[pscustomobject]@{
  role = $target.role
  path = $target.path
  status = $signature.Status.ToString()
  subject = if ($signature.SignerCertificate) { $signature.SignerCertificate.Subject } else { $null }
  thumbprint = if ($signature.SignerCertificate) { $signature.SignerCertificate.Thumbprint } else { $null }
  timestampSubject = if ($signature.TimeStamperCertificate) { $signature.TimeStamperCertificate.Subject } else { $null }
} | ConvertTo-Json -Compress -Depth 4
`;
  const { stdout } = await runPowerShell(
    win32.join(process.env.SystemRoot ?? 'C:\\Windows', 'System32', 'WindowsPowerShell', 'v1.0', 'powershell.exe'),
    ['-NoLogo', '-NoProfile', '-NonInteractive', '-ExecutionPolicy', 'Bypass', '-Command', command],
    {
      encoding: 'utf8',
      windowsHide: true,
      timeout: 120_000,
      env: createWindowsPowerShellEnvironment({ ...process.env, YOUYU_SIGNING_TARGET_JSON: JSON.stringify(target) })
    }
  );
  return JSON.parse(stdout.trim());
}

export function inspectAuthenticodeTargets(targets) {
  return Promise.all(targets.map(inspectTarget));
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
