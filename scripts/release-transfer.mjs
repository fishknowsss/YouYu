import { execFile, execFileSync } from 'node:child_process';
import { mkdir, readFile, rename, rm, stat, writeFile } from 'node:fs/promises';
import { join } from 'node:path';
import { promisify } from 'node:util';
import { setTimeout as sleep } from 'node:timers/promises';
import { createHash } from 'node:crypto';

const repository = 'fishknowsss/YouYu';
const chunk = 1024 * 1024;

export async function parallel(items, count, run) {
  const pending = [...items];
  let failed = false;
  const workers = Array.from({ length: Math.min(count, items.length) }, async () => {
    while (!failed && pending.length) {
      try {
        await run(pending.shift());
      } catch (error) {
        failed = true;
        throw error;
      }
    }
  });
  const results = await Promise.allSettled(workers);
  for (const r of results) if (r.status === 'rejected') throw r.reason;
}

async function range(id, start, end, signal) {
  const { stdout } = await promisify(execFile)(
    'gh',
    ['api', '-H', `Range: bytes=${start}-${end}`, `repos/${repository}/actions/artifacts/${id}/zip`],
    { encoding: 'buffer', maxBuffer: chunk, timeout: 120000, signal }
  );
  return stdout;
}

// Only complete ranges of this immutable artifact survive an interrupted transfer.
export async function transfer(record, cache, fetch = range, slowMs = 20000) {
  const { id, digest, size_in_bytes: size } = record;
  if (
    !Number.isSafeInteger(id) ||
    id <= 0 ||
    record.expired !== false ||
    !/^sha256:[a-f0-9]{64}$/.test(digest) ||
    !Number.isSafeInteger(size) ||
    size < 1 ||
    size > 512 * 1024 * 1024
  )
    throw new Error('封存包元数据无效');
  const dir = join(cache, id + '-' + digest.slice(7));
  await mkdir(dir, { recursive: true });
  const parts = Array.from({ length: Math.ceil(size / chunk) }, (_, i) => join(dir, String(i)));
  let remaining = parts.length;
  await parallel(parts, 16, async (file) => {
    const start = parts.indexOf(file) * chunk,
      end = Math.min(start + chunk, size) - 1;
    const length = end - start + 1;
    const existing = await stat(file).catch((e) => {
      if (e.code !== 'ENOENT') throw e;
    });
    if (existing?.size === length) {
      remaining--;
      return;
    }
    const controller = new AbortController();
    const { signal } = controller;
    let attempts = 0;
    async function request(signal) {
      attempts++;
      const bytes = await fetch(id, start, end, signal);
      if (bytes.length !== length) throw new Error('分段长度不符');
      return bytes;
    }
    // When only the tail is left, spend one retry on a slow range using
    // an idle slot. At most 8 pairs, still 3 attempts and one writer per part.
    async function backup() {
      await sleep(slowMs, undefined, { signal });
      while (remaining > 8) await sleep(1000, undefined, { signal });
      console.warn('并行复取慢区间', start, end);
      return request(signal);
    }
    const first = request(signal);
    const second = backup();
    try {
      let bytes = await Promise.race([first, second]).catch(() => null);
      if (!bytes && attempts === 2) bytes = await Promise.any([first, second]).catch(() => null);
      controller.abort();
      await Promise.allSettled([first, second]);
      while (!bytes && attempts < 3) {
        console.warn('重试封存包区间', start, end, attempts);
        bytes = await request().catch(() => null);
      }
      if (!bytes) throw new Error('无法获取封存包区间 ' + start + '-' + end);
      const temp = file + '.' + process.pid;
      await writeFile(temp, bytes);
      await rename(temp, file);
    } finally {
      remaining--;
    }
  });
  const zip = join(dir, 'sealed.zip');
  const bytes = Buffer.concat(await Promise.all(parts.map((f) => readFile(f))));
  if (bytes.length !== size || 'sha256:' + createHash('sha256').update(bytes).digest('hex') !== digest) {
    await rm(dir, { recursive: true, force: true });
    throw new Error('封存包整体摘要不符');
  }
  await writeFile(zip, bytes);
  console.log('Verified sealed archive', id, size, digest);
  return { zip, dir };
}

export async function downloadBuild(build, name, dest, patches = false) {
  if (process.env.GITHUB_ACTIONS === 'true' || process.platform === 'win32') {
    execFileSync('gh', ['run', 'download', build, '--repo', repository, '--name', name, '--dir', dest], {
      stdio: 'inherit'
    });
    return;
  }
  const records = JSON.parse(
    execFileSync(
      'gh',
      [
        'api',
        `repos/${repository}/actions/runs/${build}/artifacts?name=${name}`,
        '--jq',
        '[.artifacts[]|{id,digest,name,size_in_bytes,expired}]'
      ],
      { encoding: 'utf8', timeout: 45000 }
    )
  ).filter((r) => r.name === name);
  if (records.length !== 1) throw new Error('封存包缺失或重复');
  const { zip, dir } = await transfer(records[0], '.cache/release-transfer');
  try {
    const files = execFileSync('unzip', ['-Z1', zip], { encoding: 'utf8' }).trimEnd().split('\n');
    if (
      (patches ? !files.length || files.some((f) => !f.endsWith('.yyd')) : files.length !== 7) ||
      new Set(files).size !== files.length ||
      files.some((f) => !/^[a-z0-9][a-z0-9._-]+$/i.test(f))
    )
      throw new Error('封存包条目无效');
    execFileSync('unzip', ['-q', zip, '-d', dest]);
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
}
