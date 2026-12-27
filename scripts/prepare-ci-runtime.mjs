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
  const build = (...args) => promisify(execFile)('go', ['-C', 'native/mygo', 'build', ...args, './...']);
  try {
    const results = await Promise.allSettled([
      buildDesktopWeb(dir, false, lane === 'dist'),
      (async () => {
        await build();
        if (lane === 'core') await build('-race');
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

const endpoint =
  'repos/' +
  GITHUB_REPOSITORY +
  '/actions/runs/' +
  GITHUB_RUN_ID +
  '/artifacts?name=' +
  encodeURIComponent(CORE_ARTIFACT);
for (const deadline = Date.now() + 12 * 60_000; ;) {
  const { artifacts } = JSON.parse(
    execFileSync('gh', ['api', endpoint], {
      env: { ...process.env, GH_TOKEN },
      encoding: 'utf8',
      timeout: 30_000
    })
  );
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
    break;
  }
  if (Date.now() >= deadline) throw new Error('未收到本次运行的已校验内核，请查看对应平台的 runtime 任务');
  await sleep(8000);
}
