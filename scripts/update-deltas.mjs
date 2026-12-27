import { execFileSync } from 'node:child_process';
import { createHash, randomUUID } from 'node:crypto';
import { createReadStream } from 'node:fs';
import { mkdir, mkdtemp, readFile, readdir, rename, rm, stat, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { desktopFiles, validBaseVersion, verifyBase } from './desktop-release.mjs';

async function digest(file) {
  const h = createHash('sha256');
  let size = 0;
  for await (const bytes of createReadStream(file)) {
    h.update(bytes);
    size += bytes.length;
  }
  return { size, sha256: h.digest('hex') };
}

async function makePatch({ target, version, from, archiveRoot, current, output, publicKey }) {
  if (!validBaseVersion(from, version)) throw new Error('增量更新基准版本无效');
  const base = desktopFiles(from).files.find((f) => f.target === target);
  const work = await mkdtemp(join(tmpdir(), 'youyu-delta-'));
  try {
    let oldDir = archiveRoot && join(archiveRoot, from);
    if (
      !oldDir ||
      !(await stat(oldDir).catch((e) => {
        if (e.code !== 'ENOENT') throw e;
      }))
    ) {
      oldDir = work;
      execFileSync(
        'gh',
        [
          'release',
          'download',
          'v' + from,
          '--repo',
          'fishknowsss/YouYu',
          '--dir',
          work,
          '--pattern',
          base.file,
          '--pattern',
          base.feed
        ],
        { stdio: 'inherit' }
      );
    }
    const old = join(oldDir, base.file);
    verifyBase(JSON.parse(await readFile(join(oldDir, base.feed), 'utf8')), target, from, await digest(old), publicKey);
    execFileSync(
      'go',
      [
        '-C',
        'native/mygo',
        'run',
        '-mod=readonly',
        './cmd/updatedelta',
        '-target',
        target,
        '-from',
        from,
        '-old',
        resolve(old),
        '-new',
        resolve(current),
        '-out',
        resolve(output)
      ],
      { stdio: 'inherit' }
    );
    return await digest(output);
  } finally {
    await rm(work, { recursive: true, force: true });
  }
}

// Each builder creates and round-trips its patch before the isolated signing step.
export async function prepareDelta({ version, from, target, dir, archiveRoot, publicKey }) {
  const entry = desktopFiles(version).files.find((f) => f.target === target);
  if (!entry) throw new Error('增量平台无效');
  const current = join(dir, entry.file);
  const file = join(dir, 'update.yyd');
  const patch = await makePatch({ version, from, target, archiveRoot, current, output: file, publicKey });
  await writeFile(join(dir, 'delta-from.txt'), from, { flag: 'wx' });
  console.log('Verified delta', JSON.stringify({ target, from, version, patch, full: await digest(current) }));
}

export async function preparedDeltas(directory, version) {
  const result = new Map();
  let previous;
  for (const { target, file } of desktopFiles(version).files) {
    const dir = join(directory, target);
    const from = await readFile(join(dir, 'delta-from.txt'), 'utf8');
    if (!validBaseVersion(from, version) || (previous && previous !== from)) throw new Error('增量更新基准版本不符');
    previous = from;
    const { sha256, size } = await digest(join(dir, 'update.yyd'));
    if (!size) throw new Error('空增量包');
    if (size <= 16 * 1024 * 1024 && size * 4 <= (await stat(join(dir, file))).size * 3)
      result.set(target, { from, size, sha256 });
  }
  return result;
}

// Rebuild from signed release files. Only publish exact matches to the signed descriptors.
export async function syncSiteDeltas({ version, releaseDir, archiveRoot, directory, publicKey }) {
  await mkdir(dirname(directory), { recursive: true });
  const staging = await mkdtemp(directory + '-tmp-');
  const backup = directory + '-old-' + randomUUID();
  let saved = false;
  try {
    for (const { target, file, feed } of desktopFiles(version).files) {
      const { delta } = JSON.parse(await readFile(join(releaseDir, feed), 'utf8'));
      if (!delta) continue;
      if (!/^[a-f0-9]{64}$/.test(delta.sha256)) throw new Error('增量更新摘要无效');
      const output = join(staging, delta.sha256 + '.yyd');
      const patch = await makePatch({
        target,
        version,
        from: delta.from,
        archiveRoot,
        current: join(releaseDir, file),
        output,
        publicKey
      });
      if (patch.sha256 !== delta.sha256 || patch.size !== delta.size) throw new Error('重建的增量文件不匹配 ' + target);
    }
    try {
      const previous = await readdir(directory, { withFileTypes: true });
      if (previous.some((f) => !f.isFile() || !/^[a-f0-9]{64}\.yyd$/.test(f.name)))
        throw new Error('拒绝覆盖含其他文件的更新目录');
      await rename(directory, backup);
      saved = true;
    } catch (e) {
      if (e.code !== 'ENOENT') throw e;
    }
    try {
      await rename(staging, directory);
    } catch (e) {
      if (saved) await rename(backup, directory);
      throw e;
    }
    if (saved) await rm(backup, { recursive: true });
  } finally {
    await rm(staging, { recursive: true, force: true });
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const version = JSON.parse(await readFile('package.json', 'utf8')).version;
  const target = process.argv[2];
  const from = process.env.YOUYU_DELTA_FROM;
  if (!validBaseVersion(from, version)) throw new Error('缺少有效的上个正式版本');
  await prepareDelta({ version, target, from, dir: resolve('out/desktop', target) });
}
