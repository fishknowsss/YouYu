import { execFileSync } from 'node:child_process';
import { mkdtempSync, readFileSync, realpathSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { expect, it, vi } from 'vitest';
import { overlapGo } from '../../scripts/release-checks.mjs';
import { releaseClock } from '../../scripts/release-clock.mjs';
import { retire } from '../../scripts/release-managed.mjs';
import { hostedTree, stagePrefix } from '../../scripts/stage-bundle.mjs';

it('starts the real check before the candidate is ready and never carries a failed or stale result', async () => {
  const success = { ok: true, output: 'Mihomo: packaged' };
  let key = 'A';
  const check = vi.fn(async () => success);
  const gate = overlapGo(check, () => key, Promise.resolve('ready\n'));
  expect(check).toHaveBeenCalledOnce();
  key = 'B';
  expect(await (await gate)()).toBe(success);
  expect(check).toHaveBeenCalledTimes(2);
  const late = await overlapGo(check, () => key, 'ready\n');
  key = 'C';
  await expect(late()).rejects.toThrow();
  const failure = { ok: false, output: 'failed' };
  const failed = await overlapGo(
    async () => failure,
    () => key,
    'ready\n'
  );
  expect(await failed()).toBe(failure);
  const missing = await overlapGo(
    async () => ({ ok: true, output: 'Mihomo: unavailable' }),
    () => key,
    'ready\n'
  );
  await expect(missing()).rejects.toThrow();
  await expect(overlapGo(check, () => key, '')).rejects.toThrow();
});

it('binds the pre-deployment tree to both workflow attempts, build and client', () => {
  const sha = 'a'.repeat(40),
    tree = 'c'.repeat(40);
  const prefix = stagePrefix(sha, 42, 2, 1);
  const item = { name: prefix + tree, expired: false };
  expect(hostedTree([item], prefix)).toBe(tree);
  for (const entries of [[], [item, item], [{ ...item, expired: true }], [{ ...item, name: prefix + '123' }]])
    expect(() => hostedTree(entries, prefix)).toThrow();
  for (const changed of [
    [sha, 42, 2, 2],
    [sha, 42, 1, 1],
    [sha, 43, 2, 1],
    [tree, 42, 2, 1]
  ])
    expect(() => hostedTree([item], stagePrefix(...changed))).toThrow();
});

it('retains queued time and failed steps when resuming the same release', async () => {
  const dir = mkdtempSync(join(tmpdir(), 'release-clock-'));
  try {
    const first = releaseClock(dir);
    first.include(new Date(Date.now() - 60000).toISOString());
    await expect(
      first.measure('validate', async () => {
        throw new Error('stopped');
      })
    ).rejects.toThrow('stopped');
    first.close();
    const resumed = releaseClock(dir);
    await resumed.measure('validate', async () => {});
    resumed.close();
    const events = readFileSync(join(dir, 'timing.jsonl'), 'utf8')
      .trim()
      .split('\n')
      .map((line) => JSON.parse(line));
    expect(events.some((r) => r.status === 'failed')).toBe(true);
    expect(events.at(-1).elapsedMs).toBeGreaterThanOrEqual(60000);
    expect(events.at(-1).origin).toBe(events[0].origin);
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

it('preserves managed trees with unique ignored files or a moved tip', () => {
  const dir = realpathSync(mkdtempSync(join(tmpdir(), 'release-retire-')));
  const primary = join(dir, 'clone');
  const git = (...args) =>
    execFileSync('git', args, { cwd: dir, encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] }).trim();
  try {
    git('init', '-b', 'main', primary);
    const main = (...a) => git('-C', primary, ...a);
    writeFileSync(join(primary, '.gitignore'), '.env\n');
    main('add', '.gitignore');
    main(
      '-c',
      'user.name=fixture',
      '-c',
      'user.email=fixture@example.invalid',
      '-c',
      'commit.gpgsign=false',
      'commit',
      '-m',
      'fixture'
    );
    const client = main('rev-parse', 'HEAD');
    const name = 'youyu-release-' + client.slice(0, 12) + '-test';
    const folder = join(dir, name),
      branch = 'release/' + name;
    const record = { folder, branch, client },
      state = { client, final: client, version: '2.5.6' };
    main('remote', 'add', 'origin', primary);
    main('worktree', 'add', '--no-track', '-b', branch, folder, client);
    expect(() => retire(primary, record, { ...state, final: 'f'.repeat(40) })).toThrow();
    writeFileSync(join(folder, '.env'), 'fixture');
    expect(() => retire(primary, record, state)).toThrow('独有文件');
    expect(main('rev-parse', branch)).toBe(client);
    expect(readFileSync(join(folder, '.env'), 'utf8')).toBe('fixture');
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
