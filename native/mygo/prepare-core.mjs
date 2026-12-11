import { createHash } from 'node:crypto';
import { spawnSync } from 'node:child_process';
import { readFileSync, writeFileSync, mkdirSync, renameSync, rmSync } from 'node:fs';
import { gunzipSync } from 'node:zlib';
import { resolve } from 'node:path';

const here = import.meta.dirname;
const root = resolve(here, '../..');
if (process.platform !== 'darwin' || process.arch !== 'arm64')
  throw new Error('This downloader is for darwin-arm64 only');
const manifest = JSON.parse(readFileSync(resolve(here, 'mihomo-darwin-arm64.json'), 'utf8'));
const step = (file, args) => {
  const result = spawnSync(file, args, { cwd: root, stdio: 'inherit', timeout: 120_000 });
  if (result.error || result.status !== 0) throw new Error(`${file} failed (${result.status ?? result.error.code})`);
};
// Keep the inherited proxy environment for both preflight and the download.
step('npm', ['run', 'release:network:preflight']);
const cache = resolve(here, '.cache/runtime');
mkdirSync(cache, { recursive: true, mode: 0o700 });
const archive = resolve(cache, `${manifest.asset}.partial`);
try {
  step('curl', [
    '--fail',
    '--location',
    '--silent',
    '--show-error',
    '--connect-timeout',
    '15',
    '--max-time',
    '90',
    '--speed-limit',
    '65536',
    '--speed-time',
    '15',
    '--max-filesize',
    String(manifest.size),
    '--output',
    archive,
    manifest.url
  ]);
  const compressed = readFileSync(archive);
  const sha256 = (data) => createHash('sha256').update(data).digest('hex');
  if (compressed.length !== manifest.size || sha256(compressed) !== manifest.sha256)
    throw new Error('Mihomo archive size or SHA256 mismatch');
  const binary = gunzipSync(compressed, { maxOutputLength: 80 * 1024 * 1024 });
  const path = resolve(cache, 'mihomo');
  writeFileSync(`${path}.partial`, binary, { mode: 0o700 });
  renameSync(`${path}.partial`, path);
  writeFileSync(
    resolve(cache, 'verified.json'),
    JSON.stringify(
      { ...manifest, binaryPath: path, binarySha256: sha256(binary), binarySize: binary.length },
      null,
      2
    ) + '\n',
    { mode: 0o600 }
  );
  console.log(
    `Mihomo ${manifest.version} darwin-arm64 verified: ${compressed.length} archive bytes, ${binary.length} binary bytes`
  );
} finally {
  rmSync(archive, { force: true });
}
