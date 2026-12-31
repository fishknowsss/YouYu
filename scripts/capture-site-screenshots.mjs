import { execFile, execFileSync, spawn } from 'node:child_process';
import { existsSync } from 'node:fs';
import { mkdir, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises';
import { createServer } from 'node:http';
import { availableParallelism, tmpdir } from 'node:os';
import { extname, join, normalize, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { promisify } from 'node:util';
import { CdpClient, connectChrome, stopChrome } from './site-chrome.mjs';

const execFileAsync = promisify(execFile);
const root = fileURLToPath(new URL('../', import.meta.url));
const docsDir = join(root, 'docs');
const screenshotsDir = join(docsDir, 'screenshots', 'mac');
const socialCoverPng = join(docsDir, 'assets', 'social-cover.png');

const scenes = [
  { slug: 'easy', mode: 'easy', page: 'home' },
  { slug: 'home', mode: 'advanced', page: 'home' },
  { slug: 'nodes', mode: 'advanced', page: 'nodes' },
  { slug: 'connections', mode: 'advanced', page: 'connections' },
  { slug: 'traffic', mode: 'advanced', page: 'traffic', ready: '.usage-app' },
  { slug: 'test', mode: 'advanced', page: 'test' },
  { slug: 'pet', mode: 'advanced', page: 'petPreview', ready: '.pet-preview-card' },
  { slug: 'settings', mode: 'advanced', page: 'settings' }
];
const themes = ['light', 'dark'];

const mimeTypes = {
  '.css': 'text/css; charset=utf-8',
  '.html': 'text/html; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.json': 'application/json; charset=utf-8',
  '.mp4': 'video/mp4',
  '.png': 'image/png',
  '.svg': 'image/svg+xml',
  '.txt': 'text/plain; charset=utf-8',
  '.webp': 'image/webp',
  '.woff2': 'font/woff2'
};

function findChromeBinary() {
  const candidates = [
    process.env.YOUYU_CHROME,
    '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    '/Applications/Chromium.app/Contents/MacOS/Chromium',
    '/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge',
    '/usr/bin/google-chrome',
    '/usr/bin/chromium',
    '/usr/bin/chromium-browser',
    'C:\\Program Files\\Google\\Chrome\\Application\\chrome.exe',
    'C:\\Program Files (x86)\\Google\\Chrome\\Application\\chrome.exe'
  ].filter(Boolean);
  for (const candidate of candidates) {
    if (existsSync(candidate)) return candidate;
  }
  throw new Error('未找到本地 Chrome / Chromium，可通过 YOUYU_CHROME 指定可执行文件路径。');
}

function findWebpEncoder() {
  for (const bin of ['cwebp', 'ffmpeg']) {
    try {
      execFileSync(bin, ['-version'], { stdio: 'ignore' });
      return bin;
    } catch {
      // Try next encoder.
    }
  }
  throw new Error('未找到 cwebp 或 ffmpeg，无法导出 WebP 截图。');
}

async function encodeWebp(encoder, inputPng, outputWebp) {
  if (encoder === 'cwebp') {
    await execFileAsync('cwebp', ['-quiet', '-q', '90', '-m', '6', inputPng, '-o', outputWebp], { windowsHide: true });
    return;
  }
  await execFileAsync(
    'ffmpeg',
    ['-y', '-loglevel', 'error', '-i', inputPng, '-c:v', 'libwebp', '-quality', '90', outputWebp],
    { windowsHide: true }
  );
}

function startStaticServer(baseDir) {
  const resolvedBase = resolve(baseDir);
  const server = createServer(async (req, res) => {
    try {
      const reqUrl = new URL(req.url || '/', 'http://127.0.0.1');
      let rel = decodeURIComponent(reqUrl.pathname).replace(/^\/+/, '');
      if (!rel || rel.endsWith('/')) rel += 'index.html';
      const target = resolve(resolvedBase, normalize(rel));
      if (!target.startsWith(resolvedBase)) {
        res.writeHead(403).end('Forbidden');
        return;
      }
      const data = await readFile(target);
      res.writeHead(200, {
        'Content-Type': mimeTypes[extname(target).toLowerCase()] || 'application/octet-stream',
        'Cache-Control': 'no-store'
      });
      res.end(data);
    } catch {
      res.writeHead(404).end('Not Found');
    }
  });
  return new Promise((resolveServer, rejectServer) => {
    server.once('error', rejectServer);
    server.listen(0, '127.0.0.1', () => {
      const address = server.address();
      if (!address || typeof address === 'string') {
        rejectServer(new Error('Failed to bind local screenshot server'));
        return;
      }
      resolveServer({ server, port: address.port });
    });
  });
}

function launchHeadlessChrome(chromePath, userDataDir, check) {
  return spawn(
    chromePath,
    [
      '--headless=new',
      '--disable-gpu',
      '--disable-background-networking',
      '--disable-default-apps',
      '--disable-extensions',
      '--disable-sync',
      ...(check ? [] : ['--hide-scrollbars']),
      '--mute-audio',
      '--no-first-run',
      '--no-default-browser-check',
      '--remote-debugging-address=127.0.0.1',
      '--remote-debugging-port=0',
      `--user-data-dir=${userDataDir}`,
      'about:blank'
    ],
    { stdio: ['ignore', 'ignore', 'pipe'], windowsHide: true }
  );
}

async function waitForDemoReady(cdp, { mode, ready, slug }) {
  const expectedShell = ready ?? (mode === 'easy' ? '.easy-shell' : '.advanced-shell');
  const expression = `(async () => {
    const deadline = Date.now() + 10000;
    while (Date.now() < deadline) {
      const shell = document.querySelector(${JSON.stringify(expectedShell)});
      if (shell) break;
      await new Promise((r) => setTimeout(r, 30));
    }
    if (document.fonts && document.fonts.ready) await document.fonts.ready;
    const imgs = [...document.querySelectorAll('img')];
    await Promise.all(
      imgs.map((img) =>
        img.complete ? Promise.resolve() : new Promise((r) => {
          img.addEventListener('load', r, { once: true });
          img.addEventListener('error', r, { once: true });
        })
      )
    );
    const finiteAnimations = (document.getAnimations?.() || []).filter((anim) => {
      const timing = anim.effect?.getComputedTiming?.();
      return timing && Number.isFinite(timing.endTime);
    });
    if (finiteAnimations.length > 0) {
      await Promise.race([
        Promise.allSettled(finiteAnimations.map((a) => a.finished)),
        new Promise((r) => setTimeout(r, 550))
      ]);
    }
    await new Promise((r) => setTimeout(r, 200));
    await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
    if (${slug === 'home'}) {
      while (Date.now() < deadline) {
        const map = document.querySelector('.world-map-svg');
        const pins = Array.from(map?.querySelectorAll('.route-pin-code') ?? [], el => el.textContent);
        if (['CHN', 'JPN', 'HKG'].every(code => pins.includes(code)) &&
            map.querySelector('.route-map-flow') && map.querySelector('.route-branch') &&
            map.querySelectorAll('.route-flights').length === 2) {
          // Freeze the real outbound and return flights away from the pins.
          map.pauseAnimations();
          map.setCurrentTime(5.04);
          await new Promise(requestAnimationFrame);
          const planes = [...map.querySelectorAll('.world-map-plane')];
          const visible = planes.filter(plane => Number(getComputedStyle(plane.parentElement).opacity) > 0.9);
          return visible.length === 3 && !!document.querySelector('.runtime-subscription[data-budget-tone="success"] .runtime-subscription-status[data-budget-tone="success"]');
        }
        await new Promise(requestAnimationFrame);
      }
      return false;
    }
    return Boolean(document.querySelector(${JSON.stringify(expectedShell)}));
  })()`;
  const result = await cdp.send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true });
  if (!result?.result?.value) {
    throw new Error(`演示页面未能进入目标视图: ${expectedShell}`);
  }
}

async function waitForSvgReady(cdp) {
  const expression = `(async () => {
    if (document.fonts && document.fonts.ready) await document.fonts.ready;
    await new Promise((r) => setTimeout(r, 150));
    await new Promise((r) => requestAnimationFrame(() => requestAnimationFrame(r)));
    return true;
  })()`;
  await cdp.send('Runtime.evaluate', { expression, awaitPromise: true, returnByValue: true });
}

function createLimiter(limit) {
  let active = 0;
  const waiting = [];
  return (fn) =>
    new Promise((resolveTask, rejectTask) => {
      const start = () => {
        active++;
        Promise.resolve()
          .then(fn)
          .then(resolveTask, rejectTask)
          .finally(() => {
            active--;
            const next = waiting.shift();
            if (next) next();
          });
      };
      if (active < limit) start();
      else waiting.push(start);
    });
}

async function run() {
  if (!existsSync(join(docsDir, 'demo', 'index.html'))) {
    throw new Error('缺少 docs/demo/index.html，请先运行 npm run site:build。');
  }
  const chromePath = findChromeBinary();
  const live = process.argv.includes('--official');
  const check = live || process.argv.includes('--check');
  const encoder = check ? null : findWebpEncoder();
  const workDir = await mkdtemp(join(tmpdir(), 'youyu-site-shots-'));
  let server, child, browserCdp;
  try {
    if (!check) await mkdir(screenshotsDir, { recursive: true });
    const userDataDir = join(workDir, 'profile');
    await mkdir(userDataDir);
    const local = await startStaticServer(docsDir);
    server = local.server;
    const { port } = local;
    child = launchHeadlessChrome(chromePath, userDataDir, check);
    browserCdp = await connectChrome(child, userDataDir);
    const debugOrigin = new URL(browserCdp.ws.url).host;

    if (check) {
      const { checkSite } = await import('./check-site.mjs');
      const { targetId } = await browserCdp.send('Target.createTarget', { url: 'about:blank' });
      const cdp = await CdpClient.connect(`ws://${debugOrigin}/devtools/page/${targetId}`);
      try {
        await checkSite(cdp, live ? 'https://youyu.fishknowsss.com' : `http://127.0.0.1:${port}`, waitForDemoReady);
      } finally {
        cdp.close();
      }
      return;
    }

    const jobs = [];
    for (const theme of themes) {
      for (const scene of scenes) jobs.push({ kind: 'scene', theme, scene });
    }

    const pageWorkers = Math.min(6, Math.max(2, availableParallelism()), jobs.length);
    const limitEncode = createLimiter(Math.max(2, availableParallelism()));
    const encodePromises = [];
    const queue = [...jobs];

    const runWorker = async () => {
      const { targetId } = await browserCdp.send('Target.createTarget', { url: 'about:blank' });
      const pageCdp = await CdpClient.connect(`ws://${debugOrigin}/devtools/page/${targetId}`);
      try {
        await pageCdp.send('Page.enable');
        await pageCdp.send('Runtime.enable');
        await pageCdp.send('Emulation.setDeviceMetricsOverride', {
          width: 900,
          height: 600,
          deviceScaleFactor: 2,
          mobile: false
        });
        let lastMedia = '';

        while (queue.length > 0) {
          const job = queue.shift();
          if (!job) break;
          const motion = job.scene.slug === 'home' ? 'no-preference' : 'reduce';
          if (lastMedia !== job.theme + motion) {
            await pageCdp.send('Emulation.setEmulatedMedia', {
              features: [
                { name: 'prefers-color-scheme', value: job.theme },
                { name: 'prefers-reduced-motion', value: motion }
              ]
            });
            lastMedia = job.theme + motion;
          }
          const url = `http://127.0.0.1:${port}/demo/index.html?mode=${job.scene.mode}&page=${job.scene.page}&theme=${job.theme}`;
          const loaded = pageCdp.once('Page.loadEventFired');
          await pageCdp.send('Page.navigate', { url });
          await loaded;
          await waitForDemoReady(pageCdp, job.scene);

          const shot = await pageCdp.send('Page.captureScreenshot', { format: 'png' });
          const pngPath = join(workDir, `${job.scene.slug}-${job.theme}.png`);
          const webpPath = join(screenshotsDir, `${job.scene.slug}-${job.theme}.webp`);
          await writeFile(pngPath, Buffer.from(shot.data, 'base64'));
          const label = `docs/screenshots/mac/${job.scene.slug}-${job.theme}.webp`;
          encodePromises.push(
            limitEncode(async () => {
              await encodeWebp(encoder, pngPath, webpPath);
              console.log(`captured ${label}`);
            })
          );
        }
      } finally {
        pageCdp.close();
        await browserCdp.send('Target.closeTarget', { targetId }).catch(() => {});
      }
    };

    await Promise.all(Array.from({ length: pageWorkers }, runWorker));
    await Promise.all(encodePromises);

    // social-cover.svg embeds ../screenshots/mac/home-light.webp, so capture it
    // only after all scene WebP files have finished encoding to disk.
    const { targetId: coverTargetId } = await browserCdp.send('Target.createTarget', { url: 'about:blank' });
    const coverCdp = await CdpClient.connect(`ws://${debugOrigin}/devtools/page/${coverTargetId}`);
    try {
      await coverCdp.send('Page.enable');
      await coverCdp.send('Runtime.enable');
      await coverCdp.send('Emulation.setEmulatedMedia', {
        features: [{ name: 'prefers-color-scheme', value: 'light' }]
      });
      await coverCdp.send('Emulation.setDeviceMetricsOverride', {
        width: 1200,
        height: 630,
        deviceScaleFactor: 1,
        mobile: false
      });
      const coverLoaded = coverCdp.once('Page.loadEventFired');
      await coverCdp.send('Page.navigate', { url: `http://127.0.0.1:${port}/assets/social-cover.svg` });
      await coverLoaded;
      await waitForSvgReady(coverCdp);
      const coverShot = await coverCdp.send('Page.captureScreenshot', { format: 'png' });
      await writeFile(socialCoverPng, Buffer.from(coverShot.data, 'base64'));
      console.log('captured docs/assets/social-cover.png');
    } finally {
      coverCdp.close();
      await browserCdp.send('Target.closeTarget', { targetId: coverTargetId }).catch(() => {});
    }
  } finally {
    try {
      if (child) await stopChrome(child, browserCdp);
    } finally {
      if (server) {
        server.closeAllConnections();
        await new Promise((resolveClose) => server.close(resolveClose));
      }
      await rm(workDir, { recursive: true, force: true, maxRetries: 5, retryDelay: 100 });
    }
  }

  if (!process.argv.includes('--no-sync')) {
    await import('./sync-site-release.mjs');
  }
}

await run();
