import { windowsSigner } from '../../../scripts/windows-signing.mjs';
import { desktopFiles, publicKey, sourceAsset } from '../../../scripts/desktop-release.mjs';
import { buildSetup, withResource } from './win-resource.mjs';
import { execFileSync } from 'node:child_process';
import { recordProduct, stageRuntime, verifyProduct } from './runtime.mjs';
import { copyFileSync, mkdirSync, readFileSync } from 'node:fs';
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
const signer = release ? windowsSigner(dist, setup) : null;
if (release) {
  mkdirSync(join(root, 'out/desktop'), { recursive: true });
  mkdirSync(output);
}
mkdirSync(res, { recursive: true });
run(process.execPath, [join(root, 'node_modules/typescript/bin/tsc'), '-p', 'tsconfig.json']);
run(process.execPath, [
  join(root, 'node_modules/vite/bin/vite.js'),
  'build',
  '--config',
  'vite.config.ts',
  '--outDir',
  join(res, 'web')
]);
const runtime = stageRuntime(res);
signer?.sign('mihomo-core');
const digest = recordProduct(res, version, runtime, release);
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
withResource(version, () =>
  run(
    'go',
    ['build', ...(verify ? ['-tags', 'youyucheck'] : []), '-trimpath', '-ldflags', flags.join(' '), '-o', exe, '.'],
    { env: { ...process.env, CGO_ENABLED: '0' } }
  )
);
if (release) {
  signer.sign('application');
  buildSetup(dist, version, setup);
  signer.sign('installer');
  signer.verify();
  copyFileSync(join(native, '.cache/runtime/mihomo-source.tar.gz'), join(output, sourceAsset(version)));
  copyFileSync(join(res, 'YouYu.json'), join(output, 'YouYu.json'));
} else if (!verify) verifyProduct(dist, version);
if (verify)
  run(exe, ['-verify-window'], {
    timeout: 90000,
    env: {
      ...process.env,
      YOUYU_VERIFY_HIBERNATE: command === 'hibernate' || process.env.YOUYU_VERIFY_HIBERNATE === '1' ? '1' : '0',
      YOUYU_MAIN_HIBERNATE_MS: '150'
    }
  });
if (command === 'run') run(exe, [], { windowsHide: false });
