import { spawn } from 'node:child_process';
import { readFile, writeFile, rm, mkdtemp, mkdir } from 'node:fs/promises';
import { join } from 'node:path';
import { tmpdir } from 'node:os';
import { setTimeout as delay } from 'node:timers/promises';
import { PassThrough } from 'node:stream';
import assert from 'node:assert/strict';
assert.equal(process.env.RUNNER_ENVIRONMENT, 'github-hosted');
const src = await readFile('scripts/capture-site-screenshots.mjs', 'utf8');
assert(src.includes('await run();'));
process.argv.push('--check');
const file = 'scripts/inspect-isolated.mjs';
await writeFile(
  file,
  src
    .replace('await run();', 'export {launchHeadlessChrome,findChromeBinary,CdpClient};')
    .replace('const child = spawn(', 'const child = globalThis.launchTest('),
  { flag: 'wx' }
);
const { launchHeadlessChrome, findChromeBinary, CdpClient } = await import('../scripts/inspect-isolated.mjs');
const binary = findChromeBinary();
await rm(file);
async function measure(mode, enhanced) {
  const room = await mkdtemp(join(tmpdir(), 'yy-probe-'));
  const start = performance.now(),
    ms = () => Math.round(performance.now() - start);
  const children = [],
    clients = [],
    pending = [];
  const stop = new AbortController();
  const sleep = (n) => delay(n, null, { signal: stop.signal });
  let done = false;
  globalThis.launchTest = (file, args, opts) => {
    const fault = children.length === 0 ? mode : 'ordinary';
    const p =
      fault === 'stall' ? spawn(process.execPath, ['-e', 'setTimeout(()=>{},21000)'], opts) : spawn(file, args, opts);
    children.push(p);
    if (fault === 'mute') {
      p.stderr.resume();
      p.stderr = new PassThrough();
    }
    return p;
  };
  const stats = { mode, enhanced };
  async function probe(index, wait) {
    if (wait) await sleep(wait);
    const dir = join(room, String(index));
    await mkdir(dir);
    if (done) throw Error('cancelled');
    const { wsUrlPromise } = launchHeadlessChrome(binary, dir);
    const ann = wsUrlPromise.then((url) => {
      stats['announcement' + index] = ms();
      return url;
    });
    const endpoint = async () => {
      for (;;) {
        await sleep(40);
        try {
          const raw = await readFile(join(dir, 'DevToolsActivePort'), 'utf8');
          const m = /^(\d+)\r?\n(\/devtools\/browser\/[\da-fA-F-]+)\s*$/.exec(raw);
          if (!m || +m[1] < 1 || +m[1] > 65535) continue;
          stats['port' + index] = ms();
          return 'ws://127.0.0.1:' + m[1] + m[2];
        } catch (e) {
          if (e.code !== 'ENOENT' && e.code !== 'EBUSY') throw e;
        }
      }
    };
    const u = enhanced ? await Promise.race([ann, endpoint()]) : await ann;
    if (done) throw Error('cancelled');
    const c = await CdpClient.connect(u);
    if (done) {
      c.close();
      throw Error('cancelled');
    }
    clients.push(c);
    const reply = await c.send('Browser.getVersion');
    assert.match(reply.product, /Chrome/);
    stats.product = reply.product;
    stats.winner = index;
    stats.ready = ms();
  }
  try {
    pending.push(probe(0, 0));
    if (enhanced) pending.push(probe(1, 7500));
    const deadline = sleep(15000).then(() => {
      throw Error('deadline');
    });
    await Promise.race([Promise.any(pending), deadline]);
    assert(stats.ready < 15000);
    if (mode === 'stall') assert.equal(stats.winner, 1);
    if (mode === 'mute') assert(stats.port0 < 15000 && !stats.announcement0);
    stats.status = 'ready';
  } catch (e) {
    if (enhanced || mode === 'ordinary' || ms() < 14900) throw e;
    stats.status = 'timeout';
    stats.expired = ms();
  } finally {
    done = true;
    stop.abort();
    for (const c of clients) c.close();
    await Promise.all(
      children.map(async (p) => {
        if (p.exitCode !== null || p.signalCode !== null) return;
        const exited = new Promise((r) => p.once('exit', r));
        p.kill();
        await exited;
      })
    );
    await Promise.allSettled(pending);
    await rm(room, { recursive: true, force: true, maxRetries: 20, retryDelay: 100 });
    console.log('STARTUP', JSON.stringify({ ...stats, children: children.length, cleanup: ms() }));
  }
}
for (let i = 0; i < 4; i++) {
  await measure('ordinary', Boolean(i % 2));
  await measure('ordinary', !(i % 2));
}
for (const mode of ['mute', 'stall']) for (const enhanced of [false, true]) await measure(mode, enhanced);
