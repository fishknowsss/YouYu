import { setTimeout as sleep } from 'node:timers/promises';
import { api, findRun, repository, verifyRun } from './release-actions.mjs';
import { validatedDesktop } from './desktop-gate.mjs';

export async function waitForDesktop(sha, id, read = api, pause = sleep) {
  if (!/^[0-9a-f]{40}$/.test(sha) || !Number.isSafeInteger(id) || id < 1) throw new Error('无效的主干验证输入');
  const path = 'actions/runs/' + id;
  const limit = Date.now() + 25 * 60 * 1000;
  while (Date.now() < limit) {
    const run = await read(path);
    verifyRun(run, sha, 'validate', 'main');
    if (run.id !== id) throw new Error('Validate 编号不符');
    if (run.status !== 'completed') {
      await pause(5000);
      continue;
    }
    const { jobs, total_count } = await read(path + '/jobs?filter=latest&per_page=100');
    if (jobs.length !== total_count || !validatedDesktop(run, jobs, sha, 'push'))
      throw new Error('托管隧道需要完整双端验证');
    const latest = await read(path);
    if (
      latest.run_attempt !== run.run_attempt ||
      latest.status !== 'completed' ||
      latest.conclusion !== 'success' ||
      (await read('commits/main')).sha !== sha
    )
      throw new Error('主干或 Validate 尝试已变化');
    console.log('Verified desktop push before TUN', sha, id, run.run_attempt);
    return;
  }
  throw new Error('等待双端验证超时');
}

if (import.meta.main) {
  const {
    GITHUB_SHA: sha,
    VALIDATION_RUN,
    GITHUB_REPOSITORY,
    RUNNER_ENVIRONMENT,
    GITHUB_REF,
    GITHUB_TRIGGERING_ACTOR,
    GITHUB_REPOSITORY_OWNER
  } = process.env;
  if (
    GITHUB_REPOSITORY !== repository ||
    GITHUB_REF !== 'refs/heads/main' ||
    RUNNER_ENVIRONMENT !== 'github-hosted' ||
    GITHUB_TRIGGERING_ACTOR !== GITHUB_REPOSITORY_OWNER
  )
    throw new Error('只允许仓库所有者在一次性托管 Mac 验收');
  await waitForDesktop(sha, VALIDATION_RUN ? Number(VALIDATION_RUN) : await findRun('validate', sha, 'main'));
}
