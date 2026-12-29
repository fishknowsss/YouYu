import { execFileSync } from 'node:child_process';
import { mkdirSync, mkdtempSync, renameSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { dirname, join } from 'node:path';
import { expect, it } from 'vitest';
import { localPlan } from '../../scripts/check-options.mjs';
import {
  changedFiles,
  changedPlan,
  contractTests,
  fullChecks,
  mergeCandidate,
  workerBuilds
} from '../../scripts/check-scope.mjs';

function repository(t) {
  const cwd = mkdtempSync(join(tmpdir(), 'youyu check-'));
  t.onTestFinished(() => rmSync(cwd, { recursive: true, force: true }));
  const git = (...args) =>
    execFileSync(
      'git',
      [
        '-c',
        'user.name=Fixture',
        '-c',
        'user.email=fixture@example.invalid',
        '-c',
        'commit.gpgsign=false',
        '-c',
        'core.hooksPath=' + join(cwd, 'unused'),
        '-c',
        'core.autocrlf=false',
        ...args
      ],
      { cwd, encoding: 'utf8', windowsHide: true }
    ).trim();
  const put = (file, content = 'a\n') => {
    mkdirSync(dirname(join(cwd, file)), { recursive: true });
    writeFileSync(join(cwd, file), content);
    return file;
  };
  const commit = () => {
    git('add', '.');
    git('commit', '-qm', 'fixture');
    return git('rev-parse', 'HEAD');
  };
  git('init', '-q', '-b', 'main');
  put('README.md');
  put('.gitignore', 'out/\n');
  const base = commit();
  git('switch', '-qc', 'feature/checks');
  return { cwd, git, put, commit, base };
}

it('unions committed, staged, unstaged and untracked paths without treating a rename as an addition', (t) => {
  const { cwd, git, put, commit } = repository(t);
  put('native/mygo/internal/biz/state.go');
  commit();
  git('add', put('tests/shared/a.test.ts'));
  put('tests/shared/a.test.ts', 'b');
  renameSync(join(cwd, 'README.md'), join(cwd, '新版 文档.md'));
  put('out/ignored.ts');
  const paths = changedFiles(cwd);
  expect(paths).toEqual(['README.md', 'native/mygo/internal/biz/state.go', 'tests/shared/a.test.ts', '新版 文档.md']);
  expect(changedFiles(cwd, 'HEAD')).not.toContain('native/mygo/internal/biz/state.go');
  expect(changedPlan(paths, cwd).tasks).toEqual(fullChecks);
});

it('keeps IPC and rule contracts in mixed plans and expands a focused test on shared changes', (t) => {
  const { cwd, put } = repository(t);
  const test = put('tests/renderer/sample.test.tsx');
  const go = put('native/mygo/internal/biz/types.go');
  const worker = put('cloudflare/youyu-site/index.mjs');
  const plan = (...paths) => changedPlan(paths, cwd);
  expect(plan(test).filters).toEqual([test]);
  const moduleTest = put('tests/tooling/localChecks.test.mjs');
  expect(plan(moduleTest).filters).toEqual([moduleTest]);
  expect(plan(test, moduleTest).filters).toEqual([test, moduleTest]);
  expect(plan(test, go).filters).toEqual([test, ...contractTests]);
  expect(plan(go, worker).tasks).toEqual(
    expect.arrayContaining([
      'contracts',
      'test:go',
      'win:cross',
      'vet',
      'test:worker',
      'typecheck:worker',
      ...workerBuilds
    ])
  );
  const broad = plan(test, go, put('src/shared/ipc.ts'));
  expect(broad.filters).toEqual([]);
  expect(broad.tasks).toEqual(expect.arrayContaining(['vitest', 'test:go', 'site:verify', 'site:check']));
  for (const files of [[], [put('package-lock.json')], [put('scripts/helper.mjs')], ['deleted']])
    expect(plan(...files).tasks).toEqual(fullChecks);
});

it('rejects unknown or narrowing flags instead of silently running fewer checks', () => {
  for (const args of [
    ['--full', '--only', 'lint'],
    ['--changed', '--merge'],
    ['--merge', '--only', 'vet'],
    ['--only', ''],
    ['--only', 'test:woorker'],
    ['--jobs', '0'],
    ['--base', 'HEAD'],
    ['--nocache']
  ])
    expect(() => localPlan(args, '.')).toThrow();
  const plan = localPlan(['--merge'], '.');
  expect(plan.noCache).toBe(true);
  expect(plan.tasks).toEqual(expect.arrayContaining(['doctor', ...fullChecks, ...workerBuilds]));
});

it('only accepts clean, fast-forwardable candidates and binds the result to both commits', (t) => {
  const { cwd, put, git, commit, base } = repository(t);
  put('change.md');
  expect(() => mergeCandidate(cwd)).toThrow();
  const head = commit();
  expect(mergeCandidate(cwd)).toEqual({ head, main: base });
  put('change.md', 'dirty\n');
  git('add', '.');
  expect(() => mergeCandidate(cwd)).toThrow();
  git('commit', '-qm', 'second');
  git('switch', '-q', 'main');
  put('unrelated.md');
  commit();
  git('switch', '-q', 'feature/checks');
  expect(() => mergeCandidate(cwd)).toThrow();
});
