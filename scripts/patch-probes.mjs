import { execFile } from 'node:child_process';
import { createHash } from 'node:crypto';
import { lstat, readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { setTimeout as wait } from 'node:timers/promises';
import { promisify } from 'node:util';
import { curlTimings, curlFields } from './curl-timings.mjs';

const site = 'https://youyu.fishknowsss.com';
const mirror = 'https://dl.fishknowsss.com';
const pages = 'https://fishknowsss.github.io/YouYu';
export const patchOrigins = Object.freeze([site, mirror, pages]);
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
  return [
    { name, start: 0, size, expected: match[1] },
    { name, start: offset, size, expected: digest(bytes.subarray(offset)) }
  ];
}

// No implicit curl retries or redirects: every failed origin must be visible to the gate.
async function download(origin, { name, start, size }, execute, seconds) {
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
    '%{stderr}' + curlFields + '\\n%{header_json}',
    ...(start ? ['--range', start + '-'] : []),
    origin + '/updates/' + name
  ];
  const { stdout, stderr, code, killed } = await execute(process.platform === 'win32' ? 'curl.exe' : 'curl', args, {
    encoding: 'buffer',
    windowsHide: true,
    maxBuffer: Math.max(65536, size - start),
    timeout: seconds * 1000 + 1000
  }).catch((error) => error);
  const meta = stderr?.toString('utf8') ?? '';
  const fields = meta.slice(0, meta.indexOf('\n')).trim().split(' ');
  const status = /^\d{3}$/.test(fields[0]) ? Number(fields[0]) : 0;
  const response = {
    status,
    headers: {},
    bytes: stdout ?? Buffer.alloc(0),
    metrics: curlTimings(fields),
    code,
    killed
  };
  if (status) {
    try {
      const headers = JSON.parse(meta.slice(meta.indexOf('\n') + 1));
      if (Object.values(headers).some((v) => !Array.isArray(v) || v.some((x) => typeof x !== 'string')))
        throw new Error();
      response.headers = headers;
    } catch {
      response.reason = 'invalid response metadata';
    }
  }
  if (code !== undefined) response.reason = Number.isInteger(code) ? 'curl ' + code : 'curl failed';
  return response;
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

function failureStage({ status, code, metrics, reason }, job) {
  if (status && status !== (job.start ? 206 : 200)) return 'http';
  if (status) return reason ? 'transfer' : 'integrity';
  if (code === 5 || code === 6) return 'dns';
  if (code === 7) return 'tcp';
  if (code === 35 || code === 60) return 'tls';
  if (metrics.tlsMs !== undefined) return 'first-byte';
  if (metrics.tcpMs !== undefined) return 'tls';
  if (metrics.dnsMs !== undefined) return 'tcp';
  return code === 28 ? 'connect' : 'transport';
}

async function probe(job, source, attempt, deadline, execute, log) {
  const begin = performance.now();
  const seconds = Math.min(60, Math.floor((deadline - begin) / 1000));
  const base = { at: new Date().toISOString(), attempt, host: source.host, file: job.name, offset: job.start };
  if (seconds < 1) {
    const skipped = {
      ...base,
      status: 0,
      ms: 0,
      bytes: 0,
      stage: 'budget',
      error: 'probe deadline exceeded',
      skipped: true
    };
    log('Patch probe skipped ' + JSON.stringify(skipped));
    return skipped;
  }
  const response = await download(source.origin, job, execute, seconds);
  const { headers, status, metrics, code, killed } = response;
  const ms = Math.round(performance.now() - begin);
  const result = check(job, response);
  const version = headers['x-youyu-version']?.join();
  if (!result.error && source.origin !== pages) {
    if (
      !versionID.test(version) ||
      (source.expected && version !== source.expected) ||
      (source.version && version !== source.version)
    ) {
      result.error = 'unexpected deployment version';
      result.retry = true;
      result.stage = 'version';
    } else if (
      source.origin === mirror &&
      (headers['x-youyu-origin']?.join() !== 'edge' || headers.etag?.join() !== '"' + job.name.slice(0, 64) + '"')
    ) {
      result.error = 'invalid mirror response identity';
      result.stage = 'integrity';
    } else if (source.origin === mirror && job.start && headers['cache-control']?.join() !== 'no-store') {
      result.error = 'mirror range bypassed patch policy';
      result.stage = 'integrity';
    } else source.version = version;
  }
  if (result.error && !result.stage) {
    result.stage = failureStage(response, job);
    if (seconds < 60 && (code === 28 || killed) && (metrics.curlMs ?? ms) >= seconds * 1000 - 10) {
      result.observedStage = result.stage;
      result.stage = 'budget';
      result.error = 'probe deadline exceeded';
      result.retry = false;
    }
  }
  const ray = headers['cf-ray']?.join();
  const cache = headers['cf-cache-status']?.join() ?? headers['x-cache']?.join();
  const edge = headers['x-served-by']?.join().match(/-([A-Z]{3})$/)?.[1];
  const row = {
    ...base,
    status,
    ms,
    bytes: response.bytes.length,
    limitMs: seconds * 1000,
    ...metrics,
    cfRay: /^[a-f0-9]{16,32}-[A-Z]{3}$/.test(ray) ? ray : undefined,
    edge,
    cache: /^(?:HIT|MISS|BYPASS|DYNAMIC|STALE|REVALIDATED|EXPIRED|UPDATING|NONE|UNKNOWN)$/.test(cache)
      ? cache
      : undefined,
    version: versionID.test(version) ? version : undefined,
    curlCode: Number.isInteger(code) ? code : undefined,
    ...result
  };
  log(JSON.stringify(row));
  return row;
}

function summary(source, attempt, log) {
  const failed = source.results.filter((r) => r.error);
  const first = failed[0];
  function stats(ranged) {
    const ms = source.results
      .filter((r) => !r.error && Boolean(r.offset) === ranged)
      .map((r) => r.ms)
      .sort((a, b) => a - b);
    if (!ms.length) return;
    return {
      count: ms.length,
      medianMs: (ms[(ms.length - 1) >> 1] + ms[ms.length >> 1]) / 2,
      p95Ms: ms[Math.ceil(ms.length * 0.95) - 1]
    };
  }
  log(
    'Patch probe summary ' +
      JSON.stringify({
        attempt,
        host: source.host,
        passed: source.results.length - failed.length,
        full: stats(false),
        range: stats(true),
        failed: failed.filter((r) => r.stage !== 'budget').length,
        budget: failed.filter((r) => r.stage === 'budget').length,
        skipped: failed.filter((r) => r.skipped).length,
        bytes: source.results.reduce((n, r) => n + r.bytes, 0),
        firstFailure: first && {
          at: first.at,
          file: first.file,
          offset: first.offset,
          status: first.status,
          stage: first.stage,
          error: first.error
        }
      })
  );
  return failed;
}

export async function verifyPatchOrigins({
  directory,
  names,
  expectedVersion,
  expectedDownloadVersion,
  rounds = 2,
  execute = promisify(execFile),
  sleep = wait,
  log = console.log
}) {
  if (!Array.isArray(names) || !names.length || new Set(names).size !== names.length)
    throw new Error('Invalid patch list');
  if (!Number.isInteger(rounds) || rounds < 2 || rounds > 5) throw new Error('Invalid probe rounds');
  for (const id of [expectedVersion, expectedDownloadVersion])
    if (id !== undefined && !versionID.test(id)) throw new Error('Invalid deployment version');
  const jobs = [];
  for (const name of names) jobs.push(...(await prepare(directory, name)));
  const deadline = performance.now() + 300000;
  let streak = 0;
  let lastVersions;
  for (let attempt = 1; attempt <= rounds + 3; attempt++) {
    const sources = patchOrigins.map((origin, i) => ({
      origin,
      host: new URL(origin).hostname,
      expected: [expectedVersion, expectedDownloadVersion][i],
      queue: [...jobs],
      results: []
    }));
    // Reserve one slot per origin. The fourth helps the longest remaining queue.
    async function worker(assigned) {
      while (true) {
        const source = assigned ?? sources.reduce((a, b) => (a.queue.length >= b.queue.length ? a : b));
        const job = source.queue.shift();
        if (!job) return;
        source.results.push(await probe(job, source, attempt, deadline, execute, log));
      }
    }
    await Promise.all([...sources.map(worker), worker()]);
    const errors = sources.flatMap((s) => summary(s, attempt, log));
    const fatal = errors.find((r) => !r.retry && r.stage !== 'budget');
    if (fatal) throw new Error('Patch verification failed: ' + fatal.error);
    if (errors.some((r) => r.stage === 'budget') || performance.now() >= deadline)
      throw new Error('Patch verification failed: probe deadline exceeded');
    const versions = sources.map((s) => s.version).join(',');
    streak = errors.length ? 0 : versions === lastVersions ? streak + 1 : 1;
    lastVersions = versions;
    log('Patch probe round ' + attempt + ': ' + streak + '/' + rounds + ' consecutive passes');
    if (streak === rounds) return;
    if (attempt < rounds + 3 && performance.now() + 5000 < deadline) await sleep(5000);
    else break;
  }
  throw new Error('Patch origins did not stabilize');
}

// Exercise the exact newly deployed version before continuing with the other origins.
export async function smokeDownload({
  origin = mirror,
  directory,
  name,
  version,
  execute = promisify(execFile),
  sleep = wait,
  log = console.log
}) {
  if (!versionID.test(version)) throw new Error('Invalid deployment version');
  const jobs = await prepare(directory, name);
  const deadline = performance.now() + 90000;
  if (origin !== site && origin !== mirror) throw new Error('Invalid deployment origin');
  const source = { origin, host: new URL(origin).hostname, expected: version };
  for (let attempt = 1; attempt <= 5; attempt++) {
    let failed = false;
    for (const job of jobs) {
      const result = await probe(job, source, attempt, deadline, execute, log);
      if (!result.error) continue;
      if (!result.retry) throw new Error('Download smoke failed: ' + result.error);
      failed = true;
      break;
    }
    if (!failed) return;
    if (attempt < 5 && deadline - performance.now() > 5000) await sleep(5000);
    else break;
  }
  throw new Error('Download deployment did not converge');
}
