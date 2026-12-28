import { spawn } from 'node:child_process';
import { readFile } from 'node:fs/promises';
import { join } from 'node:path';
import { createServer } from 'node:net';
import { once } from 'node:events';
import { setTimeout as sleep } from 'node:timers/promises';
if (process.env.RUNNER_ENVIRONMENT !== 'github-hosted' || process.env.YOUYU_CI_STANDARD_USER !== '1')
  throw Error('disposable restricted desktop only');
const listener = createServer();
listener.listen(0, '127.0.0.1');
await once(listener, 'listening');
let port = process.env.ENDPOINT === 'dynamic' ? 0 : listener.address().port;
listener.close();
await once(listener, 'close');
const child = spawn(process.argv[2], [], {
  stdio: ['ignore', 'ignore', 'inherit'],
  env: {
    ...process.env,
    WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS: '--remote-debugging-address=127.0.0.1 --remote-debugging-port=' + port
  }
});
const exit = once(child, 'exit');
let ws;
let last = '';
const report = (value) => {
  if (last !== value) {
    console.log('QA WEBVIEW', value);
    last = value;
  }
};
child.on('exit', (code) => report('host exit ' + code));
for (let i = 0; i < 170 && !ws; i++) {
  let pages;
  try {
    if (!port) {
      const data = await readFile(join(process.env.WEBVIEW2_USER_DATA_FOLDER, 'DevToolsActivePort'), 'utf8');
      const active = Number(data.split('\n')[0]);
      if (!Number.isInteger(active) || active < 1024 || active > 65535) throw Error('invalid QA port');
      port = active;
    }
    pages = await (await fetch('http://127.0.0.1:' + port + '/json/list')).json();
    report(
      pages
        .map((p) => p.type + ':' + (p.webSocketDebuggerUrl ? new URL(p.webSocketDebuggerUrl).hostname : 'none'))
        .join(',')
    );
  } catch (error) {
    report(String(error?.cause?.code || error.code || error.message));
    pages = [];
  }
  for (const page of pages) {
    if (page.type !== 'page' || !page.webSocketDebuggerUrl) continue;
    const target = new URL(page.webSocketDebuggerUrl);
    if (
      !['localhost', '127.0.0.1', '[::1]'].includes(target.hostname) ||
      target.protocol !== 'ws:' ||
      Number(target.port) !== port ||
      !target.pathname.startsWith('/devtools/page/')
    )
      continue;
    const peer = new WebSocket(page.webSocketDebuggerUrl);
    await once(peer, 'open');
    ws = peer;
    break;
  }
  await sleep(150);
}
if (!ws) throw Error('no isolated WebView2 page');
let serial = 0;
async function evaluate(expression) {
  const id = ++serial;
  return new Promise((resolve, reject) => {
    const onmessage = (event) => {
      const message = JSON.parse(event.data);
      if (message.id !== id) return;
      ws.removeEventListener('message', onmessage);
      if (message.error || message.result?.exceptionDetails) reject(Error('renderer command failed'));
      else resolve(message.result.result.value);
    };
    ws.addEventListener('message', onmessage);
    ws.send(
      JSON.stringify({
        id,
        method: 'Runtime.evaluate',
        params: { expression, returnByValue: true, awaitPromise: true }
      })
    );
  });
}
const status =
  '(async()=>{if(!window.youyu?.getSnapshot)return {};const u=(await window.youyu.getSnapshot()).update;return {current:u.currentVersion,status:u.status,latest:u.availableVersion}})()';
let checked = false,
  install = false,
  prior = '';
for (let i = 0; i < 200; i++) {
  const s = await evaluate(status);
  if (prior !== JSON.stringify(s)) {
    prior = JSON.stringify(s);
    console.log('UPDATE', s);
  }
  if (s.current && s.current !== '2.4.10') throw Error('unexpected app');
  if (s.latest && s.latest !== '2.4.11') throw Error('unexpected target');
  if (s.current === '2.4.10' && s.latest === '2.4.11' && s.status === 'available') {
    await evaluate('void window.youyu.installUpdate()');
    install = true;
    break;
  }
  if (!checked && s.current === '2.4.10' && !s.latest && s.status !== 'checking') {
    await evaluate('void window.youyu.checkForUpdates()');
    checked = true;
  }
  await sleep(250);
}
ws.close();
if (!install) throw Error('no expected update');
const [code] = await exit;
if (code !== 0) throw Error('old process did not exit cleanly');
