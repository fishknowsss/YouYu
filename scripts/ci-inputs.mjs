import { appendFileSync } from 'node:fs';
import { setTimeout as sleep } from 'node:timers/promises';

// A failed-only retry inherits the plan's generation. A full retry runs plan
// again and must never select an artifact from an older generation.
export function inputId(artifacts, name, run, sha) {
  if (!name || !Number.isSafeInteger(run) || !/^[0-9a-f]{40}$/.test(sha)) throw new Error('缺少运行信息');
  const matches = artifacts.filter((a) => a.name === name);
  if (!matches.length) return;
  const [a] = matches;
  if (
    matches.length !== 1 ||
    a.workflow_run?.id !== run ||
    a.workflow_run?.head_sha !== sha ||
    !Number.isSafeInteger(a.id) ||
    a.id <= 0 ||
    a.expired !== false ||
    !/^sha256:[0-9a-f]{64}$/.test(a.digest)
  )
    throw new Error('产物身份或摘要不符 ' + name);
  return a.id;
}

async function resolveInputs() {
  const {
    GH_TOKEN,
    GITHUB_RUN_ID,
    GITHUB_REPOSITORY,
    GITHUB_SHA,
    GITHUB_OUTPUT,
    CI_OS,
    LANE,
    CORE_ARTIFACT,
    WEB_ARTIFACT
  } = process.env;
  const base = 'https://api.github.com/repos/' + GITHUB_REPOSITORY + '/actions/runs/' + GITHUB_RUN_ID;
  const api = async (endpoint) => {
    const response = await fetch(base + '/' + endpoint + '?per_page=100', {
      headers: { authorization: 'Bearer ' + GH_TOKEN, 'user-agent': 'youyu-validate' },
      signal: AbortSignal.timeout(20000)
    });
    if (!response.ok) throw new Error('GitHub Actions ' + response.status);
    return response.json();
  };
  const producing = process.argv.includes('--producer');
  const inputs = { runtime: CORE_ARTIFACT, window: WEB_ARTIFACT };
  const pending = new Set(Object.keys(inputs).filter((key) => producing === (LANE === key)));
  const end = Date.now() + 360000;
  for (let i = 0; pending.size; i++) {
    const { artifacts } = await api('artifacts');
    for (const key of pending) {
      const id = inputId(artifacts, inputs[key], Number(GITHUB_RUN_ID), GITHUB_SHA);
      if (!id) continue;
      appendFileSync(GITHUB_OUTPUT, key + '=' + id + '\n');
      console.log('Verified', key, 'artifact', id, inputs[key]);
      pending.delete(key);
    }
    if (producing || !pending.size) return;
    if (Date.now() >= end) throw new Error('等待本次验证产物超时 ' + [...pending]);
    if (i % 6 === 0) {
      const { jobs } = await api('jobs');
      for (const key of pending) {
        const job = jobs.find((j) => j.name === `desktop (${CI_OS}, ${key})`);
        if (job?.status === 'completed' && job.conclusion !== 'success')
          throw new Error('上游任务未交付有效产物 ' + key);
      }
    }
    await sleep(3000);
  }
}
if (import.meta.main) await resolveInputs();
