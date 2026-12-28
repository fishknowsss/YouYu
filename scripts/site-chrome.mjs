import { readFileSync } from 'node:fs';
import { lstat, readFile } from 'node:fs/promises';
import { join } from 'node:path';

export class CdpClient {
  constructor(ws) {
    this.ws = ws;
    this.nextId = 1;
    this.pending = new Map();
    this.listeners = new Map();
    ws.addEventListener('close', () => {
      for (const entry of this.pending.values()) entry.reject(new Error('Chrome DevTools 已断开'));
      this.pending.clear();
    });
    ws.addEventListener('message', (event) => {
      let msg;
      try {
        msg = JSON.parse(event.data);
      } catch {
        ws.close();
        return;
      }
      if (!msg) return;
      if (msg.id) {
        const entry = this.pending.get(msg.id);
        if (!entry) return;
        this.pending.delete(msg.id);
        if (msg.error) entry.reject(new Error(`${entry.method}: ${msg.error.message}`));
        else entry.resolve(msg.result);
        return;
      }
      const handlers = this.listeners.get(msg.method);
      if (handlers) {
        for (const fn of [...handlers]) fn(msg.params);
      }
    });
  }

  static async connect(wsUrl, signal = AbortSignal.timeout(15000)) {
    signal.throwIfAborted();
    const ws = new WebSocket(wsUrl);
    const opening = Promise.withResolvers();
    const failed = () => opening.reject(new Error('无法连接 Chrome DevTools'));
    const aborted = () => opening.reject(signal.reason);
    ws.addEventListener('open', opening.resolve, { once: true });
    ws.addEventListener('error', failed, { once: true });
    ws.addEventListener('close', failed, { once: true });
    signal.addEventListener('abort', aborted, { once: true });
    try {
      await opening.promise;
      return new CdpClient(ws);
    } catch (error) {
      ws.close();
      throw error;
    } finally {
      ws.removeEventListener('error', failed);
      ws.removeEventListener('close', failed);
      signal.removeEventListener('abort', aborted);
    }
  }

  send(method, params = {}) {
    if (this.ws.readyState !== WebSocket.OPEN) return Promise.reject(new Error('Chrome DevTools 已断开'));
    const id = this.nextId++;
    return new Promise((resolveSend, rejectSend) => {
      this.pending.set(id, { method, resolve: resolveSend, reject: rejectSend });
      this.ws.send(JSON.stringify({ id, method, params }));
    });
  }

  once(method, timeoutMs = 15000) {
    return new Promise((resolveEvent, rejectEvent) => {
      let handlers = this.listeners.get(method);
      if (!handlers) {
        handlers = new Set();
        this.listeners.set(method, handlers);
      }
      const timer = setTimeout(() => {
        handlers.delete(handler);
        rejectEvent(new Error(`等待事件超时: ${method}`));
      }, timeoutMs);
      const handler = (params) => {
        clearTimeout(timer);
        handlers.delete(handler);
        resolveEvent(params);
      };
      handlers.add(handler);
    });
  }

  close() {
    this.ws.close();
  }
}

function startupIO(child) {
  if (process.platform !== 'linux' || !child.pid || child.exitCode !== null || child.signalCode !== null) return '';
  try {
    const proc = '/proc/' + child.pid;
    const bytes = /^read_bytes: (\d+)/m.exec(readFileSync(proc + '/io', 'utf8'))?.[1];
    const wait = readFileSync(proc + '/wchan', 'utf8').trim();
    return `, read_bytes=${bytes}, wchan=${wait}`;
  } catch {
    return '';
  }
}

const browserPath = String.raw`/devtools/browser/[\da-fA-F]{8}-(?:[\da-fA-F]{4}-){3}[\da-fA-F]{12}`;
const announcement = new RegExp(
  String.raw`DevTools listening on (ws://(?:127\.0\.0\.1|\[::1\]):([1-9]\d{0,4})${browserPath})(?=\s|$)`
);
const portFile = new RegExp(String.raw`^([1-9]\d{0,4})\r?\n(${browserPath})\r?\n?$`);

export async function connectChrome(child, profile) {
  const started = performance.now();
  const elapsed = () => Math.round(performance.now() - started);
  const ready = Promise.withResolvers();
  const stop = new AbortController();
  const portPath = join(profile, 'DevToolsActivePort');
  let firstOutput, poll, browser, source;
  let stderr = '',
    stage = '等待端口';
  const fail = (reason) => ready.reject(new Error(reason));
  const timeout = () => fail('Chrome DevTools 启动超时');
  const timer = setTimeout(timeout, 15000);
  const exited = (code, signal) => fail(`Chrome 提前退出 (${signal || code})`);

  async function accept(url, via) {
    if (stop.signal.aborted || source) return;
    source = via;
    stage = source + ' WebSocket';
    try {
      browser = await CdpClient.connect(url, stop.signal);
      stage = source + ' Browser.getVersion';
      const version = await browser.send('Browser.getVersion');
      if (!/^[\w ]+\/[0-9.]+$/.test(version?.product) || !/^\d+\.\d+$/.test(version?.protocolVersion))
        throw new Error('Chrome 握手响应无效');
      if (performance.now() - started >= 15000) return timeout();
      console.log(`Chrome DevTools ready via ${source} in ${elapsed()}ms (${version.product}${startupIO(child)})`);
      ready.resolve(browser);
    } catch (error) {
      ready.reject(error);
    }
  }

  function output(chunk) {
    firstOutput ??= elapsed();
    stderr = (stderr + chunk).slice(-4096);
    const match = announcement.exec(stderr);
    if (match && Number(match[2]) <= 65535) void accept(match[1], 'stderr');
  }

  async function checkPort() {
    try {
      const stat = await lstat(portPath);
      if (!stat.isFile() || stat.size > 256) return;
      const match = portFile.exec(await readFile(portPath, 'utf8'));
      if (match && Number(match[1]) <= 65535)
        void accept(`ws://127.0.0.1:${match[1]}${match[2]}`, 'DevToolsActivePort');
    } catch (error) {
      if (!['ENOENT', 'EBUSY', 'EACCES'].includes(error.code)) return;
    }
    if (!stop.signal.aborted && !source) poll = setTimeout(checkPort, 50);
  }

  child.once('error', ready.reject);
  child.once('exit', exited);
  child.stderr.on('data', output);
  try {
    void checkPort();
    return await ready.promise;
  } catch (error) {
    browser?.close();
    throw new Error(
      `${error.message} (${stage}, ${elapsed()}ms, first stderr ${firstOutput === undefined ? 'none' : firstOutput + 'ms'}${startupIO(child)})\n${stderr}`,
      {
        cause: error
      }
    );
  } finally {
    stop.abort();
    clearTimeout(poll);
    clearTimeout(timer);
    child.off('exit', exited);
    child.off('error', ready.reject);
    child.stderr.off('data', output);
    child.stderr.resume();
  }
}

export async function stopChrome(child, browser) {
  if (!child.pid || child.exitCode !== null || child.signalCode !== null) {
    browser?.close();
    return;
  }
  const exited = Promise.withResolvers();
  child.once('exit', exited.resolve);
  child.once('error', exited.reject);
  const kill = setTimeout(() => child.kill('SIGKILL'), 2000);
  const timeout = setTimeout(() => exited.reject(new Error('Chrome 进程退出超时')), 4000);
  try {
    if (browser) void browser.send('Browser.close').catch(() => {});
    else child.kill('SIGTERM');
    await exited.promise;
  } finally {
    clearTimeout(kill);
    clearTimeout(timeout);
    child.off('exit', exited.resolve);
    child.off('error', exited.reject);
    browser?.close();
  }
}
