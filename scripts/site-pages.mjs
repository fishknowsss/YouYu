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

// Hand-drawn numerals share the slant and rounded strokes of the title.

const strokes = {
  0: [17, 'M10 3C5 3 2 11 2 18C2 28 14 24 15 11Q16 2 10 3'],
  1: [11, 'M1 9Q6 6 9 3L7 23'],
  2: [16, 'M1 8C6 1 16 0 14 8Q13 12 2 22Q8 21 15 22'],
  3: [16, 'M2 6Q16 -1 14 6Q13 10 7 12C21 10 13 28 1 21'],
  4: [17, 'M9 3L1 16L16 15M13 4L11 23'],
  5: [16, 'M15 3L5 4L3 12C18 5 17 26 2 22'],
  6: [17, 'M14 3C6 4 -2 19 5 23C13 27 19 12 12 12Q8 11 3 16'],
  7: [17, 'M1 5L16 3Q9 12 6 23M5 14L14 13'],
  8: [17, 'M13 4C8 0 -1 8 8 13C23 21 4 28 2 21C0 14 19 9 13 4'],
  9: [17, 'M14 10C17 1 5 1 2 10C0 17 9 17 14 9Q13 19 5 24'],
  '.': [4, 'M2 22l.4-1'],
  ' ': [4, ''],
  M: [22, 'M1 23Q2 11 5 3L10 18Q15 8 20 3L19 23'],
  B: [18, 'M4 4L2 23M2 5C15 -1 23 8 5 13C20 10 19 24 2 23']
};
function handwriting(value) {
  let width = 2;
  const paths = Array.from(value, (key) => {
    const [advance, path] = strokes[key];
    const x = width;
    width += advance + 2;
    return `<path transform="translate(${x})" d="${path}"/>`;
  }).join('');
  return `<svg aria-hidden="true" viewBox="0 0 ${width + 4} 28" height="25" fill="none" stroke="currentColor" stroke-width="2.7" stroke-linecap="round" stroke-linejoin="round"><g transform="translate(4 0) skewX(-8)">${paths}</g></svg><span>${value}</span>`;
}

// A pinned comparison, independent of the download buttons. Versions and
// sizes refer to the same Mac disk images on the projects' release pages.
const macPackages = [
  ['YouYu', '2.5.5', 'MyGo + WebKit', '定制 Mihomo', 19],
  ['Clash Verge Rev', '2.6.0', 'Tauri + WebKit', 'Mihomo', 77.5],
  ['V2rayU', '5.4.2', 'SwiftUI + AppKit', 'Xray / sing-box', 79],
  ['Karing', '1.2.29.3212', 'Flutter + Dart', '定制 sing-box', 115],
  ['Hiddify', '5.9.15', 'Flutter + Dart', '定制 sing-box', 119],
  ['v2rayN', '7.25.6', 'Avalonia + .NET', 'Xray / sing-box 等', 129]
];

function compareMacPackages() {
  const size = macPackages[0][4];
  const largest = Math.max(...macPackages.map((row) => row[4]));
  const rows = macPackages.map(
    ([name, version, desktop, core, mb], index) =>
      `<span class="note-row${index ? '' : ' note-youyu'}"><span class="note-client"><b>${name}</b> <small>${version}</small></span><span class="note-stack">${desktop}</span><span class="note-core">${core}</span><span class="note-size"><i aria-hidden="true" style="width:${((mb * 100) / largest).toFixed(1)}%"></i>${mb} MB</span></span>`
  );
  return {
    macClients: rows.join(''),
    savingInk: handwriting((macPackages[1][4] - size).toFixed(1) + ' MB')
  };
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
  const data = {
    ...release,
    ...copy,
    ...compareMacPackages(),
    releaseLinks: releaseLinks(release)
  };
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

function renderNotes(body) {
  const [, ...sections] = body.split(/^### /m);
  return sections
    .map((section) => {
      const [title, ...lines] = section.trim().split(/\r?\n/);
      if (title.trim() === '验证') return '';
      const content = lines
        .join('\n')
        .trim()
        .split(/\n\s*\n/)
        .map((block) => {
          if (!block.startsWith('- ')) return '<p>' + inline(block) + '</p>';
          return (
            '<ul>' +
            block
              .slice(2)
              .split(/\n- /)
              .map((item) => '<li>' + inline(item) + '</li>')
              .join('') +
            '</ul>'
          );
        })
        .join('');
      return '<h4>' + escape(title.trim()) + '</h4>' + content;
    })
    .join('');
}

function renderHistory(releases) {
  const series = Map.groupBy(
    releases.filter(([, tag]) => tag.split('.')[0] === published.windows.split('.')[0]),
    ([, tag]) => tag.slice(0, tag.lastIndexOf('.'))
  );
  return [...series]
    .map(([minor, items], index) => {
      const base = minor + '.0';
      const latest = items[0][2];
      const earliest = items.at(-1)[2];
      const dates = earliest === latest ? latest : earliest + ' – ' + latest;
      const children = items
        .map(([, tag, date, body]) => {
          const id = tag === base ? '' : ' id="v' + tag + '"';
          const headline = body.split(/^### /m, 1)[0].trim();
          const open = tag === published.windows ? ' open' : '';
          return `<details${id} class="changelog-release"${open}>
      <summary><span class="changelog-release-title">v${tag}</span><span>${inline(headline)}</span><time>${date}</time></summary>
      <div>${renderNotes(body)}<a class="changelog-release-link" href="${repository}/releases/tag/v${tag}">在 GitHub 查看此版本 ↗</a></div>
    </details>`;
        })
        .join('\n');
      return `<details id="v${base}" class="changelog-group"${index === 0 ? ' open' : ''}>
    <summary><span class="changelog-series-title">${minor} 系列</span><span class="changelog-series-meta">${items.length} 个版本</span><time>${dates}</time></summary>
    <div class="changelog-body">${children}</div>
  </details>`;
    })
    .join('\n');
}

export async function renderSitePages(template) {
  const root = new URL('../', import.meta.url);
  const lettering = await readFile(new URL('docs/assets/youyu-title.svg', root), 'utf8');
  const why = await readFile(new URL('docs/assets/youyu-why.svg', root), 'utf8');
  const signature = await readFile(new URL('docs/assets/youyu-signature.svg', root), 'utf8');
  const guide = await readFile(new URL('site/pages/guide.html', root), 'utf8');
  const changelog = await readFile(new URL('CHANGELOG.md', root), 'utf8');
  const releases = publishedReleases(changelog, packageJson.version, published.windows);
  const releaseDate = releases[0]?.[2];
  if (!releaseDate) throw new Error('CHANGELOG.md 缺少稳定版发布日期');
  const index = renderReleaseText(template.replace('<!-- guide -->', guide))
    .replace('<!-- hero-lettering -->', () => lettering.trim())
    .replace('<!-- why-lettering -->', () => why.trim())
    .replace('<!-- footer-lettering -->', () => signature.trim())
    .replace('<!-- history -->', () => renderHistory(releases));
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
