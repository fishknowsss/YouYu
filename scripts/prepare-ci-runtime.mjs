import { execFile, execFileSync } from 'node:child_process';
import { appendFileSync, mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { setTimeout as sleep } from 'node:timers/promises';
import { promisify } from 'node:util';
import { buildPlatform } from '../native/mygo/product/platform-build.mjs';
import { buildDesktopWeb } from '../native/mygo/product/runtime.mjs';

// Compile independent inputs while this platform's runtime job builds the core.
async function prepare(lane) {
  const dir = mkdtempSync(join(tmpdir(), 'youyu-prepare-'));
  const compile = (...args) => promisify(execFile)('go', ['-C', 'native/mygo', ...args, './...']);
  try {
    const results = await Promise.allSettled([
      buildDesktopWeb(dir, false, lane === 'dist'),
      (async () => {
        await compile('build');
        if (lane === 'core') await compile('test', '-c', '-race', '-o', dir);
        if (lane === 'window') await compile('build', '-tags', 'youyucheck');
      })(),
      (async () => {
        if (process.platform === 'darwin') buildPlatform(join(dir, 'youyu-platform'), true);
      })()
    ]);
    for (const result of results) if (result.status === 'rejected') throw result.reason;
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

const { GITHUB_REPOSITORY, GITHUB_RUN_ID, GITHUB_OUTPUT, CORE_ARTIFACT, GH_TOKEN } = process.env;
delete process.env.GH_TOKEN;
if (!CORE_ARTIFACT || !GITHUB_RUN_ID || !GH_TOKEN) throw new Error('缺少当前运行的内核信息');
await prepare(process.argv[2]);

const run = `repos/${GITHUB_REPOSITORY}/actions/runs/${GITHUB_RUN_ID}`;
const api = (path) =>
  JSON.parse(
    execFileSync('gh', ['api', run + path], {
      env: { ...process.env, GH_TOKEN },
      encoding: 'utf8',
      timeout: 30_000
    })
  );
for (let poll = 0; poll < 90; poll++) {
  const { artifacts } = api('/artifacts?name=' + encodeURIComponent(CORE_ARTIFACT));
  if (artifacts.length) {
    const [item] = artifacts;
    if (
      artifacts.length !== 1 ||
      item.name !== CORE_ARTIFACT ||
      item.expired ||
      !Number.isSafeInteger(item.id) ||
      !/^sha256:[0-9a-f]{64}$/.test(item.digest)
    )
      throw new Error('内核产物身份或摘要不符');
    appendFileSync(GITHUB_OUTPUT, 'artifact=' + item.id + '\n');
    console.log('Verified runtime artifact', item.id, item.name, item.digest);
    process.exit(0);
  }
  if (poll % 5 === 0) {
    const { jobs } = api('/attempts/' + process.env.GITHUB_RUN_ATTEMPT + '/jobs');
    const producer = jobs.find((job) => job.name === process.env.RUNTIME_JOB);
    if (producer?.conclusion && producer.conclusion !== 'success') break;
  }
  await sleep(8000);
}
throw new Error('未收到本次运行的已校验内核，请查看对应平台的 runtime 任务');
