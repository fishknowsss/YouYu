import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import {
  chmodSync,
  cpSync,
  existsSync,
  mkdirSync,
  mkdtempSync,
  readdirSync,
  readFileSync,
  renameSync,
  rmSync,
  statSync,
  writeFileSync
} from 'node:fs';
import { join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import sharp from 'sharp';

const here = fileURLToPath(new URL('../', import.meta.url));
const root = resolve(here, '../..');
const version = JSON.parse(readFileSync(join(here, 'product/version.json'))).version;
if (process.platform !== 'darwin' || process.arch !== 'arm64') throw new Error('需要 Apple Silicon Mac');
const command = (name, args, options = {}) => execFileSync(name, args, { cwd: here, stdio: 'inherit', ...options });
const dist = join(root, 'mac-builds');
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
  command(process.execPath, [join(root, 'node_modules/typescript/bin/tsc'), '-p', 'tsconfig.json']);
  command(process.execPath, [
    join(root, 'node_modules/vite/bin/vite.js'),
    'build',
    '--config',
    'vite.config.ts',
    '--outDir',
    join(res, 'web')
  ]);
  // Re-compress built web image assets in-place without touching src/.
  const webAssetsDir = join(res, 'web/assets');
  for (const name of readdirSync(webAssetsDir)) {
    const file = join(webAssetsDir, name);
    if (name.endsWith('.webp')) {
      const optimized = await sharp(file).webp({ quality: 82, alphaQuality: 90, effort: 6 }).toBuffer();
      if (optimized.length < statSync(file).size) writeFileSync(file, optimized);
    } else if (name.endsWith('.png')) {
      const optimized = await sharp(file).png({ palette: true, compressionLevel: 9, effort: 10 }).toBuffer();
      if (optimized.length < statSync(file).size) writeFileSync(file, optimized);
    }
  }
  const leanBinary = join(here, '.cache/runtime/mihomo-lean');
  const leanMetaPath = join(here, '.cache/runtime/mihomo-lean.json');
  if (!existsSync(leanBinary) || !existsSync(leanMetaPath)) {
    command(process.execPath, [join(here, 'product/build-mihomo-lean.mjs')]);
  }
  const leanMeta = JSON.parse(readFileSync(leanMetaPath, 'utf8'));
  const binary = leanBinary;
  const hash = createHash('sha256').update(readFileSync(binary)).digest('hex');
  if (hash !== leanMeta.binarySha256 || statSync(binary).size !== leanMeta.binarySize) {
    throw new Error('精简 Mihomo 内核校验失败');
  }
  cpSync(binary, join(res, 'mihomo'));
  chmodSync(join(res, 'mihomo'), 0o755);
  for (const [source, name] of [
    [join(root, 'resources/mihomo/win-x64/LICENSE-GPL-3.0.txt'), 'Mihomo-LICENSE.txt'],
    [join(root, 'LICENSE'), 'YouYu-LICENSE.txt'],
    [join(root, 'THIRD-PARTY-NOTICES.txt'), 'THIRD-PARTY-NOTICES.txt'],
    [join(here, 'components/liquid-glass/LICENSE'), 'Liquid-Glass-UI-LICENSE.txt'],
    [join(root, 'resources/traffic-api-url.txt'), 'traffic-api-url.txt'],
    [leanMetaPath, 'Mihomo-source.json']
  ])
    cpSync(source, join(res, name));
  const moduleDir = (name) =>
    execFileSync('go', ['list', '-m', '-f', '{{.Dir}}', name], { cwd: here, encoding: 'utf8' }).trim();
  for (const name of [
    'github.com/egoist/mygo',
    'github.com/ebitengine/purego',
    'golang.org/x/net',
    'golang.org/x/text',
    'gopkg.in/yaml.v3'
  ]) {
    cpSync(join(moduleDir(name), 'LICENSE'), join(res, name.split('/').at(-1) + '-LICENSE.txt'));
  }
  cpSync(
    join(execFileSync('go', ['env', 'GOROOT'], { encoding: 'utf8' }).trim(), 'LICENSE'),
    join(res, 'Go-LICENSE.txt')
  );
  command('swiftc', [
    '-target',
    'arm64-apple-macos14.0',
    '-O',
    'product/platform.swift',
    '-o',
    join(res, 'youyu-platform')
  ]);
  const flags = [
    '-s',
    '-w',
    '-buildid=',
    '-X',
    'main.productVersion=' + version,
    '-X',
    'github.com/egoist/mygo.packageVersion=' + version,
    '-X',
    'github.com/egoist/mygo.packageIdentifier=studio.youyu.mac',
    '-X',
    'github.com/egoist/mygo.production=1'
  ];
  const channelFile = join(here, 'product/update-channel.json');
  const defaultChannel = existsSync(channelFile) ? JSON.parse(readFileSync(channelFile, 'utf8')) : {};
  const disableDefaultUpdater = process.env.YOUYU_MAC_DISABLE_DEFAULT_UPDATER === '1';
  const feed = process.env.YOUYU_MAC_UPDATE_FEED || (disableDefaultUpdater ? '' : defaultChannel.feedUrl || '');
  const key = process.env.YOUYU_MAC_UPDATE_PUBLIC_KEY || (disableDefaultUpdater ? '' : defaultChannel.publicKey || '');
  if (feed || key) {
    if (!feed || !key || !/^https:\/\/[^\s'"]+$/.test(feed) || !/^[A-Za-z0-9+/]{43}=$/.test(key))
      throw new Error('Mac 更新源需要 HTTPS 地址和 Ed25519 公钥');
    flags.push(
      '-X',
      'github.com/egoist/mygo.packageUpdateFeed=' + feed,
      '-X',
      'github.com/egoist/mygo.packageUpdateKey=' + key
    );
  }
  command(
    'go',
    [
      'build',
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
  const iconset = join(stage, 'AppIcon.iconset');
  mkdirSync(iconset);
  const iconSrc = join(here, 'assets/app-icon-mac.png');
  for (const px of [16, 32, 128, 256, 512])
    for (const scale of [1, 2]) {
      const sizePx = px * scale;
      await sharp(iconSrc)
        .resize(sizePx, sizePx)
        .png({ compressionLevel: 9 })
        .toFile(join(iconset, 'icon_' + px + 'x' + px + (scale === 2 ? '@2x' : '') + '.png'));
    }
  command('iconutil', ['-c', 'icns', iconset, '-o', join(res, 'AppIcon.icns')]);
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
  // Use the same identity for the credential-store helper across local upgrades.
  const identities = execFileSync('/usr/bin/security', ['find-identity', '-v', '-p', 'codesigning'], {
    encoding: 'utf8'
  });
  const localIdentity = identities.match(/([A-F0-9]{40}) "Apple Development:/)?.[1];
  const identity = process.env.YOUYU_MAC_SIGN_ID || localIdentity || '-';
  for (const item of [join(res, 'youyu-platform'), join(res, 'mihomo')]) {
    command('codesign', ['--force', '--sign', identity, '--timestamp=none', item]);
  }
  if (existsSync(join(res, 'node')) || existsSync(join(res, 'business.mjs'))) {
    throw new Error('纯原生 Mac 包不得包含 node 或 business.mjs');
  }
  const signedMihomo = readFileSync(join(res, 'mihomo'));
  const signedMihomoHash = createHash('sha256').update(signedMihomo).digest('hex');
  const signedMihomoSize = signedMihomo.length;
  const helpers = join(contents, 'Library', 'LaunchServices'),
    daemons = join(contents, 'Library', 'LaunchDaemons');
  mkdirSync(helpers, { recursive: true });
  mkdirSync(daemons, { recursive: true });
  const label = 'studio.youyu.mac.tunnel',
    daemon = join(helpers, label);
  command('clang', [
    '-fobjc-arc',
    '-O2',
    '-mmacosx-version-min=14',
    '-DYY_MIHOMO_SHA256="' + signedMihomoHash + '"',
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
  const plist = join(daemons, label + '.plist');
  writeFileSync(
    plist,
    JSON.stringify({
      Label: label,
      BundleProgram: 'Contents/Library/LaunchServices/' + label,
      MachServices: { [label]: true },
      AssociatedBundleIdentifiers: ['studio.youyu.mac'],
      ProcessType: 'Interactive'
    })
  );
  command('plutil', ['-convert', 'xml1', plist]);
  command('codesign', [
    '--force',
    '--options',
    'runtime',
    '--identifier',
    label,
    '--sign',
    identity,
    '--timestamp=none',
    daemon
  ]);
  command('codesign', ['--force', '--options', 'runtime', '--sign', identity, '--timestamp=none', app]);
  command('codesign', ['--verify', '--deep', '--strict', app]);
  const finalMihomoHash = createHash('sha256').update(readFileSync(join(res, 'mihomo'))).digest('hex');
  if (finalMihomoHash !== signedMihomoHash) throw new Error('最终签名改变了 Resources/mihomo 校验值');
  const daemonSize = statSync(daemon).size;
  if (daemonSize >= 4 * 1024 * 1024) throw new Error('TUN 提权服务体积异常: ' + daemonSize);
  command(daemon, ['--check-core'], { stdio: 'pipe' });
  command(join(mac, 'YouYu'), ['-verify-window'], { cwd: stage, timeout: 90000 });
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
