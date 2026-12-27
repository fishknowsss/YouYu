import { createHash } from 'node:crypto';
import { execFileSync, spawnSync } from 'node:child_process';
import {
  copyFileSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  renameSync,
  rmSync,
  statSync,
  writeFileSync
} from 'node:fs';
import { join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { publicKey } from '../../../scripts/desktop-release.mjs';
import {
  allowLocalBuildCache,
  buildCacheDir,
  buildDesktopWeb,
  hashPaths,
  recordProduct,
  reuseValidationBuild,
  stageRuntime,
  verifyProduct
} from './runtime.mjs';

const here = fileURLToPath(new URL('../', import.meta.url));
const version = JSON.parse(readFileSync(join(import.meta.dirname, '../../../package.json'))).version;
if (process.platform !== 'darwin' || process.arch !== 'arm64') throw new Error('需要 Apple Silicon Mac');
const command = (name, args, options = {}) => execFileSync(name, args, { cwd: here, stdio: 'inherit', ...options });
const verify = process.argv.includes('--check');
const release = process.argv.includes('--release');
if (verify && release) throw new Error('验收程序不得用于分发');
const dist = release ? join(here, '.cache/mac-release') : join(here, '.cache', verify ? 'mac-check' : 'mac');
mkdirSync(dist, { recursive: true });
const stage = mkdtempSync(join(dist, '.build-'));
const app = join(stage, 'YouYu.app');
const contents = join(app, 'Contents');
const res = join(contents, 'Resources');
const mac = join(contents, 'MacOS');
const target = join(dist, 'YouYu.app');
try {
  mkdirSync(res, { recursive: true });
  mkdirSync(mac);
  const reuse = reuseValidationBuild(verify, release);
  const useCache = !reuse && allowLocalBuildCache(release);
  const cacheFile = (name, key) => join(buildCacheDir(), `${name}-${key}`);
  const saveCacheFile = (srcPath, dstPath) => {
    if (!useCache || existsSync(dstPath)) return;
    const tmp = `${dstPath}.tmp-${process.pid}`;
    try {
      copyFileSync(srcPath, tmp);
      if (!existsSync(dstPath)) renameSync(tmp, dstPath);
    } finally {
      rmSync(tmp, { force: true });
    }
  };
  const builtApp = join(here, '.cache/mac/YouYu.app');
  if (reuse) command('codesign', ['--verify', '--deep', '--strict', builtApp]);
  const runtime = stageRuntime(res);
  const built = join(builtApp, 'Contents/Resources');
  if (reuse) copyFileSync(join(built, 'youyu-platform'), join(res, 'youyu-platform'));
  else {
    const swiftKey = useCache
      ? hashPaths(
          {
            tool: spawnSync('swiftc', ['--version'], { encoding: 'utf8' }).stdout?.trim() || '',
            target: 'arm64-apple-macos14.0'
          },
          [join(here, 'product/platform.swift')]
        ).slice(0, 24)
      : '';
    const cachedSwift = useCache ? cacheFile('youyu-platform', swiftKey) : '';
    if (useCache && existsSync(cachedSwift)) {
      copyFileSync(cachedSwift, join(res, 'youyu-platform'));
    } else {
      command('swiftc', [
        '-target',
        'arm64-apple-macos14.0',
        '-O',
        'product/platform.swift',
        '-o',
        join(res, 'youyu-platform')
      ]);
      saveCacheFile(join(res, 'youyu-platform'), cachedSwift);
    }
  }
  // Identical signing policy on a developer Mac and a clean hosted runner.
  const identity = '-';
  const timestamp = '--timestamp=none';
  for (const item of [join(res, 'youyu-platform'), join(res, 'mihomo')]) {
    command('codesign', [
      '--force',
      '--options',
      'runtime',
      '--sign',
      identity,
      timestamp,
      '--identifier',
      item.split('/').at(-1),
      item
    ]);
  }
  if (existsSync(join(res, 'node')) || existsSync(join(res, 'business.mjs'))) {
    throw new Error('纯原生 Mac 包不得包含 node 或 business.mjs');
  }
  const signedMihomoHash = recordProduct(res, version, runtime, true);
  const signedMihomoSize = statSync(join(res, 'mihomo')).size;
  const flags = [
    '-X',
    'main.mihomoDigest=' + signedMihomoHash,
    '-s',
    '-w',
    '-buildid=',
    '-X',
    'main.productVersion=' + version,
    '-X',
    'github.com/egoist/mygo.packageVersion=' + version,
    '-X',
    'github.com/egoist/mygo.packageIdentifier=studio.youyu.mac' + (verify ? '.check' : ''),
    '-X',
    'github.com/egoist/mygo.production=1'
  ];
  if (release) flags.push('-X', 'main.updatePublicKey=' + publicKey);
  if (reuse) copyFileSync(join(built, 'AppIcon.icns'), join(res, 'AppIcon.icns'));
  else {
    const iconSrc = join(here, 'assets/app-icon-mac.png');
    const iconKey = useCache ? hashPaths({ schema: 1 }, [iconSrc]).slice(0, 24) : '';
    const cachedIcon = useCache ? cacheFile('AppIcon', iconKey) + '.icns' : '';
    if (useCache && existsSync(cachedIcon)) {
      copyFileSync(cachedIcon, join(res, 'AppIcon.icns'));
    } else {
      const iconset = join(stage, 'AppIcon.iconset');
      mkdirSync(iconset);
      for (const px of [16, 32, 128, 256, 512])
        for (const scale of [1, 2]) {
          const sizePx = px * scale;
          command(
            '/usr/bin/sips',
            [
              '-z',
              String(sizePx),
              String(sizePx),
              iconSrc,
              '--out',
              join(iconset, 'icon_' + px + 'x' + px + (scale === 2 ? '@2x' : '') + '.png')
            ],
            { stdio: 'ignore' }
          );
        }
      command('iconutil', ['-c', 'icns', iconset, '-o', join(res, 'AppIcon.icns')]);
      saveCacheFile(join(res, 'AppIcon.icns'), cachedIcon);
    }
  }
  const info = {
    CFBundleName: 'YouYu',
    CFBundleDisplayName: 'YouYu',
    CFBundleIdentifier: 'studio.youyu.mac',
    CFBundleExecutable: 'YouYu',
    CFBundlePackageType: 'APPL',
    CFBundleShortVersionString: version,
    CFBundleVersion: version,
    CFBundleIconFile: 'AppIcon',
    NSHighResolutionCapable: true,
    LSMinimumSystemVersion: '14.0'
  };
  writeFileSync(join(contents, 'Info.plist'), JSON.stringify(info));
  command('plutil', ['-convert', 'xml1', join(contents, 'Info.plist')]);
  const helpers = join(contents, 'Library', 'LaunchServices');
  mkdirSync(helpers, { recursive: true });
  const cdhash = (path) => {
    const info = spawnSync('/usr/bin/codesign', ['-d', '--verbose=4', path], { encoding: 'utf8' });
    const hash = info.stderr?.match(/^CDHash=([0-9a-f]{40})$/m)?.[1];
    if (info.status || !hash || !info.stderr.includes('Signature=adhoc')) throw new Error('无法核验临时签名');
    return hash;
  };
  const label = 'studio.youyu.mac.tunnel',
    daemon = join(helpers, label);
  const mihomoCDHash = cdhash(join(res, 'mihomo'));
  const daemonKey = useCache
    ? hashPaths(
        {
          tool: spawnSync('clang', ['--version'], { encoding: 'utf8' }).stdout?.split('\n')[0] || '',
          signedMihomoHash,
          mihomoCDHash,
          signedMihomoSize
        },
        [join(here, 'product/tun/Service.m'), join(here, 'product/tun/Protocol.h')]
      ).slice(0, 24)
    : '';
  const cachedDaemon = useCache ? cacheFile('tunnel', daemonKey) : '';
  if (useCache && existsSync(cachedDaemon)) {
    copyFileSync(cachedDaemon, daemon);
  } else {
    command('clang', [
      '-fobjc-arc',
      '-O2',
      '-mmacosx-version-min=14',
      '-DYY_MIHOMO_SHA256="' + signedMihomoHash + '"',
      '-DYY_MIHOMO_CDHASH="' + mihomoCDHash + '"',
      '-DYY_MIHOMO_SIZE=' + signedMihomoSize + 'ULL',
      '-framework',
      'Foundation',
      '-framework',
      'Security',
      '-framework',
      'SystemConfiguration',
      'product/tun/Service.m',
      '-o',
      daemon
    ]);
    command('strip', ['-x', daemon]);
    saveCacheFile(daemon, cachedDaemon);
  }
  command('codesign', [
    '--force',
    '--options',
    'runtime',
    '--identifier',
    label,
    '--sign',
    identity,
    timestamp,
    daemon
  ]);
  flags.push(
    '-X',
    'main.tunnelHelperDigest=' + createHash('sha256').update(readFileSync(daemon)).digest('hex'),
    '-X',
    'main.tunnelHelperCDHash=' + cdhash(daemon)
  );
  const web = buildDesktopWeb(res, verify, release);
  try {
    command(
      'go',
      [
        'build',
        ...(verify ? ['-tags', 'youyucheck'] : []),
        '-trimpath',
        '-ldflags',
        flags.join(' ') + ' -extldflags=-mmacosx-version-min=14.0',
        '-o',
        join(mac, 'YouYu'),
        '.'
      ],
      {
        env: {
          ...process.env,
          MACOSX_DEPLOYMENT_TARGET: '14.0',
          CGO_CFLAGS: (process.env.CGO_CFLAGS || '-O2 -g') + ' -mmacosx-version-min=14.0',
          CGO_LDFLAGS: (process.env.CGO_LDFLAGS || '-O2 -g') + ' -mmacosx-version-min=14.0'
        }
      }
    );
  } finally {
    await web;
  }
  command('codesign', ['--force', '--options', 'runtime', '--sign', identity, timestamp, app]);
  command('/usr/bin/codesign', ['--verify', '-R=identifier "studio.youyu.mac" and cdhash H"' + cdhash(app) + '"', app]);
  command('codesign', ['--verify', '--deep', '--strict', app]);
  const daemonSize = statSync(daemon).size;
  if (daemonSize > 256 * 1024) throw new Error('TUN 提权服务体积异常: ' + daemonSize);
  command(daemon, ['--check-core'], { stdio: 'pipe' });
  if (!verify && !release) verifyProduct(app, version);
  const backup = join(stage, 'previous.app');
  if (existsSync(target)) renameSync(target, backup);
  try {
    renameSync(app, target);
  } catch (error) {
    if (existsSync(backup)) renameSync(backup, target);
    throw error;
  }
  console.log('本机应用 ' + target);
} finally {
  rmSync(stage, { recursive: true, force: true });
}
