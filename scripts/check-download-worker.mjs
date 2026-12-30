import { execFileSync } from 'node:child_process';
import { mkdtemp, readFile, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { runPhase } from './release-phase.mjs';
import { inspectSite } from './patch-set.mjs';
import { smokeDownload } from './patch-probes.mjs';

export function downloadVersion(receipt) {
  return workerVersion(receipt, 'youyu-download');
}

function workerVersion(receipt, worker) {
  const deployments = receipt
    .trim()
    .split(/\r?\n/)
    .filter(Boolean)
    .map((line) => JSON.parse(line))
    .filter((row) => row.type === 'deploy');
  if (
    deployments.length !== 1 ||
    deployments[0].worker_name !== worker ||
    !/^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/.test(deployments[0].version_id)
  )
    throw new Error('Worker 部署回执无效');
  return deployments[0].version_id;
}

async function check(file) {
  const version = downloadVersion(await readFile(file, 'utf8'));
  const { directory, pending, active } = await inspectSite(process.cwd());
  const files = pending?.files ?? active.names;
  const name = files.toSorted(
    (a, b) => Number(a.split('-')[1].split('.')[0]) - Number(b.split('-')[1].split('.')[0])
  )[0];
  console.log('YOUYU_DOWNLOAD_VERSION=' + version);
  await smokeDownload({ directory, name, version });
}

export async function deploy(worker = 'youyu-download') {
  if (!['youyu-download', 'youyu-site'].includes(worker)) throw new Error('Worker 无效');
  await runPhase('deploy');
  const dir = await mkdtemp(join(tmpdir(), 'youyu-deploy-'));
  try {
    const file = join(dir, 'result.jsonl');
    execFileSync(
      process.execPath,
      [
        resolve('node_modules/wrangler/bin/wrangler.js'),
        'deploy',
        '--config',
        'cloudflare/' + worker + '/wrangler.toml'
      ],
      { stdio: 'inherit', env: { ...process.env, WRANGLER_OUTPUT_FILE_PATH: file } }
    );
    if (worker === 'youyu-download') await check(file);
    return workerVersion(await readFile(file, 'utf8'), worker);
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
}
if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  if (process.argv[2] === '--deploy') await deploy();
  else await check(process.argv[2]);
}
