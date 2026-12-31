import { spawn } from 'node:child_process';
import {
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  readdirSync,
  renameSync,
  rmSync,
  writeFileSync
} from 'node:fs';
import { availableParallelism, tmpdir } from 'node:os';
import { delimiter, join, resolve } from 'node:path';

import { contractTests, mergeCandidate, workerBuilds } from './check-scope.mjs';
import { localPlan } from './check-options.mjs';
import { runPool } from './check-pool.mjs';
import { goInputs, overlapGo } from './release-checks.mjs';
import { desktopFiles } from './desktop-release.mjs';
import { stageBrowserEvents } from '../native/mygo/product/webview.mjs';

const root = resolve(import.meta.dirname, '..');
const native = join(root, 'native/mygo');
const cacheDir = join(root, 'node_modules/.cache/youyu-check');
const ciChecks = process.argv.includes('--ci-checks');
const ciRuntime = process.argv.includes('--ci-runtime');
const corePreflight = process.argv.includes('--core-preflight');
const ciCore = process.argv.includes('--ci-core');
const ciDist = process.argv.includes('--ci-dist');
const ci = ciChecks || ciRuntime || corePreflight || ciCore || ciDist;
if (ci && process.argv.length !== 3) throw new Error('CI 检查不能与其他范围组合');
const awaitSite = process.argv.length === 3 && process.argv[2] === '--await-site';
const plan = ci ? undefined : localPlan(awaitSite ? [] : process.argv.slice(2), root);
const noCache = ci || plan.noCache;
if (plan) {
  if (plan.files) console.log('Changed:', plan.files.length, plan.files.join(', '));
  console.log('Local', plan.mode, noCache ? '(no tool caches)' : '(incremental)', plan.tasks.join(', '));
  if (plan.filters.length) console.log('Vitest:', plan.filters.join(', '));
  if (['changed', 'only'].includes(plan.mode)) console.log('局部反馈，提交前仍须执行完整检查');
  if (plan.plan) process.exit(0);
}
const candidate = plan?.mode === 'merge' ? mergeCandidate(root) : undefined;
const win = process.platform === 'win32';

if (!noCache) mkdirSync(cacheDir, { recursive: true });

const env = { ...process.env, WRANGLER_SEND_METRICS: 'false' };
if (candidate || awaitSite) {
  // Merge and release checks must not inherit a developer's Go test filter.
  env.GOFLAGS = '-count=1';
}
// A plain copy of process.env is case-sensitive, even on Windows.
const pathKey = (win && Object.keys(env).find((key) => key.toUpperCase() === 'PATH')) || 'PATH';
for (const name of win ? ['go', 'mingw64'] : ['go']) {
  const binary = name === 'go' ? 'go' : 'gcc';
  const local = join(root, '.cache', name, 'bin');
  if (existsSync(join(local, binary + (win ? '.exe' : '')))) env[pathKey] = (env[pathKey] || '') + delimiter + local;
}

const cli = {
  tsc: 'typescript/bin/tsc',
  eslint: 'eslint/bin/eslint.js',
  prettier: 'prettier/bin/prettier.cjs',
  vitest: 'vitest/vitest.mjs',
  wrangler: 'wrangler/bin/wrangler.js'
};
const tool = (name, program, args) =>
  runTask(name, process.execPath, [join(root, 'node_modules', cli[program]), ...args]);

function runTask(name, program, args, options = {}) {
  const started = performance.now();
  return new Promise((resolveTask) => {
    const child = spawn(program, args, {
      cwd: options.cwd || root,
      env: options.env ? { ...env, ...options.env } : env,
      stdio: ['ignore', 'pipe', 'pipe'],
      windowsHide: true,
      shell: false
    });
    let output = '';
    child.stdout.setEncoding('utf8').on('data', (chunk) => {
      output += chunk;
    });
    child.stderr.setEncoding('utf8').on('data', (chunk) => {
      output += chunk;
    });
    child.once('error', (error) => {
      resolveTask({
        name,
        ok: false,
        ms: performance.now() - started,
        output: output + '\n' + (error.stack || error.message)
      });
    });
    child.once('close', (code, signal) => {
      if (code !== 0) output += '\n' + (signal || 'exit ' + code);
      resolveTask({ name, ok: code === 0, ms: performance.now() - started, output });
    });
  });
}

async function runWindowsCrossCheck() {
  const started = performance.now();
  const dir = mkdtempSync(join(tmpdir(), 'youyu-win-cross-'));
  const crossEnv = { ...env, GOOS: 'windows', GOARCH: 'amd64', CGO_ENABLED: '0' };
  const go = (name, ...args) => runTask('win:' + name, 'go', args, { cwd: native, env: crossEnv });
  try {
    const modfile = stageBrowserEvents(dir, crossEnv);
    const steps = await Promise.all([
      go('test-c', 'test', '-c', '-o', dir, './internal/biz', '.'),
      go('vet', 'vet', './...'),
      go('vet:tagged', 'vet', '-tags', 'youyucheck', './...'),
      go('webview', 'build', modfile, '-trimpath', '-o', join(dir, 'webview.exe'), '.'),
      go('webview:vet', 'vet', modfile, '.', 'github.com/egoist/mygo', 'github.com/egoist/mygo/internal/windows')
    ]);
    for (const binary of ['biz.test.exe', 'mygo.test.exe', 'webview.exe']) {
      if (!existsSync(join(dir, binary))) steps.push({ name: 'win:cross', ok: false, output: '未生成 ' + binary });
    }
    const failed = steps.filter((s) => !s.ok);
    return {
      name: 'win:cross',
      ok: failed.length === 0,
      ms: performance.now() - started,
      output: failed.map((s) => `[${s.name}]\n${s.output}`).join('\n')
    };
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
}

const tscArgs = (worker) => {
  const args = worker ? ['-p', 'cloudflare/tsconfig.json'] : ['--noEmit'];
  if (!noCache)
    args.push(
      '--incremental',
      '--tsBuildInfoFile',
      join(cacheDir, worker ? 'worker.tsbuildinfo' : 'tsconfig.tsbuildinfo')
    );
  return args;
};

const eslintArgs = ['--config', 'scripts/eslint.config.js', '.', '--max-warnings', '0'];
if (!noCache)
  eslintArgs.push('--cache', '--cache-strategy', 'content', '--cache-location', join(cacheDir, 'eslintcache'));

const prettierArgs = ['--check', '.'];
if (!noCache)
  prettierArgs.push('--cache', '--cache-strategy', 'content', '--cache-location', join(cacheDir, 'prettiercache'));

function workerTests() {
  return ['cloudflare/youyu-download/test', 'cloudflare/youyu-site/test'].flatMap((dir) => {
    const tests = readdirSync(join(root, dir))
      .filter((name) => name.endsWith('.test.mjs'))
      .sort();
    if (!tests.length) throw new Error('缺少 Worker 测试 ' + dir);
    return tests.map((name) => dir + '/' + name);
  });
}

const startedAll = performance.now();

const taskFactories = [];
const desktop = (action, extra) => () =>
  runTask(action, process.execPath, ['scripts/desktop.mjs', action], { env: extra });
if (ciRuntime) {
  const token = env.GH_TOKEN;
  delete env.GH_TOKEN;
  taskFactories.push(desktop('core', { GH_TOKEN: token }));
  // Match the kernel's pure Go build. Limit compiler concurrency while modules download.
  taskFactories.push(() =>
    runTask('archive', 'go', ['-C', 'native/mygo', 'build', '-p=2', 'archive/tar', 'compress/gzip'], {
      env: { CGO_ENABLED: '0' }
    })
  );
  for (const dir of ['resources/mihomo/deps', 'native/mygo', 'resources/mihomo/deps/test'])
    taskFactories.push(() => runTask(dir, 'go', ['-C', dir, 'mod', 'download']));
} else if (ciCore) {
  const built = { YOUYU_USE_BUILT: '1', YOUYU_TEST_VERBOSE: '1' };
  taskFactories.push(desktop('ci-race', built));
  if (win) taskFactories.push(desktop('payload'));
  taskFactories.push(desktop('ci-tagged', built));
  if (!win)
    taskFactories.push(() =>
      runTask('networksetup', join(native, '.cache/mac/YouYu.app/Contents/Resources/youyu-platform'), [
        'verify-networksetup'
      ])
    );
} else if (ciDist) {
  const token = env.GH_TOKEN;
  delete env.GH_TOKEN;
  const version = JSON.parse(readFileSync(join(root, 'package.json'))).version;
  const target = win ? 'windows-x64' : 'mac-arm64';
  const dir = join(root, 'out/desktop', target);
  if (win) {
    const setup = join(dir, desktopFiles(version).files.find((f) => f.target === target).file);
    if (!existsSync(setup)) throw new Error('缺少待验收的 Windows 安装包');
    taskFactories.push(desktop('install', { YOUYU_TEST_SETUP: setup }));
  } else {
    taskFactories.push(desktop('mac-dist', { YOUYU_TEST_MAC_DIST: dir, YOUYU_TEST_MAC_VERSION: version }), () =>
      runTask('tunnel', 'bash', ['scripts/prepare-mac-tunnel-test.sh'])
    );
  }
  if (env.GITHUB_EVENT_NAME === 'workflow_dispatch') {
    taskFactories.push(() =>
      runTask('delta', process.execPath, ['scripts/update-deltas.mjs', target], { env: { GH_TOKEN: token } })
    );
  }
} else if (corePreflight) {
  const token = env.GH_TOKEN;
  delete env.GH_TOKEN;
  taskFactories.push(() =>
    runTask('test:mihomo-source', process.execPath, [join(root, 'scripts/test-mihomo-source.mjs')])
  );
  if (env.COLD !== 'true') taskFactories.push(desktop('vet'));
  if (process.env.YOUYU_TEST_CACHED_SOURCE === 'true') {
    taskFactories.push(() =>
      runTask(
        'release:network:preflight',
        process.execPath,
        [join(root, 'scripts/verify-remote-release.mjs'), '--preflight'],
        { env: { GH_TOKEN: token } }
      )
    );
  }
  // The installer mutex is session-wide, including for disposable destinations.
  if (win) taskFactories.push(desktop('uninstall'));
} else {
  const vitest = ['run', '--config', 'scripts/vitest.config.ts'];
  if (ciChecks) vitest.push('--maxWorkers=2');
  else if (plan.jobs) vitest.push('--maxWorkers=' + Math.min(plan.jobs, availableParallelism()));
  const node = (name, ...args) => runTask(name, process.execPath, args);
  const tasks = {
    doctor: () => node('doctor', 'scripts/dev-env.mjs'),
    'test:go': () => node('test:go', 'scripts/desktop.mjs', 'test', '--parallel'),
    vitest: () => tool('vitest', 'vitest', [...vitest, ...(plan?.filters ?? [])]),
    contracts: () => tool('contracts', 'vitest', [...vitest, ...contractTests]),
    lint: () => tool('lint', 'eslint', eslintArgs),
    typecheck: () => tool('typecheck', 'tsc', tscArgs(false)),
    'format:check': () => tool('format:check', 'prettier', prettierArgs),
    'test:worker': () => node('test:worker', '--import', 'tsx', '--test', ...workerTests()),
    'typecheck:worker': () => tool('typecheck:worker', 'tsc', tscArgs(true)),
    vet: () => node('vet', 'scripts/desktop.mjs', 'vet'),
    'win:cross': runWindowsCrossCheck,
    'site:verify': () => node('site:verify', 'scripts/build-site.mjs', '--check'),
    repo: () => node('repo', 'scripts/validate-repository-hygiene.mjs'),
    'site:check': async () => {
      const sync = await node('site:check', 'scripts/sync-site-release.mjs', '--check');
      if (!sync.ok) return sync;
      const phase = await node('site:check', 'scripts/release-phase.mjs', 'check');
      return { ...phase, ms: sync.ms + phase.ms, output: sync.output + phase.output };
    }
  };
  for (const name of workerBuilds) {
    const target = name.split(':').at(-1);
    tasks[name] = async () => {
      const dir = mkdtempSync(join(tmpdir(), 'youyu-worker-'));
      try {
        const result = await tool(name, 'wrangler', [
          'deploy',
          '--config',
          'cloudflare/youyu-' + target + '/wrangler.toml',
          '--dry-run',
          '--outdir',
          dir
        ]);
        if (result.ok && !readdirSync(dir).some((file) => file.endsWith('.js'))) {
          result.ok = false;
          result.output += '\n缺少 Worker 干构建产物';
        }
        return result;
      } finally {
        rmSync(dir, { recursive: true, force: true });
      }
    };
  }
  const selected = ciChecks
    ? ['vitest', 'lint', 'typecheck', 'format:check', 'test:worker', 'typecheck:worker', ...workerBuilds]
    : plan.tasks;
  if (awaitSite) {
    if (!selected.includes('test:go') || plan.mode !== 'fast') throw new Error('发布候选需要完整快速门禁');
    tasks['test:go'] = await overlapGo(tasks['test:go'], () => goInputs(root));
  }
  for (const name of selected) {
    if (!Object.hasOwn(tasks, name)) throw new Error('缺少检查 ' + name);
    taskFactories.push(async () => {
      const started = performance.now();
      let result;
      try {
        result = await tasks[name]();
      } catch (error) {
        result = { name, ok: false, ms: performance.now() - started, output: error.stack || error.message };
      }
      if (!ci) printResult(result);
      return result;
    });
  }
}

function printResult(item) {
  if (item.ok && (plan?.verbose || ciCore || ciDist || ciRuntime || corePreflight)) console.log(item.output.trim());
  const icon = item.ok ? 'PASS' : 'FAIL';
  console.log(`${icon}  ${item.name.padEnd(26)} ${(item.ms / 1000).toFixed(2)}s`);
  if (!item.ok) console.error(`\n--- ${item.name} ---\n${item.output.trim()}`);
  if (item.ok && !plan?.verbose && item.name === 'test:go') {
    for (const line of item.output.match(/^(?:Mihomo|Go cases): .+$/gm) ?? []) console.log(line);
  }
}

// Keep delta downloads and replay out of the fresh WebView2 installation handshake.
const results = await runPool(taskFactories, ci, ciDist && win ? 1 : plan?.jobs);
const totalMs = performance.now() - startedAll;

results.sort((a, b) => b.ms - a.ms);
if (ci) {
  for (const item of results) printResult(item);
} else {
  if (candidate) {
    const current = mergeCandidate(root);
    if (current.head !== candidate.head || current.main !== candidate.main) throw new Error('验证期间提交或主干已变化');
  }
  const report = {
    mode: plan.mode,
    incremental: !noCache,
    candidate,
    files: plan.files,
    filters: plan.filters,
    startedAt: new Date(Date.now() - totalMs).toISOString(),
    totalMs,
    checks: results.map(({ name, ok, ms }) => ({ name, ok, ms }))
  };
  const dir = join(root, '.cache', 'checks');
  mkdirSync(dir, { recursive: true });
  const file = join(dir, plan.mode + '.json');
  const tmp = file + '.' + process.pid;
  writeFileSync(tmp, JSON.stringify(report, null, 2) + '\n');
  renameSync(tmp, file);
  console.log('Slowest:', results[0].name, '| .cache/checks/' + plan.mode + '.json');
}

const failed = results.filter((item) => !item.ok);
if (failed.length > 0) {
  if (!ci) console.error('修复后局部复测  npm run check:fast -- --only ' + failed.map(({ name }) => name).join(','));
  process.exitCode = 1;
} else {
  if (candidate) console.log('Verified local candidate', candidate.head, 'on main', candidate.main);
  console.log(`\nAll ${results.length} checks passed in ${(totalMs / 1000).toFixed(2)}s`);
}
