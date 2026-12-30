import {
  createWindowsSigningTargets,
  inspectAuthenticodeTargets,
  verifyUnsignedTargets
} from '../../../scripts/windows-signing.mjs';
import { desktopFiles, publicKey, sourceAsset } from '../../../scripts/desktop-release.mjs';
import { withBrowserEvents } from './webview.mjs';
import { buildSetup, withResource } from './win-resource.mjs';
import { execFileSync } from 'node:child_process';
import { buildDesktopWeb, recordProduct, sha256, stageRuntime, verifyProduct } from './runtime.mjs';
import { copyFileSync, mkdirSync, mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { resolve, join } from 'node:path';

if (process.platform !== 'win32' || process.arch !== 'x64') throw new Error('需要 Windows x64');
const root = resolve(import.meta.dirname, '../../..');
const native = join(root, 'native/mygo');
const command = process.argv[2] || 'build';
const verify = command === 'check' || command === 'hibernate';
const release = command === 'release';
const dist = join(native, release ? '.cache/windows-release' : verify ? '.cache/windows-check' : '.cache/windows');
const res = join(dist, 'resources');
const exe = join(dist, 'YouYu.exe');
const { version } = JSON.parse(readFileSync(join(root, 'package.json'), 'utf8'));
if (!['build', 'check', 'run', 'hibernate', 'release'].includes(command)) throw new Error('未知的 Windows 命令');
const run = (program, args, options = {}) =>
  execFileSync(program, args, { cwd: native, stdio: 'inherit', windowsHide: true, ...options });
const output = join(root, 'out/desktop/windows-x64');
const setup = join(output, desktopFiles(version).files.find((f) => f.target === 'windows-x64').file);
if (release) {
  mkdirSync(join(root, 'out/desktop'), { recursive: true });
  mkdirSync(output);
}
mkdirSync(res, { recursive: true });
const runtime = stageRuntime(res);
const digest = recordProduct(res, version, runtime);
const flags = [
  '-X',
  'main.mihomoDigest=' + digest,
  '-s',
  '-w',
  '-buildid=',
  '-X',
  'main.productVersion=' + version,
  '-X',
  'github.com/egoist/mygo.production=1',
  '-X',
  'github.com/egoist/mygo.packageVersion=' + version,
  '-X',
  'github.com/egoist/mygo.packageIdentifier=studio.youyu.proxy' + (verify ? '.check' : '')
];
if (release) flags.push('-X', 'main.updatePublicKey=' + publicKey);
if (!verify) flags.push('-H=windowsgui');
const web = buildDesktopWeb(res, verify, release);
try {
  withResource(version, () =>
    withBrowserEvents((modfile) =>
      run(
        'go',
        [
          'build',
          modfile,
          ...(verify ? ['-tags', 'youyucheck'] : []),
          '-trimpath',
          '-ldflags',
          flags.join(' '),
          '-o',
          exe,
          '.'
        ],
        { env: { ...process.env, CGO_ENABLED: '0' } }
      )
    )
  );
} finally {
  await web;
}
if (release) {
  const targets = createWindowsSigningTargets(dist, setup);
  if (process.env.GITHUB_WORKFLOW === 'Validate') {
    // The application and kernel are final. Inspect the installer only once it is closed.
    const payload = targets.slice(0, 2);
    const digests = payload.map(({ path }) => sha256(path));
    const [appRecords, setupRecords] = await Promise.all([
      inspectAuthenticodeTargets(payload),
      (async () => {
        buildSetup(dist, version, setup);
        return inspectAuthenticodeTargets(targets.slice(2));
      })()
    ]);
    if (payload.some(({ path }, i) => sha256(path) !== digests[i])) throw new Error('打包期间 Windows 载荷发生变化');
    verifyUnsignedTargets(targets, [...appRecords, ...setupRecords]);
  } else {
    buildSetup(dist, version, setup);
    verifyUnsignedTargets(targets, await inspectAuthenticodeTargets(targets));
  }
  copyFileSync(join(native, '.cache/runtime/mihomo-source.tar.gz'), join(output, sourceAsset(version)));
  copyFileSync(join(res, 'YouYu.json'), join(output, 'YouYu.json'));
} else if (!verify) verifyProduct(dist, version);

function checkWindow(arg, flags) {
  // MyGo can load the runtime directly and derive its folder from LOCALAPPDATA.
  // Keep both loader paths inside the same disposable profile on the test volume.
  const profile = mkdtempSync(join(tmpdir(), 'youyu-web-'));
  run(exe, [arg], {
    timeout: 90000,
    env: {
      ...process.env,
      APPDATA: profile,
      LOCALAPPDATA: profile,
      WEBVIEW2_USER_DATA_FOLDER: join(profile, 'YouYu Check', 'WebView2'),
      ...flags,
      YOUYU_MAIN_HIBERNATE_MS: '150'
    }
  });
  // A failed shutdown can still own the profile. Only remove it on success.
  rmSync(profile, { recursive: true });
}

if (verify) {
  checkWindow('-verify-window', {
    YOUYU_VERIFY_HIBERNATE: command === 'hibernate' || process.env.YOUYU_VERIFY_HIBERNATE === '1' ? '1' : '0'
  });
  if (command === 'check' && process.env.GITHUB_WORKFLOW === 'Validate' && process.env.YOUYU_FULL_CHECK === 'true') {
    const standalone = {
      YOUYU_VERIFY_HIBERNATE: '0',
      YOUYU_VERIFY_DELIVERY: '0',
      YOUYU_VERIFY_EXPANDED: '0',
      YOUYU_VERIFY_WIN_SNAP: '0'
    };
    console.log('Windows appearance with 4096 nodes');
    checkWindow('-verify-window', { ...standalone, YOUYU_VERIFY_APPEARANCE: '1', YOUYU_VERIFY_LARGE_NODES: '1' });
    console.log('Native Windows pet input');
    checkWindow('-interaction', { ...standalone, YOUYU_VERIFY_PET_INPUT: '1' });
  }
}
if (command === 'run') run(exe, [], { windowsHide: false });
