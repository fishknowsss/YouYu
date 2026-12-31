import { describe, expect, it } from 'vitest';
import { validatedDesktop } from '../../scripts/desktop-gate.mjs';
import { waitForDesktop } from '../../scripts/tunnel-gate.mjs';
import { inputId } from '../../scripts/ci-inputs.mjs';
import { checkGoEvents } from '../../scripts/go-test.mjs';

describe('desktop release gate', () => {
  const run = {
    id: 17,
    event: 'push',
    head_branch: 'main',
    head_sha: 'abc',
    status: 'completed',
    conclusion: 'success'
  };
  const job = (name) => ({ name, run_id: 17, head_sha: 'abc', status: 'completed', conclusion: 'success' });
  const general = [job('plan'), job('checks')];
  const jobs = [...general];
  for (const os of ['windows-latest', 'macos-15'])
    for (const lane of ['core', 'dist', 'window', 'product', 'runtime']) jobs.push(job(`desktop (${os}, ${lane})`));
  it('requires every distinct job from the same successful run', () => {
    expect(validatedDesktop(run, jobs, 'abc', 'push')).toBe(true);
    for (const change of [
      { conclusion: 'skipped' },
      { conclusion: 'failure' },
      { head_sha: 'other' },
      { run_id: 18 },
      { status: 'in_progress' }
    ]) {
      const modified = jobs.map((j, i) => (i === 3 ? { ...j, ...change } : j));
      expect(() => validatedDesktop(run, modified, 'abc', 'push')).toThrow();
    }
    expect(() => validatedDesktop(run, jobs.slice(1), 'abc', 'push')).toThrow('plan');
    const pending = [{ ...jobs[0], status: 'in_progress' }, ...jobs.slice(1)];
    expect(() => validatedDesktop(run, pending, 'abc', 'push')).toThrow('plan');
    expect(() => validatedDesktop(run, [...jobs, jobs[4]], 'abc', 'push')).toThrow();
    expect(() => validatedDesktop({ ...run, head_branch: 'fix/x' }, jobs, 'abc', 'push')).toThrow();
    expect(() => validatedDesktop(run, jobs, 'other', 'push')).toThrow();
    expect(() => validatedDesktop({ ...run, conclusion: 'failure' }, jobs, 'abc', 'push')).toThrow();
  });
  it('waits for a complete pinned push before TUN and checks main again after preparation', async () => {
    const sha = 'a'.repeat(40);
    const complete = {
      ...run,
      head_sha: sha,
      run_attempt: 1,
      path: '.github/workflows/validate.yml',
      head_repository: { full_name: 'fishknowsss/YouYu' }
    };
    const matrix = jobs.map((j) => ({ ...j, head_sha: sha }));
    const verify = (data = matrix, final = complete, tip = sha) => {
      const responses = [
        { ...complete, status: 'in_progress' },
        complete,
        { jobs: data, total_count: data.length },
        final,
        { sha: tip }
      ];
      return waitForDesktop(
        sha,
        17,
        async () => responses.shift(),
        async () => {}
      );
    };
    await expect(verify()).resolves.toBeUndefined();
    await expect(verify(matrix.slice(0, 2))).rejects.toThrow();
    await expect(verify(matrix.slice(0, -1))).rejects.toThrow();
    await expect(verify(matrix, { ...complete, run_attempt: 2 })).rejects.toThrow();
    await expect(verify(matrix, complete, 'b'.repeat(40))).rejects.toThrow();
  });
  it('does not treat a successful scoped workflow as desktop evidence', () => {
    const scoped = [...general, { ...job('desktop (matrix)'), conclusion: 'skipped' }];
    expect(validatedDesktop(run, scoped, 'abc', 'push')).toBe(false);
    const manual = { ...run, event: 'workflow_dispatch' };
    expect(() => validatedDesktop(manual, scoped, 'abc', 'workflow_dispatch')).toThrow();
    expect(validatedDesktop(manual, jobs, 'abc', 'workflow_dispatch')).toBe(true);
    expect(() => validatedDesktop(manual, jobs, 'abc', 'push')).toThrow();
  });
});

it('requires the Go case itself to pass, even if the parent and package pass', async () => {
  const test = 'TestProduct/pet';
  const verify = (events) =>
    checkGoEvents(
      events.map((e) => JSON.stringify(e)),
      [test],
      () => {}
    );
  const parent = [
    { Action: 'pass', Test: 'TestProduct' },
    { Action: 'pass', Package: 'product' }
  ];
  await expect(verify(parent)).rejects.toThrow(test);
  await expect(verify([{ Action: 'skip', Test: test }, ...parent])).rejects.toThrow(test);
  await expect(verify([{ Action: 'output', Output: '--- PASS: ' + test + ' (0.00s)' }])).rejects.toThrow(test);
  await expect(verify([{ Action: 'pass', Test: test }, { Action: 'fail' }])).rejects.toThrow();
  await expect(verify([{ Action: 'pass', Test: test }, ...parent])).resolves.toBeUndefined();
});

it('binds a retry to one live artifact from the original plan, run and checkout', () => {
  const sha = 'a'.repeat(40);
  const item = {
    name: 'web-1',
    id: 42,
    digest: 'sha256:' + '0'.repeat(64),
    expired: false,
    workflow_run: { id: 27, head_sha: sha }
  };
  const select = (...items) => inputId(items, item.name, 27, sha);
  expect(select(item)).toBe(42);
  expect(select({ ...item, name: 'web-2' })).toBeUndefined();
  expect(() => select(item, item)).toThrow();
  for (const change of [
    { id: 0 },
    { expired: true },
    { digest: '' },
    { workflow_run: { id: 28, head_sha: sha } },
    { workflow_run: { id: 27, head_sha: 'other' } }
  ])
    expect(() => select({ ...item, ...change })).toThrow();
});
