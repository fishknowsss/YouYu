import { readFileSync } from 'node:fs';

const base = 'https://github.com/fishknowsss/YouYu/releases';
const mirrorBase = 'https://dl.fishknowsss.com';

export function publishedDownloads(snapshot) {
  const unified = Object.hasOwn(snapshot, 'version');
  if (Object.keys(snapshot).sort().join(',') !== (unified ? 'version' : 'macos,windows'))
    throw new Error('稳定版信息不完整');
  const windows = unified ? snapshot.version : snapshot.windows;
  const macos = unified ? snapshot.version : snapshot.macos;
  for (const version of [windows, macos]) {
    if (
      typeof version !== 'string' ||
      !/^[1-9]\d*\.(?:0|[1-9]\d*)\.(?:0|[1-9]\d*)$/.test(version) ||
      unified === version.startsWith('1.')
    )
      throw new Error('1.x 保留历史标签，2.0 起只可使用单一版本号');
  }
  const winTag = 'v' + windows,
    macTag = (unified ? 'v' : 'mac-v') + macos;
  const winName = 'YouYu-' + windows + '-x64.exe';
  const macName = 'YouYu-' + macos + '-arm64.dmg';
  return {
    unified,
    windows,
    macos,
    winPage: base + '/tag/' + winTag,
    macPage: base + '/tag/' + macTag,
    winFile: base + '/download/' + winTag + '/' + winName,
    macFile: base + '/download/' + macTag + '/' + macName,
    winDownload: mirrorBase + '/' + winTag + '/' + winName,
    macDownload: mirrorBase + '/' + macTag + '/' + macName
  };
}

export const published = publishedDownloads(
  JSON.parse(readFileSync(new URL('../site/published.json', import.meta.url), 'utf8'))
);

export function readmeDownloads(links) {
  return [
    '<!-- published -->',
    '| 平台 | 高速下载 | GitHub 备用 / 说明 |',
    '| --- | --- | --- |',
    '| Windows 10 / 11 x64 | [下载 YouYu ' +
      links.windows +
      '](' +
      links.winDownload +
      ') | [GitHub](' +
      links.winFile +
      ') · [发布说明](' +
      links.winPage +
      ') |',
    '| macOS 14+ Apple Silicon | [下载 YouYu ' +
      links.macos +
      '](' +
      links.macDownload +
      ') | [GitHub](' +
      links.macFile +
      ') · [发布说明](' +
      links.macPage +
      ') |',
    '<!-- /published -->'
  ].join('\n');
}
