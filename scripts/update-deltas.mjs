import { parallel } from './release-transfer.mjs';
import { replaceSiteFiles } from './site-update-files.mjs';
import { execFile, execFileSync } from 'node:child_process';
import { promisify } from 'node:util';
import { createHash } from 'node:crypto';
import { createReadStream } from 'node:fs';
import { mkdtemp, readFile, readdir, rm, stat, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { constants, crc32, gunzipSync, inflateRawSync, zstdDecompressSync } from 'node:zlib';
import {
  desktopFiles,
  fitsDelta,
  maxBases,
  requiresFullInstaller,
  validBaseVersion,
  verifyBase
} from './desktop-release.mjs';

const repository = 'fishknowsss/YouYu';
const maxRaw = 264 * 1024 * 1024;
const maxFull = 128 * 1024 * 1024;
const sha256 = (bytes) => createHash('sha256').update(bytes).digest('hex');
const legacyPatch = (target, version) => target === 'mac-arm64' || validBaseVersion(version, '2.4.10');

function checkBases(version, bases) {
  if (
    !Array.isArray(bases) ||
    !bases.length ||
    bases.length > maxBases ||
    bases.some((from, i) => !validBaseVersion(from, i ? bases[i - 1] : version))
  )
    throw new Error('增量基底版本或顺序无效');
  return bases;
}

export function releaseBases(version, raw) {
  const bases = checkBases(version, raw?.split(','));
  if (bases.length !== maxBases) throw new Error('缺少正式增量基底');
  return bases;
}

function publishedReleases() {
  return JSON.parse(
    execFileSync(
      'gh',
      [
        'release',
        'list',
        '--repo',
        repository,
        '--exclude-drafts',
        '--exclude-pre-releases',
        '--limit',
        String(maxBases + 1),
        '--json',
        'tagName,isLatest'
      ],
      { encoding: 'utf8' }
    )
  );
}

export function publishedBases(version, rehearsal, tags = publishedReleases()) {
  if (tags[0]?.isLatest !== true) throw new Error('最新正式版本与发布列表不符');
  if (rehearsal && tags[0].tagName === 'v' + version) tags.shift();
  const versions = tags.slice(0, maxBases).map(({ tagName }) => /^v(\d+\.\d+\.\d+)$/.exec(tagName)?.[1]);
  return releaseBases(version, versions.join(','));
}

async function digest(file) {
  const h = createHash('sha256');
  let size = 0;
  for await (const bytes of createReadStream(file)) {
    h.update(bytes);
    size += bytes.length;
  }
  return { size, sha256: h.digest('hex') };
}

async function downloadBase(base, from, directory) {
  await promisify(execFile)('gh', [
    'release',
    'download',
    'v' + from,
    '--repo',
    repository,
    '--dir',
    directory,
    '--pattern',
    base.file,
    '--pattern',
    base.feed
  ]);
}

async function makePatches({ target, version, from, archiveRoot, current, legacy, content, publicKey, localOnly }) {
  if (!validBaseVersion(from, version)) throw new Error('增量更新基准版本无效');
  const replayOnly = requiresFullInstaller(target, from, version);
  if (replayOnly && (legacy || content)) throw new Error('旧版 Windows 只能使用新版完整安装包');
  const base = desktopFiles(from).files.find((f) => f.target === target);
  const work = await mkdtemp(join(tmpdir(), 'youyu-delta-'));
  try {
    // Exercise the same differential reconstruction for every pinned base.
    // A replay-only file never enters the build artifact or the signing job.
    if (replayOnly) content = join(work, 'replay.yyd');
    let oldDir = archiveRoot && join(archiveRoot, from);
    if (
      !oldDir ||
      !(await stat(oldDir).catch((e) => {
        if (e.code !== 'ENOENT') throw e;
      }))
    ) {
      if (localOnly) throw new Error('缺少本地回放基底 ' + from);
      oldDir = work;
      await downloadBase(base, from, work);
    }
    const old = join(oldDir, base.file);
    verifyBase(JSON.parse(await readFile(join(oldDir, base.feed), 'utf8')), target, from, await digest(old), publicKey);
    const info = join(work, 'content.json');
    await promisify(execFile)(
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
        ...(legacy ? ['-out', resolve(legacy)] : []),
        ...(content ? ['-content', resolve(content), '-info', info] : [])
      ],
      { windowsHide: true }
    );
    const result = {};
    if (legacy) result.delta = { from, ...(await digest(legacy)) };
    if (content) {
      const { contentSize, contentSHA256, algorithm } = JSON.parse(await readFile(info, 'utf8'));
      const patch = { from, ...(await digest(content)), contentSize, contentSHA256, algorithm };
      if (replayOnly) result.replay = await checkedPatch(content, from, patch, contentSHA256, false);
      else result.content = patch;
    }
    return result;
  } finally {
    await rm(work, { recursive: true, force: true });
  }
}

// Each builder creates and round-trips its patches before the isolated signing step.
export async function prepareDelta({ version, bases, target, dir, archiveRoot, publicKey }) {
  const entry = desktopFiles(version).files.find((f) => f.target === target);
  if (!entry) throw new Error('增量平台无效');
  const current = join(dir, entry.file);
  const full = await digest(current);
  // Join every child, including on failure. Each base uses its own files.
  const completed = await Promise.allSettled(
    checkBases(version, bases).map((from) =>
      makePatches({
        target,
        version,
        from,
        archiveRoot,
        current,
        publicKey,
        legacy: from === bases[0] && legacyPatch(target, version) ? join(dir, 'update.yyd') : undefined,
        content: requiresFullInstaller(target, from, version) ? undefined : join(dir, from + '.yyd')
      })
    )
  );
  const results = completed.map((item, i) => {
    if (item.status === 'rejected') throw item.reason;
    console.log('Verified delta', JSON.stringify({ target, from: bases[i], version, ...item.value, full }));
    return item.value;
  });
  await writeFile(join(dir, 'deltas.json'), JSON.stringify({ target, version, full, results }), { flag: 'wx' });
  // Exercise the signer's independent extraction in Validate, before tagging.
  await checkTarget(dir, entry, version, bases);
}

export function deltaFile({ sha256, size }) {
  if (!/^[a-f0-9]{64}$/.test(sha256) || !Number.isSafeInteger(size) || size < 1 || size > 16 * 1024 * 1024)
    throw new Error('增量更新文件名无效');
  return sha256 + '-' + size + '.yyd';
}

export function windowsContent(bytes, version) {
  if (legacyPatch('windows-x64', version)) {
    // Rehearsals with archived installers use the original single gzip member.
    const marker = Buffer.from('1f8b08000000000002ff', 'hex');
    const start = bytes.indexOf(marker);
    if (start < 1) throw new Error('找不到历史安装载荷');
    const { buffer, engine } = inflateRawSync(bytes.subarray(start + marker.length), {
      info: true,
      maxOutputLength: maxRaw
    });
    const end = start + marker.length + engine.bytesWritten;
    if (bytes.readUInt32LE(end) !== crc32(buffer) || bytes.readUInt32LE(end + 4) !== buffer.length)
      throw new Error('历史安装载荷损坏');
    return buffer;
  }
  const marker = Buffer.from('YouYuWinZstd1\n');
  let frame;
  for (let i = bytes.indexOf(marker); i >= 0; i = bytes.indexOf(marker, i + marker.length)) {
    const start = i + marker.length + 8;
    if (!i || start + 4 > bytes.length || bytes.readUInt32LE(start) !== 0xfd2fb528) continue;
    const size = bytes.readUInt32LE(start - 8),
      raw = bytes.readUInt32LE(start - 4);
    if (size < 4 || size > maxFull || start + size > bytes.length || !raw || raw > maxRaw) continue;
    if (frame) throw new Error('Windows 安装载荷重复');
    frame = { data: bytes.subarray(start, start + size), raw };
  }
  if (!frame) throw new Error('找不到 Windows 安装载荷');
  const { buffer, engine } = zstdDecompressSync(frame.data, {
    info: true,
    maxOutputLength: frame.raw,
    params: { [constants.ZSTD_d_windowLogMax]: 23 }
  });
  if (buffer.length !== frame.raw || engine.bytesWritten !== frame.data.length)
    throw new Error('Windows 安装载荷长度不符');
  return buffer;
}

function checkDigest(bytes, expected) {
  const digest = sha256(bytes);
  if (!bytes.length || bytes.length !== expected?.size || digest !== expected.sha256)
    throw new Error('更新文件与构建记录不符');
  return digest;
}

async function checkedPatch(file, from, expected, output, legacy) {
  const bytes = await readFile(file);
  const hash = checkDigest(bytes, expected);
  if (
    bytes.length <= (legacy ? 84 : 80) ||
    from !== expected.from ||
    !bytes.subarray(0, 8).equals(Buffer.from(legacy ? 'YYDELTA1' : 'YYDELTA2')) ||
    bytes.subarray(40, 72).toString('hex') !== output
  )
    throw new Error('补丁版本或还原摘要不符');
  const patch = { from, size: bytes.length, sha256: hash };
  if (legacy) return patch;
  const algorithm = [null, 'copy', 'add'][bytes.readUInt32LE(72)];
  const contentSize = bytes.readUInt32LE(76);
  if (
    !algorithm ||
    algorithm !== expected.algorithm ||
    contentSize !== expected.contentSize ||
    output !== expected.contentSHA256
  )
    throw new Error('补丁算法或还原内容不符');
  return { ...patch, contentSize, contentSHA256: output, algorithm };
}

async function checkTarget(dir, { target, file }, version, bases, releaseDir = dir) {
  const receipt = JSON.parse(await readFile(join(dir, 'deltas.json'), 'utf8'));
  if (
    receipt.target !== target ||
    receipt.version !== version ||
    !Array.isArray(receipt.results) ||
    receipt.results.length !== bases.length
  )
    throw new Error('增量构建记录不符');
  const asset = join(releaseDir, file);
  if ((await stat(asset)).size > maxFull) throw new Error('完整更新包过大');
  const full = await readFile(asset);
  const fullHash = checkDigest(full, receipt.full);
  const raw = target === 'mac-arm64' ? gunzipSync(full, { maxOutputLength: maxRaw }) : windowsContent(full, version);
  const rawHash = sha256(raw);
  const patches = {};
  if (legacyPatch(target, version)) {
    const delta = await checkedPatch(join(dir, 'update.yyd'), bases[0], receipt.results[0].delta, fullHash, true);
    if (fitsDelta(delta.size, full.length)) patches.delta = delta;
  }
  const deltas = [];
  const allowedFiles = new Set(legacyPatch(target, version) ? ['update.yyd'] : []);
  for (const [index, from] of bases.entries()) {
    const result = receipt.results[index];
    if (requiresFullInstaller(target, from, version)) {
      const replay = result?.replay;
      if (
        replay?.from !== from ||
        'delta' in result ||
        'content' in result ||
        !Number.isSafeInteger(replay.size) ||
        replay.size <= 80 ||
        replay.size > maxFull ||
        typeof replay.sha256 !== 'string' ||
        !/^[a-f0-9]{64}$/.test(replay.sha256) ||
        !['copy', 'add'].includes(replay.algorithm) ||
        replay.contentSize !== raw.length ||
        replay.contentSHA256 !== rawHash
      )
        throw new Error('Windows 完整安装包回放记录不符');
      continue;
    }
    allowedFiles.add(from + '.yyd');
    const content = await checkedPatch(join(dir, from + '.yyd'), from, result.content, rawHash, false);
    if (content.contentSize !== raw.length) throw new Error('补丁还原长度与安装载荷不符');
    if (fitsDelta(content.size, full.length)) deltas.push(content);
  }
  if ((await readdir(dir)).some((name) => name.endsWith('.yyd') && !allowedFiles.has(name)))
    throw new Error('构建产物含发布策略未允许的补丁');
  if (deltas.length) patches.deltas = deltas;
  return patches;
}

// Cross-check the unsigned builder receipts against the actual release files.
// No builder code or binaries are executed by the signer.
export async function preparedDeltas(directory, version, bases, releaseDir) {
  checkBases(version, bases);
  const result = new Map();
  for (const entry of desktopFiles(version).files) {
    const patches = await checkTarget(join(directory, entry.target), entry, version, bases, releaseDir);
    if (patches.delta || patches.deltas) result.set(entry.target, patches);
  }
  return result;
}

// Rebuild from signed release files. Only publish exact matches to the signed descriptors.
export async function syncSiteDeltas({ version, releaseDir, archiveRoot, directory, publicKey, localOnly }) {
  await replaceSiteFiles(
    directory,
    (name) => /^[a-f0-9]{64}-[1-9]\d{0,7}\.yyd$/.test(name),
    async (staging) => {
      const jobs = [];
      for (const { target, file, feed } of desktopFiles(version).files) {
        const { delta, deltas = [] } = JSON.parse(await readFile(join(releaseDir, feed), 'utf8'));
        const bases = new Set([...(delta ? [delta.from] : []), ...deltas.map((d) => d.from)]);
        for (const from of bases) {
          const legacy = delta?.from === from ? delta : undefined;
          const content = deltas.find((item) => item.from === from);
          jobs.push(async () => {
            const rebuilt = await makePatches({
              target,
              version,
              from,
              archiveRoot,
              localOnly,
              current: join(releaseDir, file),
              publicKey,
              legacy: legacy && join(staging, deltaFile(legacy)),
              content: content && join(staging, deltaFile(content))
            });
            for (const [name, patch] of Object.entries(rebuilt)) {
              const signed = name === 'delta' ? legacy : content;
              if (Object.keys(patch).some((key) => patch[key] !== signed[key]))
                throw new Error('重建的增量文件不匹配 ' + target + ' ' + from);
            }
          });
        }
      }
      await parallel(jobs, 3, (job) => job());
    }
  );
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  const version = JSON.parse(await readFile('package.json', 'utf8')).version;
  const target = process.argv[2];
  if (target === '--bases') console.log(publishedBases(version, process.argv.includes('--rehearsal')).join(','));
  else {
    const bases =
      process.env.GITHUB_WORKFLOW === 'Validate'
        ? publishedBases(version, true, JSON.parse(process.env.YOUYU_VALIDATE_RELEASES))
        : releaseBases(version, process.env.YOUYU_DELTA_BASES);
    const archiveRoot =
      process.env.RUNNER_TEMP &&
      (process.env.YOUYU_PREFETCH_RELEASE === '1' ||
        (process.env.GITHUB_WORKFLOW === 'Validate' && target === 'windows-x64'))
        ? join(process.env.RUNNER_TEMP, 'youyu-bases')
        : undefined;
    if (process.argv.includes('--sample-base'))
      console.log(bases.find((from) => !requiresFullInstaller(target, from, version)) ?? '');
    else if (process.argv.includes('--prefetch')) {
      if (!archiveRoot) throw new Error('需要隔离的预取目录');
      await Promise.all(
        bases.map((from) =>
          downloadBase(
            desktopFiles(from).files.find((f) => f.target === target),
            from,
            join(archiveRoot, from)
          )
        )
      );
      console.log('Prefetched bases', target, bases.join(','));
    } else await prepareDelta({ version, target, bases, archiveRoot, dir: resolve('out/desktop', target) });
  }
}
