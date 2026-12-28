import { execFile } from 'node:child_process';
import { createHash } from 'node:crypto';
import { lstat, readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { setTimeout as wait } from 'node:timers/promises';
import { promisify } from 'node:util';
import { runPool } from './check-pool.mjs';

const site = 'https://youyu.fishknowsss.com';
const origins = [site, 'https://fishknowsss.github.io/YouYu'];
const digest = (bytes) => createHash('sha256').update(bytes).digest('hex');
const versionID = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/;

async function prepare(directory, name) {
  const match = typeof name === 'string' && /^([a-f0-9]{64})-([1-9]\d{0,7})\.yyd$/.exec(name);
  const size = Number(match?.[2]);
  if (!match || size < 2 || size > 16 * 1024 * 1024) throw new Error('Invalid patch name or size');
  const path = join(directory, name);
  const info = await lstat(path);
  if (!info.isFile() || info.size !== size) throw new Error('Invalid local patch: ' + name);
  const bytes = await readFile(path);
  if (bytes.length !== size || digest(bytes) !== match[1]) throw new Error('Local digest mismatch: ' + name);
  const offset = size - Math.min(32768, Math.ceil(size / 2));
  return origins.flatMap((origin) =>
    [0, offset].map((start) => ({
      name,
      origin,
      start,
      size,
      expected: start ? digest(bytes.subarray(start)) : match[1]
    }))
  );
}

// Keep the binary body separate from the last response's headers, even behind CONNECT proxies.
// No implicit curl retries or redirects: every failed origin must be visible to the gate.
async function download({ origin, name, start, size }, execute, seconds) {
  const args = [
    '-q',
    '--silent',
    '--proto',
    '=https',
    '--connect-timeout',
    '10',
    '--max-time',
    String(seconds),
    '--max-filesize',
    String(size - start),
    '--header',
    'Accept-Encoding: identity',
    '--user-agent',
    'YouYu-release-verifier',
    '--write-out',
    '%{stderr}%{http_code}\\n%{header_json}',
    ...(start ? ['--range', start + '-'] : []),
    origin + '/updates/' + name
  ];
  const { stdout, stderr, code } = await execute(process.platform === 'win32' ? 'curl.exe' : 'curl', args, {
    encoding: 'buffer',
    windowsHide: true,
    maxBuffer: Math.max(65536, size - start),
    timeout: seconds * 1000 + 1000
  }).catch((error) => error);
  const meta = stderr?.toString('utf8') ?? '';
  let headers = {};
  const status = Number(/^([0-9]{3})\r?\n/.exec(meta)?.[1]) || 0;
  if (status) {
    try {
      headers = JSON.parse(meta.slice(meta.indexOf('\n') + 1));
    } catch {
      return { status, headers, reason: 'invalid response metadata' };
    }
  }
  const reason = code === undefined ? undefined : Number.isInteger(code) ? 'curl ' + code : 'curl failed';
  return { status, headers, bytes: stdout, reason };
}

function check({ size, start, expected }, { status, headers, bytes, reason }) {
  if (status === 0 || [404, 408, 425, 429].includes(status) || status >= 500)
    return { retry: true, error: reason ?? 'origin unavailable' };
  if (status !== (start ? 206 : 200)) return { error: 'unexpected HTTP status' };
  if (reason) return { error: reason, retry: ['curl 18', 'curl 28', 'curl 56'].includes(reason) };
  const length = size - start;
  const range = start ? 'bytes ' + start + '-' + (size - 1) + '/' + size : undefined;
  if (headers['content-range']?.join() !== range) return { error: 'invalid Content-Range' };
  if (headers['content-encoding'] && headers['content-encoding'].join() !== 'identity')
    return { error: 'encoded payload' };
  if (bytes.length !== length || (headers['content-length'] && headers['content-length'].join() !== String(length)))
    return { error: 'invalid length' };
  if (digest(bytes) !== expected) return { error: 'digest mismatch' };
  return {};
}

export async function verifyPatchOrigins({
  directory,
  names,
  expectedVersion,
  rounds = 2,
  execute = promisify(execFile),
  sleep = wait,
  log = console.log
}) {
  if (!Array.isArray(names) || !names.length || new Set(names).size !== names.length)
    throw new Error('Invalid patch list');
  if (!Number.isInteger(rounds) || rounds < 2 || rounds > 5) throw new Error('Invalid probe rounds');
  if (expectedVersion !== undefined && !versionID.test(expectedVersion)) throw new Error('Invalid site version');
  const jobs = [];
  for (const name of names) jobs.push(...(await prepare(directory, name)));
  const deadline = performance.now() + 300000;
  let streak = 0;
  let lastVersion;
  for (let attempt = 1; attempt <= rounds + 3; attempt++) {
    const versions = new Set();
    const reports = await runPool(
      jobs.map((job) => async () => {
        const startTime = performance.now();
        const seconds = Math.min(60, Math.floor((deadline - startTime) / 1000));
        if (seconds < 1) return { error: 'probe deadline exceeded' };
        const at = new Date().toISOString();
        const response = await download(job, execute, seconds);
        const result = check(job, response);
        const { headers, status } = response;
        const version = headers['x-youyu-version']?.join();
        if (job.origin === site) {
          versions.add(version);
          if (
            !result.error &&
            ((version !== undefined && !versionID.test(version)) ||
              (expectedVersion !== undefined && version !== expectedVersion))
          ) {
            result.error = 'unexpected site version';
            result.retry = true;
          }
        }
        const ray = headers['cf-ray']?.join();
        const cache = headers['cf-cache-status']?.join();
        log(
          JSON.stringify({
            at,
            attempt,
            host: new URL(job.origin).hostname,
            file: job.name,
            offset: job.start,
            status,
            ms: Math.round(performance.now() - startTime),
            cfRay: /^[a-f0-9]{16,32}-[A-Z]{3}$/.test(ray) ? ray : undefined,
            cache: /^[A-Z_]{2,24}$/.test(cache) ? cache : undefined,
            version: versionID.test(version) ? version : undefined,
            error: result.error
          })
        );
        return result;
      }),
      false,
      4
    );
    const fatal = reports.find((r) => r.error && !r.retry);
    if (fatal) throw new Error('Patch verification failed: ' + fatal.error);
    const failed = reports.some((r) => r.error) || versions.size !== 1;
    const [version] = versions;
    streak = failed ? 0 : version === lastVersion ? streak + 1 : 1;
    lastVersion = version;
    log(
      'Patch probe round ' +
        attempt +
        ': ' +
        streak +
        '/' +
        rounds +
        ' consecutive passes' +
        (versions.size > 1 ? ' (mixed site versions)' : '')
    );
    if (streak === rounds) return;
    if (attempt < rounds + 3 && performance.now() + 5000 < deadline) await sleep(5000);
    else break;
  }
  throw new Error('Patch origins did not stabilize');
}
