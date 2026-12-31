import { createHash } from 'node:crypto';
import { copyFile, lstat, mkdir, readFile, readdir, rename, rm, writeFile } from 'node:fs/promises';
import { dirname, join } from 'node:path';
import { isDeepStrictEqual } from 'node:util';
import { desktopFiles, processFeeds, validBaseVersion } from './desktop-release.mjs';
import { verifyReleaseSha256Manifest } from './release-sha256-manifest.mjs';
import { deltaFile, syncSiteDeltas } from './update-deltas.mjs';

export const stagePath = 'site/patch-stage.json';
const patches = 'docs/updates';
const current = 'docs/feeds';
const previous = 'site/previous-feeds';
const published = 'site/published.json';
const legacy = 'docs/mac/latest-mac-arm64.json';
const mac = 'latest-mac-arm64.json';
const journal = '.cache/patch-switch';
export const hash = (bytes) => createHash('sha256').update(bytes).digest('hex');
const readJSON = async (file) => JSON.parse(await readFile(file, 'utf8'));
const save = (file, value) => writeFile(file, JSON.stringify(value, null, 2) + '\n', { flag: 'wx' });
const unique = (...lists) => [...new Set(lists.flat())].sort();
const exists = async (path) =>
  lstat(path).catch((error) => {
    if (error.code !== 'ENOENT') throw error;
  });

async function files(path) {
  if (!(await lstat(path)).isDirectory()) throw new Error('更新目录无效 ' + path);
  return (await readdir(path, { withFileTypes: true }))
    .map((entry) => {
      if (!entry.isFile()) throw new Error('只允许普通文件 ' + entry.name);
      return entry.name;
    })
    .sort();
}

export async function signedSet(directory, version, publicKey) {
  const digests = new Map();
  const names = [];
  const feeds = new Map();
  for (const { file, feed } of desktopFiles(version).files) {
    const path = join(directory, feed);
    const info = await lstat(path);
    if (!info.isFile() || info.size > 16384) throw new Error('更新描述无效');
    const data = await readFile(path);
    const descriptor = JSON.parse(data);
    const { size, sha256, delta, deltas = [] } = descriptor;
    if (!Number.isSafeInteger(size) || !/^[a-f0-9]{64}$/.test(sha256)) throw new Error('安装包描述无效');
    digests.set(file, { size, sha256 });
    digests.set(feed, { data });
    feeds.set(feed, data);
    names.push(...(delta ? [delta, ...deltas] : deltas).map(deltaFile));
  }
  // Detached copies have no installers alongside them. Authenticate all fields
  // used for routing and every patch with the same verifier as the sealed build.
  processFeeds({ version, digests, publicKey });
  return { version, feeds, names: unique(names) };
}

export async function candidate({ releaseDir, version, publicKey }) {
  await verifyReleaseSha256Manifest({ releaseDir, version, publicKey });
  const set = await signedSet(releaseDir, version, publicKey);
  return { ...set, manifest: hash(await readFile(join(releaseDir, 'SHA256SUMS.txt'))) };
}

function receipt(active, next) {
  if (!validBaseVersion(active.version, next.version) || !next.names.length)
    throw new Error('预部署必须包含更高版本的签名补丁');
  return { base: active.version, version: next.version, manifest: next.manifest, files: next.names };
}

export async function checkFiles(directory, names) {
  if (!isDeepStrictEqual(await files(directory), names)) throw new Error('补丁目录与发布清单不一致');
  for (const name of names) {
    const size = (await lstat(join(directory, name))).size;
    if (size > 16 * 1024 * 1024 || deltaFile({ size, sha256: hash(await readFile(join(directory, name))) }) !== name)
      throw new Error('补丁长度或摘要不一致 ' + name);
  }
}

async function localSet(root, folder, version, key) {
  const directory = join(root, folder);
  const set = await signedSet(directory, version, key);
  if (!isDeepStrictEqual(await files(directory), [...set.feeds.keys()].sort()))
    throw new Error('更新描述目录含有额外文件');
  return set;
}

export async function inspectSite(root, { version, publicKey, next } = {}) {
  const live = (await readJSON(join(root, published))).version;
  const prior = (await readJSON(join(root, previous, mac))).version;
  if (!validBaseVersion(prior, live) || (version && version !== live && !validBaseVersion(live, version)))
    throw new Error('保留版本或已发布版本顺序无效');
  const active = await localSet(root, current, live, publicKey);
  const retained = await localSet(root, previous, prior, publicKey);
  const compat = await readJSON(join(root, legacy));
  const feed = JSON.parse(active.feeds.get(mac));
  if (!['version', 'size', 'sha256', 'url', 'signature', 'signed'].every((k) => compat[k] === feed[k]))
    throw new Error('旧版 Mac 更新描述不匹配');
  const stage = await exists(join(root, stagePath));
  if (stage && !stage.isFile()) throw new Error('预部署清单无效');
  const pending = stage && (await readJSON(join(root, stagePath)));
  if (
    stage &&
    (pending?.base !== live ||
      !validBaseVersion(live, pending.version) ||
      (version && version !== pending.version) ||
      !/^[a-f0-9]{64}$/.test(pending.manifest) ||
      !Array.isArray(pending.files) ||
      !pending.files.length ||
      pending.files.some((name) => typeof name !== 'string' || !/^[a-f0-9]{64}-[1-9]\d{0,7}\.yyd$/.test(name)))
  )
    throw new Error('预部署清单无效');
  if (next && !isDeepStrictEqual(pending, receipt(active, next))) throw new Error('预部署与封存产物不一致');
  const names = unique(active.names, retained.names, pending?.files ?? []);
  const directory = join(root, patches);
  await checkFiles(directory, names);
  return { active, retained, pending, names, directory };
}

// Only swap known, checked paths. If the process is killed, leave the old
// snapshot and stop subsequent deployments until it is recovered.
export async function switchPaths(root, paths, build, verify) {
  const work = join(root, journal);
  await mkdir(dirname(work), { recursive: true });
  await mkdir(work);
  const staging = join(work, 'next'),
    old = join(work, 'old');
  const undo = [];
  let clean = true;
  try {
    for (const path of paths) {
      await mkdir(dirname(join(staging, path)), { recursive: true });
      await mkdir(dirname(join(old, path)), { recursive: true });
    }
    await build(staging);
    for (const path of paths) {
      const target = join(root, path),
        replacement = join(staging, path),
        backup = join(old, path);
      if (await exists(target)) {
        await rename(target, backup);
        undo.push(() => rename(backup, target));
      }
      if (await exists(replacement)) {
        await rename(replacement, target);
        undo.push(() => rename(target, replacement));
      }
    }
    await verify();
  } catch (error) {
    for (const revert of undo.reverse()) {
      try {
        await revert();
      } catch {
        clean = false;
      }
    }
    if (!clean) throw new Error('回退未完成，已保留 ' + work, { cause: error });
    throw error;
  } finally {
    if (clean) await rm(work, { recursive: true, force: true });
  }
}

export async function checkIdle(root) {
  if (await exists(join(root, journal))) throw new Error('检测到未结束的发布操作，请先核查 ' + journal);
}

export async function preparePatches({
  root,
  version,
  releaseDir,
  archiveRoot,
  publicKey,
  promote = false,
  rebuild = syncSiteDeltas
}) {
  await checkIdle(root);
  const next = await candidate({ version, releaseDir, publicKey });
  const { active, retained, pending, directory } = await inspectSite(root, { version, publicKey });
  const record = receipt(active, next);
  if ((promote || pending) && !isDeepStrictEqual(pending, record)) throw new Error('预部署与封存产物不一致');
  if (!promote && pending) return;
  const paths = [patches, stagePath];
  if (promote) paths.push(previous, current, legacy, published);
  await switchPaths(
    root,
    paths,
    async (staging) => {
      const dest = join(staging, patches);
      await rebuild({ version, releaseDir, archiveRoot, directory: dest, publicKey });
      await checkFiles(dest, next.names);
      // Retire the oldest generation only after publication.
      for (const name of unique(active.names, promote ? [] : retained.names)) {
        if (!next.names.includes(name)) await copyFile(join(directory, name), join(dest, name));
      }
      if (!promote) return save(join(staging, stagePath), record);
      for (const [folder, set] of [
        [previous, active],
        [current, next]
      ]) {
        await mkdir(join(staging, folder));
        for (const [name, data] of set.feeds) await writeFile(join(staging, folder, name), data, { flag: 'wx' });
      }
      await save(join(staging, legacy), legacyDescriptor(JSON.parse(next.feeds.get(mac))));
      await save(join(staging, published), { version });
    },
    () => inspectSite(root, { version, publicKey, next: promote ? undefined : next })
  );
}

export function legacyDescriptor(source, releasedAt = new Date().toISOString()) {
  const { version, size, sha256, url, signature } = source;
  return { version, size, sha256, url, signature, signed: source.signed === true, releasedAt };
}
