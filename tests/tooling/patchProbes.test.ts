import { execFile } from 'node:child_process';
import { createHash } from 'node:crypto';
import { mkdtemp, rm, writeFile } from 'node:fs/promises';
import { createServer } from 'node:http';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { promisify } from 'node:util';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { verifyPatchOrigins } from '../../scripts/patch-probes.mjs';

const current = '12345678-1234-1234-1234-0123456789ab';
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
    log: (line) => lines.push(line),
    sleep: async () => {
      round++;
    },
    execute: async (_command, args) => {
      const site = new URL(args.at(-1)!).hostname === 'youyu.fishknowsss.com';
      const start = args.includes('--range') ? parseInt(args[args.indexOf('--range') + 1]) : 0;
      const body = Buffer.from(bytes.subarray(start));
      const headers: Response['headers'] = { 'content-length': [String(body.length)] };
      if (start) headers['content-range'] = ['bytes ' + start + '-' + (bytes.length - 1) + '/' + bytes.length];
      if (site)
        Object.assign(headers, {
          'x-youyu-version': [current],
          'cf-ray': [ray],
          'cf-cache-status': ['HIT'],
          'set-cookie': ['private-value']
        });
      const r: Response = { round, site, body, headers, start, status: start ? 206 : 200 };
      change(r);
      return { stdout: r.body, stderr: Buffer.from(r.status + '\n' + JSON.stringify(r.headers)) };
    }
  };
  return { config, lines, rounds: () => round };
}

describe('public patch gate', () => {
  it('checks every byte and open-ended nonzero ranges on both hosts through real curl', async () => {
    const server = createServer((req, res) => {
      const ranged = req.headers.range === 'bytes=32771-';
      if (req.url?.startsWith('/updates/')) res.setHeader('X-YouYu-Version', current);
      if (ranged) {
        res.statusCode = 206;
        res.setHeader('Content-Range', 'bytes 32771-65538/65539');
      }
      res.end(ranged ? bytes.subarray(32771) : bytes);
    });
    await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve));
    try {
      const address = server.address();
      if (!address || typeof address === 'string') throw new Error('No TCP listener');
      const { config, rounds } = fixture();
      const calls: string[] = [];
      config.execute = async (command, args, options) => {
        const url = new URL(args.at(-1)!);
        calls.push(url.href);
        const argv = args.slice(0, -1);
        argv.splice(argv.indexOf('=https'), 1, '=http');
        return promisify(execFile)(
          command,
          [...argv, '--noproxy', '*', 'http://127.0.0.1:' + address.port + url.pathname],
          options
        );
      };
      await verifyPatchOrigins(config);
      expect(rounds()).toBe(2);
      expect(calls.sort()).toEqual([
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
    const events = lines.filter((s) => s.startsWith('{')).map((s) => JSON.parse(s));
    expect(events).toHaveLength(16);
    expect(events.find((row) => row.status === 404)).toMatchObject({
      at: expect.any(String),
      cfRay: ray,
      host: 'youyu.fishknowsss.com',
      version: previous,
      file: name,
      attempt: 2
    });
    expect(lines.join('')).not.toContain('private-value');
  });
  it.each(['stale', 'missing', 'mixed', 'rotating', 'pages-down', 'timeout'])(
    'fails closed on %s despite other successful downloads',
    async (mode) => {
      const { config, rounds, lines } = fixture((r) => {
        if (mode === 'pages-down' && !r.site) r.status = 503;
        if (mode === 'timeout' && !r.site) throw new Error('proxy private-value');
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
