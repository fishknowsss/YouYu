import { execFile, execFileSync } from 'node:child_process';
import { copyFileSync, existsSync, lstatSync, mkdirSync, mkdtempSync, readFileSync, renameSync, rmSync } from 'node:fs';
import { delimiter, join, resolve } from 'node:path';
import { promisify } from 'node:util';
import { inspectRuntime, runtimeFiles, verifiedRuntime } from '../native/mygo/product/runtime.mjs';

const root = resolve(import.meta.dirname, '..');
const native = join(root, 'native/mygo');
const runtime = join(native, '.cache/runtime');
const win = process.platform === 'win32';
const setup = process.argv[2] === 'setup';
const read = (path) => JSON.parse(readFileSync(join(root, path), 'utf8'));
const command = (bin, ...args) => execFileSync(bin, args, { cwd: native, encoding: 'utf8', windowsHide: true }).trim();
const problems = [];

function probe(label, check) {
  try {
    console.log(label, check());
  } catch (error) {
    problems.push(label + '  ' + error.message);
  }
}

// Only import the three pinned files from this repository's primary checkout.
// Never share writable directories or replace an existing development cache.
function seedRuntime() {
  if (process.env.CI || process.env.GITHUB_ACTIONS || existsSync(runtime)) return;
  const primary = command('git', 'worktree', 'list', '--porcelain', '-z').split('\0')[0];
  if (!primary.startsWith('worktree ')) return;
  const source = join(primary.slice(9), 'native/mygo/.cache/runtime');
  if (source === runtime || !existsSync(source)) return;
  mkdirSync(join(native, '.cache'), { recursive: true });
  const temp = mkdtempSync(runtime + '-');
  try {
    if (!lstatSync(source).isDirectory()) throw new Error('内核目录无效');
    for (const name of runtimeFiles) {
      const file = join(source, name);
      if (!lstatSync(file).isFile()) throw new Error('内核缓存文件无效 ' + name);
      copyFileSync(file, join(temp, name));
    }
    inspectRuntime(temp);
    renameSync(temp, runtime);
    console.log('已复制并核对本仓库的内核、构建记录和源码包');
  } catch (error) {
    console.warn('未复用本机内核', error.message);
  } finally {
    rmSync(temp, { recursive: true, force: true });
  }
}

for (const dir of win ? ['go', 'mingw64'] : ['go']) {
  const bin = join(root, '.cache', dir, 'bin');
  if (existsSync(bin)) process.env.PATH += delimiter + bin;
}
probe('Node', () => {
  if (process.versions.node.split('.')[0] !== '24') throw new Error('需要 Node.js 24，当前 ' + process.version);
  return process.version;
});
probe('Go', () => {
  const actual = command('go', 'env', 'GOVERSION');
  const required = readFileSync(join(native, 'go.mod'), 'utf8').match(/^go (\S+)/m)[1];
  const parts = (v) =>
    v
      .replace(/^go/, '')
      .split('.')
      .reduce((n, s) => n * 1000 + Number(s), 0);
  if (!(parts(actual) >= parts(required))) throw new Error('需要 Go ' + required + '，当前 ' + actual);
  return actual;
});
probe('Desktop', () => {
  if (win && process.arch === 'x64')
    return ['gcc', 'windres'].map((t) => command(t, '--version').split('\n')[0]).join(' / ');
  if (process.platform === 'darwin' && process.arch === 'arm64') return command('xcrun', '--find', 'swiftc');
  throw new Error('需要 Apple Silicon Mac 或 Windows x64');
});
if (setup && !problems.length) {
  const run = promisify(execFile);
  const jobs = [run('go', ['list', '-mod=readonly', '-deps', '-test', './...'], { cwd: native, windowsHide: true })];
  if (!existsSync(join(root, 'node_modules'))) {
    jobs.push(
      run(process.execPath, [process.env.npm_execpath, 'ci', '--prefer-offline', '--no-audit', '--no-fund'], {
        cwd: root,
        windowsHide: true
      })
    );
  }
  for (const job of await Promise.allSettled(jobs)) if (job.status === 'rejected') problems.push(job.reason.message);
  if (!problems.length) seedRuntime();
}
probe('npm', () => {
  const declared = read('package.json').devDependencies;
  const lock = read('package-lock.json').packages;
  const deps = [...new Set([...Object.keys(declared), ...Object.keys(lock[''].devDependencies)])];
  const missing = deps.filter((name) => {
    const path = 'node_modules/' + name;
    return (
      declared[name] !== lock[''].devDependencies[name] ||
      !existsSync(join(root, path, 'package.json')) ||
      read(path + '/package.json').version !== lock[path]?.version
    );
  });
  if (missing.length) throw new Error('请运行 npm ci，缺失或与锁文件不符  ' + missing.join(', '));
  return deps.length + ' 项直接依赖与锁文件一致';
});
try {
  console.log('Mihomo', verifiedRuntime(false).version);
} catch (error) {
  console.warn('桌面构建前需要 npm run build:core 和 npm run validate:mihomo', error.message);
}
if (problems.length) {
  console.error(problems.join('\n'));
  process.exitCode = 1;
}
