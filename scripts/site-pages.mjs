import { published } from './publication.mjs';
import { readFile } from 'node:fs/promises';

const repository = 'https://github.com/fishknowsss/YouYu';
const escape = (value) =>
  value.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;').replaceAll('"', '&quot;');
const inline = (value) => escape(value).replace(/`([^`]+)`/g, '<code>$1</code>');

function releaseLinks(release) {
  const entries = release.unified
    ? [['', release.winPage]]
    : [
        ['macOS ', release.macPage],
        ['Windows ', release.winPage]
      ];
  const label = '发布页与校验清单 ↗';
  return entries.map(([platform, url]) => '<a href="' + url + '">' + platform + label + '</a>').join(' / ');
}

// Keep the published guide and the download links on the same release.
export function renderReleaseText(template, release = published) {
  const copy = release.unified
    ? {
        registration: '在设置中保存自己的订阅地址，无需登记。',
        start:
          '本地使用无需登记。云服务默认关闭，在专业模式左下角连续点击版本号 7 次即可管理。云端订阅和规则请在“云服务”里编辑，保存后会同步到云端。',
        windowBehavior: '隐藏窗口后，代理继续运行。',
        modeSwitch: '点击窗口顶部的“专业模式”或“小白模式”即可切换。',
        repairGuide:
          '遇到网络问题，在设置中点击“修复”。YouYu 会根据当前状态检查订阅、内核或代理，保留你手动更改的系统代理设置。若提示重新连接，请先停止代理再启动。',
        updateGuide:
          '软件更新独立于云服务。2.0.0 和 2.0.1 可在应用内更新到 2.0.2，macOS 1.8.21 也可在设置中直接迁移。Windows 1.x 使用旧 Electron 安装协议，首次迁移仍需下载安装包。先停止代理，关闭旧版开机启动并退出，备份应用和数据。不要同时运行两个版本。回退时先停止代理、退出新版，确认系统网络恢复后再打开旧版。新版新增的数据不会自动写回旧版。'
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

export async function renderSitePages(template) {
  const root = new URL('../', import.meta.url);
  const guide = await readFile(new URL('site/pages/guide.html', root), 'utf8');
  const changelog = await readFile(new URL('CHANGELOG.md', root), 'utf8');
  const releases = [
    ...changelog.matchAll(/^## \[([\d.]+)\] - (\d{4}-\d{2}-\d{2})\r?\n([\s\S]*?)(?=^## |$(?![\s\S]))/gm)
  ];
  if (releases[0]?.[1] !== published.windows) throw new Error('稳定版本与 CHANGELOG.md 不一致');
  // Keep the public page about supported channels. Older release details
  // and their download variants remain in the linked complete changelog.
  const history = releases
    .filter(([, tag]) => tag.split('.')[0] === published.windows.split('.')[0])
    .map(([, tag, date, body], i) => {
      const groups = [...body.matchAll(/^### (.+)\r?\n([\s\S]*?)(?=^### |$(?![\s\S]))/gm)].filter(
        (group) => group[1].trim() !== '验证'
      );
      const notes = groups
        .map(([, heading, text]) => {
          const items = text
            .split(/\r?\n/)
            .filter((line) => line.startsWith('- '))
            .map((line) => '<li>' + inline(line.slice(2)) + '</li>')
            .join('');
          return items ? '<h3>' + escape(heading.trim()) + '</h3><ul>' + items + '</ul>' : '';
        })
        .join('');
      return `<details id="v${tag}"${i === 0 ? ' open' : ''}><summary>v${tag} <time>${date}</time></summary><div>${notes}<a href="${repository}/releases/tag/v${tag}">GitHub Release ↗</a></div></details>`;
    })
    .join('\n');
  const index = renderReleaseText(template.replace('<!-- guide -->', guide)).replace('<!-- history -->', () => history);
  const pages = new Map([['index.html', index.replace(/\r\n/g, '\n')]]);
  // GitHub Pages has no server-side rewrite rules. Preserve bookmarked 1.x URLs and fragments.
  for (const section of ['download', 'guide', 'changelog']) {
    const fallback =
      section === 'download'
        ? `<a href="${published.macFile}">macOS</a> <a href="${published.winFile}">Windows</a>`
        : '';
    pages.set(
      section + '.html',
      `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>YouYu</title>
<link rel="canonical" href="https://fishknowsss.github.io/YouYu/"><meta name="robots" content="noindex">
<script>location.replace('./' + (location.hash.startsWith('#v1.') ? '#changelog' : location.hash || '#${section}'))</script>
<a href="./#${section}">打开 YouYu 官网</a> ${fallback}</html>\n`
    );
  }
  return pages;
}
