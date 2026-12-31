import { it, expect } from 'vitest';
import { requireSource, releaseNotes } from '../../scripts/release-run.mjs';
import {
  confirmJobs,
  confirmRecheck,
  verifyRun,
  repository,
  pendingPublicationChecks
} from '../../scripts/release-actions.mjs';

const client = 'a'.repeat(40);
const other = 'b'.repeat(40);

function published() {
  const state = { stage: other, version: '2.5.6', runs: { publish: 7 } };
  const run = {
    id: 7,
    head_sha: other,
    head_branch: 'main',
    path: '.github/workflows/publish-github-release.yml',
    event: 'workflow_dispatch',
    head_repository: { full_name: repository },
    run_attempt: 1,
    status: 'completed',
    conclusion: 'failure'
  };
  const at = (s) => '2026-12-31T05:14:' + s + 'Z';
  const release = {
    tag_name: 'v2.5.6',
    draft: false,
    prerelease: false,
    published_at: at(32),
    updated_at: at(32),
    assets: Array.from({ length: 7 }, () => ({ updated_at: at(31) }))
  };
  const jobs = [
    'publish',
    'origins / probe (macos-15)',
    'origins / probe (windows-latest)',
    'published / verify',
    'installers / desktop (macos-15)',
    'installers / desktop (windows-latest)',
    'installers / updates (windows-latest)'
  ].map((name, i) => ({
    name,
    run_id: run.id,
    run_attempt: 1,
    head_sha: other,
    status: 'completed',
    conclusion: i === 3 ? 'failure' : 'success',
    started_at: at(i < 3 ? 20 : 40),
    completed_at: at(i < 3 ? 35 : 55)
  }));
  const pending = () => pendingPublicationChecks(state, release, run, { jobs, total_count: jobs.length });
  return { pending, state, run, jobs, release, at };
}

it('resumes only the failed public gate and rechecks any already dispatched receipts', () => {
  const { pending, jobs, run, state } = published();
  expect(pending()).toEqual(['verify']);
  jobs[4].conclusion = 'failure';
  expect(pending()).toEqual(['verify', 'install']);
  jobs[3].conclusion = 'success';
  expect(pending()).toEqual(['install']);
  jobs[4].conclusion = 'success';
  jobs[6].conclusion = 'failure';
  expect(pending()).toEqual(['install']);
  jobs[6].conclusion = 'success';
  run.conclusion = 'success';
  expect(pending()).toEqual([]);
  state.runs.verify = 8;
  expect(pending()).toEqual(['verify']);
});

it('rejects a stale platform in a successful installer recheck after a partial rerun', () => {
  const { release, jobs, at } = published();
  const receipt = {
    run_started_at: at(38),
    run_attempt: 2,
    jobs: jobs.slice(4).map((j) => ({ ...j, run_attempt: 2 }))
  };
  confirmRecheck(release, receipt);
  const [mac, windows, ...updates] = receipt.jobs;
  for (const change of [{ run_attempt: 1 }, { started_at: at(30) }, { completed_at: null }, { conclusion: 'skipped' }])
    expect(() => confirmRecheck(release, { ...receipt, jobs: [mac, { ...windows, ...change }, ...updates] })).toThrow();
  release.assets[0].updated_at = at(39);
  expect(() => confirmRecheck(release, receipt)).toThrow();
});

it('never credits a changed release, a skipped platform or an unrelated attempt', () => {
  for (const patch of [{ conclusion: 'skipped' }, { started_at: null }, { completed_at: null }]) {
    const { pending, jobs } = published();
    Object.assign(jobs[5], patch);
    expect(pending()).toEqual(['verify', 'install']);
  }
  const { pending, release, at } = published();
  release.assets[0].updated_at = at(48);
  expect(pending()).toEqual(['verify', 'install']);
  for (const mutate of [
    (r) => r.jobs.pop(),
    (r) => (r.jobs[5] = r.jobs[4]),
    (r) => (r.jobs[0].conclusion = 'failure'),
    (r) => (r.jobs[1].conclusion = 'skipped'),
    (r) => (r.run.head_sha = client),
    (r) => r.run.id++,
    (r) => r.jobs[4].run_id++,
    (r) => r.jobs[4].run_attempt++,
    (r) => (r.jobs[5].head_sha = client),
    (r) => (r.run.status = 'in_progress'),
    (r) => (r.release.draft = true),
    (r) => (r.release.published_at = r.at(15)),
    (r) => (r.release.assets[1].updated_at = null),
    (r) => r.release.assets.pop()
  ]) {
    const record = published();
    mutate(record);
    expect(record.pending).toThrow();
  }
});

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
