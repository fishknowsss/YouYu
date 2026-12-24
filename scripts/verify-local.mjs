import { spawn } from 'node:child_process';
import { existsSync, mkdirSync, mkdtempSync, readdirSync, rmSync } from 'node:fs';
import { availableParallelism, tmpdir } from 'node:os';
import { delimiter, join, resolve } from 'node:path';

const root = resolve(import.meta.dirname, '..');
const native = join(root, 'native/mygo');
const cacheDir = join(root, 'node_modules/.cache/youyu-check');
const full = process.argv.includes('--full');
const ciChecks = process.argv.includes('--ci-checks');
const corePreflight = process.argv.includes('--core-preflight');
const noCache = ciChecks || corePreflight || process.argv.includes('--no-cache');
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

const workerTests = ['cloudflare/youyu-traffic/test', 'cloudflare/youyu-download/test'].flatMap((dir) =>
  readdirSync(join(root, dir))
    .filter((name) => name.endsWith('.test.mjs'))
    .sort()
    .map((name) => `${dir}/${name}`)
);

const startedAll = performance.now();

async function runPool(factories, limit) {
  const queue = [...factories];
  const out = [];
  const workers = Array.from({ length: Math.min(limit, queue.length) }, async () => {
    while (queue.length > 0) {
      const next = queue.shift();
      if (next) out.push(await next());
    }
  });
  await Promise.all(workers);
  return out;
}

const taskFactories = [];
if (corePreflight) {
  taskFactories.push(
    () => runTask('vet', process.execPath, [join(root, 'scripts/desktop.mjs'), 'vet']),
    () => runTask('validate:mihomo', process.execPath, [join(root, 'scripts/desktop.mjs'), 'validate'])
  );
  if (process.env.YOUYU_TEST_CACHED_SOURCE === 'true') {
    taskFactories.push(() =>
      runTask('release:network:preflight', process.execPath, [
        join(root, 'scripts/verify-remote-release.mjs'),
        '--preflight'
      ])
    );
  }
} else {
  taskFactories.push(
    () => runTask('vitest', bin('vitest'), ['run', '--config', 'scripts/vitest.config.ts']),
    () => runTask('lint', bin('eslint'), eslintArgs),
    () => runTask('typecheck', bin('tsc'), tscArgs),
    () => runTask('format:check', bin('prettier'), prettierArgs),
    () =>
      runTask('test:worker', process.execPath, [
        '--import',
        'tsx',
        '--import',
        './cloudflare/youyu-traffic/test/textModuleHook.mjs',
        '--test',
        ...workerTests
      ]),
    () => runTask('typecheck:worker:traffic', bin('tsc'), ['-p', 'cloudflare/youyu-traffic/tsconfig.json']),
    () => runTask('typecheck:worker:admin', bin('tsc'), ['-p', 'cloudflare/youyu-traffic/tsconfig.admin.json']),
    () => runTask('typecheck:worker:download', bin('tsc'), ['-p', 'cloudflare/youyu-download/tsconfig.json'])
  );

  if (ciChecks) {
    taskFactories.push(
      () =>
        runTask('build:worker:traffic', bin('wrangler'), [
          'deploy',
          '--config',
          'cloudflare/youyu-traffic/wrangler.toml',
          '--dry-run',
          '--outdir',
          'out/worker'
        ]),
      () =>
        runTask('build:worker:download', bin('wrangler'), [
          'deploy',
          '--config',
          'cloudflare/youyu-download/wrangler.toml',
          '--dry-run',
          '--outdir',
          'out/worker-download'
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
      execFileSync(process.execPath, ['scripts/sync-site-release.mjs', '--check'], { stdio: 'inherit' });`
      ])
    );
  }
}

const maxParallel = ciChecks ? Math.max(2, Math.min(3, availableParallelism())) : Math.max(2, availableParallelism());
const results = await runPool(taskFactories, maxParallel);
const totalMs = performance.now() - startedAll;

for (const item of results.sort((a, b) => b.ms - a.ms)) {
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
