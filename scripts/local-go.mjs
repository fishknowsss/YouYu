import { execFile } from 'node:child_process';
import { mkdtemp, rm } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { promisify } from 'node:util';
import { goTest, testBinary } from './go-test.mjs';

const cwd = resolve(import.meta.dirname, '../native/mygo');
const go = (...args) => promisify(execFile)('go', args, { cwd, windowsHide: true });

async function finish(tasks) {
  const results = await Promise.allSettled(tasks);
  const errors = results.filter((r) => r.status === 'rejected').map((r) => r.reason);
  if (errors.length) throw new AggregateError(errors, '本机 Go 检查失败');
  return results.map((r) => r.value);
}

// Start the real five-second watchdog while the sequential settings tests run.
// Both halves execute the same binary, with opposite filters and their own pass evidence.
async function business() {
  const dir = await mkdtemp(join(tmpdir(), 'youyu-biz-'));
  try {
    const binary = join(dir, process.platform === 'win32' ? 'biz.test.exe' : 'biz.test');
    await go('test', '-c', '-o', binary, './internal/biz');
    const early = ['TestMacTunnelMonitorRestoresWithoutWindow', 'TestTrafficSlowFinalSample', 'TestPortableBackup'];
    if (process.platform === 'darwin') early.push('TestDarwinPlatformSwiftNetworksetupAndIsolatedChecks');
    if (process.env.YOUYU_MIHOMO_DIR) early.push('TestLiveReleaseRecovery', 'TestLiveRouteRecovery');
    const filter = '^(' + early.join('|') + ')$';
    return await finish([
      testBinary(binary, '-test.run=' + filter, early, 'internal/biz'),
      testBinary(binary, '-test.skip=' + filter, ['TestPureLocalPreferencesDoNotBlockOnLifecycleLock'], 'internal/biz')
    ]);
  } finally {
    await rm(dir, { recursive: true, force: true });
  }
}

export async function runLocalTests({ testPackages, buildOnlyPackages }) {
  const { stdout } = await go('list', './internal/biz', './...');
  const [biz, ...packages] = stdout.trim().split(/\s+/);
  if (!biz.endsWith('/internal/biz') || !packages.length || packages.includes(biz)) throw new Error('Go 包清单异常');
  console.log('Mihomo:', process.env.YOUYU_MIHOMO_DIR ? 'packaged' : 'unavailable (live tests skipped)');
  const [halves, standard, tagged] = await finish([
    business(),
    goTest(packages, []),
    goTest(['-tags', 'youyucheck', ...testPackages], ['TestFirstPaintConfirmation', 'TestNativeDeadline']),
    ...(buildOnlyPackages.length ? [go('build', '-tags', 'youyucheck', ...buildOnlyPackages)] : [])
  ]);
  const stats = [...halves, standard, tagged];
  const total = (key) => stats.reduce((sum, result) => sum + result[key], 0);
  const slow = stats.sort((a, b) => b.seconds - a.seconds)[0];
  console.log(
    'Go cases:',
    total('passed'),
    'passed,',
    total('skipped'),
    'skipped, slowest',
    slow.slowest,
    slow.seconds + 's'
  );
}

export function runNamedTest(args) {
  const [pkg, name, option] = args;
  if (
    args.length < 2 ||
    args.length > 3 ||
    (option !== undefined && option !== '--tagged') ||
    !/^(\.|\.\/(?:internal|cmd)(?:\/[\w-]+)+)$/.test(pkg) ||
    !/^Test\w+(?:\/[^/\r\n]+)*$/.test(name)
  ) {
    throw new Error('用法 npm run test:case -- ./internal/biz TestName[/subtest] [--tagged]');
  }
  const filter = name
    .split('/')
    .map((part) => '^' + RegExp.escape(part) + '$')
    .join('/');
  return goTest([...(option ? ['-tags', 'youyucheck'] : []), '-run', filter, pkg], [name]);
}
