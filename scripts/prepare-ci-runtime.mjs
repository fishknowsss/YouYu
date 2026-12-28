import { execFile, execFileSync } from 'node:child_process';
import { appendFileSync, mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { setTimeout as sleep } from 'node:timers/promises';
import { promisify } from 'node:util';
import { buildPlatform } from '../native/mygo/product/platform-build.mjs';
import { prepareRenderer } from '../native/mygo/product/runtime.mjs';

// Compile independent inputs while this platform's runtime job builds the core.
async function prepare(lane) {
  const dir = mkdtempSync(join(tmpdir(), 'youyu-prepare-'));
  const compile = (...args) => promisify(execFile)('go', ['-C', 'native/mygo', ...args]);
  try {
    const results = await Promise.allSettled([
      (async () => {
        await compile('build', './...');
        if (lane === 'core') await compile('test', '-c', '-race', '-o', dir, './...');
        if (lane === 'window') await compile('build', '-tags', 'youyucheck', './...');
        if (lane === 'product' && process.platform === 'win32') await compile('test', '-c', '-o', dir, '.');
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

const {
  GITHUB_REPOSITORY,
  GITHUB_RUN_ID,
  GITHUB_RUN_ATTEMPT,
  GITHUB_OUTPUT,
  CORE_ARTIFACT,
  WEB_ARTIFACT,
  GH_TOKEN,
  LANE
} = process.env;
delete process.env.GH_TOKEN;

if (process.argv[2] === '--web') {
  if (!WEB_ARTIFACT || LANE !== 'window') throw new Error('此任务不构建前端');
  await prepareRenderer();
  process.exit(0);
}

// Run wall-clock-sensitive loopback tests before concurrent builds and GUI installs.
if (LANE === 'core') {
  execFileSync('go', ['-C', 'native/mygo', 'test', '-race', '-count=1', '-v', './internal/update'], {
    stdio: 'inherit'
  });
  appendFileSync(process.env.GITHUB_ENV, 'YOUYU_UPDATE_RACE_PASSED=1\n');
}

const pending = new Map();
if (LANE !== 'window') pending.set(WEB_ARTIFACT, 'window');
if (process.env.RUNTIME_HIT !== 'true') {
  pending.set(CORE_ARTIFACT, 'runtime');
  await prepare(LANE);
}
if (!WEB_ARTIFACT || !CORE_ARTIFACT || !GITHUB_RUN_ID || !GH_TOKEN) throw new Error('缺少当前运行的产物信息');

const run = `repos/${GITHUB_REPOSITORY}/actions/runs/${GITHUB_RUN_ID}`;
const api = (path) =>
  JSON.parse(
    execFileSync('gh', ['api', run + path], {
      env: { ...process.env, GH_TOKEN },
      encoding: 'utf8',
      timeout: 30_000
    })
  );
const deadline = Date.now() + 720_000;
for (let poll = 0; pending.size; poll++) {
  const { artifacts } = api('/artifacts?per_page=100');
  for (const [name, lane] of pending) {
    const matches = artifacts.filter((item) => item.name === name);
    if (!matches.length) continue;
    const [item] = matches;
    if (
      matches.length !== 1 ||
      item.expired ||
      !Number.isSafeInteger(item.id) ||
      !/^sha256:[0-9a-f]{64}$/.test(item.digest)
    )
      throw new Error('产物身份或摘要不符 ' + name);
    appendFileSync(GITHUB_OUTPUT, lane + '=' + item.id + '\n');
    console.log('Verified ' + lane + ' artifact', item.id, item.name, item.digest);
    pending.delete(name);
  }
  if (!pending.size) break;
  if (Date.now() >= deadline) throw new Error('等待构建产物超时 ' + [...pending.keys()]);
  if (poll % 5 === 0) {
    const { jobs } = api('/attempts/' + GITHUB_RUN_ATTEMPT + '/jobs');
    for (const lane of pending.values()) {
      const producer = jobs.find((job) => job.name === `desktop (${process.env.CI_OS}, ${lane})`);
      if (producer?.conclusion && producer.conclusion !== 'success') throw new Error('构建任务失败 ' + producer.name);
    }
  }
  await sleep(poll < 5 ? 2000 : 6000);
}
