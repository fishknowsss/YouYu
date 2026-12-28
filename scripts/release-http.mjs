import { spawn } from 'node:child_process';
import { curlFields, curlTimings } from './curl-timings.mjs';

// curl may include proxy credentials or signed redirect query strings on stderr.
// Only propagate numeric measurements and the initial public service name.
const writeOut = '%{stderr}\\nyouyu-transfer ' + curlFields + ' %{size_download} %{num_redirects}\\n';
const services = new Set([
  'api.github.com',
  'github.com',
  'dl.fishknowsss.com',
  'youyu.fishknowsss.com',
  'fishknowsss.github.io'
]);

export function transferReport(url, stderr, code, elapsedMs) {
  const source = new URL(url).hostname;
  const line = stderr.split(/\r?\n/).findLast((l) => l.startsWith('youyu-transfer '));
  const values = line?.slice('youyu-transfer '.length).split(' ') ?? [];
  const timings = curlTimings(values);
  const failures = Array.from(stderr.matchAll(/^curl: \((\d{1,3})\)/gm), (m) => Number(m[1]));
  if (code && failures.at(-1) === code) failures.pop();
  const status = /^\d{3}$/.test(values[0]) ? Number(values[0]) : 0;
  const count = (value) => (/^\d+$/.test(value) ? Number(value) : undefined);
  let stage;
  if (code !== 0) {
    if (code === 22 || status >= 400) stage = 'http';
    else if (code === 5 || code === 6) stage = 'dns';
    else if (code === 7) stage = 'tcp';
    else if (code === 35 || code === 60) stage = 'tls';
    else if (code === 23 || code === 63) stage = 'output';
    else if (status >= 200 && status < 300) stage = 'transfer';
    else if (timings.tlsMs !== undefined) stage = 'first-byte';
    else if (timings.tcpMs !== undefined) stage = 'tls';
    else if (timings.dnsMs !== undefined) stage = 'tcp';
    else stage = 'connection';
  }
  return {
    host: services.has(source) ? source : 'other',
    status,
    code,
    stage,
    elapsedMs,
    ...timings,
    bytes: count(values[8]),
    redirects: count(values[9]),
    earlierCurlErrors: failures.length ? failures : undefined
  };
}

export function resolveCurlRuntime(platform = process.platform) {
  return platform === 'win32'
    ? { command: 'curl.exe', platformArgs: ['--ssl-no-revoke'] }
    : { command: 'curl', platformArgs: [] };
}

export async function runCurl(args, environment = process.env, captureOutput = false, strictTLS = false) {
  const runtime = resolveCurlRuntime();
  const argv = [
    '-q',
    '--proto',
    '=https',
    '--proto-redir',
    '=https',
    ...(strictTLS ? [] : runtime.platformArgs),
    ...args
  ];
  const idx = argv.indexOf('--write-out');
  if (idx >= 0) argv[idx + 1] += writeOut;
  else argv.splice(-1, 0, '--write-out', writeOut);
  const started = performance.now();
  return new Promise((resolvePromise, reject) => {
    const child = spawn(runtime.command, argv, {
      env: environment,
      windowsHide: true,
      stdio: ['ignore', captureOutput ? 'pipe' : 'ignore', 'pipe']
    });
    const output = [];
    let stderr = '';
    child.stdout?.on('data', (data) => output.push(data));
    child.stderr.setEncoding('utf8');
    child.stderr.on('data', (s) => {
      stderr = (stderr + s).slice(-4096);
    });
    child.once('error', () => reject(new Error('无法启动 curl')));
    child.once('close', (code, signal) => {
      const row = transferReport(args.at(-1), stderr, code, Math.round(performance.now() - started));
      console.log('Release transfer ' + JSON.stringify(row));
      if (signal) return reject(new Error('curl stopped by ' + signal));
      if (code !== 0)
        return reject(new Error('curl ' + code + ' / ' + row.host + ' / ' + row.stage + ' / HTTP ' + row.status));
      const bytes = Buffer.concat(output);
      resolvePromise({ stdout: bytes.toString('utf8'), bytes, report: row });
    });
  });
}
