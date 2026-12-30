import { createHash, generateKeyPairSync, verify } from 'node:crypto';
import { copyFile, mkdir, mkdtemp, readFile, readdir, rm, stat, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { basename, join } from 'node:path';
import { gzipSync, zstdCompressSync } from 'node:zlib';
import { it, expect } from 'vitest';
import { preparedDeltas, releaseBases } from '../../scripts/update-deltas.mjs';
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
    const feedsDirectory = join(root, 'docs/feeds');
    const archived = await archiveRelease({ ...options, archiveRoot, feedsDirectory });
    for (const file of ['latest-mac-arm64.json', 'latest-windows-x64.json']) {
      expect(await readFile(join(feedsDirectory, file))).toEqual(await readFile(join(releaseDir, file)));
    }
    const personal = join(feedsDirectory, 'notes.txt');
    await writeFile(personal, 'preserve');
    await expect(archiveRelease({ ...options, archiveRoot, feedsDirectory })).rejects.toThrow('拒绝覆盖');
    expect(await readFile(personal, 'utf8')).toBe('preserve');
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

it('signs adjacent and direct patches independently and verifies both mirrors for every base', async () => {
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
    const installer = Buffer.alloc(512, full);
    for (const f of files) await writeFile(join(root, f), f === full ? installer : f);
    const patch = Buffer.from('patch');
    const sha = (value: string | Buffer) => createHash('sha256').update(value).digest('hex');
    const versions = ['2.4.6', '2.4.5', '2.4.4'];
    const patches = [patch, ...versions.map((v) => Buffer.alloc(96, 'diff-' + v))];
    const direct = versions.map((base, i) => ({
      from: base,
      size: patches[i + 1].length,
      sha256: sha(patches[i + 1]),
      contentSize: 2048,
      contentSHA256: sha('raw'),
      algorithm: i === 1 ? 'add' : 'copy'
    }));
    const deltas = new Map([
      ['windows-x64', { delta: { from, size: patch.length, sha256: sha(patch) }, deltas: direct }]
    ]);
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
      sha(installer),
      patch.length,
      sha(patch),
      ''
    ].join('\n');
    expect(verify(null, Buffer.from(signed), key, Buffer.from(feed.delta.signature, 'base64'))).toBe(true);
    expect(feed.deltas).toHaveLength(3);
    for (const [i, item] of direct.entries()) {
      const raw = [
        'YouYu Desktop Content v1',
        item.from,
        version,
        'windows-x64',
        sha(installer),
        item.size,
        item.sha256,
        item.contentSize,
        item.contentSHA256,
        item.algorithm,
        ''
      ].join('\n');
      expect(verify(null, Buffer.from(raw), key, Buffer.from(feed.deltas[i].signature, 'base64'))).toBe(true);
    }
    await verifyReleaseSha256Manifest(options);
    const hits: string[] = [];
    const waiting = new Map<string, string>();
    const ranges: string[] = [];
    const descriptions: string[] = [];
    const wire = (url: string) => patches.find((data) => url.endsWith(sha(data) + '-' + data.length + '.yyd'))!;
    const assets = await Promise.all(
      (await readdir(root)).map(async (name) => ({
        name,
        size: (await stat(join(root, name))).size,
        browser_download_url: 'https://github.com/fishknowsss/YouYu/releases/download/v' + version + '/' + name
      }))
    );
    const verifySite = (mismatch = false) =>
      verifyRemoteRelease({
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
          downloadEdgeFile: async (url, dest) => {
            if (url.includes('/feeds/')) {
              descriptions.push(url);
              if (mismatch && url.includes('github.io/')) return writeFile(dest, '{}');
            }
            await copyFile(join(root, basename(new URL(url).pathname)), dest);
          },
          verifyDeltaRange: async (url, dest, expected) => {
            expect(waiting.get(dest)).toBe(url);
            expect(waiting.delete(dest)).toBe(true);
            ranges.push(url);
            expect(expected.equals(wire(url))).toBe(true);
          },
          downloadLargeFile: async (url, dest) => {
            if (url.endsWith('.yyd')) {
              hits.push(url);
              await writeFile(dest, wire(url));
              expect(waiting.has(dest + '.range')).toBe(false);
              waiting.set(dest + '.range', url);
            } else await copyFile(join(root, basename(url)), dest);
          }
        }
      });
    await verifySite();
    expect(descriptions.sort()).toEqual(
      ['https://youyu.fishknowsss.com', 'https://fishknowsss.github.io/YouYu']
        .flatMap((host) => ['mac-arm64', 'windows-x64'].map((platform) => host + '/feeds/latest-' + platform + '.json'))
        .sort()
    );
    expect(waiting.size).toBe(0);
    expect(ranges.sort()).toEqual([...hits].sort());
    expect(hits).toEqual(
      patches.flatMap((part) =>
        ['https://youyu.fishknowsss.com', 'https://dl.fishknowsss.com', 'https://fishknowsss.github.io/YouYu'].map(
          (x) => x + '/updates/' + sha(part) + '-' + part.length + '.yyd'
        )
      )
    );
    await expect(verifySite(true)).rejects.toThrow('Signed feed mismatch');
    const manifestPath = join(root, 'SHA256SUMS.txt');
    const before = await readFile(manifestPath, 'utf8');
    const [first, second, third] = feed.deltas;
    for (const change of [
      { delta: { ...feed.delta, from: '2.4.4' } },
      { delta: { ...feed.delta, size: 3 } },
      { delta: { ...feed.delta, sha256: sha(installer) } },
      { delta: { ...feed.delta, signature: feed.metadataSignature } },
      { deltas: [first, first] },
      { deltas: [third, second] },
      { deltas: [first, second, third, third] },
      { deltas: [{ ...first, algorithm: 'other' }] },
      { deltas: [{ ...first, algorithm: 'add' }] },
      { deltas: [{ ...first, contentSize: 1234 }] },
      { deltas: [{ ...first, contentSHA256: sha(installer) }] },
      { deltas: [first, { ...second, signature: first.signature }] },
      { deltas: [{ ...second, from: third.from }] },
      { deltas: { ...first } }
    ]) {
      const body = JSON.stringify({ ...feed, ...change });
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

it('pins three distinct, ordered public bases before building either platform', () => {
  const version = '2.4.10';
  expect(releaseBases('2.4.11', '2.4.10,2.4.9,2.4.8')).toEqual(['2.4.10', '2.4.9', '2.4.8']);
  for (const malformed of [
    undefined,
    '',
    '2.4.9,2.4.8',
    '2.4.10,2.4.9,2.4.8',
    '2.4.9,2.4.10,2.4.8',
    '2.4.9,2.4.8,2.4.8',
    '2.4.9,2.4.8,../2.4.7'
  ])
    expect(() => releaseBases(version, malformed)).toThrow();
});

it.each([
  { version: '2.4.10', bases: '2.4.9,2.4.8,2.4.7', windows: ['2.4.9', '2.4.8'] },
  { version: '2.4.12', bases: '2.4.11,2.4.10,2.4.9', windows: [] },
  { version: '2.4.13', bases: '2.4.12,2.4.11,2.4.10', windows: ['2.4.12'] }
])('checks both release receipts at $version', async ({ version, bases: pinned, windows }) => {
  const root = await mkdtemp(join(tmpdir(), 'youyu-delta-receipts-'));
  try {
    const bases = releaseBases(version, pinned);
    const raw = Buffer.from(Array.from({ length: 2048 }, (_, i) => i % 256));
    const hash = (bytes: Buffer) => createHash('sha256').update(bytes).digest();
    const digest = (bytes: Buffer) => ({ size: bytes.length, sha256: hash(bytes).toString('hex') });
    const marker = Buffer.from('YouYuWinZstd1\n');
    const sizes = Buffer.alloc(8);
    const compressed = zstdCompressSync(raw);
    sizes.writeUInt32LE(compressed.length);
    sizes.writeUInt32LE(raw.length, 4);
    const frame = Buffer.concat([marker, sizes, compressed]);
    const exe = Buffer.concat([Buffer.from('MZ'), marker, Buffer.alloc(14), frame, Buffer.from('stub')]);
    const win = join(root, 'windows-x64');
    const winFile = join(win, 'YouYu-' + version + '-x64.exe');
    const receipt = join(win, 'deltas.json');
    for (const target of ['windows-x64', 'mac-arm64']) {
      const mac = target === 'mac-arm64';
      const dir = join(root, target);
      await mkdir(dir);
      const full = mac ? gzipSync(raw) : exe;
      await writeFile(mac ? join(dir, 'YouYu-' + version + '-arm64-update.tar.gz') : winFile, full);
      const legacy = Buffer.alloc(85);
      legacy.write('YYDELTA1');
      hash(full).copy(legacy, 40);
      if (mac) await writeFile(join(dir, 'update.yyd'), legacy);
      const results = [];
      for (const [i, from] of bases.entries()) {
        const patch = Buffer.alloc(i === 2 ? full.length : 81);
        patch.write('YYDELTA2');
        patch.writeUInt32LE(i, 8);
        hash(raw).copy(patch, 40);
        patch.writeUInt32LE(i === 1 ? 2 : 1, 72);
        patch.writeUInt32LE(raw.length, 76);
        const replay = !mac && version !== '2.4.10' && !windows.includes(from);
        if (!replay) await writeFile(join(dir, from + '.yyd'), patch);
        results.push({
          delta: mac && !i ? { from, ...digest(legacy) } : undefined,
          [replay ? 'replay' : 'content']: {
            from,
            ...digest(patch),
            contentSHA256: digest(raw).sha256,
            contentSize: raw.length,
            algorithm: i === 1 ? 'add' : 'copy'
          }
        });
      }
      await writeFile(join(dir, 'deltas.json'), JSON.stringify({ target, version, full: digest(full), results }));
    }
    const prepared = await preparedDeltas(root, version, bases);
    expect(prepared.get('windows-x64')?.delta).toBeUndefined();
    expect(prepared.get('mac-arm64')?.delta?.from).toBe(bases[0]);
    expect(prepared.get('mac-arm64')?.deltas?.map((patch) => patch.from)).toEqual(bases.slice(0, 2));
    expect(prepared.get('mac-arm64')?.deltas?.map((patch) => patch.algorithm)).toEqual(['copy', 'add']);
    expect(prepared.get('windows-x64')?.deltas?.map((patch) => patch.from) ?? []).toEqual(windows);
    expect(prepared.get('windows-x64')?.deltas?.map((patch) => patch.algorithm) ?? []).toEqual(
      ['copy', 'add'].slice(0, windows.length)
    );
    const original = JSON.parse(await readFile(receipt, 'utf8'));
    const reject = async (record: typeof original, pattern: RegExp) => {
      await writeFile(receipt, JSON.stringify(record));
      await expect(preparedDeltas(root, version, bases)).rejects.toThrow(pattern);
    };
    await reject({ ...original, results: original.results.slice(1) }, /记录/);
    const altered = structuredClone(original);
    if (version !== '2.4.10') {
      altered.results[1].replay.contentSHA256 = '0'.repeat(64);
      await reject(altered, /回放记录/);
      await writeFile(join(win, bases[1] + '.yyd'), Buffer.alloc(81));
      await reject(original, /未允许的补丁/);
      await rm(join(win, bases[1] + '.yyd'));
      const forged = structuredClone(original);
      forged.results[1] = { content: original.results[1].replay };
      await reject(forged, /回放记录/);
    } else {
      altered.results[1].content.algorithm = 'copy';
      await reject(altered, /算法/);
    }
    for (const bytes of [Buffer.concat([exe, frame]), exe.subarray(0, 40)]) {
      await writeFile(winFile, bytes);
      await reject({ ...original, full: digest(bytes) }, /载荷/);
    }
    await writeFile(winFile, exe);
    if (!windows.length) return;
    // A builder cannot sign different content just by changing both patch and receipt.
    const path = join(win, bases[0] + '.yyd');
    const changed = await readFile(path);
    changed.fill(0, 40, 72);
    await writeFile(path, changed);
    Object.assign(original.results[0].content, digest(changed), { contentSHA256: '0'.repeat(64) });
    await reject(original, /还原摘要/);
  } finally {
    await rm(root, { recursive: true, force: true });
  }
});

it('never signs a patch for a pre-fix Windows worker, even with a hand-crafted manifest input', async () => {
  const tmp = await mkdtemp(join(tmpdir(), 'youyu-legacy-worker-'));
  try {
    const version = '2.4.12';
    const { privateKey: signingKey, publicKey: key } = generateKeyPairSync('ed25519');
    const publicKey = key.export({ type: 'spki', format: 'der' }).subarray(-32).toString('base64');
    for (const suffix of [
      'x64.exe',
      'arm64.dmg',
      'arm64-update.tar.gz',
      'Mihomo-v' + manifest.version + '-source.tar.gz'
    ]) {
      await writeFile(join(tmp, 'YouYu-' + version + '-' + suffix), Buffer.alloc(2048, 1));
    }
    const opts = { version, releaseDir: tmp, publicKey, signingKey };
    for (const from of ['2.4.9', '2.4.10', '2.4.11']) {
      const patch = {
        from,
        size: 128,
        sha256: 'a'.repeat(64),
        contentSize: 1024,
        contentSHA256: 'b'.repeat(64),
        algorithm: 'copy'
      };
      for (const patches of [{ deltas: [patch] }, { delta: patch }]) {
        await expect(
          createReleaseSha256Manifest({ ...opts, deltas: new Map([['windows-x64', patches]]) })
        ).rejects.toThrow('增量更新描述无效');
      }
    }
    await createReleaseSha256Manifest(opts);
    await verifyReleaseSha256Manifest({ version, releaseDir: tmp, publicKey });
    const feed = JSON.parse(await readFile(join(tmp, 'latest-windows-x64.json'), 'utf8'));
    expect(feed.deltas).toBeUndefined();
    expect(feed.delta).toBeUndefined();
  } finally {
    await rm(tmp, { recursive: true, force: true });
  }
});
