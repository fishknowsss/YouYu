import { createHash } from 'node:crypto';
import { readdir, readFile, writeFile } from 'node:fs/promises';
import { fileURLToPath } from 'node:url';
import { renderSitePages } from './site-pages.mjs';

const root = new URL('../', import.meta.url);
import { published, readmeDownloads } from './publication.mjs';
const { windows: version } = published;
const readmePath = new URL('README.md', root);
const readme = await readFile(readmePath, 'utf8');
const block = /<!-- published -->[\s\S]*?<!-- \/published -->/;
if (!block.test(readme)) throw new Error('README 缺少稳定版下载表');
const updatedReadme = readme.replace(block, readmeDownloads(published));
const indexPath = new URL('docs/index.html', root);

const template = await readFile(new URL('site/pages/index.html', root), 'utf8');
const pages = await renderSitePages(template);
let updated = pages.get('index.html');
for (const asset of ['site.css', 'site.js', 'showcase.js', 'pages.js']) {
  const content = (await readFile(new URL(`docs/assets/${asset}`, root), 'utf8')).replace(/\r\n/g, '\n');
  const digest = createHash('sha256').update(content).digest('hex').slice(0, 10);
  const escaped = asset.replace('.', '\\.');
  updated = updated.replace(new RegExp(`assets/${escaped}(?:\\?v=[a-f0-9]+)?`, 'g'), `assets/${asset}?v=${digest}`);
}
const pngAssets = [...new Set([...updated.matchAll(/assets\/([A-Za-z0-9._-]+\.png)/g)].map((match) => match[1]))];
for (const asset of pngAssets) {
  const content = await readFile(new URL(`docs/assets/${asset}`, root));
  const digest = createHash('sha256').update(content).digest('hex').slice(0, 10);
  const escaped = asset.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  updated = updated.replace(new RegExp(`assets/${escaped}(?:\\?v=[a-f0-9]+)?`, 'g'), `assets/${asset}?v=${digest}`);
}
const screenshotDir = new URL('docs/screenshots/mac/', root);
const screenshotFiles = (await readdir(screenshotDir)).filter((name) => name.endsWith('.webp')).sort();
if (screenshotFiles.length === 0) throw new Error('缺少官网截图 docs/screenshots/mac/*.webp');
const screenshotHash = createHash('sha256');
for (const file of screenshotFiles) {
  screenshotHash
    .update(file)
    .update('\0')
    .update(await readFile(new URL(file, screenshotDir)));
}
const screenshotsDigest = screenshotHash.digest('hex').slice(0, 10);
updated = updated
  .replace(/screenshots\/mac\/([A-Za-z0-9._-]+\.webp)(?:\?v=[a-f0-9]+)?/g, `screenshots/mac/$1?v=${screenshotsDigest}`)
  .replace(/data-screenshots-v="[^"]*"/, `data-screenshots-v="${screenshotsDigest}"`);
const entries = JSON.parse(await readFile(new URL('docs/demo/entries.json', root), 'utf8'));
const petEntry = entries['pet.tsx'].file;
const petAtlas = entries['../src/renderer/assets/pet/youyu/main-spritesheet.webp'].file;
const demoVersion = JSON.parse(await readFile(new URL('docs/demo/version.json', root), 'utf8')).version;
if (demoVersion !== published.macos) throw new Error('Website demo version is stale. Run npm run site:build.');
const demoHtml = (await readFile(new URL('docs/demo/index.html', root), 'utf8')).replace(/\r\n/g, '\n');
const demoDigest = createHash('sha256').update(demoHtml).digest('hex').slice(0, 10);
updated = updated
  .replace(/data-sprite-src="[^"]*"/, `data-sprite-src="demo/${petAtlas}"`)
  .replace(/data-pet-src="[^"]*"/, `data-pet-src="demo/${petEntry}"`)
  .replace(/data-demo-src="[^"]+"/, `data-demo-src="demo/index.html?v=${demoDigest}"`);
pages.set('index.html', updated);
const allowedDownloads = new Set([
  published.macDownload,
  published.winDownload,
  published.macFile,
  published.winMirror
]);
for (const name of ['index.html', 'download.html']) {
  const file = pages.get(name);
  if (!file) throw new Error('官网缺少下载页面 ' + name);
  const downloads = [
    ...file.matchAll(
      /href="((?:https:\/\/dl\.fishknowsss\.com\/|https:\/\/github\.com\/fishknowsss\/YouYu\/releases\/download\/)[^"]+)"/g
    )
  ].map((m) => m[1]);
  if (
    !downloads.includes(published.winDownload) ||
    !downloads.includes(published.macDownload) ||
    !downloads.includes(published.winMirror) ||
    (name === 'index.html' && !downloads.includes(published.macFile)) ||
    downloads.some((url) => !allowedDownloads.has(url))
  )
    throw new Error('官网安装包主备链接缺失或与当前发布版本不符');
}
if (
  !updated.includes('data-pet-src="demo/' + petEntry + '"') ||
  !updated.includes('data-sprite-src="demo/' + petAtlas + '"')
)
  throw new Error('页面缺少桌宠资源');

const normalizeLF = (text) => text.replace(/\r\n/g, '\n');

let pagesStale = false;
for (const [file, content] of pages) {
  const path = new URL(`docs/${file}`, root);
  const existing = await readFile(path, 'utf8').catch((error) => {
    if (error.code === 'ENOENT') return '';
    throw error;
  });
  if (normalizeLF(existing) !== normalizeLF(content)) {
    pagesStale = true;
    if (!process.argv.includes('--check')) await writeFile(path, content);
  }
}
if (process.argv.includes('--check')) {
  if (pagesStale || normalizeLF(updatedReadme) !== normalizeLF(readme)) {
    console.error('README or website release information or asset revisions are stale. Run npm run site:sync.');
    process.exitCode = 1;
  } else console.log(`README and website release v${version} and asset revisions are current.`);
} else {
  if (updatedReadme !== readme) await writeFile(readmePath, updatedReadme);

  console.log(`Synced ${fileURLToPath(indexPath)} to v${version}.`);
}
