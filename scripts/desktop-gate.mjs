import { execFileSync } from 'node:child_process';
import { setTimeout as sleep } from 'node:timers/promises';

const desktop = ['macos-15', 'windows-latest'].flatMap((os) =>
  ['runtime', 'window', 'core', 'product', 'dist'].map((lane) => `desktop (${os}, ${lane})`)
);

export function validatedDesktop(run, jobs, sha, event) {
  if (
    run.event !== event ||
    run.head_branch !== 'main' ||
    run.head_sha !== sha ||
    run.status !== 'completed' ||
    run.conclusion !== 'success'
  )
    throw new Error('Validate 未在目标 main 提交上成功');
  const passed = (name) => {
    const matches = jobs.filter((job) => job.name === name);
    return (
      matches.length === 1 &&
      matches[0].run_id === run.id &&
      matches[0].head_sha === sha &&
      matches[0].status === 'completed' &&
      matches[0].conclusion === 'success'
    );
  };
  for (const name of ['plan', 'checks']) {
    if (!passed(name)) throw new Error(`通用检查 ${name} 缺失或未确认成功`);
  }
  const missing = desktop.filter((name) => !passed(name));
  if (!missing.length) return true;
  // A docs-only push can be supplemented by a full manual run of the same commit.
  if (event === 'push' && !jobs.some((j) => j.name.startsWith('desktop (') && j.conclusion !== 'skipped')) return false;
  throw new Error('未通过双端检查 ' + missing.join(', '));
}

async function gate() {
  const { GITHUB_REPOSITORY, GITHUB_SHA: sha } = process.env;
  if (!GITHUB_REPOSITORY || !/^[a-f0-9]{40}$/.test(sha)) throw new Error('缺少目标提交');
  const api = (path) =>
    JSON.parse(
      execFileSync('gh', ['api', `repos/${GITHUB_REPOSITORY}/actions/${path}`], { encoding: 'utf8', timeout: 30000 })
    );
  const start = Date.now();
  for (const event of ['push', 'workflow_dispatch']) {
    for (;;) {
      const [run] = api(
        `workflows/validate.yml/runs?event=${event}&branch=main&head_sha=${sha}&per_page=1`
      ).workflow_runs;
      if (run?.status === 'completed') {
        const { jobs } = api(`runs/${run.id}/jobs?filter=latest&per_page=100`);
        if (validatedDesktop(run, jobs, sha, event)) {
          console.log('Verified desktop Validate', run.id, sha);
          return;
        }
        break;
      }
      if (!run && event === 'workflow_dispatch')
        throw new Error('本次推送仅有通用检查，请在同一 main 提交上完成全量 Validate');
      if (Date.now() - start >= (run ? 1500000 : 90000)) throw new Error('等待 Validate 超时');
      await sleep(10000);
    }
  }
}

if (import.meta.main) await gate();
