import { createHash } from 'node:crypto';
import { readFile, writeFile } from 'node:fs/promises';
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
const original = await readFile(indexPath, 'utf8');
const template = await readFile(new URL('site/pages/index.html', root), 'utf8');
const data = {
  ...published,
  registration: published.unified
    ? '在设置中保存自己的订阅地址，无需登记。'
    : '1.x 按提示登记后，在设置中保存订阅地址。'
};
let updated = template.replace(/\{\{(\w+)\}\}/g, (_, key) => {
  if (!Object.hasOwn(data, key)) throw new Error('Unknown website token ' + key);
  return data[key];
});
for (const asset of ['site.css', 'site.js', 'showcase.js', 'pages.js']) {
  const content = (await readFile(new URL(`docs/assets/${asset}`, root), 'utf8')).replace(/\r\n/g, '\n');
  const digest = createHash('sha256').update(content).digest('hex').slice(0, 10);
  const escaped = asset.replace('.', '\\.');
  updated = updated.replace(new RegExp(`assets/${escaped}(?:\\?v=[a-f0-9]+)?`, 'g'), `assets/${asset}?v=${digest}`);
}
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
const pages = await renderSitePages(updated);
for (const file of [updated, pages.get('download.html')]) {
  const downloads = [
    ...file.matchAll(/href="(https:\/\/github\.com\/fishknowsss\/YouYu\/releases\/download\/[^"]+)"/g)
  ].map((m) => m[1]);
  if (
    !downloads.includes(published.winFile) ||
    !downloads.includes(published.macFile) ||
    downloads.some((url) => url !== published.macFile && url !== published.winFile)
  )
    throw new Error('官网应只展示两个已发布的安装包');
}
if (
  !updated.includes('data-pet-src="demo/' + petEntry + '"') ||
  !updated.includes('data-sprite-src="demo/' + petAtlas + '"')
)
  throw new Error('页面缺少桌宠资源');

let pagesStale = false;
for (const [file, content] of pages) {
  const path = new URL(`docs/${file}`, root);
  const existing = await readFile(path, 'utf8').catch((error) => {
    if (error.code === 'ENOENT') return '';
    throw error;
  });
  if (existing !== content) {
    pagesStale = true;
    if (!process.argv.includes('--check')) await writeFile(path, content);
  }
}
if (process.argv.includes('--check')) {
  if (updated !== original || pagesStale || updatedReadme !== readme) {
    console.error('README or website release information or asset revisions are stale. Run npm run site:sync.');
    process.exitCode = 1;
  } else console.log(`README and website release v${version} and asset revisions are current.`);
} else {
  if (updatedReadme !== readme) await writeFile(readmePath, updatedReadme);
  if (updated !== original) await writeFile(indexPath, updated);
  console.log(`Synced ${fileURLToPath(indexPath)} to v${version}.`);
}
