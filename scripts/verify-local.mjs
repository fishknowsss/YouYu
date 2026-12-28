import { spawn } from 'node:child_process';
import { existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { delimiter, join, resolve } from 'node:path';

import { runPool } from './check-pool.mjs';
import { desktopFiles } from './desktop-release.mjs';

const root = resolve(import.meta.dirname, '..');
const native = join(root, 'native/mygo');
const cacheDir = join(root, 'node_modules/.cache/youyu-check');
const full = process.argv.includes('--full');
const ciChecks = process.argv.includes('--ci-checks');
const ciRuntime = process.argv.includes('--ci-runtime');
const corePreflight = process.argv.includes('--core-preflight');
const ciCore = process.argv.includes('--ci-core');
const ciDist = process.argv.includes('--ci-dist');
const ci = ciChecks || ciRuntime || corePreflight || ciCore || ciDist;
const noCache = ci || process.argv.includes('--no-cache');
const win = process.platform === 'win32';

if (!noCache) mkdirSync(cacheDir, { recursive: true });

const env = { ...process.env, WRANGLER_SEND_METRICS: 'false' };
for (const name of win ? ['go', 'mingw64'] : ['go']) {
  const binary = name === 'go' ? 'go' : 'gcc';
  const local = join(root, '.cache', name, 'bin');
  if (existsSync(join(local, binary + (win ? '.exe' : '')))) env.PATH = (env.PATH || '') + delimiter + local;
}

const bin = (name) => join(root, 'node_modules/.bin', win ? name + '.cmd' : name);

function runTask(name, program, args, options = {}) {
  const started = performance.now();
  return new Promise((resolveTask) => {
    const child = spawn(program, args, {
      cwd: options.cwd || root,
      env: options.env ? { ...env, ...options.env } : env,
      stdio: ['ignore', 'pipe', 'pipe'],
      windowsHide: true,
      shell: win && program.endsWith('.cmd')
    });
    let output = '';
    child.stdout.on('data', (chunk) => {
      output += chunk.toString('utf8');
    });
    child.stderr.on('data', (chunk) => {
      output += chunk.toString('utf8');
    });
    child.once('error', (error) => {
      resolveTask({
        name,
        ok: false,
        ms: performance.now() - started,
        output: output + '\n' + (error.stack || error.message)
      });
    });
    child.once('close', (code) => {
      resolveTask({ name, ok: code === 0, ms: performance.now() - started, output });
    });
  });
}

async function runWindowsCrossCheck() {
  const started = performance.now();
  const dir = mkdtempSync(join(tmpdir(), 'youyu-win-cross-'));
  const crossEnv = { GOOS: 'windows', GOARCH: 'amd64', CGO_ENABLED: '0' };
  try {
    const steps = await Promise.all([
      runTask('win:test-c:biz', 'go', ['test', '-c', '-o', join(dir, 'biz.test.exe'), './internal/biz'], {
        cwd: native,
        env: crossEnv
      }),
      runTask('win:test-c:root', 'go', ['test', '-c', '-o', join(dir, 'mygo.test.exe'), '.'], {
        cwd: native,
        env: crossEnv
      }),
      runTask('win:vet', 'go', ['vet', './...'], { cwd: native, env: crossEnv })
    ]);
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

const tscArgs = ['--noEmit'];
if (!noCache) tscArgs.push('--incremental', '--tsBuildInfoFile', join(cacheDir, 'tsconfig.tsbuildinfo'));

const eslintArgs = ['--config', 'scripts/eslint.config.js', '.', '--max-warnings', '0'];
if (!noCache) eslintArgs.push('--cache', '--cache-location', join(cacheDir, 'eslintcache'));

const prettierArgs = ['--check', '.'];
if (!noCache) prettierArgs.push('--cache', '--cache-location', join(cacheDir, 'prettiercache'));

const workerTests = ['cloudflare/youyu-download/test', 'cloudflare/youyu-site/test'].flatMap((dir) =>
  readdirSync(join(root, dir))
    .filter((name) => name.endsWith('.test.mjs'))
    .sort()
    .map((name) => `${dir}/${name}`)
);

const startedAll = performance.now();

const taskFactories = [];
const desktop = (action, extra) => () =>
  runTask(action, process.execPath, ['scripts/desktop.mjs', action], { env: extra });
if (ciRuntime) {
  const token = env.GH_TOKEN;
  delete env.GH_TOKEN;
  taskFactories.push(desktop('core', { GH_TOKEN: token }));
  for (const dir of ['resources/mihomo/deps', 'native/mygo', 'resources/mihomo/deps/test'])
    taskFactories.push(() => runTask(dir, 'go', ['-C', dir, 'mod', 'download']));
} else if (ciCore) {
  const built = { YOUYU_USE_BUILT: '1', YOUYU_TEST_VERBOSE: '1' };
  taskFactories.push(desktop('ci-race', built));
  if (!win) taskFactories.push(desktop('mac-install'));
  taskFactories.push(desktop('payload'));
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
    taskFactories.push(
      () =>
        runTask('dmg', 'go', ['test', '-count=1', '-v', '-run', '^TestMacDistribution$', '.'], {
          cwd: native,
          env: { YOUYU_TEST_MAC_DIST: dir, YOUYU_TEST_MAC_VERSION: version }
        }),
      () => runTask('tunnel', 'bash', ['scripts/prepare-mac-tunnel-test.sh'])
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
  if (env.VET_LANE !== 'dist') taskFactories.push(desktop('vet'));
  taskFactories.push(() =>
    runTask('validate:mihomo', process.execPath, [join(root, 'scripts/desktop.mjs'), 'validate'])
  );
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
  if (win) {
    taskFactories.push(() =>
      runTask(
        'uninstall',
        'go',
        ['test', '-count=1', '-v', '-run', 'TestRetiringMappedImage|TestCleanup', './internal/install'],
        { cwd: native, env: { YOUYU_CLEANUP_BOUNDARY: '1' } }
      )
    );
  }
} else {
  taskFactories.push(
    () =>
      runTask('vitest', bin('vitest'), [
        'run',
        '--config',
        'scripts/vitest.config.ts',
        ...(ciChecks ? ['--maxWorkers=2'] : [])
      ]),
    () => runTask('lint', bin('eslint'), eslintArgs),
    () => runTask('typecheck', bin('tsc'), tscArgs),
    () => runTask('format:check', bin('prettier'), prettierArgs),
    () => runTask('test:worker', process.execPath, ['--import', 'tsx', '--test', ...workerTests]),
    () => runTask('typecheck:worker', bin('tsc'), ['-p', 'cloudflare/tsconfig.json'])
  );

  if (ciChecks) {
    for (const name of ['download', 'site'])
      taskFactories.push(() =>
        runTask('build:worker:' + name, bin('wrangler'), [
          'deploy',
          '--config',
          'cloudflare/youyu-' + name + '/wrangler.toml',
          '--dry-run',
          '--outdir',
          'out/worker-' + name
        ])
      );
  } else {
    taskFactories.push(
      () => runTask('test:go', process.execPath, [join(root, 'scripts/desktop.mjs'), 'test']),
      () => runTask('vet', process.execPath, [join(root, 'scripts/desktop.mjs'), 'vet']),
      () => runWindowsCrossCheck()
    );
  }

  if (full) {
    taskFactories.push(() =>
      runTask('site:build+repo', process.execPath, [
        '-e',
        `import { execFileSync } from 'node:child_process';
      execFileSync(process.execPath, ['scripts/build-site.mjs'], { stdio: 'inherit' });
      execFileSync(process.execPath, ['scripts/validate-repository-hygiene.mjs'], { stdio: 'inherit' });
      execFileSync(process.execPath, ['scripts/sync-site-release.mjs', '--check'], { stdio: 'inherit' });
      execFileSync(process.execPath, ['scripts/release-phase.mjs','check'], { stdio: 'inherit' });`
      ])
    );
  }
}

const results = await runPool(taskFactories, ci);
const totalMs = performance.now() - startedAll;
if (
  ciCore &&
  results.every((item) => item.ok) &&
  !results.some((item) => item.name === 'ci-race' && item.output.includes('--- PASS: TestLiveReleaseRecovery ('))
)
  throw new Error('缺少独立回环恢复竞态测试的通过记录');

for (const item of results.sort((a, b) => b.ms - a.ms)) {
  if (item.ok && (ciCore || ciDist || ciRuntime || corePreflight)) console.log(item.output.trim());
  const icon = item.ok ? 'PASS' : 'FAIL';
  console.log(`${icon}  ${item.name.padEnd(26)} ${(item.ms / 1000).toFixed(2)}s`);
}

const failed = results.filter((item) => !item.ok);
if (failed.length > 0) {
  for (const item of failed) {
    console.error(`\n--- ${item.name} ---\n${item.output.trim()}`);
  }
  process.exitCode = 1;
} else {
  console.log(`\nAll ${results.length} checks passed in ${(totalMs / 1000).toFixed(2)}s`);
}
