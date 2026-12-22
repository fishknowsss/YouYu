import { generateKeyPairSync } from 'node:crypto';
import { mkdtemp, mkdir, readFile, readdir, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { archiveRelease, syncLegacyMacFeed } from '../../scripts/archive-release.mjs';
import { createReleaseSha256Manifest } from '../../scripts/release-sha256-manifest.mjs';
import mihomoManifest from '../../resources/mihomo/manifest.json';

const temporaryDirectories: string[] = [];

afterEach(async () => {
  await Promise.all(temporaryDirectories.splice(0).map((path) => rm(path, { recursive: true, force: true })));
});

describe('Desktop release archive', () => {
  it('preserves all 11 public assets under original names and prunes only old version directories', async () => {
    const root = await makeTemporaryDirectory();
    const releaseDir = join(root, 'release');
    const archiveRoot = join(root, 'release-archive');
    await createFixtureRelease(releaseDir, '1.6.9');
    for (const version of ['1.6.6', '1.6.7', '1.6.8']) {
      await mkdir(join(archiveRoot, version), { recursive: true });
      await writeFile(join(archiveRoot, version, 'marker.txt'), version, 'utf8');
    }
    await writeFile(join(archiveRoot, 'legacy-flat-file.txt'), 'preserved', 'utf8');

    const result = await archiveRelease({ releaseDir, archiveRoot, version: '1.6.9' });
    const archivedNames = (await readdir(result.archiveDirectory)).sort();

    expect(result.assetCount).toBe(11);
    expect(result.removedVersions).toEqual(['1.6.6']);
    expect(archivedNames).toHaveLength(11);
    expect(archivedNames).toContain('SHA256SUMS.txt');
    expect(archivedNames).toContain('latest.yml');
    expect(archivedNames).toContain('latest-in.yml');
    expect(archivedNames).toContain('latest-no.yml');
    await expect(readFile(join(archiveRoot, 'legacy-flat-file.txt'), 'utf8')).resolves.toBe('preserved');
    await expect(readdir(join(archiveRoot, '1.6.6'))).rejects.toMatchObject({ code: 'ENOENT' });
  });

  it('fails closed without changing the archive when a future version directory is present', async () => {
    const root = await makeTemporaryDirectory();
    const releaseDir = join(root, 'release');
    const archiveRoot = join(root, 'release-archive');
    await createFixtureRelease(releaseDir, '1.6.9');
    for (const version of ['1.6.8', '1.6.10']) {
      await mkdir(join(archiveRoot, version), { recursive: true });
      await writeFile(join(archiveRoot, version, 'marker.txt'), version, 'utf8');
    }

    await expect(archiveRelease({ releaseDir, archiveRoot, version: '1.6.9' })).rejects.toThrow(
      'Desktop release archive contains version(s) newer than 1.6.9: 1.6.10'
    );

    await expect(readFile(join(archiveRoot, '1.6.8', 'marker.txt'), 'utf8')).resolves.toBe('1.6.8');
    await expect(readFile(join(archiveRoot, '1.6.10', 'marker.txt'), 'utf8')).resolves.toBe('1.6.10');
    await expect(readdir(join(archiveRoot, '1.6.9'))).rejects.toMatchObject({ code: 'ENOENT' });
  });

  it('prunes only excess 2.x archives beyond retainCount while keeping 1.x archives untouched', async () => {
    const root = await makeTemporaryDirectory();
    const releaseDir = join(root, 'release');
    const archiveRoot = join(root, 'release-archive');
    const { publicKey } = await createSignedV2FixtureRelease(releaseDir, '2.0.4');

    for (const version of ['1.8.6', '1.8.7', '2.0.1', '2.0.2', '2.0.3']) {
      await mkdir(join(archiveRoot, version), { recursive: true });
      await writeFile(join(archiveRoot, version, 'marker.txt'), version, 'utf8');
    }

    const result = await archiveRelease({ releaseDir, archiveRoot, version: '2.0.4', publicKey, retainCount: 3 });
    const archivedNames = (await readdir(result.archiveDirectory)).sort();

    expect(result.assetCount).toBe(7);
    expect(result.removedVersions).toEqual(['2.0.1']);
    expect(archivedNames).toHaveLength(7);
    expect(archivedNames).toContain('latest-windows-x64.json');
    expect(archivedNames).toContain('latest-mac-arm64.json');
    expect(archivedNames).toContain('SHA256SUMS.txt');

    for (const kept of ['1.8.6', '1.8.7', '2.0.2', '2.0.3']) {
      await expect(readFile(join(archiveRoot, kept, 'marker.txt'), 'utf8')).resolves.toBe(kept);
    }
    await expect(readdir(join(archiveRoot, '2.0.1'))).rejects.toMatchObject({ code: 'ENOENT' });
  });

  it('syncs legacy macOS feed with only legacy fields and deterministic releasedAt', async () => {
    const root = await makeTemporaryDirectory();
    const releaseDir = join(root, 'release');
    await mkdir(releaseDir, { recursive: true });
    await writeFile(
      join(releaseDir, 'latest-mac-arm64.json'),
      JSON.stringify({
        version: '2.1.1',
        target: 'mac-arm64',
        url: 'https://github.com/fishknowsss/YouYu/releases/download/v2.1.1/YouYu-2.1.1-arm64-update.tar.gz',
        size: 123456,
        sha256: 'a'.repeat(64),
        metadataSignature: 'meta-sig',
        signed: true,
        signature: 'legacy-sig'
      }),
      'utf8'
    );

    const targetPath = join(root, 'docs', 'mac', 'latest-mac-arm64.json');
    const releasedAt = '2026-12-22T00:00:00.000Z';
    const feed = await syncLegacyMacFeed(releaseDir, targetPath, releasedAt);
    const written = JSON.parse(await readFile(targetPath, 'utf8'));

    expect(feed).toEqual({
      version: '2.1.1',
      size: 123456,
      sha256: 'a'.repeat(64),
      url: 'https://github.com/fishknowsss/YouYu/releases/download/v2.1.1/YouYu-2.1.1-arm64-update.tar.gz',
      signature: 'legacy-sig',
      signed: true,
      releasedAt
    });
    expect(written).toEqual(feed);
    expect(written).not.toHaveProperty('metadataSignature');
    expect(written).not.toHaveProperty('target');
  });
});

async function makeTemporaryDirectory() {
  const directory = await mkdtemp(join(tmpdir(), 'youyu-release-archive-test-'));
  temporaryDirectories.push(directory);
  return directory;
}

async function createFixtureRelease(releaseDir: string, version: string) {
  await mkdir(releaseDir, { recursive: true });
  const names = [
    `YouYu-${version}-x64.exe`,
    `YouYu-${version}-x64.exe.blockmap`,
    `YouYu-${version}-x64-in.exe`,
    `YouYu-${version}-x64-in.exe.blockmap`,
    `YouYu-${version}-x64-no.exe`,
    `YouYu-${version}-x64-no.exe.blockmap`,
    'latest.yml',
    'latest-in.yml',
    'latest-no.yml',
    `YouYu-${version}-Mihomo-v1.19.28-source.tar.gz`
  ];
  await Promise.all(names.map((name) => writeFile(join(releaseDir, name), `fixture:${name}\n`, 'utf8')));
  await createReleaseSha256Manifest({ releaseDir, version });
}

async function createSignedV2FixtureRelease(releaseDir: string, version: string) {
  await mkdir(releaseDir, { recursive: true });
  const key = generateKeyPairSync('ed25519');
  const publicKey = key.publicKey.export({ type: 'spki', format: 'der' }).subarray(-32).toString('base64');
  const names = [
    `YouYu-${version}-x64.exe`,
    `YouYu-${version}-arm64.dmg`,
    `YouYu-${version}-arm64-update.tar.gz`,
    `YouYu-${version}-Mihomo-v${mihomoManifest.version}-source.tar.gz`
  ];
  await Promise.all(names.map((name) => writeFile(join(releaseDir, name), `fixture:${name}\n`, 'utf8')));
  await createReleaseSha256Manifest({ releaseDir, version, signingKey: key.privateKey, publicKey });
  return { publicKey };
}
