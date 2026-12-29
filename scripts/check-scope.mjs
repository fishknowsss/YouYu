import { execFileSync } from 'node:child_process';
import { existsSync } from 'node:fs';
import { join } from 'node:path';

const git = (cwd, ...args) => execFileSync('git', args, { cwd, encoding: 'utf8', windowsHide: true });
const names = (result) => result.split('\0').filter(Boolean);

export function changedFiles(cwd, base = 'main') {
  const ref = git(cwd, 'rev-parse', '--verify', '--end-of-options', base + '^{commit}').trim();
  const start = git(cwd, 'merge-base', ref, 'HEAD').trim();
  const diff = (...args) => names(git(cwd, 'diff', '--no-renames', '--name-only', '-z', ...args, '--'));
  return [
    ...new Set([
      ...diff(start, 'HEAD'),
      ...diff('--cached', 'HEAD'),
      ...diff(),
      ...names(git(cwd, 'ls-files', '--others', '--exclude-standard', '-z'))
    ])
  ].sort();
}

export const fastChecks = [
  'test:go',
  'vitest',
  'lint',
  'typecheck',
  'format:check',
  'test:worker',
  'typecheck:worker',
  'vet',
  'win:cross'
];
export const fullChecks = [...fastChecks, 'site:verify', 'repo', 'site:check'];
export const workerBuilds = ['build:worker:download', 'build:worker:site'];

export function changedPlan(files, cwd) {
  const tasks = new Set(['repo']);
  const filters = [];
  const add = (...items) => items.forEach((name) => tasks.add(name));
  const full = () => ({
    tasks: files.some((path) => path.startsWith('cloudflare/')) ? [...fullChecks, ...workerBuilds] : fullChecks,
    filters: []
  });
  if (!files.length) return full();
  for (const path of files) {
    // Deleted inputs and renamed paths can affect users outside the new path.
    if (!existsSync(join(cwd, path))) return full();
    if (/^tests\/(renderer|tooling|shared)\/[-\w]+\.test\.(?:[cm]?[jt]s|[jt]sx)$/.test(path)) {
      filters.push(path);
      add('lint', 'typecheck', 'format:check');
    } else if (path.startsWith('tests/') && !path.endsWith('.md')) {
      add('vitest', 'lint', 'typecheck', 'format:check');
    } else if (/^(src\/|site\/|docs\/|README\.md$|CHANGELOG\.md$)/.test(path)) {
      add('vitest', 'site:verify', 'site:check', 'format:check', 'lint', 'typecheck');
      if (/^docs\/(updates|feeds)\//.test(path)) add('test:worker');
    } else if (/^native\/mygo\/.+\.(go|m|h)$/.test(path)) {
      add('test:go', 'vet', 'win:cross', 'contracts');
    } else if (path.startsWith('cloudflare/')) {
      add('test:worker', 'typecheck:worker', 'contracts', 'lint', 'format:check', ...workerBuilds);
    } else if (!/^[^/]+\.md$|^tests\/.*\.md$/.test(path)) return full();
  }
  if (tasks.has('vitest')) {
    tasks.delete('contracts');
    filters.length = 0;
  } else if (filters.length) {
    if (tasks.delete('contracts')) filters.push(...contractTests);
    add('vitest');
  }
  return { tasks: [...tasks], filters: [...new Set(filters)] };
}

export const contractTests = ['tests/tooling/ipcContract.test.ts', 'tests/tooling/rulesetContract.test.ts'];

export function mergeCandidate(cwd) {
  if (git(cwd, 'status', '--porcelain', '--untracked-files=all'))
    throw new Error('请先提交改动，合入检查需要干净的工作树');
  const head = git(cwd, 'rev-parse', 'HEAD').trim();
  const main = git(cwd, 'rev-parse', 'refs/heads/main').trim();
  git(cwd, 'merge-base', '--is-ancestor', main, head);
  git(cwd, 'diff', '--check', main, head, '--');
  return { main, head };
}
