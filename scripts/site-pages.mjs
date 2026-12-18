import { published } from './publication.mjs';
import { readFile } from 'node:fs/promises';

const repository = 'https://github.com/fishknowsss/YouYu';
const escape = (value) =>
  value.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;').replaceAll('"', '&quot;');
const inline = (value) => escape(value).replace(/`([^`]+)`/g, '<code>$1</code>');

function releaseLinks(release, detailed = false) {
  const entries = release.unified
    ? [['', release.winPage]]
    : [
        ['macOS ', release.macPage],
        ['Windows ', release.winPage]
      ];
  const label = detailed ? '安装包与校验清单 <span aria-hidden="true">↗</span>' : 'Release 与校验清单';
  return entries
    .map(([platform, url]) => '<a href="' + url + '">' + platform + label + '</a>')
    .join(detailed ? '' : ' / ');
}

// Keep the published guide and the download links on the same release.
export function renderReleaseText(template, release = published) {
  const copy = release.unified
    ? {
        registration: '在设置中保存自己的订阅地址，无需登记。',
        start:
          '首次打开无需登记。Windows 可能提示未知发布者，Mac 版未经 Apple 公证。请先核对官方发布页的 SHA256。Mac 重启或更新后首次使用 TUN 时按系统提示授权。云服务默认关闭。如需使用，请在专业模式左下角连续点击版本号 7 次，在弹出的面板中启用并管理云服务。',
        windowBehavior:
          '主窗口隐藏片刻后会释放网页界面占用的资源，已启动的代理继续运行。关闭桌宠会同时释放桌宠窗口和动画资源。',
        modeSwitch: '点击窗口顶部的“专业模式”或“小白模式”即可切换。也可以依次按 ↑ ↑ ↓ ↓ ← → ← → B A。',
        repairGuide:
          '遇到网络问题，在设置中点击“修复”。YouYu 会根据当前状态检查订阅、内核或代理，保留你手动更改的系统代理设置。若提示重新连接，请先停止代理再启动。',
        updateGuide:
          '软件更新独立于云服务。从 1.x 升级请手动下载安装包。先停止代理，关闭旧版开机启动并退出，备份应用和数据。不要同时运行两个版本。回退时先停止代理、退出新版，确认系统网络恢复后再打开旧版。新版新增的数据不会自动写回旧版。'
      }
    : {
        registration: '1.x 按提示登记后，在设置中保存订阅地址。',
        start: '1.x 首次打开后按提示完成使用登记。',
        windowBehavior:
          'macOS 版隐藏窗口 20 秒后会自动休眠，释放 WebView 内存，支持切换网络和从深度睡眠唤醒后恢复连接。',
        modeSwitch:
          '从小白模式进入专业模式，连续点击窗口左下角 7 次，也可以依次按 ↑ ↑ ↓ ↓ ← → ← → B A 切换模式。专业模式首页的“返回小白”可直接返回。',
        repairGuide: '停止代理后仍不能联网，先尝试设置页的“修复”。需要重启应用时，可使用托盘里的“网络修复”。',
        updateGuide: '手动安装前，请先停止代理并退出应用。'
      };
  const data = { ...release, ...copy, releaseLinks: releaseLinks(release) };
  return template.replace(/\{\{(\w+)\}\}/g, (_, key) => {
    if (!Object.hasOwn(data, key)) throw new Error('Unknown website token ' + key);
    return data[key];
  });
}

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
  const { windows: version, macos: macVersion, macFile, winFile, unified } = published;
  const download = `<section class="page-intro page-width centered-intro"><img class="intro-icon" src="assets/youyu-icon.png" width="72" height="72" alt=""/><h1>下载 YouYu</h1><p>两个平台都包含离线内核和桌宠。请自备订阅。</p></section>
    <section class="page-width download-page-options" aria-label="选择安装包">
    <article class="download-option"><span class="option-tag">macOS 14+\u3000Apple Silicon</span><h2>macOS 版</h2><p>通过菜单栏控制代理和节点。</p><ul><li>小白模式与专业模式</li><li>节点测速、连通性测试与 TUN</li><li>桌宠与应用内更新</li></ul><a class="button" href="${macFile}">下载 macOS 版（${macVersion}）</a></article>
    <article class="download-option"><span class="option-tag">Windows 10 / 11\u3000x64</span><h2>Windows 版</h2><p>通过系统托盘管理代理和桌宠。</p><ul><li>小白模式与专业模式</li><li>节点测速、连通性测试与 TUN</li><li>桌宠与应用内更新</li></ul><a class="button" href="${winFile}">下载 Windows 版（${version}）</a></article></section>
    <section class="page-width download-support"><div><h2>安装前</h2><p>Mac 打开 DMG，将 YouYu 拖入“应用程序”。Windows 运行安装包，按提示完成安装。</p><p>请从官方 GitHub Release 下载，并对照同一版本的 SHA256 清单核验文件。</p>${unified ? '<p>从 1.x 升级请先退出旧版，备份应用和数据，再手动安装新版。</p><p>Windows 可能提示未知发布者，Mac 版未经 Apple 公证。请保留系统安全保护。</p>' : ''}</div><div class="resource-links"><a href="guide.html#start">首次安装与使用 <span aria-hidden="true">↗</span></a>${releaseLinks(published, true)}<a href="changelog.html">查看更新记录 <span aria-hidden="true">↗</span></a></div></section>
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
  const guide = renderReleaseText(await readFile(new URL('site/pages/guide.html', root), 'utf8'));
  return new Map([
    [
      'download.html',
      page('download.html', '下载', '下载 YouYu 的 macOS Apple Silicon 版或 Windows x64 版。', download)
    ],
    ['guide.html', page('guide.html', '使用指南', 'YouYu 安装、订阅、双模式操作、网络修复与更新指南。', guide)],
    ['changelog.html', page('changelog.html', '更新记录', '查看 YouYu 每个版本的功能变化、改进和修复。', changes)]
  ]);
}
