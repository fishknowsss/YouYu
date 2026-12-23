import { execFileSync } from 'node:child_process';
import { existsSync, mkdirSync, readFileSync } from 'node:fs';
import { delimiter, join, resolve } from 'node:path';
import { verifiedRuntime } from '../native/mygo/product/runtime.mjs';

const root = resolve(import.meta.dirname, '..');
const native = join(root, 'native/mygo');
const product = join(native, 'product');
const win = process.platform === 'win32' && process.arch === 'x64';
const mac = process.platform === 'darwin' && process.arch === 'arm64';
const action = process.argv[2];
const built = process.env.YOUYU_USE_BUILT === '1';
const hibernate = action === 'hibernate' || process.env.YOUYU_VERIFY_HIBERNATE === '1';
if (!win && !mac) throw new Error('需要 Windows x64 或 Apple Silicon Mac');
const paths = win ? ['go', 'mingw64'] : ['go'];
for (const name of paths) {
  const binary = name === 'go' ? 'go' : 'gcc';
  // Keep system tools first. The OS can choose the project fallback without spawning probes.
  const local = join(root, '.cache', name, 'bin');
  if (existsSync(join(local, binary + (win ? '.exe' : '')))) process.env.PATH += delimiter + local;
}
const run = (program, args, options = {}) =>
  execFileSync(program, args, { cwd: native, stdio: 'inherit', windowsHide: true, ...options });
const script = (name, ...args) => run(process.execPath, [join(product, name + '.mjs'), ...args]);
const app = join(native, '.cache/mac/YouYu.app');
const macBin = join(app, 'Contents/MacOS/YouYu');
const resources = win ? join(native, '.cache/windows/resources') : join(app, 'Contents/Resources');
const build = () => (win ? script('windows', 'build') : script('package'));
const go = (...args) => run('go', args);

if (
  win &&
  process.env.GITHUB_ACTIONS === 'true' &&
  process.env.YOUYU_CI_STANDARD_USER !== '1' &&
  ['install', 'check', 'product', 'hibernate'].includes(action)
) {
  go('run', '../../scripts/desktop-ci_windows.go', action);
  process.exit(0);
}

switch (action) {
  case 'core':
    script('build-mihomo-lean');
    break;
  case 'validate':
    run(process.execPath, [join(root, 'scripts/validate-mihomo-runtime.mjs')]);
    break;
  case 'release':
    if (win) script('windows', 'release');
    else script('release-mac');
    break;
  case 'build':
    build();
    break;
  case 'run':
    if (win) script('windows', 'run');
    else {
      build();
      run('/usr/bin/open', [app]);
    }
    break;
  case 'check':
  case 'hibernate':
    if (win) script('windows', action);
    else {
      script('package', '--check');
      run(join(native, '.cache/mac-check/YouYu.app/Contents/MacOS/YouYu'), ['-verify-window'], {
        timeout: 90000,
        env: {
          ...process.env,
          YOUYU_VERIFY_HIBERNATE: hibernate ? '1' : '0',
          YOUYU_MAIN_HIBERNATE_MS: '150'
        }
      });
    }
    break;
  case 'vet':
    go('vet', './...');
    go('vet', '-tags', 'youyucheck', './...');
    break;
  case 'install':
    if (!win) throw new Error('此项使用 Windows 原生安装器');
    // Distribution tests supply an installer. Compare its payload with
    // the release directory from this build, never the development tree.
    process.env.YOUYU_TEST_APP_DIR = join(
      native,
      process.env.YOUYU_TEST_SETUP ? '.cache/windows-release' : '.cache/windows'
    );
    go('test', '-count=1', '-v', '-run', '^TestWindowsInstallLifecycle$', './internal/install');
    break;
  case 'payload': {
    process.env.YOUYU_TEST_APP_DIR = win ? join(native, '.cache/windows') : app;
    go('test', '-v', '-count=1', './internal/bundle');
    break;
  }
  case 'test':
  case 'race':
  case 'coverage':
  case 'product': {
    if ((action === 'product' && !built) || action === 'race') build();
    if (action === 'race') process.env.YOUYU_ART_ROOT = join(resources, 'web');
    const cachedCore = join(resources, win ? 'mihomo.exe' : 'mihomo');
    if (existsSync(cachedCore)) {
      const runtimeDir = join(native, '.cache/runtime');
      const hasLeanArtifacts =
        existsSync(join(runtimeDir, win ? 'mihomo-lean.exe' : 'mihomo-lean')) &&
        existsSync(join(runtimeDir, 'mihomo-lean.json')) &&
        existsSync(join(runtimeDir, 'mihomo-source.tar.gz')) &&
        existsSync(join(resources, 'YouYu.json'));
      let coreFresh = false;
      if (hasLeanArtifacts) {
        try {
          const expected = verifiedRuntime().binarySha256;
          const recorded = JSON.parse(readFileSync(join(resources, 'YouYu.json'), 'utf8')).coreSha256;
          coreFresh = Boolean(expected) && recorded === expected;
        } catch {
          coreFresh = false;
        }
      }
      if (coreFresh) {
        process.env.YOUYU_MIHOMO_DIR = resources;
      } else {
        console.warn(
          '[youyu] 跳过过期缓存内核（与当前内核源码或 manifest 不符）；如需运行含活核单测，请先执行 npm run build:core && npm run build'
        );
      }
    }
    if (action === 'product') {
      if (win) {
        process.env.YOUYU_RUN_PRODUCT = '1';
        go('test', '-count=1', '-v', '-run', '^TestWindowsProductProcess$', '.');
      } else {
        if (!existsSync(macBin)) throw new Error('未找到本机应用');
        if (!built) script('package', '--check');
        script('check');
        process.env.YOUYU_TEST_APP_DIR = app;
        go(
          'test',
          '-count=1',
          '-v',
          '-ldflags',
          '-X github.com/egoist/mygo.production=1 -X github.com/egoist/mygo.packageIdentifier=studio.youyu.mac.updatecheck',
          '-run',
          '^TestMac(InstallLifecycle|Distribution)$',
          '.'
        );
      }
      break;
    }
    const opts = ['test', '-count=1'];
    if (action === 'race') opts.push('-race');
    if (action === 'coverage' || (action === 'test' && process.env.YOUYU_TEST_COVERAGE === '1')) {
      mkdirSync(join(root, 'coverage'), { recursive: true });
      opts.push('-coverprofile=' + join(root, 'coverage/desktop.out'));
    }
    go(...opts, './...');
    if (action === 'test') go('test', '-tags', 'youyucheck', '-count=1', './...');
    break;
  }
  default:
    throw new Error('未知桌面命令');
}
