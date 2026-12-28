import { randomUUID } from 'node:crypto';
import { copyFile, mkdir, mkdtemp, readFile, readdir, rename, rm, writeFile } from 'node:fs/promises';
import { dirname, join, resolve, sep } from 'node:path';
import { fileURLToPath } from 'node:url';
import { desktopFiles } from './desktop-release.mjs';
import { syncSiteDeltas } from './update-deltas.mjs';
import { listAssets, releaseSha256ManifestName, verifyReleaseSha256Manifest } from './release-sha256-manifest.mjs';

export async function syncLegacyMacFeed(releaseDir, targetPath, releasedAt = new Date().toISOString()) {
  const source = JSON.parse(await readFile(join(releaseDir, 'latest-mac-arm64.json'), 'utf8'));
  const feed = {
    version: source.version,
    size: source.size,
    sha256: source.sha256,
    url: source.url,
    signature: source.signature,
    signed: source.signed === true,
    releasedAt
  };
  await mkdir(dirname(targetPath), { recursive: true });
  await writeFile(targetPath, JSON.stringify(feed, null, 2) + '\n', 'utf8');
  return feed;
}

// Promote both verified feeds together. Never reserialize signed release files.
async function syncSiteFeeds(source, version, directory) {
  const names = desktopFiles(version).files.map(({ feed }) => feed);
  const parent = dirname(resolve(directory));
  await mkdir(parent, { recursive: true });
  const staging = await mkdtemp(join(parent, '.next-feeds-'));
  const previous = join(parent, '.prior-feeds-' + randomUUID());
  let saved = false;
  try {
    for (const name of names) await copyFile(join(source, name), join(staging, name));
    try {
      const files = await readdir(directory, { withFileTypes: true });
      if (files.some((file) => !file.isFile() || !names.includes(file.name)))
        throw new Error('拒绝覆盖含其他文件的更新描述目录');
      await rename(directory, previous);
      saved = true;
    } catch (err) {
      if (err.code !== 'ENOENT') throw err;
    }
    try {
      await rename(staging, directory);
    } catch (err) {
      if (saved) await rename(previous, directory);
      throw err;
    }
    if (saved) await rm(previous, { recursive: true });
  } finally {
    await rm(staging, { recursive: true, force: true });
  }
}

export async function archiveRelease({
  releaseDir,
  archiveRoot,
  version,
  publicKey,
  retainCount = 3,
  updatesDirectory,
  feedsDirectory
}) {
  assertVersion(version);
  if (!Number.isSafeInteger(retainCount) || retainCount < 1 || retainCount > 10) {
    throw new Error(`Invalid Desktop release archive retention: ${String(retainCount)}`);
  }

  // Verify the bytes actually copied, not two passes over the same release.
  const assetNames = await listAssets(releaseDir, version, false);
  await mkdir(archiveRoot, { recursive: true });
  await assertNoFutureVersionDirectories(archiveRoot, version);
  const stagingDirectory = await mkdtemp(join(archiveRoot, `.${version}-staging-`));
  let stagingMoved = false;

  try {
    for (const name of [...assetNames, releaseSha256ManifestName]) {
      await copyFile(join(releaseDir, name), join(stagingDirectory, name));
    }
    await verifyReleaseSha256Manifest({ releaseDir: stagingDirectory, version, publicKey });

    const targetDirectory = join(archiveRoot, version);
    const backupDirectory = join(archiveRoot, `.${version}-backup-${randomUUID()}`);
    let previousArchived = false;
    try {
      await rename(targetDirectory, backupDirectory);
      previousArchived = true;
    } catch (error) {
      if (error?.code !== 'ENOENT') throw error;
    }

    try {
      await rename(stagingDirectory, targetDirectory);
      stagingMoved = true;
    } catch (error) {
      if (previousArchived) await rename(backupDirectory, targetDirectory);
      throw error;
    }
    if (previousArchived) await rm(backupDirectory, { recursive: true, force: true });

    // The oldest base is still needed to reproduce the signed patches.
    if (updatesDirectory)
      await syncSiteDeltas({
        version,
        releaseDir: targetDirectory,
        archiveRoot,
        directory: updatesDirectory,
        publicKey
      });
    if (feedsDirectory && !version.startsWith('1.')) await syncSiteFeeds(targetDirectory, version, feedsDirectory);
    const removedVersions = await pruneArchivedVersions(archiveRoot, version, retainCount);
    return { archiveDirectory: targetDirectory, assetCount: assetNames.length + 1, removedVersions };
  } finally {
    if (!stagingMoved) await rm(stagingDirectory, { recursive: true, force: true });
  }
}

async function readArchivedVersions(archiveRoot) {
  const entries = await readdir(archiveRoot, { withFileTypes: true });
  return entries
    .filter((entry) => entry.isDirectory() && /^\d+\.\d+\.\d+$/.test(entry.name))
    .map((entry) => entry.name);
}

async function assertNoFutureVersionDirectories(archiveRoot, currentVersion) {
  const futureVersions = (await readArchivedVersions(archiveRoot))
    .filter((version) => compareVersions(version, currentVersion) > 0)
    .sort(compareVersionsDescending);
  if (futureVersions.length > 0) {
    throw new Error(
      `Desktop release archive contains version(s) newer than ${currentVersion}: ${futureVersions.join(', ')}`
    );
  }
}

async function pruneArchivedVersions(archiveRoot, currentVersion, retainCount) {
  const versions = await readArchivedVersions(archiveRoot);
  const futureVersions = versions.filter((version) => compareVersions(version, currentVersion) > 0);
  if (futureVersions.length > 0) {
    throw new Error(
      `Desktop release archive contains version(s) newer than ${currentVersion}: ${futureVersions
        .sort(compareVersionsDescending)
        .join(', ')}`
    );
  }
  const anchoredVersions = versions
    .filter(
      (version) =>
        (currentVersion.startsWith('1.') || !version.startsWith('1.')) && compareVersions(version, currentVersion) <= 0
    )
    .sort(compareVersionsDescending);
  if (!anchoredVersions.includes(currentVersion)) {
    throw new Error(`Desktop release archive is missing the current version after promotion: ${currentVersion}`);
  }
  const removedVersions = anchoredVersions.slice(retainCount);
  const resolvedRoot = resolve(archiveRoot);
  for (const version of removedVersions) {
    const target = resolve(archiveRoot, version);
    if (!target.startsWith(`${resolvedRoot}${sep}`)) throw new Error(`Unsafe archive removal target: ${target}`);
    await rm(target, { recursive: true, force: true });
  }
  return removedVersions;
}

function compareVersionsDescending(left, right) {
  return compareVersions(right, left);
}

function compareVersions(left, right) {
  const leftParts = left.split('.').map(Number);
  const rightParts = right.split('.').map(Number);
  for (let index = 0; index < 3; index += 1) {
    if (leftParts[index] !== rightParts[index]) return leftParts[index] - rightParts[index];
  }
  return 0;
}

function assertVersion(version) {
  if (typeof version !== 'string' || !/^\d+\.\d+\.\d+$/.test(version)) {
    throw new Error(`Invalid Desktop release archive version: ${String(version)}`);
  }
}

async function run() {
  const root = process.cwd();
  const packageJson = JSON.parse(await readFile(join(root, 'package.json'), 'utf8'));
  const releaseDir = join(root, 'release');
  const result = await archiveRelease({
    releaseDir,
    archiveRoot: join(root, 'release-archive'),
    version: packageJson.version,
    updatesDirectory: join(root, 'docs/updates'),
    feedsDirectory: join(root, 'docs/feeds')
  });
  await syncLegacyMacFeed(result.archiveDirectory, join(root, 'docs/mac/latest-mac-arm64.json'));
  console.log(
    `archived Desktop release ${packageJson.version}: ${result.assetCount} assets; synced docs/feeds and docs/mac/latest-mac-arm64.json${
      result.removedVersions.length > 0 ? `; removed ${result.removedVersions.join(', ')}` : ''
    }`
  );
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) await run();
