import { spawn } from 'node:child_process';
import { createHash } from 'node:crypto';
import { existsSync, mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir, homedir } from 'node:os';
import { join } from 'node:path';
import { setTimeout as sleep } from 'node:timers/promises';
import { CdpClient } from './site-chrome.mjs';
import { published } from './publication.mjs';

const apple = process.platform === 'darwin';
const bin = apple
  ? '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome'
  : [process.env.ProgramFiles, process.env['ProgramFiles(x86)'], process.env.LOCALAPPDATA]
      .filter(Boolean)
      .map((p) => join(p, 'Google', 'Chrome', 'Application', 'chrome.exe'))
      .find((p) => existsSync(p));
const { ENTRY, EXPECTED } = process.env;
if (
  !bin ||
  !existsSync(bin) ||
  process.env.RUNNER_ENVIRONMENT !== 'github-hosted' ||
  !['hero', 'download'].includes(ENTRY) ||
  !/^[0-9a-f]{64}$/.test(EXPECTED)
)
  throw new Error('Requires stock Chrome and verified release on a hosted desktop');
const root = mkdtempSync(join(tmpdir(), 'youyu-chrome-'));
const app = spawn(
  bin,
  [
    '--no-first-run',
    '--no-default-browser-check',
    '--user-data-dir=' + root,
    '--remote-debugging-port=0',
    'about:blank'
  ],
  { stdio: 'ignore' }
);
async function until(fn, limit) {
  const end = Date.now() + limit;
  do {
    const value = await fn();
    if (value) return value;
    await sleep(400);
  } while (Date.now() < end);
  throw new Error('Timed out waiting for ' + fn.toString().slice(0, 100));
}
const expected = apple ? published.macDownload : published.winDownload;
const name = expected.split('/').at(-1);
let cdp;
try {
  const endpoint = join(root, 'DevToolsActivePort');
  await until(() => existsSync(endpoint), 30000);
  const port = Number(readFileSync(endpoint, 'utf8').split('\n')[0]);
  const page = await until(
    async () =>
      (await (await fetch('http://127.0.0.1:' + port + '/json/list')).json()).find(
        (t) => t.type === 'page' && t.url === 'about:blank'
      ),
    20000
  );
  cdp = await CdpClient.connect(page.webSocketDebuggerUrl);
  const send = cdp.send.bind(cdp);
  const evaluate = async (expression) =>
    (await send('Runtime.evaluate', { expression, returnByValue: true })).result.value;
  const version = await send('Browser.getVersion');
  console.log(version.product, version.userAgent);
  let guid, progress, gesture;
  cdp.ws.addEventListener('message', (event) => {
    const { method, params: p } = JSON.parse(event.data);
    if (method === 'Page.downloadWillBegin' && p.suggestedFilename === name) guid = p.guid;
    if (method === 'Page.downloadProgress' && p.guid === guid) progress = p;
    if (method === 'Runtime.consoleAPICalled' && p.args[0]?.value === 'youyu-click') gesture = p.args[1]?.value;
  });
  for (const domain of ['Page', 'Network', 'Runtime']) await send(domain + '.enable');
  await send('Page.navigate', { url: 'https://youyu.fishknowsss.com/' });
  const selector =
    ENTRY === 'hero'
      ? '[data-platform-cta="' + (apple ? 'mac' : 'win') + '"]'
      : '#download a.button[href$="' + (apple ? '.dmg' : '.exe') + '"]';
  const link = 'document.querySelector(' + JSON.stringify(selector) + ')';
  await until(() => evaluate('document.readyState==="complete" && !!' + link), 45000);
  const links = await evaluate('Array.from(document.links, a=>a.href)');
  for (const [suffix, first, last] of [
    ['.dmg', published.macDownload, published.macFile],
    ['.exe', published.winDownload, published.winMirror]
  ]) {
    const list = links.filter((a) => a.endsWith(suffix));
    if (list.length !== 3 || list[0] !== first || list[1] !== first || list[2] !== last)
      throw new Error('Unexpected primary/backup order ' + JSON.stringify(list));
  }
  if ((await evaluate(link + '.href')) !== expected) throw new Error('Incorrect CTA');
  await evaluate(link + '.addEventListener("click",evt=>console.log("youyu-click",evt.isTrusted),{once:true})');
  await evaluate(link + '.scrollIntoView({block:"center",behavior:"instant"})');
  const pt = await until(
    () =>
      evaluate(
        '(()=>{const a=' +
          link +
          ',r=a.getBoundingClientRect(),x=r.left+r.width/2,y=r.top+r.height/2;return a.contains(document.elementFromPoint(x,y))?{x,y}:null})()'
      ),
    15000
  );
  for (const type of ['mouseMoved', 'mousePressed', 'mouseReleased'])
    await send('Input.dispatchMouseEvent', {
      type,
      ...pt,
      button: 'left',
      clickCount: 1,
      buttons: type === 'mousePressed' ? 1 : 0
    });
  await until(() => progress?.state === 'completed' || progress?.state === 'canceled', 80000);
  const bytes = readFileSync(join(homedir(), 'Downloads', name));
  if (
    !gesture ||
    progress.state !== 'completed' ||
    progress.receivedBytes !== progress.totalBytes ||
    bytes.length !== progress.totalBytes ||
    createHash('sha256').update(bytes).digest('hex') !== EXPECTED
  )
    throw new Error('Unverified Chrome download ' + name);
  console.log('Verified trusted click, saved file and SHA256', ENTRY, name, EXPECTED);
} finally {
  if (cdp) cdp.send('Browser.close').catch(() => {});
  try {
    await until(() => app.exitCode !== null, 8000);
  } finally {
    cdp?.close();
    if (app.exitCode === null) app.kill();
    rmSync(root, { recursive: true, force: true, maxRetries: 3 });
  }
}
