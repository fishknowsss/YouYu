import { createHash, createPrivateKey, randomUUID } from 'node:crypto';
import { createReadStream } from 'node:fs';
import { copyFile, mkdir, readFile, readdir, rename, rm, writeFile } from 'node:fs/promises';
import { basename, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { preparedDeltas, releaseBases } from './update-deltas.mjs';
import { desktopFiles, processFeeds, sourceAsset } from './desktop-release.mjs';

export const releaseSha256ManifestName = 'SHA256SUMS.txt';

// Historical releases are read as published, including all legacy updater channels.
export const legacyRelease = (version) => version.startsWith('1.');
export function fixedPublicAssets(version) {
  if (legacyRelease(version))
    return ['', '-in', '-no'].flatMap((suffix) => {
      const name = 'YouYu-' + version + '-x64' + suffix + '.exe';
      return [name, name + '.blockmap', 'latest' + suffix + '.yml'];
    });
  const { files, dmg } = desktopFiles(version);
  return [dmg, ...files.flatMap((x) => [x.file, x.feed])];
}

export async function listAssets(releaseDir, version, signing) {
  if (typeof version !== 'string' || !/^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$/.test(version))
    throw new Error('Invalid package version for SHA256 manifest: ' + String(version));
  const fixed = fixedPublicAssets(version).filter((name) => !signing || !name.endsWith('.json'));
  const entries = await readdir(releaseDir, { withFileTypes: true });
  const names = entries.filter((e) => e.isFile()).map((e) => e.name);
  const missing = fixed.filter((name) => !names.includes(name));
  if (missing.length) throw new Error('Public release is missing SHA256 assets: ' + missing.join(', '));
  const sources = names.filter(
    (name) =>
      name.startsWith('YouYu-' + version + '-Mihomo-v') &&
      /^v[0-9A-Za-z.-]+-source\.tar\.gz$/.test(name.slice(('YouYu-' + version + '-Mihomo-').length))
  );
  if (sources.length !== 1) throw new Error('Expected exactly one Mihomo source archive, found ' + sources.length);
  if (signing && sources[0] !== sourceAsset(version)) throw new Error('对应源码版本不符');
  const expected = [...fixed, sources[0]].sort();
  if (
    !legacyRelease(version) &&
    entries.some(
      (e) => !e.isFile() || (!expected.includes(e.name) && (signing || e.name !== releaseSha256ManifestName))
    )
  )
    throw new Error('Unexpected file in desktop release');
  return expected;
}

async function digestFile(releaseDir, name) {
  const file = join(releaseDir, name);
  const hash = createHash('sha256');
  const feed = name.endsWith('.json');
  const parts = [];
  let size = 0;
  for await (const chunk of createReadStream(file)) {
    size += chunk.length;
    hash.update(chunk);
    if (feed) {
      if (size > 16384) throw new Error('Update metadata too large');
      parts.push(chunk);
    }
  }
  if (!size) throw new Error('Empty asset ' + name);
  return { sha256: hash.digest('hex'), size, data: feed ? Buffer.concat(parts) : undefined };
}

// Read each payload once. The same digest feeds the desktop signatures and SHA256SUMS.
async function processManifest({ releaseDir, version, publicKey, signingKey, expectedSource, tunnel, deltas }, create) {
  const signing = Boolean(signingKey);
  if (signing && (!create || legacyRelease(version))) throw new Error('只能签署新桌面版');
  const expected = await listAssets(releaseDir, version, signing);
  const manifestPath = join(releaseDir, releaseSha256ManifestName);
  const digests = new Map();
  let lines;
  if (!create) {
    lines = (await readFile(manifestPath, 'utf8'))
      .trimEnd()
      .split('\n')
      .map((line, i) => {
        const match = line.match(/^([a-f0-9]{64}) {2}([^/\\]+)$/);
        if (!match) throw new Error('Invalid SHA256 manifest line ' + (i + 1));
        return { sha256: match[1], name: match[2] };
      });
    const names = lines.map((e) => e.name);
    if (new Set(names).size !== names.length) throw new Error('SHA256 manifest contains duplicate assets');
    if (names.length !== expected.length || names.some((n, i) => n !== expected[i]))
      throw new Error('SHA256 manifest asset list does not match the public release assets');
  }
  for (const [i, name] of expected.entries()) {
    const digest = await digestFile(releaseDir, name);
    if (!create && digest.sha256 !== lines[i].sha256) throw new Error('SHA256 mismatch for ' + name);
    digests.set(name, digest);
  }
  if (!legacyRelease(version)) {
    if (expectedSource && digests.get(sourceAsset(version)).sha256 !== expectedSource)
      throw new Error('构建记录与对应源码不符');
    const feeds = processFeeds({ version, digests, signingKey, publicKey, tunnel, deltas });
    for (const [name, data] of feeds) {
      await writeFile(join(releaseDir, name), data, { flag: 'wx' });
      digests.set(name, { sha256: createHash('sha256').update(data).digest('hex') });
    }
  }
  if (create) {
    const temp = join(releaseDir, '.manifest-' + randomUUID());
    try {
      const data = [...digests.keys()]
        .sort()
        .map((name) => digests.get(name).sha256 + '  ' + name + '\n')
        .join('');
      await writeFile(temp, data, { flag: 'wx' });
      await rename(temp, manifestPath);
    } finally {
      await rm(temp, { force: true });
    }
  }
  return { manifestPath, assetCount: digests.size };
}
export const createReleaseSha256Manifest = (options) => processManifest(options, true);
export const verifyReleaseSha256Manifest = (options) => processManifest(options, false);

// Copy only the platform outputs from this run. Build receipts never enter the public directory.
export async function combine({ directory, version, releaseDir }) {
  const { files, dmg } = desktopFiles(version);
  const sources = new Set();
  const artifacts = [];
  for (const { target, file } of files) {
    const dir = join(directory, target);
    const receipt = JSON.parse(await readFile(join(dir, 'YouYu.json'), 'utf8'));
    if (
      receipt.name !== 'YouYu' ||
      receipt.schema !== 2 ||
      receipt.version !== version ||
      receipt.target !== target ||
      !/^[a-f0-9]{64}$/.test(receipt.sourceSha256)
    )
      throw new Error('构建记录不匹配 ' + target);
    sources.add(receipt.sourceSha256);
    for (const name of [file, target === 'windows-x64' ? sourceAsset(version) : dmg])
      artifacts.push({ name, path: join(dir, name) });
  }
  if (sources.size !== 1) throw new Error('两端的 Mihomo 对应源码不同');
  await mkdir(releaseDir);
  for (const { name, path } of artifacts) await copyFile(path, join(releaseDir, name));
  return [...sources][0];
}

async function run() {
  const versionIndex = process.argv.indexOf('--version');
  const version =
    versionIndex >= 0 ? process.argv[versionIndex + 1] : JSON.parse(await readFile('package.json', 'utf8')).version;
  const releaseDir = resolve('release');
  if (legacyRelease(version)) throw new Error('历史包仅供归档核验');
  let result;
  if (process.argv.includes('--seal')) {
    const pem = process.env.YOUYU_UPDATE_PRIVATE_KEY;
    if (!pem) throw new Error('缺少更新私钥');
    const signingKey = createPrivateKey(pem);
    const expectedSource = await combine({ directory: resolve('out/desktop'), version, releaseDir });
    const { tunnel } = JSON.parse(await readFile(resolve('out/desktop/mac-arm64/YouYu.json'), 'utf8'));
    if (!tunnel) throw new Error('缺少 TUN 构建记录');
    const deltas = process.argv.includes('--deltas')
      ? await preparedDeltas(
          resolve('out/desktop'),
          version,
          releaseBases(version, process.env.YOUYU_DELTA_BASES),
          releaseDir
        )
      : undefined;
    result = await createReleaseSha256Manifest({ releaseDir, version, signingKey, expectedSource, tunnel, deltas });
  } else result = await verifyReleaseSha256Manifest({ releaseDir, version });
  console.log(basename(result.manifestPath) + ': ' + result.assetCount + ' assets');
}
if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) await run();
