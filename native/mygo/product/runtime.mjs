import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { chmodSync, existsSync, readFileSync, statSync, writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';

const here = resolve(import.meta.dirname, '..');
const root = resolve(here, '../..');
const win = process.platform === 'win32';
const recipe = join(import.meta.dirname, 'build-mihomo-lean.mjs');
const bin = join(here, '.cache/runtime', win ? 'mihomo-lean.exe' : 'mihomo-lean');
const sourceBundle = join(here, '.cache/runtime/mihomo-source.tar.gz');
const meta = join(here, '.cache/runtime/mihomo-lean.json');
const manifest = JSON.parse(readFileSync(join(root, 'resources/mihomo/manifest.json'), 'utf8'));
const sha256 = (path) => createHash('sha256').update(readFileSync(path)).digest('hex');

export function verifiedRuntime() {
  if (!(win && process.arch === 'x64') && !(process.platform === 'darwin' && process.arch === 'arm64'))
    throw new Error('需要 Windows x64 或 Apple Silicon Mac');
  if (!existsSync(bin) || !existsSync(meta) || !existsSync(sourceBundle)) {
    execFileSync(process.execPath, [recipe], { cwd: root, stdio: 'inherit', windowsHide: true });
  }
  const m = JSON.parse(readFileSync(meta, 'utf8'));
  const expected = win ? 'windows-x64-lean-no-gvisor' : 'mac-arm64-lean-no-gvisor';
  if (
    m.version !== manifest.version ||
    m.tagCommit !== manifest.tagCommit ||
    m.sourceArchiveSha256 !== manifest.sourceArchive.sha256 ||
    m.buildProfile !== expected ||
    m.recipeSha256 !== sha256(recipe) ||
    m.correspondingSourceSize !== statSync(sourceBundle).size ||
    m.correspondingSourceSha256 !== sha256(sourceBundle) ||
    m.binarySize !== statSync(bin).size ||
    m.binarySha256 !== sha256(bin) ||
    !m.versionOutput.startsWith('Mihomo Meta v' + m.version + (win ? ' windows amd64 ' : ' darwin arm64 '))
  ) {
    throw new Error('精简内核与源码、平台或构建记录不符，请先重建内核');
  }
  return m;
}

// Go's module cache can be read-only. Preserve bytes without carrying
// its read-only attribute into the next Windows development build.
function copyRuntimeFile(source, target) {
  if (win && existsSync(target)) chmodSync(target, 0o644);
  writeFileSync(target, readFileSync(source));
}

export function stageRuntime(resources) {
  const m = verifiedRuntime();
  const target = join(resources, win ? 'mihomo.exe' : 'mihomo');
  copyRuntimeFile(bin, target);
  if (!win) chmodSync(target, 0o755);
  if (sha256(target) !== m.binarySha256) throw new Error('内核复制校验失败');
  for (const [source, name] of [
    [meta, 'Mihomo-source.json'],
    [join(root, 'resources/mihomo/LICENSE-GPL-3.0.txt'), 'Mihomo-LICENSE.txt'],
    [join(root, 'src/renderer/desktop/liquid-glass/LICENSE'), 'Liquid-Glass-UI-LICENSE.txt'],
    [join(root, 'LICENSE'), 'YouYu-LICENSE.txt'],
    [join(root, 'THIRD-PARTY-NOTICES.txt'), 'THIRD-PARTY-NOTICES.txt'],
    [join(root, 'resources/traffic-api-url.txt'), 'traffic-api-url.txt']
  ])
    copyRuntimeFile(source, join(resources, name));
  const go = (...args) => execFileSync('go', args, { cwd: here, windowsHide: true, encoding: 'utf8' }).trim();
  for (const name of [
    'github.com/egoist/mygo',
    'github.com/ebitengine/purego',
    'golang.org/x/net',
    'golang.org/x/sys',
    'golang.org/x/text',
    'gopkg.in/yaml.v3'
  ]) {
    copyRuntimeFile(
      join(go('list', '-m', '-f', '{{.Dir}}', name), 'LICENSE'),
      join(resources, name.split('/').at(-1) + '-LICENSE.txt')
    );
  }
  copyRuntimeFile(join(go('env', 'GOROOT'), 'LICENSE'), join(resources, 'Go-LICENSE.txt'));
  return m;
}

export function recordProduct(resources, version, runtime) {
  const target = win ? 'windows-x64' : 'mac-arm64';
  const coreSha256 = sha256(join(resources, win ? 'mihomo.exe' : 'mihomo'));
  const sourceSha256 = runtime.correspondingSourceSha256;
  writeFileSync(
    join(resources, 'YouYu.json'),
    JSON.stringify({ schema: 2, name: 'YouYu', version, target, coreSha256, sourceSha256 }, null, 2) + '\n'
  );
  return coreSha256;
}

export function verifyProduct(directory, version, archive) {
  const target = win ? 'windows-x64' : 'mac-arm64';
  const args = ['run', '-mod=readonly', './cmd/payload', '-dir', directory, '-target', target, '-version', version];
  if (archive) args.push('-out', archive);
  execFileSync('go', args, { cwd: here, stdio: 'inherit', windowsHide: true });
}
