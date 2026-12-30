import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import { setTimeout as sleep } from 'node:timers/promises';
import { validatedDesktop } from './desktop-gate.mjs';

export const repository = 'fishknowsss/YouYu';
export async function gh(...args) {
  const { stdout } = await promisify(execFile)('gh', args, {
    encoding: 'utf8',
    timeout: 45000,
    maxBuffer: 16 * 1024 * 1024
  });
  return stdout.trim();
}

export async function api(path) {
  for (let i = 0; ; i++) {
    try {
      return JSON.parse(await gh('api', 'repos/' + repository + '/' + path));
    } catch (error) {
      if (i === 2) throw error;
      await sleep(2000);
    }
  }
}

export function verifyRun(run, sha, file, branch) {
  if (
    run.head_sha !== sha ||
    run.head_branch !== branch ||
    run.head_repository?.full_name !== repository ||
    (file === 'pages'
      ? run.name !== 'pages build and deployment'
      : run.path !== '.github/workflows/' + file + '.yml') ||
    run.event !==
      (file === 'pages' ? 'dynamic' : ['validate', 'build-desktop'].includes(file) ? 'push' : 'workflow_dispatch')
  )
    throw new Error('工作流与目标提交或触发方式不符');
}

export async function findRun(file, sha, branch) {
  const path =
    'actions/' + (file === 'pages' ? '' : 'workflows/' + file + '.yml/') + 'runs?branch=' + branch + '&head_sha=' + sha;
  for (let n = 0; n < 18; n++) {
    const { workflow_runs: runs } = await api(path);
    const result = runs.find((r) => (file === 'pages' ? r.name === 'pages build and deployment' : r.event === 'push'));
    if (result) return result.id;
    await sleep(5000);
  }
  throw new Error('未找到工作流 ' + file + ' ' + sha);
}

export async function dispatch(file, inputs) {
  const args = Object.entries(inputs).flatMap(([key, value]) => ['-f', key + '=' + value]);
  const url = await gh('workflow', 'run', file + '.yml', '--repo', repository, '--ref', 'main', ...args);
  const id = url.match(/\/actions\/runs\/(\d+)/)?.[1];
  if (!id) throw new Error('未取得工作流编号，请核对 GitHub 回执 ' + file);
  console.log(file, url);
  return Number(id);
}

export function confirmJobs(jobs, required) {
  const names = jobs.map((j) => j.name);
  if (
    jobs.some((j) => j.conclusion !== 'success') ||
    new Set(names).size !== names.length ||
    required.some((n) => !names.includes(n))
  )
    throw new Error('工作流有缺失、跳过或未通过的任务 ' + JSON.stringify(names));
}
export async function waitFor(id, file, sha, branch = 'main', required = []) {
  const deadline = Date.now() + 60 * 60 * 1000;
  while (Date.now() < deadline) {
    const run = await api('actions/runs/' + id);
    verifyRun(run, sha, file, branch);
    if (run.status !== 'completed') {
      await sleep(8000);
      continue;
    }
    const { jobs } = await api('actions/runs/' + id + '/jobs?filter=latest&per_page=100');
    if (run.conclusion !== 'success') {
      const bad = jobs.filter((j) => j.conclusion === 'failure');
      for (const j of bad) console.error(j.html_url, j.steps?.find((s) => s.conclusion === 'failure')?.name);
      if (
        file === 'validate' &&
        run.run_attempt === 1 &&
        bad.length === 1 &&
        bad[0].name === 'desktop (macos-15, window)'
      ) {
        const log = await gh(
          'run',
          'view',
          String(id),
          '--repo',
          repository,
          '--job',
          String(bad[0].id),
          '--log-failed'
        );
        if (
          /workspace unavailable during batch: waiting for first paint, document .*context deadline exceeded/.test(log)
        ) {
          await gh('run', 'rerun', String(id), '--repo', repository, '--failed');
          throw new Error('已用原条件复测首帧超时，保留第一次的日志。对照独立启动耗时并确认原因后再继续。');
        }
      }
      throw new Error('检查失败，保留现场 ' + run.html_url);
    }
    if (!jobs.length || jobs.some((j) => j.head_sha !== sha || j.run_id !== id)) throw new Error('任务来源无效');
    if (file === 'validate') {
      const full = validatedDesktop(run, jobs, sha, 'push');
      if (required.includes('desktop') && !full) throw new Error('需要完整双端验证');
    } else confirmJobs(jobs, required);
    console.log('Verified', run.html_url, jobs.length);
    return run;
  }
  throw new Error('等待工作流超时 ' + id);
}
