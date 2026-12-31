import { execFile } from 'node:child_process';
import { cp, mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { isDeepStrictEqual, promisify } from 'node:util';
import { candidate, checkFiles } from './patch-set.mjs';
import { publicKey } from './desktop-release.mjs';
import { testBinary } from './go-test.mjs';
import { parallel } from './release-transfer.mjs';
import { releaseBases, syncSiteDeltas } from './update-deltas.mjs';

export async function replayUpdates({ version, bases, root, current, archiveRoot }) {
  if (!Array.isArray(bases) || !isDeepStrictEqual(releaseBases(version, bases.join(',')), bases))
    throw new Error('回放基底无效');
  const work = await mkdtemp(join(root, 'replay-'));
  const binary = join(work, process.platform === 'win32' ? 'update.test.exe' : 'update.test');
  const updates = join(root, 'updates');
  try {
    await parallel(
      [
        () => syncSiteDeltas({ version, releaseDir: current, archiveRoot, directory: updates, localOnly: true }),
        () => promisify(execFile)('go', ['-C', 'native/mygo', 'test', '-c', '-o', binary, './internal/update'])
      ],
      2,
      (run) => run()
    );
    const required = ['TestReleaseDelivery', 'TestReleaseDelivery/mac-arm64', 'TestReleaseDelivery/windows-x64'];
    await parallel(bases, 3, async (from) => {
      const fixture = join(work, from);
      for (const [dir, source] of [
        ['current', current],
        ['previous', join(archiveRoot, from)],
        ['updates', updates]
      ]) {
        await cp(source, join(fixture, dir), { recursive: true, force: false, errorOnExist: true });
      }
      await writeFile(join(fixture, 'channel.json'), JSON.stringify({ publicKey, version, from }));
      await testBinary(binary, '-test.run=^TestReleaseDelivery$', required, 'internal/update', {
        ...process.env,
        YOUYU_UPDATE_FIXTURE: fixture
      });
      console.log('Replayed public update', from, version);
    });
  } finally {
    await rm(work, { recursive: true, force: true });
  }
}

// This entry point accepts published bytes only. Never invoke the publisher,
// installer, signing code, or a remote workflow from a rehearsal.
export async function rehearse(archiveRoot, version, bases) {
  if (!/^\d+\.\d+\.\d+$/.test(version)) throw new Error('演练版本无效');
  releaseBases(version, bases.join(','));
  const started = performance.now();
  const current = join(archiveRoot, version);
  const { manifest, feeds, names } = await candidate({ version, releaseDir: current });
  for (const data of feeds.values()) {
    const { delta, deltas = [] } = JSON.parse(data);
    if ([...deltas, ...(delta ? [delta] : [])].some((p) => !bases.includes(p.from)))
      throw new Error('演练缺少签名指定的历史基底');
  }
  for (const from of bases) await candidate({ version: from, releaseDir: join(archiveRoot, from) });
  const root = await mkdtemp(join(tmpdir(), 'youyu-rehearse-'));
  try {
    await replayUpdates({ version, bases, root, current, archiveRoot });
    await checkFiles(join(root, 'updates'), names);
    return { version, bases, manifest, patches: names.length, ms: Math.round(performance.now() - started) };
  } finally {
    await rm(root, { recursive: true, force: true });
  }
}

if (import.meta.main) {
  const [archive, ...versions] = process.argv.slice(2);
  if (!archive || versions.length !== 4) throw new Error('请提供归档根目录和从旧到新的四个正式版本');
  console.log(JSON.stringify(await rehearse(resolve(archive), versions.pop(), versions.reverse())));
}
