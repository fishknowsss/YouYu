import { published } from './publication.mjs';
import { readFile } from 'node:fs/promises';

const repository = 'https://github.com/fishknowsss/YouYu';
const escape = (value) =>
  value.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;').replaceAll('"', '&quot;');
const inline = (value) => escape(value).replace(/`([^`]+)`/g, '<code>$1</code>');

export async function renderSitePages(index) {
  const root = new URL('../', import.meta.url);
  const header = index.match(/<div class="header-shell">[\s\S]*?<\/header>\s*<\/div>/)[0];
  const footer = index.match(/<footer class="site-footer">[\s\S]*?<\/footer>/)[0];
  const baseHead = index
    .slice(0, index.indexOf('</head>'))
    .replace(/\s*<script[\s\S]*?<\/script>/g, '')
    .replace(/\s*<link rel="preload"[^>]*>/g, '');
  const script = index.match(/<script src="assets\/pages.js[^>]*><\/script>/)[0];
  function page(file, title, description, content) {
    const url = `https://fishknowsss.github.io/YouYu/${file}`;
    const head = baseHead
      .replace(/<title>[^<]*<\/title>/, `<title>${title}\u3000YouYu</title>`)
      .replace(/(<meta\s+name="description"\s+content=")[^"]+/, `$1${description}`)
      .replace(/(<meta\s+property="og:title"\s+content=")[^"]+/, `$1${title}\u3000YouYu`)
      .replace(/(<meta\s+property="og:description"\s+content=")[^"]+/, `$1${description}`)
      .replace(/(<meta property="og:url" content=")[^"]+/, `$1${url}`)
      .replace(/(<link rel="canonical" href=")[^"]+/, `$1${url}`);
    // Repository hygiene runs before npm ci. Keep generation deterministic and dependency-free.
    return (
      `${head}${script}</head><body><a class="skip-link" href="#top">跳到正文</a>${header}<main id="top" class="subpage">${content}</main>${footer}</body></html>`
        .replace(/\r\n/g, '\n')
        .replace(/>\s*</g, '>\n<') + '\n'
    );
  }
  const { windows: version, macos: macVersion, macFile, winFile, winPage, macPage, unified } = published;
  const download = `<section class="page-intro page-width centered-intro"><img class="intro-icon" src="assets/youyu-icon.png" width="72" height="72" alt=""/><h1>下载 YouYu</h1><p>两个平台都包含离线内核和桌宠。请自备订阅。</p></section>
    <section class="page-width download-page-options" aria-label="选择安装包">
    <article class="download-option"><span class="option-tag">macOS 14+\u3000Apple Silicon</span><h2>macOS 版</h2><p>通过菜单栏控制代理和节点。</p><ul><li>小白模式与专业模式</li><li>节点测速、连通性测试与 TUN</li><li>桌宠与应用内更新</li></ul><a class="button" href="${macFile}">下载 macOS 版（${macVersion}）</a></article>
    <article class="download-option"><span class="option-tag">Windows 10 / 11\u3000x64</span><h2>Windows 版</h2><p>通过系统托盘管理代理和桌宠。</p><ul><li>小白模式与专业模式</li><li>节点测速、连通性测试与 TUN</li><li>桌宠与应用内更新</li></ul><a class="button" href="${winFile}">下载 Windows 版（${version}）</a></article></section>
    <section class="page-width download-support"><div><h2>安装前</h2><p>Mac 打开 DMG，将 YouYu 拖入“应用程序”。Windows 运行安装包，按提示完成安装。</p><p>请从官方 GitHub Release 下载，并对照同一版本的 SHA256 清单核验文件。</p></div><div class="resource-links"><a href="guide.html#start">首次安装与使用 <span aria-hidden="true">↗</span></a><a href="${macPage}">macOS 安装包与校验清单 <span aria-hidden="true">↗</span></a><a href="${winPage}">Windows 安装包与校验清单 <span aria-hidden="true">↗</span></a><a href="changelog.html">查看更新记录 <span aria-hidden="true">↗</span></a></div></section>
    <section class="page-width subpage-note"><h2>已经装过 YouYu？</h2><p>可以在设置中检查更新。手动安装前，请先停止代理并退出应用。</p><a class="story-link" href="guide.html#update">查看更新说明 <span aria-hidden="true">↗</span></a></section>`;

  const changelog = await readFile(new URL('CHANGELOG.md', root), 'utf8');
  const releases = [
    ...changelog.matchAll(/^## \[([\d.]+)\] - (\d{4}-\d{2}-\d{2})\r?\n([\s\S]*?)(?=^## |$(?![\s\S]))/gm)
  ];
  if (releases[0]?.[1] !== version) throw new Error('稳定版本与 CHANGELOG.md 不一致');
  const timeline = releases
    .map(([, tag, date, body], index) => {
      // Public changelog remains the sole source. Keep engineering validation details in the full record.
      const groups = [...body.matchAll(/^### (.+)\r?\n([\s\S]*?)(?=^### |$(?![\s\S]))/gm)].filter(
        (group) => group[1].trim() !== '验证'
      );
      return `<article class="release-entry" id="v${tag}"><div class="release-meta"><time datetime="${date}">${date}</time><a href="${repository}/releases/tag/v${tag}">v${tag}</a>${index === 0 ? (unified ? '<span>当前版本</span>' : '<span>Windows 稳定版</span>') : ''}</div><div class="release-body"><h2>版本 ${tag}</h2>${groups
        .map(
          ([, heading, text]) =>
            `<h3>${escape(heading.trim())}</h3><ul>${text
              .split(/\r?\n/)
              .filter((line) => line.startsWith('- '))
              .map((line) => `<li>${inline(line.slice(2))}</li>`)
              .join('')}</ul>`
        )
        .join(
          ''
        )}<a class="story-link" href="${repository}/blob/main/CHANGELOG.md">完整更新日志 <span aria-hidden="true">↗</span></a></div></article>`;
    })
    .join('');
  const changes = `<div class="reading-width"><header class="page-intro"><h1>更新记录</h1><p>记录 YouYu 的功能变化、改进和修复。</p><div class="version-line">Windows v${version}\u3000macOS v${macVersion}</div></header><div class="release-timeline">${timeline}</div></div>`;
  const guide = (await readFile(new URL('site/pages/guide.html', root), 'utf8')).replace(
    '{{start}}',
    unified
      ? '首次打开无需登记。需要云服务时，在专业模式左下角连续点击版本号 7 次，再按需开启。'
      : '1.x 首次打开后按提示完成使用登记。'
  );
  return new Map([
    [
      'download.html',
      page('download.html', '下载', '下载 YouYu 的 macOS Apple Silicon 版或 Windows x64 版。', download)
    ],
    ['guide.html', page('guide.html', '使用指南', 'YouYu 安装、登记、订阅、双模式操作、网络修复与更新指南。', guide)],
    ['changelog.html', page('changelog.html', '更新记录', '查看 YouYu 每个版本的功能变化、改进和修复。', changes)]
  ]);
}
