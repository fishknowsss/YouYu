import { generateKeyPairSync } from 'node:crypto';
import { mkdir, mkdtemp, readFile, readdir, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { it, expect, afterEach, vi } from 'vitest';
import { desktopFiles, sourceAsset } from '../../scripts/desktop-release.mjs';
import { createReleaseSha256Manifest } from '../../scripts/release-sha256-manifest.mjs';
import { archiveRelease } from '../../scripts/archive-release.mjs';
import {
  candidate,
  checkIdle,
  hash,
  inspectSite,
  legacyDescriptor,
  preparePatches,
  switchPaths
} from '../../scripts/patch-set.mjs';
import { publish } from '../../scripts/publish-release.mjs';
import { deltaFile } from '../../scripts/update-deltas.mjs';

const roots = [];
afterEach(async () => {
  for (const root of roots.splice(0)) await rm(root, { recursive: true, force: true });
});

async function fixture() {
  const root = await mkdtemp(join(tmpdir(), 'release-phases-'));
  roots.push(root);
  const { publicKey: key, privateKey } = generateKeyPairSync('ed25519');
  const publicKey = key.export({ type: 'spki', format: 'der' }).subarray(-32).toString('base64');
  const payloads = new Map();
  const make = async (version, from, folder) => {
    const releaseDir = join(root, version);
    await mkdir(releaseDir);
    const { files, dmg } = desktopFiles(version);
    const deltas = new Map();
    for (const { target, file } of files) {
      const patch = Buffer.alloc(128, payloads.size + 1);
      const p = {
        from,
        sha256: hash(patch),
        size: patch.length,
        contentSize: 1024,
        contentSHA256: hash(Buffer.alloc(1024)),
        algorithm: 'copy'
      };
      payloads.set(deltaFile(p), patch);
      deltas.set(target, { deltas: [p] });
      if (folder) await writeFile(join(root, 'docs/updates', deltaFile(p)), patch);
      await writeFile(join(releaseDir, file), Buffer.alloc(512));
    }
    for (const n of [dmg, sourceAsset(version)]) await writeFile(join(releaseDir, n), n);
    const opts = { version, releaseDir, publicKey };
    await createReleaseSha256Manifest({ ...opts, signingKey: privateKey, deltas });
    const set = await candidate(opts);
    if (folder) for (const [name, bytes] of set.feeds) await writeFile(join(root, folder, name), bytes);
    return set;
  };
  for (const folder of ['docs/feeds', 'site/previous-feeds', 'docs/updates', 'docs/mac'])
    await mkdir(join(root, folder), { recursive: true });
  const old = await make('2.4.13', '2.4.12', 'site/previous-feeds');
  const live = await make('2.4.14', '2.4.13', 'docs/feeds');
  const next = await make('2.4.15', '2.4.14');
  await writeFile(join(root, 'site/published.json'), JSON.stringify({ version: live.version }));
  const mac = 'latest-mac-arm64.json';
  await writeFile(join(root, 'docs/mac', mac), JSON.stringify(legacyDescriptor(JSON.parse(live.feeds.get(mac)))));
  const rebuild = async ({ directory }) => {
    await mkdir(directory);
    for (const name of next.names) await writeFile(join(directory, name), payloads.get(name));
  };
  const opts = {
    root,
    publicKey,
    version: next.version,
    releaseDir: join(root, next.version),
    archiveRoot: join(root, 'archive'),
    rebuild
  };
  const snapshot = async () => inspectSite(root, opts);
  return { root, opts, snapshot, live, old, next, mac };
}

it('stages additively, keeps the published pointers, retires just the oldest generation on promotion', async () => {
  const { root, opts, snapshot, live, old, next } = await fixture();
  const before = await snapshot();
  await expect(preparePatches({ ...opts, promote: true })).rejects.toThrow('预部署');
  await preparePatches(opts);
  await preparePatches({
    ...opts,
    rebuild: () => {
      throw new Error('unexpected rebuild');
    }
  });
  const staged = await inspectSite(root, { ...opts, next });
  expect(staged.active).toEqual(before.active);
  expect(staged.retained).toEqual(before.retained);
  expect(staged.names).toEqual([...old.names, ...live.names, ...next.names].sort());
  await preparePatches({ ...opts, promote: true });
  const final = await snapshot();
  expect(final.retained).toEqual(before.active);
  expect(final.active.feeds).toEqual(next.feeds);
  expect(final.names).toEqual([...live.names, ...next.names].sort());
  expect(final.pending).toBeUndefined();
});

it('rejects changed signed inputs, wrong reconstruction, foreign files and interrupted swaps', async () => {
  const { root, opts, snapshot, next, mac } = await fixture();
  const before = await snapshot();
  await expect(
    preparePatches({
      ...opts,
      rebuild: async (o) => {
        await opts.rebuild(o);
        await writeFile(join(o.directory, next.names[0]), Buffer.alloc(128));
      }
    })
  ).rejects.toThrow('摘要');
  expect(await snapshot()).toEqual(before);
  const unknown = join(root, 'docs/updates/notes');
  await writeFile(unknown, 'keep');
  await expect(preparePatches(opts)).rejects.toThrow('清单');
  expect(await readFile(unknown, 'utf8')).toBe('keep');
  await rm(unknown);
  await preparePatches(opts);
  const staged = await snapshot();
  await expect(inspectSite(root, { ...opts, next: { ...next, manifest: 'a'.repeat(64) } })).rejects.toThrow('封存');
  await writeFile(join(opts.releaseDir, mac), '{}');
  await expect(preparePatches({ ...opts, promote: true })).rejects.toThrow();
  expect(await snapshot()).toEqual(staged);
  await expect(
    switchPaths(
      root,
      ['docs/updates', 'site/patch-stage.json'],
      async (stage) => {
        await mkdir(join(stage, 'docs/updates'));
      },
      () => {
        throw new Error('after swap');
      }
    )
  ).rejects.toThrow('after swap');
  expect(await snapshot()).toEqual(staged);
  await mkdir(join(root, '.cache/patch-switch'));
  await expect(checkIdle(root)).rejects.toThrow('未结束');
  await expect(preparePatches(opts)).rejects.toThrow('未结束');
});

it('does not discard old archives when activation fails', async () => {
  const { opts } = await fixture();
  await mkdir(join(opts.archiveRoot, opts.version), { recursive: true });
  await writeFile(join(opts.archiveRoot, opts.version, 'marker'), 'kept');
  await expect(
    archiveRelease({
      ...opts,
      promote: () => {
        throw new Error('stop');
      }
    })
  ).rejects.toThrow('stop');
  expect(await readFile(join(opts.archiveRoot, opts.version, 'marker'), 'utf8')).toBe('kept');
});

it('resumes only the exact draft and never promotes a stale ref, partial upload or failed origin check', async () => {
  const {
    opts: { version, releaseDir }
  } = await fixture();
  const tag = 'v' + version;
  const assets = await Promise.all(
    (await readdir(releaseDir)).map(async (name) => {
      const bytes = await readFile(join(releaseDir, name));
      return { name, size: bytes.length, digest: 'sha256:' + hash(bytes), state: 'uploaded' };
    })
  );
  const draft = { id: 42, tag_name: tag, draft: true, body: 'notes', name: 'YouYu ' + tag, assets };
  const promote = vi.fn();
  const create = vi.fn(() => draft);
  const options = {
    version,
    tag,
    releaseDir,
    notes: 'notes',
    promote,
    create,
    read: () => draft,
    lookup: () => draft,
    guard: vi.fn(),
    verify: vi.fn()
  };
  await expect(publish({ ...options, lookup: () => ({ ...draft, draft: false }) })).rejects.toThrow('公开');
  await expect(
    publish({
      ...options,
      verify: () => {
        throw new Error('404');
      }
    })
  ).rejects.toThrow('404');
  await expect(
    publish({ ...options, guard: vi.fn().mockResolvedValueOnce(true).mockRejectedValueOnce(new Error('moved')) })
  ).rejects.toThrow('moved');
  for (const bad of [
    { id: 43 },
    { body: 'other' },
    { assets: assets.slice(1) },
    { assets: [{ ...assets[0], digest: 'wrong' }, ...assets.slice(1)] }
  ]) {
    await expect(publish({ ...options, read: () => ({ ...draft, ...bad }) })).rejects.toThrow();
  }
  expect(promote).not.toHaveBeenCalled();
  await publish(options);
  expect(create).not.toHaveBeenCalled();
  expect(promote).toHaveBeenCalledWith(42);
  await publish({ ...options, lookup: () => undefined });
  expect(create).toHaveBeenCalledOnce();
  const upload = vi.fn();
  await publish({ ...options, upload, lookup: () => ({ ...draft, assets: assets.slice(1) }) });
  expect(upload).toHaveBeenCalledWith([assets[0].name]);
  await expect(
    publish({ ...options, upload, lookup: () => ({ ...draft, assets: [assets[1], assets[1]] }) })
  ).rejects.toThrow('重复');
  expect(upload).toHaveBeenCalledOnce();
});

it('pins the build run, rejects edits after the tag and allows only additive staging', async () => {
  const { artifactName, checkStageDiff } = await import('../../scripts/signed-build.mjs');
  const sha = 'e'.repeat(40);
  const tag = 'v2.4.13';
  const run = {
    head_sha: sha,
    head_branch: tag,
    status: 'completed',
    conclusion: 'success',
    event: 'push',
    path: '.github/workflows/build-desktop.yml',
    head_repository: { full_name: 'fishknowsss/YouYu' },
    run_attempt: 2
  };
  expect(artifactName(run, sha, tag)).toBe('desktop-v2.4.13-' + sha + '-2');
  for (const diff of [
    { head_sha: 'f'.repeat(40) },
    { head_branch: 'v2.4.12' },
    { event: 'workflow_dispatch' },
    { path: 'other' },
    { head_repository: {} },
    { conclusion: 'failure' },
    { run_attempt: 0 }
  ]) {
    expect(() => artifactName({ ...run, ...diff }, sha, tag)).toThrow();
  }
  const changes = 'A\tsite/patch-stage.json\nA\tdocs/updates/new.yyd';
  checkStageDiff(changes, ['new.yyd']);
  expect(() => checkStageDiff(changes, [])).toThrow();
  for (const change of [
    'M\tsite/published.json',
    'D\tdocs/updates/old.yyd',
    'M\tdocs/feeds/latest-mac-arm64.json',
    'A\tdocs/unknown'
  ]) {
    expect(() => checkStageDiff(changes + '\n' + change, ['new.yyd'])).toThrow();
  }
});
