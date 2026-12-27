import { createHash, generateKeyPairSync, verify } from 'node:crypto';
import { copyFile, mkdir, mkdtemp, readFile, readdir, rm, stat, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { basename, join } from 'node:path';
import { it, expect } from 'vitest';
import { archiveRelease } from '../../scripts/archive-release.mjs';
import {
  combine,
  createReleaseSha256Manifest,
  verifyReleaseSha256Manifest
} from '../../scripts/release-sha256-manifest.mjs';
import { verifyRemoteRelease } from '../../scripts/verify-remote-release.mjs';
import manifest from '../../resources/mihomo/manifest.json';

it('binds one Windows installer and one Mac app to a single release and keeps v1 rollback assets', async () => {
  const root = await mkdtemp(join(tmpdir(), 'youyu-desktop-artifacts-'));
  try {
    const version = '2.0.0',
      releaseDir = join(root, 'release'),
      archiveRoot = join(root, 'archive');
    const key = generateKeyPairSync('ed25519');
    const publicKey = key.publicKey.export({ type: 'spki', format: 'der' }).subarray(-32).toString('base64');
    const source = 'YouYu-2.0.0-Mihomo-v' + manifest.version + '-source.tar.gz';
    const windows = 'YouYu-2.0.0-x64.exe',
      mac = 'YouYu-2.0.0-arm64-update.tar.gz',
      dmg = 'YouYu-2.0.0-arm64.dmg';
    const sha256 = createHash('sha256').update(source).digest('hex');
    for (const target of ['windows-x64', 'mac-arm64']) {
      const dir = join(root, target);
      await mkdir(dir);
      await writeFile(
        join(dir, 'YouYu.json'),
        JSON.stringify({ name: 'YouYu', schema: 2, target, version, sourceSha256: sha256 })
      );
      for (const name of target === 'windows-x64' ? [windows, source] : [dmg, mac])
        await writeFile(join(dir, name), name);
      await writeFile(join(dir, 'unrelated.txt'), 'not public');
    }
    const expectedSource = await combine({ directory: root, releaseDir, version });
    const options = { releaseDir, version, publicKey };
    const tunnel = { host: 'a'.repeat(40), helper: 'b'.repeat(40) };
    const seal = { ...options, expectedSource, signingKey: key.privateKey, tunnel };
    await expect(createReleaseSha256Manifest({ ...seal, expectedSource: 'a'.repeat(64) })).rejects.toThrow('源码不符');
    await expect(
      createReleaseSha256Manifest({ ...seal, publicKey: Buffer.alloc(32).toString('base64') })
    ).rejects.toThrow('公钥不匹配');
    await createReleaseSha256Manifest(seal);
    const names = await readdir(releaseDir);
    expect(names.sort()).toEqual(
      [windows, mac, dmg, source, 'latest-windows-x64.json', 'latest-mac-arm64.json', 'SHA256SUMS.txt'].sort()
    );
    for (const [target, name] of [
      ['windows-x64', windows],
      ['mac-arm64', mac]
    ]) {
      const feed = JSON.parse(await readFile(join(releaseDir, 'latest-' + target + '.json'), 'utf8'));
      const digest = createHash('sha256').update(name).digest();
      const url = 'https://github.com/fishknowsss/YouYu/releases/download/v2.0.0/' + name;
      const payload = ['YouYu Desktop Update v2', version, target, url, name.length, digest.toString('hex'), ''].join(
        '\n'
      );
      expect(verify(null, Buffer.from(payload), key.publicKey, Buffer.from(feed.metadataSignature, 'base64'))).toBe(
        true
      );
      if (name === mac) {
        expect(verify(null, digest, key.publicKey, Buffer.from(feed.signature, 'base64'))).toBe(true);
        const grant = Buffer.from(
          ['YouYu TUN grant v1', digest.toString('hex'), tunnel.host, tunnel.helper, ''].join('\n')
        );
        expect(verify(null, grant, key.publicKey, Buffer.from(feed.tunnelSignature, 'base64'))).toBe(true);
      } else expect(feed.tunnelSignature).toBeUndefined();
    }
    const assets = await Promise.all(
      names.map(async (name) => ({
        name,
        size: (await stat(join(releaseDir, name))).size,
        browser_download_url: 'https://github.com/fishknowsss/YouYu/releases/download/v2.0.0/' + name
      }))
    );
    const result = await verifyRemoteRelease({
      version,
      root,
      dependencies: {
        publicKey,
        preflightReleaseCdn: async () => ({
          httpCode: 206,
          bytes: 12345,
          bytesPerSecond: 999999,
          route: 'fixture',
          assetName: windows
        }),
        downloadGitHubApiFile: async (_, dest) =>
          writeFile(dest, JSON.stringify({ assets, tag_name: 'v2.0.0', draft: false, prerelease: false })),
        downloadLargeFile: async (url, dest) => copyFile(join(releaseDir, basename(url)), dest),
        downloadEdgeFile: async (url, dest) => copyFile(join(releaseDir, basename(new URL(url).pathname)), dest)
      }
    });
    expect(result).toEqual({ version, assetCount: 7, manifestAssetCount: 6 });
    for (const v of ['1.8.5', '1.8.6', '1.8.7']) await mkdir(join(archiveRoot, v), { recursive: true });
    const archived = await archiveRelease({ ...options, archiveRoot });
    expect(archived.removedVersions).toEqual([]);
    expect((await readdir(archived.archiveDirectory)).sort()).toEqual(names);
    const extra = join(releaseDir, 'YouYu-2.0.0-x64-no.exe');
    await writeFile(extra, 'unexpected');
    await expect(verifyReleaseSha256Manifest(options)).rejects.toThrow('Unexpected file');
    await rm(extra);
    const feedFile = join(releaseDir, 'latest-mac-arm64.json');
    const changed = JSON.parse(await readFile(feedFile, 'utf8'));
    await writeFile(feedFile, JSON.stringify({ ...changed, tunnelHost: 'c'.repeat(40) }));
    await expect(createReleaseSha256Manifest(options)).rejects.toThrow('签名');
    changed.target = 'windows-x64';
    await writeFile(feedFile, JSON.stringify(changed));
    await expect(createReleaseSha256Manifest(options)).rejects.toThrow('签名');
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});

it('binds optional delta metadata to a verified release without changing the v2 signature', async () => {
  const tmp = await mkdtemp(join(tmpdir(), 'youyu-sign-delta-'));
  const root = join(tmp, 'release');
  await mkdir(root);
  try {
    const { privateKey, publicKey: key } = generateKeyPairSync('ed25519');
    const publicKey = key.export({ type: 'spki', format: 'der' }).subarray(-32).toString('base64');
    const version = '2.4.7',
      from = '2.4.6';
    const full = 'YouYu-2.4.7-x64.exe';
    const files = [
      full,
      'YouYu-2.4.7-arm64.dmg',
      'YouYu-2.4.7-arm64-update.tar.gz',
      'YouYu-2.4.7-Mihomo-v' + manifest.version + '-source.tar.gz'
    ];
    for (const f of files) await writeFile(join(root, f), f);
    const patch = Buffer.from('patch');
    const sha = (value: string | Buffer) => createHash('sha256').update(value).digest('hex');
    const deltas = new Map([['windows-x64', { from, size: patch.length, sha256: sha(patch) }]]);
    const options = { releaseDir: root, version, publicKey };
    await createReleaseSha256Manifest({ ...options, signingKey: privateKey, deltas });
    const filename = 'latest-windows-x64.json',
      path = join(root, filename);
    const feed = JSON.parse(await readFile(path, 'utf8'));
    const signed = [
      'YouYu Desktop Delta v1',
      from,
      version,
      'windows-x64',
      sha(full),
      patch.length,
      sha(patch),
      ''
    ].join('\n');
    expect(verify(null, Buffer.from(signed), key, Buffer.from(feed.delta.signature, 'base64'))).toBe(true);
    await verifyReleaseSha256Manifest(options);
    const hits: string[] = [];
    const assets = await Promise.all(
      (await readdir(root)).map(async (name) => ({
        name,
        size: (await stat(join(root, name))).size,
        browser_download_url: 'https://github.com/fishknowsss/YouYu/releases/download/v' + version + '/' + name
      }))
    );
    await verifyRemoteRelease({
      root: tmp,
      version,
      site: true,
      archive: false,
      dependencies: {
        publicKey,
        preflightReleaseCdn: async () => ({
          httpCode: 206,
          bytes: 12345,
          bytesPerSecond: 999999,
          route: 'fixture',
          assetName: full
        }),
        downloadGitHubApiFile: async (_, dest) =>
          writeFile(dest, JSON.stringify({ assets, tag_name: 'v' + version, draft: false, prerelease: false })),
        downloadEdgeFile: async (url, dest) => copyFile(join(root, basename(new URL(url).pathname)), dest),
        verifyDeltaRange: async (url, _, expected) => {
          expect(url).toBe(hits.at(-1));
          expect(expected.equals(patch)).toBe(true);
        },
        downloadLargeFile: async (url, dest) => {
          if (url.endsWith('.yyd')) {
            hits.push(url);
            await writeFile(dest, patch);
          } else await copyFile(join(root, basename(url)), dest);
        }
      }
    });
    expect(hits).toEqual(
      ['https://youyu.fishknowsss.com', 'https://fishknowsss.github.io/YouYu'].map(
        (x) => x + '/updates/' + sha(patch) + '-' + patch.length + '.yyd'
      )
    );
    const manifestPath = join(root, 'SHA256SUMS.txt');
    const before = await readFile(manifestPath, 'utf8');
    for (const change of [
      { from: '2.4.4' },
      { size: 3 },
      { sha256: sha(full) },
      { signature: feed.metadataSignature }
    ]) {
      const body = JSON.stringify({ ...feed, delta: { ...feed.delta, ...change } });
      await writeFile(path, body);
      await writeFile(
        manifestPath,
        before
          .split('\n')
          .map((line) => (line.endsWith('  ' + filename) ? sha(body) + '  ' + filename : line))
          .join('\n')
      );
      await expect(verifyReleaseSha256Manifest(options)).rejects.toThrow(/签名|无效/);
    }
  } finally {
    await rm(tmp, { recursive: true, force: true });
  }
});
