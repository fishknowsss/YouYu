import { fixedPublicAssets } from './release-sha256-manifest.mjs';
const repository = 'fishknowsss/YouYu';

export function getExpectedPublicAssetNames(version, sourceName) {
  assertVersion(version);
  return [...fixedPublicAssets(version), sourceName, 'SHA256SUMS.txt'].sort();
}

export function resolveReleaseSourceArchiveName(names, version) {
  assertVersion(version);
  const pattern = new RegExp(`^YouYu-${escapeRegExp(version)}-Mihomo-v[0-9A-Za-z.-]+-source\\.tar\\.gz$`);
  const matches = names.filter((name) => typeof name === 'string' && pattern.test(name));
  if (matches.length !== 1) throw new Error(`Expected exactly one Mihomo source archive, found ${matches.length}`);
  return matches[0];
}

export function validateReleaseAssetNames(release, expectedNames, expectedTag) {
  if (!release || typeof release !== 'object' || !Array.isArray(release.assets)) {
    throw new Error('GitHub Release API response does not contain an asset list');
  }
  if (release.draft) throw new Error('GitHub Release is still a draft');
  if (release.prerelease) throw new Error('GitHub Release is marked as a prerelease');
  if (expectedTag && release.tag_name !== expectedTag) {
    throw new Error(`Remote release tag is ${String(release.tag_name)}`);
  }
  const actualNames = release.assets
    .map((asset) => asset?.name)
    .filter((name) => typeof name === 'string')
    .sort();
  if (JSON.stringify(actualNames) !== JSON.stringify([...expectedNames].sort())) {
    throw new Error(
      `Remote release asset list mismatch\nexpected: ${expectedNames.join(', ')}\nactual: ${actualNames.join(', ')}`
    );
  }
  if (expectedTag) {
    for (const asset of release.assets) {
      if (!Number.isSafeInteger(asset.size) || asset.size < 1) {
        throw new Error(`${asset.name} has invalid remote size metadata`);
      }
      let downloadUrl;
      try {
        downloadUrl = new URL(asset.browser_download_url);
      } catch {
        throw new Error(`${asset.name} has invalid download URL`);
      }
      const expectedPath = `/${repository}/releases/download/${expectedTag}/${asset.name}`;
      if (
        downloadUrl.protocol !== 'https:' ||
        downloadUrl.host !== 'github.com' ||
        downloadUrl.username ||
        downloadUrl.password ||
        downloadUrl.pathname !== expectedPath ||
        downloadUrl.search ||
        downloadUrl.hash
      ) {
        throw new Error(`${asset.name} has invalid download URL`);
      }
    }
  }
  return release.assets;
}

function escapeRegExp(value) {
  return value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

export function assertVersion(value) {
  if (typeof value !== 'string' || !/^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$/.test(value)) {
    throw new Error(`Invalid release version: ${String(value)}`);
  }
}
