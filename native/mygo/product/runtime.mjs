import { execFileSync, spawn } from 'node:child_process';
import { createHash } from 'node:crypto';
import {
  chmodSync,
  closeSync,
  copyFileSync,
  cpSync,
  mkdirSync,
  mkdtempSync,
  openSync,
  readdirSync,
  readSync,
  existsSync,
  readFileSync,
  renameSync,
  rmSync,
  statSync,
  writeFileSync
} from 'node:fs';
import { join, relative, resolve } from 'node:path';

const here = resolve(import.meta.dirname, '..');
const root = resolve(here, '../..');
const win = process.platform === 'win32';
const recipe = join(import.meta.dirname, 'build-mihomo-lean.mjs');
const runtime = join(here, '.cache/runtime');
export const runtimeFiles = [win ? 'mihomo-lean.exe' : 'mihomo-lean', 'mihomo-source.tar.gz', 'mihomo-lean.json'];
const [bin, sourceBundle, meta] = runtimeFiles.map((name) => join(runtime, name));
const manifest = JSON.parse(readFileSync(join(root, 'resources/mihomo/manifest.json'), 'utf8'));
export function sha256(path) {
  const hash = createHash('sha256');
  const chunk = Buffer.allocUnsafe(512 * 1024);
  const fd = openSync(path, 'r');
  try {
    let n;
    while ((n = readSync(fd, chunk, 0, chunk.length, null)) !== 0) hash.update(chunk.subarray(0, n));
    return hash.digest('hex');
  } finally {
    closeSync(fd);
  }
}

export function verifiedRuntime(buildIfMissing = true) {
  if (!(win && process.arch === 'x64') && !(process.platform === 'darwin' && process.arch === 'arm64'))
    throw new Error('需要 Windows x64 或 Apple Silicon Mac');
  if (!existsSync(bin) || !existsSync(meta) || !existsSync(sourceBundle)) {
    if (!buildIfMissing || process.env.GITHUB_WORKFLOW === 'Validate') throw new Error('内核缓存不完整');
    execFileSync(process.execPath, [recipe], { cwd: root, stdio: 'inherit', windowsHide: true });
  }
  return inspectRuntime(runtime);
}

export function inspectRuntime(directory) {
  const [bin, sourceBundle, meta] = runtimeFiles.map((name) => join(directory, name));
  const m = JSON.parse(readFileSync(meta, 'utf8'));
  const expected = win ? 'windows-x64-client-gvisor' : 'mac-arm64-client-gvisor';
  if (
    m.version !== manifest.version ||
    m.tagCommit !== manifest.tagCommit ||
    m.sourceArchiveSha256 !== manifest.sourceArchive.sha256 ||
    m.buildProfile !== expected ||
    manifest.buildTags?.length !== 1 ||
    manifest.buildTags[0] !== 'with_gvisor' ||
    m.buildTags?.length !== 1 ||
    m.buildTags[0] !== 'with_gvisor' ||
    m.prunedOutbounds?.length !== 0 ||
    m.recipeSha256 !== sha256(recipe) ||
    manifest.dependencyFiles.some(
      (name) => m.moduleSha256?.[name] !== sha256(join(root, 'resources/mihomo/deps', name))
    ) ||
    manifest.controllerSources.some(
      (name) => m.controllerSha256?.[name] !== sha256(join(root, 'resources/mihomo', name))
    ) ||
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

export function reuseValidationBuild(verify, release) {
  return (verify || release) && process.env.GITHUB_WORKFLOW === 'Validate' && process.env.YOUYU_USE_BUILT === '1';
}

export function allowLocalBuildCache(release) {
  if (process.env.YOUYU_NO_BUILD_CACHE === '1') return false;
  if (process.env.GITHUB_WORKFLOW === 'Build Desktop') return false;
  if (release && process.env.GITHUB_ACTIONS === 'true' && process.env.GITHUB_WORKFLOW !== 'Validate') return false;
  return true;
}

export function buildCacheDir() {
  const dir = join(here, '.cache/build-cache');
  mkdirSync(dir, { recursive: true });
  return dir;
}

export function hashPaths(extra, paths) {
  const hash = createHash('sha256');
  hash.update(JSON.stringify(extra));
  const files = [];
  const walk = (target) => {
    const stat = statSync(target);
    if (stat.isDirectory()) {
      for (const entry of readdirSync(target, { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
        if (entry.name === '.DS_Store') continue;
        walk(join(target, entry.name));
      }
      return;
    }
    files.push(target);
  };
  for (const p of paths) walk(p);
  for (const file of files) {
    hash.update('\0' + relative(root, file).replaceAll('\\', '/') + '\0');
    hash.update(readFileSync(file));
  }
  return hash.digest('hex');
}

function desktopWebCacheKey() {
  return hashPaths(
    {
      schema: 2,
      node: process.version,
      platform: process.platform,
      arch: process.arch,
      bundleWinFonts: process.platform === 'win32' || process.env.YOUYU_BUNDLE_WINDOWS_FONTS === '1'
    },
    [
      join(root, 'index.html'),
      join(root, 'package.json'),
      join(root, 'package-lock.json'),
      join(root, 'tsconfig.json'),
      join(here, 'internal/biz/connectivity.json'),
      join(here, 'internal/biz/region-catalog.json'),
      join(here, 'tsconfig.json'),
      join(here, 'vite.config.ts'),
      join(root, 'scripts/renderer-csp.ts'),
      join(root, 'src/renderer'),
      join(root, 'src/shared')
    ]
  ).slice(0, 24);
}

const ciRenderer = join(here, '.cache/ci-renderer');
const rendererReceipt = join(ciRenderer, 'receipt.json');

export async function prepareRenderer() {
  mkdirSync(join(here, '.cache'), { recursive: true });
  mkdirSync(ciRenderer);
  await compileWeb(ciRenderer, false, false);
  const receipt = rendererIdentity();
  writeFileSync(rendererReceipt, JSON.stringify(receipt), { flag: 'wx' });
  console.log('Built renderer', receipt.artifact, receipt.sha256);
}

function rendererIdentity() {
  const web = join(ciRenderer, 'web');
  if (!statSync(join(web, 'index.html')).isFile()) throw new Error('缺少桌面前端入口');
  return { artifact: process.env.WEB_ARTIFACT, sha256: hashPaths(desktopWebCacheKey(), [web]) };
}

export async function buildDesktopWeb(resources, verify, release) {
  const dest = join(resources, 'web');
  // Only Validate guarantees that the sibling build came from this checkout.
  if (reuseValidationBuild(verify, release)) {
    const built = join(here, '.cache', win ? 'windows/resources' : 'mac/YouYu.app/Contents/Resources', 'web');
    cpSync(built, dest, { recursive: true, errorOnExist: true, force: false });
    return;
  }
  if (process.env.GITHUB_WORKFLOW === 'Validate' && process.env.GITHUB_ACTIONS === 'true') {
    const expected = rendererIdentity();
    const receipt = JSON.parse(readFileSync(rendererReceipt, 'utf8'));
    if (!expected.artifact || receipt.artifact !== expected.artifact || receipt.sha256 !== expected.sha256)
      throw new Error('桌面前端与当前运行、平台或源码不一致');
    console.log('Verified renderer', expected.artifact, expected.sha256);
    cpSync(join(ciRenderer, 'web'), dest, { recursive: true, errorOnExist: true, force: false });
    return;
  }
  return compileWeb(resources, release, allowLocalBuildCache(release));
}

async function compileWeb(resources, release, useCache) {
  const dest = join(resources, 'web');
  const cachedDir = useCache ? join(buildCacheDir(), 'web-' + desktopWebCacheKey()) : '';
  if (useCache && existsSync(join(cachedDir, 'index.html'))) {
    rmSync(dest, { recursive: true, force: true });
    cpSync(cachedDir, dest, { recursive: true });
    return;
  }
  const run = (tool, ...args) =>
    new Promise((resolveRun, reject) => {
      const child = spawn(process.execPath, [join(root, 'node_modules', tool), ...args], {
        cwd: here,
        stdio: 'inherit',
        windowsHide: true
      });
      child.once('error', reject);
      child.once('close', (code, signal) => {
        if (code === 0) resolveRun();
        else reject(new Error(`${tool} 失败（${signal || code}）`));
      });
    });
  const tsArgs = ['-p', 'tsconfig.json'];
  if (useCache && !release && process.env.GITHUB_ACTIONS !== 'true') {
    tsArgs.push('--incremental', '--tsBuildInfoFile', join(buildCacheDir(), 'desktop.tsbuildinfo'));
  }
  const stage = mkdtempSync(join(resources, '.web-'));
  try {
    // Both children must exit before cleanup. Never publish a bundle that failed type checking.
    const results = await Promise.allSettled([
      run('typescript/bin/tsc', ...tsArgs),
      run('vite/bin/vite.js', 'build', '--config', 'vite.config.ts', '--outDir', stage)
    ]);
    for (const result of results) if (result.status === 'rejected') throw result.reason;
    rmSync(dest, { recursive: true, force: true });
    renameSync(stage, dest);
  } finally {
    rmSync(stage, { recursive: true, force: true });
  }
  if (useCache) {
    const tmp = mkdtempSync(join(buildCacheDir(), '.web-tmp-'));
    try {
      cpSync(dest, tmp, { recursive: true });
      if (!existsSync(cachedDir)) renameSync(tmp, cachedDir);
    } finally {
      rmSync(tmp, { recursive: true, force: true });
    }
  }
}

export function stageRuntime(resources) {
  const m = verifiedRuntime();
  const target = join(resources, win ? 'mihomo.exe' : 'mihomo');
  copyFileSync(bin, target);
  if (!win) chmodSync(target, 0o755);
  for (const [source, name] of [
    [meta, 'Mihomo-source.json'],
    [join(root, 'resources/mihomo/LICENSE-GPL-3.0.txt'), 'Mihomo-LICENSE.txt'],
    [join(root, 'LICENSE'), 'YouYu-LICENSE.txt'],
    [join(root, 'resources', 'THIRD-PARTY-NOTICES.txt'), 'THIRD-PARTY-NOTICES.txt'],
    [join(root, 'resources/traffic-api-url.txt'), 'traffic-api-url.txt']
  ])
    copyRuntimeFile(source, join(resources, name));
  const go = (...args) => execFileSync('go', args, { cwd: here, windowsHide: true, encoding: 'utf8' }).trim();
  const modules = [
    'github.com/egoist/mygo',
    'github.com/ebitengine/purego',
    'golang.org/x/image',
    'golang.org/x/net',
    'golang.org/x/sys',
    'golang.org/x/text',
    'gopkg.in/yaml.v3'
  ];
  const dirs = go('list', '-m', '-f', '{{.Path}}\t{{.Dir}}', ...modules).split(/\r?\n/);
  for (const row of dirs) {
    const [name, dir] = row.split('\t');
    copyRuntimeFile(join(dir, 'LICENSE'), join(resources, name.split('/').at(-1) + '-LICENSE.txt'));
  }
  copyRuntimeFile(join(go('env', 'GOROOT'), 'LICENSE'), join(resources, 'Go-LICENSE.txt'));
  writeFileSync(
    join(resources, 'Liquid-Glass-UI-LICENSE.txt'),
    'Liquid-Glass-UI 已于 YouYu 2.1.5 移除，此说明仅用于兼容 2.0.0–2.1.1 版 macOS 应用内更新。\n'
  );
  return m;
}

export function recordProduct(resources, version, runtime, signed = false) {
  const target = win ? 'windows-x64' : 'mac-arm64';
  // Unsigned copies are byte-identical. The bundle packer checks the staged bytes.
  const coreSha256 = !signed ? runtime.binarySha256 : sha256(join(resources, win ? 'mihomo.exe' : 'mihomo'));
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
