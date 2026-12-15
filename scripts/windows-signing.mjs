import { execFileSync, spawnSync } from 'node:child_process';
import { join, win32 } from 'node:path';

export const windowsTimestampServer = 'https://timestamp.digicert.com';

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

export function assertWindowsSigningEnvironment(env) {
  const enforcement = normalizeOptionalString(env.YOUYU_REQUIRE_CODE_SIGNING);
  if (enforcement && enforcement !== '0' && enforcement !== '1') {
    throw new Error('YOUYU_REQUIRE_CODE_SIGNING must be either 0 or 1');
  }

  const signingMaterialNames = [
    'YOUYU_WINDOWS_CERT_SHA1',
    'CSC_LINK',
    'WIN_CSC_LINK',
    'CSC_KEY_PASSWORD',
    'WIN_CSC_KEY_PASSWORD',
    'YOUYU_WINDOWS_PUBLISHER_NAME'
  ];
  const detectedSigningMaterials = signingMaterialNames.filter((name) => normalizeOptionalString(env[name]));
  const required = enforcement === '1';
  const publisherName = normalizeOptionalString(env.YOUYU_WINDOWS_PUBLISHER_NAME);
  if (!required && detectedSigningMaterials.length > 0) {
    throw new Error(
      `Windows signing material is configured (${detectedSigningMaterials.join(', ')}) but YOUYU_REQUIRE_CODE_SIGNING is not 1`
    );
  }
  if (!required) return { required: false, publisherName };

  if (!/^[A-Fa-f0-9]{40}$/.test(env.YOUYU_WINDOWS_CERT_SHA1 || '')) {
    throw new Error(
      'YOUYU_REQUIRE_CODE_SIGNING=1 requires YOUYU_WINDOWS_CERT_SHA1 in the current user certificate store'
    );
  }
  if (!publisherName) {
    throw new Error('YOUYU_REQUIRE_CODE_SIGNING=1 requires YOUYU_WINDOWS_PUBLISHER_NAME');
  }
  return { required: true, publisherName };
}

export function createWindowsSigningTargets(directory, installer) {
  return [
    { role: 'mihomo-core', path: join(directory, 'resources', 'mihomo.exe') },
    { role: 'application', path: join(directory, 'YouYu.exe') },
    { role: 'installer', path: installer }
  ];
}

export function windowsSigner(directory, installer) {
  const { required, publisherName } = assertWindowsSigningEnvironment(process.env);
  if (!required) throw new Error('Windows 分发包必须启用签名');
  const targets = createWindowsSigningTargets(directory, installer);
  const thumbprint = process.env.YOUYU_WINDOWS_CERT_SHA1.toUpperCase();
  return {
    sign(role) {
      const { path } = targets.find((item) => item.role === role);
      execFileSync(
        'signtool.exe',
        ['sign', '/fd', 'SHA256', '/sha1', thumbprint, '/tr', windowsTimestampServer, '/td', 'SHA256', path],
        { windowsHide: true, stdio: 'inherit' }
      );
    },
    verify() {
      const records = inspectAuthenticodeTargets(targets);
      const result = validateAuthenticodeRecords(records, { expectedPublisher: publisherName });
      if (result.signerThumbprint !== thumbprint || result.targetCount !== targets.length)
        throw new Error('签名证书或文件数不符');
    }
  };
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

export function validateAuthenticodeRecords(records, { expectedPublisher }) {
  if (!Array.isArray(records) || records.length === 0) throw new Error('Authenticode target list is empty');
  const normalizedPublisher = normalizeOptionalString(expectedPublisher);
  let signerThumbprint;

  for (const record of records) {
    if (record.status !== 'Valid') {
      throw new Error(`Authenticode ${record.role ?? record.path} status is ${String(record.status)}`);
    }
    const subject = normalizeOptionalString(record.subject);
    const thumbprint = normalizeOptionalString(record.thumbprint)?.toUpperCase();
    if (!subject || !thumbprint) throw new Error(`Authenticode ${record.role ?? record.path} has no signer`);
    if (normalizedPublisher && !matchesUpdaterPublisher(subject, normalizedPublisher)) {
      throw new Error(`Authenticode ${record.role ?? record.path} signer does not match ${expectedPublisher}`);
    }
    if (!normalizeOptionalString(record.timestampSubject)) {
      throw new Error(`Authenticode ${record.role ?? record.path} is missing an RFC3161 timestamp`);
    }
    if (signerThumbprint && signerThumbprint !== thumbprint) {
      throw new Error('Authenticode targets are not signed by the same certificate');
    }
    signerThumbprint = thumbprint;
  }

  return { signerThumbprint, targetCount: records.length };
}

function matchesUpdaterPublisher(subject, expectedPublisher) {
  const subjectFields = parseDistinguishedName(subject);
  const expectedFields = parseDistinguishedName(expectedPublisher);
  if (expectedFields.size > 0) {
    return [...expectedFields].every(([key, value]) => subjectFields.get(key) === value);
  }
  return expectedPublisher === subjectFields.get('CN');
}

// Match the RFC2253 subject fields used by existing publisher configurations.
// separators and escaping are normalized, while attribute names and values remain exact.
function parseDistinguishedName(sequence) {
  let quoted = false;
  let key = null;
  let token = '';
  let nextNonSpace = 0;
  const value = sequence.trim();
  const result = new Map();

  for (let index = 0; index <= value.length; index += 1) {
    if (index === value.length) {
      if (key !== null) result.set(key, token);
      break;
    }

    const character = value[index];
    if (quoted) {
      if (character === '"') {
        quoted = false;
        continue;
      }
    } else {
      if (character === '"') {
        quoted = true;
        continue;
      }
      if (character === '\\') {
        index += 1;
        const ordinal = Number.parseInt(value.slice(index, index + 2), 16);
        if (Number.isNaN(ordinal)) {
          token += value[index] ?? '';
        } else {
          index += 1;
          token += String.fromCharCode(ordinal);
        }
        continue;
      }
      if (key === null && character === '=') {
        key = token;
        token = '';
        continue;
      }
      if (character === ',' || character === ';' || character === '+') {
        if (key !== null) result.set(key, token);
        key = null;
        token = '';
        continue;
      }
    }

    if (character === ' ' && !quoted) {
      if (token.length === 0) continue;
      if (index > nextNonSpace) {
        nextNonSpace = index;
        while (value[nextNonSpace] === ' ') nextNonSpace += 1;
      }
      if (
        nextNonSpace >= value.length ||
        value[nextNonSpace] === ',' ||
        value[nextNonSpace] === ';' ||
        (key === null && value[nextNonSpace] === '=') ||
        (key !== null && value[nextNonSpace] === '+')
      ) {
        index = nextNonSpace - 1;
        continue;
      }
    }
    token += character;
  }

  return result;
}

function normalizeOptionalString(value) {
  return typeof value === 'string' && value.trim() ? value.trim() : undefined;
}
