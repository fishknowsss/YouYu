import { createHash, generateKeyPairSync } from 'node:crypto';
import { cp, mkdir, mkdtemp, readFile, readdir, rm, stat, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { basename, join } from 'node:path';
import { describe, expect, it } from 'vitest';
import mihomoManifest from '../../resources/mihomo/manifest.json';
import { createReleaseSha256Manifest } from '../../scripts/release-sha256-manifest.mjs';
import {
  describeEffectiveProxy,
  getExpectedPublicAssetNames,
  parseCurlMetrics,
  resolveCurlRuntime,
  resolveGitHubApiEndpoint,
  resolveReleaseSourceArchiveName,
  validateChannelMetadata,
  validateReleaseAssetNames,
  verifyEdgeMirror,
  verifyRemoteRelease
} from '../../scripts/verify-remote-release.mjs';

async function createReleaseFixture(version = '1.7.4') {
  const directory = await mkdtemp(join(tmpdir(), 'youyu-remote-release-fixture-'));
  const sourceName = `YouYu-${version}-Mihomo-v1.19.28-source.tar.gz`;
  const installers = [`YouYu-${version}-x64.exe`, `YouYu-${version}-x64-in.exe`, `YouYu-${version}-x64-no.exe`];
  for (const name of [...installers, ...installers.map((name) => `${name}.blockmap`), sourceName]) {
    await writeFile(join(directory, name), `fixture:${name}`, 'utf8');
  }
  for (const [metadataName, installerName] of [
    ['latest.yml', installers[0]],
    ['latest-in.yml', installers[1]],
    ['latest-no.yml', installers[2]]
  ] as const) {
    const bytes = await readFile(join(directory, installerName));
    const sha512 = createHash('sha512').update(bytes).digest('base64');
    await writeFile(
      join(directory, metadataName),
      `version: ${version}\npath: ${installerName}\nsha512: ${sha512}\nfiles:\n  - url: ${installerName}\n    sha512: ${sha512}\n    size: ${bytes.length}\n`,
      'utf8'
    );
  }
  await createReleaseSha256Manifest({ releaseDir: directory, version });
  return { directory, sourceName, version };
}

async function createRemoteVerificationHarness({ tamperAsset } = { tamperAsset: false }) {
  const fixture = await createReleaseFixture();
  const root = await mkdtemp(join(tmpdir(), 'youyu-remote-release-root-'));
  const remoteDirectory = await mkdtemp(join(tmpdir(), 'youyu-remote-release-assets-'));
  await cp(fixture.directory, join(root, 'release'), { recursive: true });
  await cp(fixture.directory, remoteDirectory, { recursive: true });
  if (tamperAsset) {
    await writeFile(join(remoteDirectory, `YouYu-${fixture.version}-x64.exe`), 'tampered remote installer', 'utf8');
  }

  const names = (await readdir(remoteDirectory)).sort();
  const assets = await Promise.all(
    names.map(async (name) => ({
      name,
      size: (await stat(join(remoteDirectory, name))).size,
      browser_download_url: `https://github.com/fishknowsss/YouYu/releases/download/v${fixture.version}/${name}`
    }))
  );
  const downloads: string[] = [];
  return {
    fixture,
    root,
    remoteDirectory,
    downloads,
    dependencies: {
      preflightReleaseCdn: async () => ({
        httpCode: 206,
        bytes: 2 * 1024 * 1024,
        bytesPerSecond: 2 * 1024 * 1024,
        route: 'local fixture',
        assetName: `YouYu-${fixture.version}-x64.exe`
      }),
      downloadGitHubApiFile: async (_url: string, destination: string) => {
        await writeFile(
          destination,
          JSON.stringify({ tag_name: `v${fixture.version}`, draft: false, prerelease: false, assets }),
          'utf8'
        );
      },
      downloadLargeFile: async (url: string, destination: string) => {
        const name = basename(new URL(url).pathname);
        downloads.push(name);
        await cp(join(remoteDirectory, name), destination);
      }
    },
    cleanup: async () => {
      await Promise.all(
        [fixture.directory, root, remoteDirectory].map((path) => rm(path, { recursive: true, force: true }))
      );
    }
  };
}

describe('remote release verifier', () => {
  it('describes a proxy route without exposing credentials', () => {
    expect(describeEffectiveProxy({ HTTPS_PROXY: 'http://secret-user:secret-pass@127.0.0.1:17890' })).toEqual({
      label: 'HTTPS_PROXY http://127.0.0.1:17890',
      proxyConfigured: true
    });
  });

  it('derives the Mihomo source archive from the downloaded release instead of the current checkout manifest', () => {
    expect(
      resolveReleaseSourceArchiveName(['YouYu-1.7.4-Mihomo-v1.18.9-source.tar.gz', 'SHA256SUMS.txt'], '1.7.4')
    ).toBe('YouYu-1.7.4-Mihomo-v1.18.9-source.tar.gz');
    expect(() =>
      resolveReleaseSourceArchiveName(
        ['YouYu-1.7.4-Mihomo-v1.18.9-source.tar.gz', 'YouYu-1.7.4-Mihomo-v1.19.28-source.tar.gz'],
        '1.7.4'
      )
    ).toThrow('exactly one');
  });

  it('requires the exact public asset set', () => {
    const expected = getExpectedPublicAssetNames('1.7.4', 'YouYu-1.7.4-Mihomo-v1.19.28-source.tar.gz');
    expect(expected).toHaveLength(11);
    expect(
      validateReleaseAssetNames(
        { draft: false, prerelease: false, assets: expected.map((name) => ({ name })) },
        expected
      )
    ).toHaveLength(11);
    expect(() =>
      validateReleaseAssetNames(
        { draft: false, prerelease: false, assets: expected.slice(1).map((name) => ({ name })) },
        expected
      )
    ).toThrow('Remote release asset list mismatch');
  });

  it('requires complete size and credential-free download metadata for all 11 remote assets', () => {
    const version = '1.7.4';
    const tag = `v${version}`;
    const expected = getExpectedPublicAssetNames(version, `YouYu-${version}-Mihomo-v1.19.28-source.tar.gz`);
    const assets = expected.map((name) => ({
      name,
      size: 128,
      browser_download_url: `https://github.com/fishknowsss/YouYu/releases/download/${tag}/${name}`
    }));

    expect(
      validateReleaseAssetNames({ tag_name: tag, draft: false, prerelease: false, assets }, expected, tag)
    ).toHaveLength(11);
    expect(() =>
      validateReleaseAssetNames(
        { tag_name: tag, draft: false, prerelease: false, assets: [{ ...assets[0], size: 0 }, ...assets.slice(1)] },
        expected,
        tag
      )
    ).toThrow('size');
    expect(() =>
      validateReleaseAssetNames(
        {
          tag_name: tag,
          draft: false,
          prerelease: false,
          assets: [
            {
              ...assets[0],
              browser_download_url: `https://token@github.com/fishknowsss/YouYu/releases/download/${tag}/${assets[0].name}`
            },
            ...assets.slice(1)
          ]
        },
        expected,
        tag
      )
    ).toThrow('download URL');
  });

  it('validates each update channel installer path', () => {
    const installer = Buffer.from('internal installer bytes');
    const digest = createHash('sha512').update(installer).digest('base64');
    const expected = { sha512: digest, size: installer.length };
    validateChannelMetadata(
      'latest-in.yml',
      `version: 1.7.4\npath: YouYu-1.7.4-x64-in.exe\nsha512: ${digest}\nfiles:\n  - url: YouYu-1.7.4-x64-in.exe\n    sha512: ${digest}\n    size: ${installer.length}\n`,
      '1.7.4',
      expected
    );
    expect(() =>
      validateChannelMetadata('latest-no.yml', 'version: 1.7.4\npath: YouYu-1.7.4-x64.exe\n', '1.7.4', expected)
    ).toThrow('does not point to YouYu-1.7.4-x64-no.exe');
    expect(() =>
      validateChannelMetadata(
        'latest-in.yml',
        'version: 1.7.4\npath: YouYu-1.7.4-x64-in.exe\nfiles:\n  - url: YouYu-1.7.4-x64.exe\n',
        '1.7.4',
        expected
      )
    ).toThrow('files do not contain only YouYu-1.7.4-x64-in.exe');
    expect(() =>
      validateChannelMetadata(
        'latest-in.yml',
        `version: 1.7.4\npath: YouYu-1.7.4-x64-in.exe\nsha512: wrong\nfiles:\n  - url: YouYu-1.7.4-x64-in.exe\n    sha512: ${digest}\n    size: ${installer.length}\n`,
        '1.7.4',
        expected
      )
    ).toThrow('top-level SHA512');
  });

  it('uses the platform curl command without sending a Schannel-only option to Linux runners', () => {
    expect(resolveCurlRuntime('win32')).toEqual({ command: 'curl.exe', platformArgs: ['--ssl-no-revoke'] });
    expect(resolveCurlRuntime('linux')).toEqual({ command: 'curl', platformArgs: [] });
  });

  it('parses curl range metrics', () => {
    expect(parseCurlMetrics('http=206 bytes=2097152 speed=3041382')).toEqual({
      httpCode: 206,
      bytes: 2097152,
      bytesPerSecond: 3041382
    });
  });

  it('accepts only credential-free HTTPS GitHub API URLs', () => {
    expect(resolveGitHubApiEndpoint('https://api.github.com/repos/fishknowsss/YouYu/releases/latest')).toBe(
      'repos/fishknowsss/YouYu/releases/latest'
    );
    expect(() => resolveGitHubApiEndpoint('https://token@api.github.com/repos/example')).toThrow('invalid');
    expect(() => resolveGitHubApiEndpoint('https://github.com/repos/example')).toThrow('invalid');
  });

  it('executes the complete 11-asset, manifest, and three-channel verification state machine with local downloads', async () => {
    const harness = await createRemoteVerificationHarness();
    try {
      await expect(
        verifyRemoteRelease({
          version: harness.fixture.version,
          root: harness.root,
          dependencies: harness.dependencies
        })
      ).resolves.toEqual({ version: harness.fixture.version, assetCount: 11, manifestAssetCount: 10 });
      expect(harness.downloads).toHaveLength(11);
      expect(harness.downloads.sort()).toEqual((await readdir(harness.remoteDirectory)).sort());
    } finally {
      await harness.cleanup();
    }
  });

  it('rejects a remotely tampered asset through the complete local verification state machine', async () => {
    const harness = await createRemoteVerificationHarness({ tamperAsset: true });
    try {
      await expect(
        verifyRemoteRelease({
          version: harness.fixture.version,
          root: harness.root,
          dependencies: harness.dependencies
        })
      ).rejects.toThrow('SHA256 mismatch');
      expect(harness.downloads).toHaveLength(11);
    } finally {
      await harness.cleanup();
    }
  });

  it('verifies dl.fishknowsss.com latest feeds and SHA256SUMS.txt for 2.x releases', async () => {
    const version = '2.1.1';
    const root = await mkdtemp(join(tmpdir(), 'youyu-remote-v2-root-'));
    const releaseDir = join(root, 'release');
    await mkdir(releaseDir, { recursive: true });
    try {
      const key = generateKeyPairSync('ed25519');
      const publicKey = key.publicKey.export({ type: 'spki', format: 'der' }).subarray(-32).toString('base64');
      const sourceName = `YouYu-${version}-Mihomo-v${mihomoManifest.version}-source.tar.gz`;
      const payloadNames = [
        `YouYu-${version}-x64.exe`,
        `YouYu-${version}-arm64.dmg`,
        `YouYu-${version}-arm64-update.tar.gz`,
        sourceName
      ];
      for (const name of payloadNames) {
        await writeFile(join(releaseDir, name), `v2-fixture:${name}\n`, 'utf8');
      }
      await createReleaseSha256Manifest({ releaseDir, version, signingKey: key.privateKey, publicKey });
      const names = (await readdir(releaseDir)).sort();
      const assets = await Promise.all(
        names.map(async (name) => ({
          name,
          size: (await stat(join(releaseDir, name))).size,
          browser_download_url: `https://github.com/fishknowsss/YouYu/releases/download/v${version}/${name}`
        }))
      );

      const edgeRequests: string[] = [];
      const sleptIntervals: number[] = [];
      const baseDependencies = {
        publicKey,
        sleep: async (ms: number) => {
          sleptIntervals.push(ms);
        },
        retryIntervalMs: 10,
        retryTimeoutMs: 25,
        preflightReleaseCdn: async () => ({
          httpCode: 206,
          bytes: 2 * 1024 * 1024,
          bytesPerSecond: 2 * 1024 * 1024,
          route: 'local fixture',
          assetName: `YouYu-${version}-x64.exe`
        }),
        downloadGitHubApiFile: async (_url: string, destination: string) => {
          await writeFile(
            destination,
            JSON.stringify({ tag_name: `v${version}`, draft: false, prerelease: false, assets }),
            'utf8'
          );
        },
        downloadLargeFile: async (url: string, destination: string) => {
          await cp(join(releaseDir, basename(new URL(url).pathname)), destination);
        },
        downloadEdgeFile: async (url: string, destination: string) => {
          edgeRequests.push(url);
          await cp(join(releaseDir, basename(new URL(url).pathname)), destination);
        }
      };

      await expect(verifyRemoteRelease({ version, root, dependencies: baseDependencies })).resolves.toEqual({
        version,
        assetCount: 7,
        manifestAssetCount: 6
      });
      expect(edgeRequests).toEqual([
        `https://dl.fishknowsss.com/v${version}/SHA256SUMS.txt`,
        'https://dl.fishknowsss.com/latest/latest-windows-x64.json',
        'https://dl.fishknowsss.com/latest/latest-mac-arm64.json'
      ]);
      expect(sleptIntervals).toEqual([]);

      // Transient 404 on SHA256SUMS.txt and stale cached 200 feed recover within retry budget.
      let manifestAttempts = 0;
      let winFeedAttempts = 0;
      let retryNow = 0;
      const retrySleeps: number[] = [];
      await expect(
        verifyRemoteRelease({
          version,
          root,
          dependencies: {
            ...baseDependencies,
            now: () => retryNow,
            sleep: async (ms: number) => {
              retrySleeps.push(ms);
              retryNow += ms;
            },
            retryIntervalMs: 10,
            retryTimeoutMs: 50,
            downloadEdgeFile: async (url: string, destination: string) => {
              if (url.endsWith('/SHA256SUMS.txt')) {
                manifestAttempts += 1;
                if (manifestAttempts === 1) throw new Error('curl exited with 22: 404 Not Found');
              }
              if (url.endsWith('/latest-windows-x64.json')) {
                winFeedAttempts += 1;
                if (winFeedAttempts === 1) {
                  await writeFile(destination, JSON.stringify({ version: '2.1.0' }), 'utf8');
                  return;
                }
              }
              await cp(join(releaseDir, basename(new URL(url).pathname)), destination);
            }
          }
        })
      ).resolves.toEqual({
        version,
        assetCount: 7,
        manifestAssetCount: 6
      });
      expect(manifestAttempts).toBe(2);
      expect(winFeedAttempts).toBe(2);
      expect(retrySleeps).toEqual([10, 10]);

      // Persistent stale feed version times out with a clear error.
      let timeoutNow = 0;
      const timeoutSleeps: number[] = [];
      await expect(
        verifyRemoteRelease({
          version,
          root,
          dependencies: {
            ...baseDependencies,
            now: () => timeoutNow,
            sleep: async (ms: number) => {
              timeoutSleeps.push(ms);
              timeoutNow += ms;
            },
            retryIntervalMs: 10,
            retryTimeoutMs: 25,
            downloadEdgeFile: async (url: string, destination: string) => {
              if (url.endsWith('/latest-mac-arm64.json')) {
                await writeFile(destination, JSON.stringify({ version: '2.1.0' }), 'utf8');
                return;
              }
              await cp(join(releaseDir, basename(new URL(url).pathname)), destination);
            }
          }
        })
      ).rejects.toThrow(
        'Edge mirror did not converge within 25ms: Edge mirror latest-mac-arm64.json points to version 2.1.0'
      );
      expect(timeoutSleeps).toEqual([10, 10, 5]);

      // Matching version string with tampered feed bytes (e.g. altered signature or URL) is rejected.
      await expect(
        verifyRemoteRelease({
          version,
          root,
          dependencies: {
            ...baseDependencies,
            retryTimeoutMs: 0,
            downloadEdgeFile: async (url: string, destination: string) => {
              if (url.endsWith('/latest-windows-x64.json')) {
                const feed = JSON.parse(await readFile(join(releaseDir, 'latest-windows-x64.json'), 'utf8'));
                feed.metadataSignature = 'tampered';
                await writeFile(destination, JSON.stringify(feed, null, 2) + '\n', 'utf8');
                return;
              }
              await cp(join(releaseDir, basename(new URL(url).pathname)), destination);
            }
          }
        })
      ).rejects.toThrow('Edge mirror latest-windows-x64.json differs from the local signed feed');

      await expect(
        verifyRemoteRelease({
          version,
          root,
          dependencies: {
            ...baseDependencies,
            retryTimeoutMs: 0,
            downloadEdgeFile: async (url: string, destination: string) => {
              if (url.endsWith('/SHA256SUMS.txt')) {
                await writeFile(destination, 'tampered manifest\n', 'utf8');
                return;
              }
              await cp(join(releaseDir, basename(new URL(url).pathname)), destination);
            }
          }
        })
      ).rejects.toThrow('Edge mirror SHA256SUMS.txt differs from the local manifest');

      const archiveEdgeRequests: string[] = [];
      const localManifest = await readFile(join(releaseDir, 'SHA256SUMS.txt'));
      await expect(
        verifyEdgeMirror({
          version,
          localManifest,
          temporaryDirectory: root,
          archive: true,
          sleep: async () => {},
          retryTimeoutMs: 0,
          downloadEdgeFile: async (url: string, destination: string) => {
            archiveEdgeRequests.push(url);
            await cp(join(releaseDir, basename(new URL(url).pathname)), destination);
          }
        })
      ).resolves.toEqual({ version, manifestMatched: true, verifiedFeeds: [] });
      expect(archiveEdgeRequests).toEqual([`https://dl.fishknowsss.com/v${version}/SHA256SUMS.txt`]);
    } finally {
      await rm(root, { recursive: true, force: true });
    }
  });
});
