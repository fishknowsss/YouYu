import { execFile } from 'node:child_process';
import { createHash } from 'node:crypto';
import { mkdtemp, rm, writeFile } from 'node:fs/promises';
import { createServer } from 'node:http';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { promisify } from 'node:util';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { smokeDownload, verifyPatchOrigins } from '../../scripts/patch-probes.mjs';

const current = '12345678-1234-1234-1234-0123456789ab';
const download = 'dddddddd-1234-1234-1234-0123456789ab';
const previous = '01234567-1234-1234-1234-0123456789ab';
const bytes = Buffer.alloc(65539, 0xfa);
const name = createHash('sha256').update(bytes).digest('hex') + '-' + bytes.length + '.yyd';
const ray = '0123456789abcdef-NRT';
let directory: string;
beforeEach(async () => {
  directory = await mkdtemp(join(tmpdir(), 'youyu-patch-probes-'));
  await writeFile(join(directory, name), bytes);
});
afterEach(async () => rm(directory, { recursive: true, force: true }));

type ProbeOptions = Parameters<typeof verifyPatchOrigins>[0];
type Response = {
  site: boolean;
  mirror: boolean;
  start: number;
  round: number;
  status: number;
  body: Buffer;
  headers: Record<string, string[]>;
};
function fixture(change: (res: Response) => void = () => {}) {
  let round = 1;
  const lines: string[] = [];
  const config: ProbeOptions = {
    directory,
    names: [name],
    expectedVersion: current,
    expectedDownloadVersion: download,
    log: (line) => lines.push(line),
    sleep: async () => {
      round++;
    },
    execute: async (_command, args) => {
      const host = new URL(args.at(-1)!).hostname;
      const site = host === 'youyu.fishknowsss.com';
      const mirror = host === 'dl.fishknowsss.com';
      const start = args.includes('--range') ? parseInt(args[args.indexOf('--range') + 1]) : 0;
      const body = Buffer.from(bytes.subarray(start));
      const headers: Response['headers'] = { 'content-length': [String(body.length)] };
      if (start) headers['content-range'] = ['bytes ' + start + '-' + (bytes.length - 1) + '/' + bytes.length];
      if (mirror) {
        headers['x-youyu-origin'] = ['edge'];
        if (start) headers['cache-control'] = ['no-store'];
        headers.etag = ['"' + name.slice(0, 64) + '"'];
      }
      if (site || mirror)
        Object.assign(headers, {
          'x-youyu-version': [site ? current : download],
          'cf-ray': [ray],
          'cf-cache-status': ['HIT'],
          'set-cookie': ['private-value']
        });
      const r: Response = { round, site, mirror, body, headers, start, status: start ? 206 : 200 };
      change(r);
      return {
        stdout: r.body,
        stderr: Buffer.from(r.status + ' 0.001 0.040 0.100 0.330 0.750 50000 2\n' + JSON.stringify(r.headers))
      };
    }
  };
  return { config, lines, rounds: () => round };
}

function events(lines: string[]) {
  return lines.filter((s) => s.startsWith('{')).map((s) => JSON.parse(s));
}
function summaries(lines: string[]) {
  const prefix = 'Patch probe summary ';
  return lines.filter((s) => s.startsWith(prefix)).map((s) => JSON.parse(s.slice(prefix.length)));
}

describe('public patch gate', () => {
  it('checks every byte and open-ended nonzero ranges on all three hosts through real curl', async () => {
    const server = createServer((req, res) => {
      const ranged = req.headers.range === 'bytes=32771-';
      if (req.headers.host === 'dl.fishknowsss.com') {
        res.setHeader('X-YouYu-Origin', 'edge');
        res.setHeader('ETag', '"' + name.slice(0, 64) + '"');
      }
      if (req.url?.startsWith('/updates/'))
        res.setHeader('X-YouYu-Version', req.headers.host === 'dl.fishknowsss.com' ? download : current);
      if (ranged) {
        res.statusCode = 206;
        res.setHeader('Cache-Control', 'no-store');
        res.setHeader('Content-Range', 'bytes 32771-65538/65539');
      }
      res.end(ranged ? bytes.subarray(32771) : bytes);
    });
    await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
    try {
      const address = server.address();
      if (!address || typeof address === 'string') throw new Error('No TCP listener');
      const { config, rounds, lines } = fixture();
      const calls: string[] = [];
      config.execute = async (command, args, options) => {
        const url = new URL(args.at(-1)!);
        calls.push(url.href);
        const argv = args.slice(0, -1);
        argv.splice(argv.indexOf('=https'), 1, '=http');
        return promisify(execFile)(
          command,
          [...argv, '--noproxy', '*', '-H', 'Host: ' + url.hostname, 'http://127.0.0.1:' + address.port + url.pathname],
          options
        );
      };
      await verifyPatchOrigins(config);
      expect(rounds()).toBe(2);
      const rows = events(lines);
      expect(rows).toHaveLength(12);
      for (const row of rows)
        expect(row).toMatchObject({
          bytes: row.offset ? 32768 : bytes.length,
          firstByteMs: expect.any(Number),
          bytesPerSecond: expect.any(Number),
          limitMs: 60000
        });
      expect(calls.sort()).toEqual([
        ...Array(4).fill('https://dl.fishknowsss.com/updates/' + name),
        ...Array(4).fill('https://fishknowsss.github.io/YouYu/updates/' + name),
        ...Array(4).fill('https://youyu.fishknowsss.com/updates/' + name)
      ]);
    } finally {
      server.close();
    }
  });
  it('starts the entire streak over after a late 404, keeping only safe diagnostics', async () => {
    const { config, lines, rounds } = fixture((r) => {
      if (r.round === 2 && r.site && !r.start) {
        r.status = 404;
        r.headers['x-youyu-version'] = [previous];
        r.headers['cf-cache-status'] = ['cache private-value'];
      }
    });
    await verifyPatchOrigins(config);
    expect(rounds()).toBe(4);
    expect(events(lines)).toHaveLength(24);
    expect(events(lines).find((row) => row.status === 404)).toMatchObject({
      at: expect.any(String),
      cfRay: ray,
      host: 'youyu.fishknowsss.com',
      version: previous,
      file: name,
      attempt: 2,
      stage: 'http',
      dnsMs: 1,
      tcpMs: 39,
      tlsMs: 60,
      firstByteMs: 330,
      transferMs: 420,
      bytesPerSecond: 50000
    });
    expect(lines.join('')).not.toContain('private-value');
  });
  it.each(['stale', 'missing', 'mixed', 'rotating', 'pages-down', 'timeout'])(
    'fails closed on %s despite other successful downloads',
    async (mode) => {
      const { config, rounds, lines } = fixture((r) => {
        if (mode === 'pages-down' && !r.site && !r.mirror) r.status = 503;
        if (mode === 'timeout' && !r.site && !r.mirror) throw new Error('proxy private-value');
        if (!r.site) return;
        if (mode === 'missing') delete r.headers['x-youyu-version'];
        if (mode === 'stale' || (mode === 'mixed' && r.start) || (mode === 'rotating' && r.round % 2))
          r.headers['x-youyu-version'] = [previous];
      });
      if (mode === 'mixed' || mode === 'rotating') delete config.expectedVersion;
      await expect(verifyPatchOrigins(config)).rejects.toThrow(/stabilize/);
      expect(rounds()).toBe(5);
      expect(lines.join('')).not.toContain('private-value');
    }
  );
  it.each(['ignored', 'wrong offset', 'changed tail', 'short', 'length', 'redirect', 'full digest'])(
    'rejects %s without retrying through a bad response',
    async (mode) => {
      const { config, rounds } = fixture((r) => {
        if (!r.site) return;
        if (mode === 'full digest' && !r.start) r.body[0] ^= 1;
        if (!r.start) return;
        if (mode === 'redirect') r.status = 302;
        if (mode === 'ignored') r.status = 200;
        if (mode === 'wrong offset') r.headers['content-range'] = ['bytes 0-32767/65539'];
        if (mode === 'changed tail') r.body[0] ^= 1;
        if (mode === 'short') r.body = r.body.subarray(1);
        if (mode === 'length') r.headers['content-length'] = ['5'];
      });
      await expect(verifyPatchOrigins(config)).rejects.toThrow(/verification failed/);
      expect(rounds()).toBe(1);
    }
  );
  it('rejects damaged local inputs, unsafe names and weakened gates before any requests', async () => {
    const { config, lines } = fixture();
    await expect(verifyPatchOrigins({ ...config, names: [] })).rejects.toThrow(/list/);
    await expect(verifyPatchOrigins({ ...config, names: ['../' + name] })).rejects.toThrow(/name/);
    await expect(verifyPatchOrigins({ ...config, rounds: 1 })).rejects.toThrow(/rounds/);
    await writeFile(join(directory, name), Buffer.alloc(bytes.length));
    await expect(verifyPatchOrigins(config)).rejects.toThrow(/Local digest/);
    expect(lines).toHaveLength(0);
  });
});

describe('independent rollout checks', () => {
  it.each(['wrong', 'missing', 'mixed', 'rotating', 'damaged'])(
    'blocks a %s download mirror even when the site and Pages pass',
    async (mode) => {
      const { config, lines, rounds } = fixture((r) => {
        if (!r.mirror) return;
        if (mode === 'missing') delete r.headers['x-youyu-version'];
        if (mode === 'wrong' || (mode === 'mixed' && r.start) || (mode === 'rotating' && r.round % 2))
          r.headers['x-youyu-version'] = [current];
        if (mode === 'damaged') r.body[0] ^= 1;
      });
      if (mode === 'mixed' || mode === 'rotating') delete config.expectedDownloadVersion;
      await expect(verifyPatchOrigins(config)).rejects.toThrow(
        mode === 'damaged' ? /verification failed/ : /stabilize/
      );
      expect(rounds()).toBe(mode === 'damaged' ? 1 : 5);
      if (mode !== 'rotating')
        expect(events(lines).find((r) => r.error)).toMatchObject({
          host: 'dl.fishknowsss.com',
          stage: mode === 'damaged' ? 'integrity' : 'version'
        });
      expect(
        summaries(lines)
          .filter((s) => s.host !== 'dl.fishknowsss.com')
          .every((s) => s.passed === 2)
      ).toBe(true);
    }
  );
  it('detects ranges sliced from a cached full response before the download Worker ran', async () => {
    const { config, rounds } = fixture((r) => {
      if (r.mirror && r.start) r.headers['cache-control'] = ['public, max-age=31536000, immutable'];
    });
    await expect(verifyPatchOrigins(config)).rejects.toThrow('mirror range bypassed patch policy');
    expect(rounds()).toBe(1);
  });

  it.each(['etag', 'x-youyu-origin'])('requires the mirror identity %s for both response types', async (header) => {
    for (const ranged of [true, false]) {
      const { config, lines } = fixture((r) => {
        if (r.mirror && Boolean(r.start) === ranged) r.headers[header] = ['other'];
      });
      await expect(verifyPatchOrigins(config)).rejects.toThrow(/mirror response identity/);
      expect(events(lines).find((r) => r.error)).toMatchObject({
        host: 'dl.fishknowsss.com',
        stage: 'integrity',
        status: ranged ? 206 : 200
      });
    }
  });
  it('preserves a slot per source even if all Pages requests block', async () => {
    const { config } = fixture();
    const original = config.execute!;
    const calls = new Map<string, number>();
    for (let i = 0; i < 3; i++) {
      const payload = Buffer.alloc(1024, i);
      const file = createHash('sha256').update(payload).digest('hex') + '-1024.yyd';
      await writeFile(join(directory, file), payload);
      config.names.push(file);
    }
    let release!: () => void;
    const waiting = new Promise<void>((resolve) => {
      release = resolve;
    });
    let peak = 0,
      pending = 0;
    config.execute = async (command, args, opts) => {
      const path = new URL(args.at(-1)!);
      calls.set(path.hostname, (calls.get(path.hostname) ?? 0) + 1);
      peak = Math.max(peak, ++pending);
      if (path.hostname === 'fishknowsss.github.io') await waiting;
      const response = await original(command, args, opts);
      pending--;
      const i = config.names.indexOf(path.pathname.split('/').at(-1)!);
      if (!i) return response;
      const ranged = args.includes('--range');
      const data = Buffer.alloc(ranged ? 512 : 1024, i - 1);
      const headers = {
        'content-length': [String(data.length)],
        'x-youyu-origin': ['edge'],
        etag: ['"' + config.names[i].slice(0, 64) + '"'],
        'x-youyu-version': [path.hostname === 'dl.fishknowsss.com' ? download : current],
        ...(ranged ? { 'content-range': ['bytes 512-1023/1024'], 'cache-control': ['no-store'] } : {})
      };
      return { stdout: data, stderr: Buffer.from((ranged ? 206 : 200) + '\n' + JSON.stringify(headers)) };
    };
    const done = verifyPatchOrigins(config);
    try {
      await vi.waitFor(() => expect(calls.get('youyu.fishknowsss.com')).toBe(8));
      expect(calls.get('dl.fishknowsss.com')).toBe(8);
      expect(calls.get('fishknowsss.github.io')).toBeLessThanOrEqual(2);
      expect(peak).toBe(4);
    } finally {
      release();
      await done;
    }
  });
});

describe('network diagnosis', () => {
  it.each([
    ['dns', 6, '000 0 0 0 0 10 0 0'],
    ['tcp', 28, '000 0.002 0 0 0 10 0 0'],
    ['tls', 28, '000 0.002 0.204 0 0 10 0 0'],
    ['first-byte', 28, '000 0.002 0.204 0.535 0 60 0 0'],
    ['transfer', 28, '200 0.002 0.204 0.535 0.795 60 4532 2']
  ] as const)('identifies %s failures without exposing stderr or headers', async (stage, code, metrics) => {
    let failed = false;
    const { config, lines } = fixture();
    const original = config.execute!;
    config.execute = async (...args) => {
      if (failed) return original(...args);
      failed = true;
      throw Object.assign(new Error('http://secret:pw@10.0.0.1:8080'), {
        code,
        stdout: Buffer.alloc(stage === 'transfer' ? 301 : 0),
        stderr: Buffer.from(
          metrics +
            '\n' +
            JSON.stringify({
              'x-served-by': ['cache-private-NRT'],
              'x-cache': ['TOPSECRET'],
              'set-cookie': ['secret'],
              'x-youyu-version': ['badversion 10.0.0.1']
            })
        )
      });
    };
    await verifyPatchOrigins(config);
    const row = events(lines).find((r) => r.error);
    expect(row).toMatchObject({ stage, curlCode: code, attempt: 1, bytes: stage === 'transfer' ? 301 : 0 });
    if (stage === 'transfer')
      expect(row).toMatchObject({
        status: 200,
        dnsMs: 2,
        tcpMs: 202,
        tlsMs: 331,
        firstByteMs: 795,
        transferMs: 59205,
        bytesPerSecond: 4532,
        edge: 'NRT'
      });
    expect(lines.join('')).not.toMatch(/secret|private|TOPSECRET|10\.0\.0\.1|https?:\/\//);
    expect(summaries(lines)[0]).toMatchObject({ attempt: 1, passed: 1, failed: 1, budget: 0, firstFailure: { stage } });
  });
  it('treats a curtailed curl deadline as a gate failure, not a broken origin', async () => {
    let now = 0;
    const clock = vi.spyOn(performance, 'now').mockImplementation(() => now);
    try {
      const { config, lines } = fixture();
      const original = config.execute!;
      config.execute = async (command, args, opts) => {
        const seconds = Number(args[args.indexOf('--max-time') + 1]);
        if (seconds === 60) {
          now = 298000;
          return original(command, args, opts);
        }
        expect(seconds).toBe(2);
        now = 300000;
        throw Object.assign(new Error('too late'), {
          code: 28,
          stdout: Buffer.alloc(123),
          stderr: Buffer.from('200 0.002 0.204 0.535 0.795 2 61 2\n{}')
        });
      };
      await expect(verifyPatchOrigins(config)).rejects.toThrow(/deadline exceeded/);
      expect(events(lines).find((r) => r.error)).toMatchObject({
        stage: 'budget',
        bytes: 123,
        status: 200,
        limitMs: 2000,
        curlCode: 28
      });
      const summary = summaries(lines);
      expect(summary).toHaveLength(3);
      expect(summary.every((r) => r.failed === 0)).toBe(true);
      expect(summary.reduce((n, r) => n + r.budget, 0)).toBe(5);
      expect(summary.reduce((n, r) => n + r.skipped, 0)).toBe(4);
    } finally {
      clock.mockRestore();
    }
  });
});

it('rechecks a propagating download deployment and fails on mismatched native identity', async () => {
  const { config, rounds, lines } = fixture((response) => {
    expect(response.mirror).toBe(true);
    if (response.round === 1) response.headers['x-youyu-version'] = [previous];
  });
  await smokeDownload({ ...config, name, version: download });
  expect(rounds()).toBe(2);
  expect(events(lines).map((e) => e.status)).toEqual([200, 200, 206]);
  const wrong = fixture((r) => {
    r.headers.etag = ['wrong'];
  });
  await expect(smokeDownload({ ...wrong.config, name, version: download })).rejects.toThrow('identity');
});
