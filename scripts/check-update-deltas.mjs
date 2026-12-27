// Offline rehearsal with two public releases and a throwaway signing key.
import { execFileSync } from 'node:child_process';
import { generateKeyPairSync } from 'node:crypto';
import { copyFile, mkdir, mkdtemp, readdir, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { desktopFiles, validBaseVersion } from './desktop-release.mjs';
import { createReleaseSha256Manifest, verifyReleaseSha256Manifest } from './release-sha256-manifest.mjs';
import { prepareDelta, preparedDeltas, syncSiteDeltas } from './update-deltas.mjs';

const [from, version] = process.argv.slice(2);
if (!/^\d+\.\d+\.\d+$/.test(version) || !validBaseVersion(from, version))
  throw new Error('请指定两个依次递增的归档版本');
const archiveRoot = resolve('release-archive');
for (const v of [from, version]) {
  await verifyReleaseSha256Manifest({ version: v, releaseDir: join(archiveRoot, v) });
}
const tmp = await mkdtemp(join(tmpdir(), 'youyu-delta-check-'));
try {
  const releaseDir = join(tmp, 'current');
  const previous = join(tmp, 'previous');
  await mkdir(releaseDir);
  await mkdir(previous);
  for (const name of await readdir(join(archiveRoot, version))) {
    if (!name.endsWith('.json') && name !== 'SHA256SUMS.txt')
      await copyFile(join(archiveRoot, version, name), join(releaseDir, name));
  }
  for (const { target, file } of desktopFiles(version).files) {
    const dir = join(tmp, target);
    await mkdir(dir);
    const old = desktopFiles(from).files.find((f) => f.target === target).file;
    await copyFile(join(archiveRoot, from, old), join(previous, old));
    await copyFile(join(releaseDir, file), join(dir, file));
    await prepareDelta({ from, version, target, dir, archiveRoot });
  }
  const deltas = await preparedDeltas(tmp, version);
  if (deltas.size !== 2) throw new Error('该版本组合未产生双端可用补丁');
  const keys = generateKeyPairSync('ed25519');
  const publicKey = keys.publicKey.export({ type: 'spki', format: 'der' }).subarray(-32).toString('base64');
  await writeFile(join(tmp, 'channel.json'), JSON.stringify({ publicKey, version, from }));
  await createReleaseSha256Manifest({ version, releaseDir, publicKey, signingKey: keys.privateKey, deltas });
  await verifyReleaseSha256Manifest({ version, releaseDir, publicKey });
  await syncSiteDeltas({ version, releaseDir, archiveRoot, directory: join(tmp, 'updates') });
  execFileSync(
    'go',
    ['-C', 'native/mygo', 'test', '-count=1', '-v', '-run', '^TestReleaseDelivery$', './internal/update'],
    { env: { ...process.env, YOUYU_UPDATE_FIXTURE: tmp }, stdio: 'inherit' }
  );
} finally {
  await rm(tmp, { recursive: true, force: true });
}
