import { it, expect } from 'vitest';
import { requireSource, releaseNotes } from '../../scripts/release-run.mjs';
import { confirmJobs, verifyRun, repository } from '../../scripts/release-actions.mjs';

const client = 'a'.repeat(40);
const other = 'b'.repeat(40);

it('rejects changed main, a different local HEAD or an already public version before tagging', () => {
  requireSource(client, client, client, '2.6.1', '2.6.0');
  for (const args of [
    [client, other],
    [other, client],
    [other, other]
  ]) {
    expect(() => requireSource(client, ...args, '2.6.1', '2.6.0')).toThrow();
  }
  for (const live of ['2.6.1', '2.6.2']) expect(() => requireSource(client, client, client, '2.6.1', live)).toThrow();
  const log = '# Changes\n## [2.6.1] - 2026-12-30\n\n### fixes\n- current\n\n## [2.6.0]\n- old';
  expect(releaseNotes(log, '2.6.1')).toBe('### fixes\n- current');
  expect(() => releaseNotes(log, '2.6.0')).toThrow();
});

it('cannot substitute a different workflow, ref, repository, trigger or incomplete job matrix', () => {
  const build = {
    head_repository: { full_name: repository },
    head_sha: client,
    head_branch: 'v2.6.1',
    event: 'push',
    path: '.github/workflows/build-desktop.yml'
  };
  const check = (run) => verifyRun(run, client, 'build-desktop', 'v2.6.1');
  check(build);
  for (const patch of [
    { head_sha: other },
    { head_branch: 'main' },
    { head_repository: { full_name: 'other/YouYu' } },
    { event: 'workflow_dispatch' },
    { path: '.github/workflows/validate.yml' }
  ])
    expect(() => check({ ...build, ...patch })).toThrow();
  const required = ['mac', 'windows'];
  const jobs = required.map((name) => ({ name, conclusion: 'success' }));
  confirmJobs(jobs, required);
  for (const invalid of [
    [jobs[0]],
    [...jobs, jobs[0]],
    [jobs[0], { name: 'windows', conclusion: 'skipped' }],
    [...jobs, { name: 'extra', conclusion: 'failure' }]
  ])
    expect(() => confirmJobs(invalid, required)).toThrow();
});
