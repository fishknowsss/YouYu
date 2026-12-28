import { EventEmitter } from 'node:events';
import { mkdtemp, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { PassThrough } from 'node:stream';
import { afterEach, beforeEach, it, expect, vi } from 'vitest';
import { connectChrome, stopChrome } from '../../scripts/site-chrome.mjs';

const endpoint = '/devtools/browser/b1c4ca98-9d3f-4658-b940-43e6646205e7';
let profile, child, sockets;

class Socket extends EventTarget {
  static OPEN = 1;
  readyState = Socket.OPEN;
  constructor(url) {
    super();
    this.url = url;
    sockets.push(this);
    queueMicrotask(() => this.dispatchEvent(new Event('open')));
  }
  send(message) {
    const { id, method } = JSON.parse(message);
    if (method === 'Browser.getVersion') {
      const result = { product: 'Chrome/159.0', protocolVersion: '1.3' };
      this.dispatchEvent(new MessageEvent('message', { data: JSON.stringify({ id, result }) }));
    } else if (method === 'Browser.close') child.emit('exit', 0);
  }
  close() {
    this.readyState = 3;
    this.dispatchEvent(new Event('close'));
  }
}

beforeEach(async () => {
  profile = await mkdtemp(join(tmpdir(), 'youyu-chrome-test-'));
  child = Object.assign(new EventEmitter(), {
    stderr: new PassThrough(),
    pid: 99999999,
    exitCode: null,
    signalCode: null
  });
  sockets = [];
  vi.stubGlobal('WebSocket', Socket);
});
afterEach(async () => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  await rm(profile, { recursive: true, force: true });
});

it('recovers the browser from its profile when stderr is missing or untrusted', async () => {
  await writeFile(join(profile, 'DevToolsActivePort'), '41235\r\n' + endpoint + '\r\n');
  const ready = connectChrome(child, profile);
  for (const host of ['example.com:443', '127.0.0.1:80@remote.invalid:8080', '127.0.0.1:0', '127.0.0.1:65536']) {
    child.stderr.write('DevTools listening on ws://' + host + endpoint + '\n');
  }
  const browser = await ready;
  expect(sockets.map((s) => s.url)).toEqual(['ws://127.0.0.1:41235' + endpoint]);
  await stopChrome(child, browser);
  expect(browser.ws.readyState).toBe(3);
});

it('ignores an invalid profile endpoint and waits for the real split announcement', async () => {
  await writeFile(join(profile, 'DevToolsActivePort'), '8866\n//external.invalid' + endpoint);
  const ready = connectChrome(child, profile);
  child.stderr.write('DevTools listening on ws://127.0.0.1:42001' + endpoint.slice(0, -1));
  child.stderr.write(endpoint.slice(-1) + '\n');
  const browser = await ready;
  expect(sockets.map((s) => s.url)).toEqual(['ws://127.0.0.1:42001' + endpoint]);
  await stopChrome(child, browser);
});

it('allows split output, requires a real response and keeps the original shared deadline', async () => {
  vi.useFakeTimers();
  const send = vi.spyOn(Socket.prototype, 'send').mockImplementation(() => {});
  const ready = connectChrome(child, profile);
  const result = expect(ready).rejects.toThrow('Browser.getVersion');
  await vi.advanceTimersByTimeAsync(14000);
  child.stderr.write('DevTools listening on ws://127.0.0.1:1234' + endpoint.slice(0, -3));
  child.stderr.write(endpoint.slice(-3) + '\n');
  await vi.advanceTimersByTimeAsync(1000);
  await result;
  expect(send).toHaveBeenCalledOnce();
  expect(sockets[0].readyState).toBe(3);
});

it('rejects a process that exits before discovery and stops watching its profile', async () => {
  const ready = connectChrome(child, profile);
  child.emit('exit', 1);
  await expect(ready).rejects.toThrow();
  expect(child.stderr.listenerCount('data')).toBe(0);
});

it('terminates only the launched child if a cooperative exit stalls', async () => {
  vi.useFakeTimers();
  child.kill = vi.fn((signal) => {
    if (signal === 'SIGKILL') child.emit('exit', null, signal);
  });
  const stopped = stopChrome(child);
  await vi.advanceTimersByTimeAsync(2000);
  await stopped;
  expect(child.kill.mock.calls).toEqual([['SIGTERM'], ['SIGKILL']]);
});
