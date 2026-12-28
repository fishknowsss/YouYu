import packageJson from '../package.json' with { type: 'json' };
import { desktopFiles, validBaseVersion } from './desktop-release.mjs';
import { published } from './publication.mjs';
import { readFile } from 'node:fs/promises';

const repository = 'https://github.com/fishknowsss/YouYu';
const escape = (value) =>
  value.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;').replaceAll('"', '&quot;');
const inline = (value) =>
  escape(value)
    .split(/(`[^`]+`)/g)
    .map((part) =>
      part.startsWith('`') && part.endsWith('`')
        ? '<code>' + part.slice(1, -1) + '</code>'
        : part.replace(/\*\*([^*]+)\*\*/g, '<strong>$1</strong>')
    )
    .join('');

function releaseLinks(release) {
  const entries = release.unified
    ? [['', release.winPage]]
    : [
        ['macOS ', release.macPage],
        ['Windows ', release.winPage]
      ];
  const label = '发布说明 ↗';
  return entries.map(([platform, url]) => '<a href="' + url + '">' + platform + label + '</a>').join(' / ');
}

// Keep the published guide and the download links on the same release.
export function renderReleaseText(template, release = published) {
  const copy = release.unified
    ? {
        registration: '在设置中保存自己的订阅地址，无需登记。',
        start: '本地使用无需登记。准备订阅地址后即可开始连接。',
        windowBehavior: '隐藏窗口后，代理继续运行。',
        modeSwitch: '在窗口顶部切换简洁视图和专业视图。',
        repairGuide: '断开后仍然上不了网，先试试「设置 → 网络 → 修复」。',
        updateGuide: '2.x 和 Mac 版 1.8.21 可以直接在应用里更新。Windows 版 1.x 需要下载新版安装程序。'
      }
    : {
        registration: '1.x 按提示登记后，在设置中保存订阅地址。',
        start: '1.x 首次打开后按提示完成使用登记。',
        windowBehavior:
          'macOS 版隐藏窗口 20 秒后会自动休眠，释放 WebView 内存，支持切换网络和从深度睡眠唤醒后恢复连接。',
        modeSwitch:
          '从简洁视图进入专业视图，连续点击窗口左下角 7 次，也可以依次按 ↑ ↑ ↓ ↓ ← → ← → B A 切换模式。专业视图首页可以直接返回简洁视图。',
        repairGuide: '停止代理后仍不能联网，先尝试设置页的“修复”。需要重启应用时，可使用托盘里的“网络修复”。',
        updateGuide: '手动安装前，请先停止代理并退出应用。'
      };
  const data = { ...release, ...copy, releaseLinks: releaseLinks(release) };
  return template.replace(/\{\{(\w+)\}\}/g, (_, key) => {
    if (!Object.hasOwn(data, key)) throw new Error('Unknown website token ' + key);
    return data[key];
  });
}

export function publishedReleases(changelog, version, stable) {
  desktopFiles(version);
  const releases = [
    ...changelog.matchAll(/^## \[([\d.]+)\] - (\d{4}-\d{2}-\d{2})\r?\n([\s\S]*?)(?=^## |$(?![\s\S]))/gm)
  ];
  const first = version === stable ? 0 : 1;
  if (releases[0]?.[1] !== version || releases[first]?.[1] !== stable)
    throw new Error('CHANGELOG.md 必须以构建版本开头，且最多只包含一个待发布版本');
  for (let i = 1; i < releases.length; i++) {
    const tag = releases[i][1];
    if (!tag.startsWith('1.') && !validBaseVersion(tag, releases[i - 1][1]))
      throw new Error('CHANGELOG.md 的版本须按降序排列');
  }
  return releases.slice(first);
}

export async function renderSitePages(template) {
  const root = new URL('../', import.meta.url);
  const lettering = await readFile(new URL('docs/assets/youyu-title.svg', root), 'utf8');
  const guide = await readFile(new URL('site/pages/guide.html', root), 'utf8');
  const changelog = await readFile(new URL('CHANGELOG.md', root), 'utf8');
  const releases = publishedReleases(changelog, packageJson.version, published.windows);
  // Keep the public page about supported channels, collapsing patch releases
  // under each minor series (e.g. 2.3.x under v2.3.0) to keep the page compact.
  const renderNotes = (body, headingTag) =>
    [...body.matchAll(/^### (.+)\r?\n([\s\S]*?)(?=^### |$(?![\s\S]))/gm)]
      .filter((group) => group[1].trim() !== '验证')
      .map(([, heading, text]) => {
        const items = text
          .split(/\r?\n/)
          .filter((line) => line.startsWith('- '))
          .map((line) => '<li>' + inline(line.slice(2)) + '</li>')
          .join('');
        return items ? `<${headingTag}>${escape(heading.trim())}</${headingTag}><ul>${items}</ul>` : '';
      })
      .join('');

  const seriesOrder = [];
  const seriesMap = new Map();
  for (const [, tag, date, body] of releases) {
    const parts = tag.split('.');
    if (parts[0] !== published.windows.split('.')[0]) continue;
    const base = `${parts[0]}.${parts[1]}.0`;
    if (!seriesMap.has(base)) {
      seriesMap.set(base, []);
      seriesOrder.push(base);
    }
    seriesMap.get(base).push({ tag, date, body });
  }

  const history = seriesOrder
    .map((base, i) => {
      const items = seriesMap.get(base);
      const openAttr = i === 0 ? ' open' : '';
      if (items.length === 1) {
        const { tag, date, body } = items[0];
        const notes = renderNotes(body, 'h3');
        return `<details id="v${tag}" class="changelog-group"${openAttr}><summary><span class="changelog-series-title">v${tag}</span><time>${date}</time></summary><div class="changelog-body">${notes}<a class="changelog-release-link" href="${repository}/releases/tag/v${tag}">GitHub Release ↗</a></div></details>`;
      }
      const latest = items[0];
      const earliest = items[items.length - 1];
      const dateLabel = earliest.date === latest.date ? latest.date : `${earliest.date} – ${latest.date}`;
      const metaLabel = `${earliest.tag} – ${latest.tag}，共 ${items.length} 个版本`;
      const children = items
        .map(({ tag, date, body }) => {
          const idAttr = tag === base ? '' : ` id="v${tag}"`;
          const notes = renderNotes(body, 'h4');
          return `<article${idAttr} class="changelog-release"><header class="changelog-release-head"><h3 class="changelog-release-title">v${tag}</h3><time>${date}</time><a class="changelog-release-link" href="${repository}/releases/tag/v${tag}">GitHub Release ↗</a></header>${notes}</article>`;
        })
        .join('');
      return `<details id="v${base}" class="changelog-group"${openAttr}><summary><span class="changelog-series-title">v${base}</span><span class="changelog-series-meta">${metaLabel}</span><time>${dateLabel}</time></summary><div class="changelog-body">${children}</div></details>`;
    })
    .join('\n');
  const releaseDate = releases[0]?.[2];
  if (!releaseDate) throw new Error('CHANGELOG.md 缺少稳定版发布日期');
  const index = renderReleaseText(template.replace('<!-- guide -->', guide))
    .replace('<!-- hero-lettering -->', () => lettering.trim())
    .replace('<!-- history -->', () => history);
  const pages = new Map([
    ['index.html', index.replace(/\r\n/g, '\n')],
    [
      'sitemap.xml',
      `<?xml version="1.0" encoding="UTF-8"?>\n<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">\n  <url>\n    <loc>https://youyu.fishknowsss.com/</loc>\n    <lastmod>${releaseDate}</lastmod>\n    <changefreq>weekly</changefreq>\n    <priority>1.0</priority>\n  </url>\n</urlset>\n`
    ]
  ]);
  // GitHub Pages has no server-side rewrite rules. Preserve bookmarked 1.x URLs and fragments.
  for (const section of ['download', 'guide', 'changelog']) {
    const fallback =
      section === 'download'
        ? `<a href="${published.macDownload}">macOS</a> <a href="${published.winDownload}">Windows</a> <a href="${published.winMirror}">Windows 备用加速源</a>`
        : '';
    pages.set(
      section + '.html',
      `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>YouYu</title>
<link rel="canonical" href="https://youyu.fishknowsss.com/"><meta name="robots" content="noindex">
<script>location.replace('./' + (location.hash.startsWith('#v1.') ? '#changelog' : location.hash || '#${section}'))</script>
<a href="./#${section}">打开 YouYu 官网</a> ${fallback}</html>\n`
    );
  }
  return pages;
}
