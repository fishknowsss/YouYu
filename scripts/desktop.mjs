import { execFile, execFileSync } from 'node:child_process';
import { promisify } from 'node:util';
import { appendFileSync, existsSync, mkdirSync, readdirSync, readFileSync } from 'node:fs';
import { delimiter, join, relative, resolve } from 'node:path';
import { goTest, testBinary } from './go-test.mjs';
import { runLocalTests, runNamedTest } from './local-go.mjs';
import { sha256, verifiedRuntime } from '../native/mygo/product/runtime.mjs';

const root = resolve(import.meta.dirname, '..');
const native = join(root, 'native/mygo');
const product = join(native, 'product');
const win = process.platform === 'win32' && process.arch === 'x64';
const mac = process.platform === 'darwin' && process.arch === 'arm64';
const productBinary = join(native, '.cache', win ? 'product.test.exe' : 'product.test');
const macTestFlags = [
  '-ldflags',
  '-X github.com/egoist/mygo.production=1 -X github.com/egoist/mygo.packageIdentifier=studio.youyu.mac.updatecheck'
];
const raceBinary = join(native, '.cache', win ? 'biz.test.exe' : 'biz.test');
const action = process.argv[2];
const ciWindow = action === 'check' && process.argv.includes('--ci');
if (ciWindow) {
  if (process.env.GITHUB_ACTIONS !== 'true') delete process.env.YOUYU_USE_BUILT;
  process.env.YOUYU_VERIFY_HIBERNATE = '1';
  process.env.YOUYU_VERIFY_DELIVERY = '1';
  process.env.YOUYU_VERIFY_EXPANDED = '1';
}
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

function checkMacWindow(flags) {
  run(join(native, '.cache/mac-check/YouYu.app/Contents/MacOS/YouYu'), ['-verify-window'], {
    timeout: 90000,
    env: { ...process.env, YOUYU_MAIN_HIBERNATE_MS: '150', ...flags }
  });
}

function testPayload() {
  return goTest(
    ['./internal/bundle'],
    ['TestIsolatedProductRoundTrip', ...(mac ? ['TestLegacyMacRequiredPayload'] : [])],
    { env: { ...process.env, YOUYU_TEST_APP_DIR: win ? join(native, '.cache/windows') : app } }
  );
}

function testMacInstallation(...cases) {
  if (!mac || !existsSync(macBin)) throw new Error('未找到本机 Mac 应用');
  const filter = '^(' + cases.join('|') + ')$';
  const env = { ...process.env, YOUYU_TEST_APP_DIR: app };
  if (process.env.GITHUB_WORKFLOW === 'Validate' && ['mac-install', 'mac-checks'].includes(action))
    return testBinary(productBinary, '-test.run=' + filter, cases, '.', env);
  return goTest([...macTestFlags, '-run', filter, '.'], cases, { env });
}

function findYouyuCheckPackages() {
  const testDirs = new Set();
  const buildDirs = new Set();
  const walk = (dir) => {
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      if (entry.name.startsWith('.') || entry.name === 'testdata' || entry.name === 'vendor') continue;
      const full = join(dir, entry.name);
      if (entry.isDirectory()) {
        walk(full);
        continue;
      }
      if (!entry.name.endsWith('.go')) continue;
      const head = readFileSync(full, 'utf8').slice(0, 256);
      if (!/^\/\/go:build\s+.*\byouyucheck\b/m.test(head)) continue;
      const rel = relative(native, dir).replaceAll('\\', '/');
      const pkg = rel ? './' + rel : '.';
      if (entry.name.endsWith('_test.go')) testDirs.add(pkg);
      else buildDirs.add(pkg);
    }
  };
  walk(native);
  return {
    testPackages: [...testDirs].sort(),
    buildOnlyPackages: [...buildDirs].filter((pkg) => !testDirs.has(pkg)).sort()
  };
}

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
  case 'ci-prepare': {
    if (process.env.GITHUB_WORKFLOW !== 'Validate') throw new Error('仅支持 Validate');
    const lane = process.env.LANE;
    const prepare = [];
    const cold = process.env.COLD === 'true';
    // Go builds this tool on demand. Resolve it once before launching parallel test binaries.
    const eventTool = () => go('tool', '-n', 'test2json');
    mkdirSync(join(native, '.cache'), { recursive: true });
    // Run clock-sensitive probes alone. The core job and this step share the same checkout.
    if (lane === 'core') {
      await goTest(
        ['-race', './internal/update'],
        ['TestPreviouslyFastDirectCanYieldToProxy', 'TestCheckTraceSameTick']
      );
      prepare.push(
        promisify(execFile)('go', ['test', '-race', '-c', '-o', raceBinary, './internal/biz'], {
          cwd: native,
          windowsHide: true
        }),
        goTest(['-race', './internal/delta'], ['TestContentRoundTrip', 'TestInstructionsCannotReadOutsideBase'])
      );
    }
    if (cold) {
      // Prepare the actual compiler caches while this runner waits for the kernel.
      const compile = (...tags) =>
        promisify(execFile)('go', ['build', ...tags, './...'], {
          cwd: native,
          windowsHide: true,
          env: win && !tags.includes('-race') ? { ...process.env, CGO_ENABLED: '0' } : process.env
        });
      prepare.push(
        compile().then(() => {
          if (lane === 'core') {
            const race = compile('-race');
            eventTool();
            return race;
          }
          if (lane === 'window' || (mac && lane === 'product')) return compile('-tags', 'youyucheck');
        })
      );
      if (mac) {
        const { buildPlatform } = await import('../native/mygo/product/platform-build.mjs');
        buildPlatform(join(native, '.cache/youyu-platform'), true);
      }
    }
    await Promise.all(prepare);
    const productTest =
      (lane === 'product' && (win || process.env.YOUYU_FULL_CHECK === 'true')) || (mac && lane === 'window');
    const installTest = win && lane === 'dist';
    if (productTest || installTest)
      go('test', '-c', '-o', productBinary, ...(mac ? macTestFlags : []), installTest ? './internal/install' : '.');
    if (productTest || installTest || (lane === 'core' && !cold)) eventTool();
    if (lane === 'core' && process.env.GITHUB_OUTPUT) appendFileSync(process.env.GITHUB_OUTPUT, 'race=passed\n');
    break;
  }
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
  case 'mac-install':
    await testMacInstallation('TestMacInstallLifecycle');
    break;
  case 'mac-dist':
    if (!mac || !process.env.YOUYU_TEST_MAC_DIST || !process.env.YOUYU_TEST_MAC_VERSION)
      throw new Error('缺少 Mac 分发包');
    await goTest(['-run', '^TestMacDistribution$', '.'], ['TestMacDistribution']);
    break;
  case 'uninstall':
    if (!win || process.env.GITHUB_WORKFLOW !== 'Validate') throw new Error('仅在 Windows Validate 验收卸载');
    process.env.YOUYU_CLEANUP_BOUNDARY = '1';
    await goTest(
      ['-run', 'TestRetiringMappedImage|TestCleanup', './internal/install'],
      [
        'TestRetiringMappedImage',
        'TestCleanupIsolation',
        'TestCleanupStageSafeguards',
        'TestCleanupUpdateOwnership',
        'TestCleanupStartupRefusesBusyAndUnregistered'
      ]
    );
    break;
  case 'mac-checks': {
    if (!mac || !built || process.env.GITHUB_ACTIONS !== 'true') throw new Error('需要托管 Mac 窗口验收构建');
    script('package', '--check');
    run('/usr/bin/codesign', ['--verify', '--deep', '--strict', join(native, '.cache/mac-check/YouYu.app')]);
    const full = process.env.YOUYU_FULL_CHECK === 'true';
    // Exercise cold WebKit before the 4096-node fixture and appearance captures.
    const checks = [{ YOUYU_VERIFY_APPEARANCE: '1', YOUYU_VERIFY_LARGE_NODES: full ? '1' : '0' }];
    if (full) checks.unshift({ YOUYU_VERIFY_HIBERNATE: '1' });
    for (const flags of checks) {
      try {
        checkMacWindow(flags);
      } catch (error) {
        console.error(error);
        process.exitCode = 1;
      }
    }
    // Only the isolated media copy opens windows, after GUI sampling has ended.
    const product = [testPayload()];
    if (full) product.push(testMacInstallation('TestMacDistribution'));
    try {
      script('check');
    } finally {
      await Promise.all(product);
    }
    break;
  }
  case 'check':
  case 'hibernate':
    if (ciWindow && !built) {
      script('native-theme', '--check');
      script('native-vectors', '--check');
      script('native-terrain', '--check');
      script('native-sprites', '--check');
    }
    if (ciWindow && process.env.GITHUB_ACTIONS !== 'true')
      await goTest(
        ['-run', 'Migrat|LegacyHiddenPet|Settings', './internal/biz'],
        [
          'TestLegacyHiddenPetMigratesToDesktopPetDisabled',
          'TestSettingsV6ToV7MigrationAndExtendedPreferences',
          'TestSettingsStoreNormalizationAndPersistence'
        ]
      );
    if (win) script('windows', action);
    else {
      script('package', '--check');
      checkMacWindow({ YOUYU_VERIFY_HIBERNATE: hibernate ? '1' : '0' });
    }
    break;
  case 'vet':
    go('run', '../../scripts/check-native-paths.go');
    go('vet', './...');
    go('vet', '-tags', 'youyucheck', './...');
    break;
  case 'published-install':
  case 'published-uninstall':
  case 'published-legacy': {
    if (!win || process.env.RUNNER_ENVIRONMENT !== 'github-hosted' || process.env.YOUYU_CI_STANDARD_USER !== '1')
      throw new Error('需要托管 Windows 普通用户');
    const required =
      action === 'published-install'
        ? [
            ...['native', 'webview'].flatMap((mode) =>
              ['same', 'upgrade'].map((step) => `TestWindowsInstallLifecycle/${mode}/${step}`)
            ),
            'TestWindowsStartupTray'
          ]
        : [action === 'published-legacy' ? 'TestLegacyResidue' : 'TestRealUninstall'];
    const filter = '^(' + [...new Set(required.map((s) => s.split('/')[0]))].join('|') + ')$';
    await goTest(['-timeout=4m', '-run', filter, './internal/install'], required);
    break;
  }
  case 'install': {
    if (!win) throw new Error('此项使用 Windows 原生安装器');
    // Distribution tests supply an installer. Compare its payload with
    // the release directory from this build, never the development tree.
    process.env.YOUYU_TEST_APP_DIR = join(
      native,
      process.env.YOUYU_TEST_SETUP ? '.cache/windows-release' : '.cache/windows'
    );
    const filter = '^TestWindows(InstallLifecycle|StartupTray)$';
    const required = [
      'TestWindowsInstallLifecycle/native',
      'TestWindowsInstallLifecycle/webview',
      ...(process.env.GITHUB_ACTIONS === 'true' ? ['TestWindowsStartupTray'] : [])
    ];
    if (process.env.GITHUB_WORKFLOW === 'Validate' && process.env.LANE === 'dist')
      await testBinary(productBinary, '-test.run=' + filter, required, 'internal/install');
    else await goTest(['-run', filter, './internal/install'], required);
    break;
  }
  case 'payload':
    await testPayload();
    break;
  case 'ci-race':
  case 'ci-tagged':
  case 'test':
  case 'race':
  case 'coverage':
  case 'product': {
    const split = action === 'ci-race' || action === 'ci-tagged';
    if (split && !(built && process.env.GITHUB_WORKFLOW === 'Validate')) throw new Error('需要本次 Validate 构建');
    if ((action === 'product' && !built) || action === 'race') build();
    const race = action === 'race' || split;
    if (race) process.env.YOUYU_ART_ROOT = join(resources, 'web');
    const cachedCore = join(resources, win ? 'mihomo.exe' : 'mihomo');
    if (race || existsSync(cachedCore)) {
      let coreFresh = false;
      try {
        const expected = verifiedRuntime(false);
        const recorded = JSON.parse(readFileSync(join(resources, 'YouYu.json'), 'utf8'));
        // Ad hoc signing changes the packaged Mach-O digest.
        const original = JSON.parse(readFileSync(join(resources, 'Mihomo-source.json'), 'utf8'));
        coreFresh =
          original.binarySha256 === expected.binarySha256 &&
          recorded.sourceSha256 === expected.correspondingSourceSha256 &&
          recorded.coreSha256 === sha256(cachedCore) &&
          (mac || recorded.coreSha256 === expected.binarySha256);
      } catch (error) {
        if (race) throw error;
      }
      if (coreFresh) {
        process.env.YOUYU_MIHOMO_DIR = resources;
      } else {
        if (race) throw new Error('竞态检查必须使用本次打包的已验证内核');
        console.warn(
          '[youyu] 跳过过期缓存内核（与当前内核源码或 manifest 不符）；如需运行含活核单测，请先执行 npm run build:core && npm run build'
        );
      }
    }
    if (action === 'product') {
      if (win) {
        process.env.YOUYU_RUN_PRODUCT = '1';
        const modes = ['manual', 'login', 'hidden'];
        if (process.env.GITHUB_WORKFLOW === 'Validate' || process.env.YOUYU_SAMPLE_PET === '1') modes.push('pet');
        const required = ['native', 'webview'].flatMap((renderer) =>
          modes.map((mode) => `TestWindowsProductProcess/${renderer}/${mode}`)
        );
        if (process.env.GITHUB_WORKFLOW === 'Validate' && process.env.LANE === 'product')
          await testBinary(productBinary, '-test.run=^TestWindowsProductProcess$', required);
        else await goTest(['-run', '^TestWindowsProductProcess$', '.'], required);
      } else {
        if (!existsSync(macBin)) throw new Error('未找到本机应用');
        if (!built) script('package', '--check');
        script('check');
        const tests = ['TestMacInstallLifecycle'];
        if (process.env.YOUYU_SKIP_TEMP_MAC_DIST !== '1') tests.push('TestMacDistribution');
        await testMacInstallation(...tests);
      }
      break;
    }
    if (action === 'test' && process.argv[3] === '--case') {
      await runNamedTest(process.argv.slice(4));
      break;
    }
    if (
      action === 'test' &&
      process.argv.includes('--parallel') &&
      !process.env.GITHUB_ACTIONS &&
      process.env.YOUYU_TEST_COVERAGE !== '1' &&
      (!process.env.GOFLAGS || process.env.GOFLAGS === '-count=1')
    ) {
      await runLocalTests(findYouyuCheckPackages());
      break;
    }
    if (action === 'ci-race') {
      const continuity = [
        'TestLiveProxyPortReuseAndConflict',
        'TestLiveSlowProxyHandshake/HTTPS',
        'TestLiveSlowProxyHandshake/WSS',
        'TestLiveQualityHistoryAndAISettings',
        'TestLiveFinalSessionRecovery',
        'TestLiveMissedTunnelHandoff',
        'TestLiveDirectTunnelMissedNotification',
        'TestLiveDNSAndServiceHandoff',
        'TestLiveWindowsLoginHandoff',
        'TestAutoBatchObsoleteConfirmations'
      ];
      if (win)
        continuity.push(
          'TestWindowsUplinkAddressChanges',
          'TestWindowsNetworkChangeBurst',
          'TestWindowsNetworkChangeAfterDeadline',
          'TestWindowsMissedNetworkNotification',
          'TestWindowsUplinkSelection',
          'TestWindowsEndSessionSlowTunnel',
          'TestWindowsProxyRecoveryWithoutWebView',
          'TestWindowsRecoverySharingViolation',
          'TestWindowsPersistentRecoveryLock',
          'TestWindowsSubscriptionPAC'
        );
      const platformChecks = ['TestPlanBeforeInspectRunsUnderLockAndRollsBack'];
      if (win)
        platformChecks.push(
          'TestLANDeviceContinuity',
          'TestDiscoveryRouteOwnership',
          'TestRestrictedRelayConfiguration',
          'TestWindowsCorePortOwnershipAndRelaySyntax'
        );
      const packages = run(
        'go',
        ['list', '-race', './internal/update', './internal/biz', './internal/delta', './...'],
        {
          encoding: 'utf8',
          stdio: ['ignore', 'pipe', 'inherit']
        }
      )
        .trim()
        .split(/\s+/);
      const update = packages.shift();
      if (!update.endsWith('/internal/update') || !packages.length) throw new Error('竞态测试包清单异常');
      if (process.env.YOUYU_EARLY_RACE === 'passed') {
        const biz = packages.shift();
        const delta = packages.shift();
        if (!biz?.endsWith('/internal/biz') || !delta?.endsWith('/internal/delta') || !packages.length)
          throw new Error('缺少业务竞态测试包');
        const long = ['TestLiveReleaseRecovery', 'TestLiveRouteRecovery', 'TestPortableBackup'];
        const filter = '^(' + long.join('|') + ')$';
        await Promise.all([
          testBinary(raceBinary, '-test.run=' + filter, long, 'internal/biz'),
          testBinary(raceBinary, '-test.skip=' + filter, ['TestLiveAutomaticChoice', ...continuity], 'internal/biz'),
          goTest(['-race', ...packages], platformChecks)
        ]);
      } else {
        await goTest(['-race', update], ['TestPreviouslyFastDirectCanYieldToProxy', 'TestCheckTraceSameTick']);
        await goTest(
          ['-race', ...packages],
          ['TestLiveReleaseRecovery', 'TestLiveRouteRecovery', ...continuity, ...platformChecks]
        );
      }
    } else if (action !== 'ci-tagged') {
      const opts = ['test', '-count=1'];
      if (race) opts.push('-race');
      if (process.env.YOUYU_TEST_VERBOSE === '1') opts.push('-v');
      if (action === 'coverage' || (action === 'test' && process.env.YOUYU_TEST_COVERAGE === '1')) {
        mkdirSync(join(root, 'coverage'), { recursive: true });
        opts.push('-coverprofile=' + join(root, 'coverage/desktop.out'));
      }
      go(...opts, './...');
    }
    if (action === 'test' || action === 'race' || action === 'ci-tagged') {
      const { testPackages, buildOnlyPackages } = findYouyuCheckPackages();
      if (action === 'ci-tagged')
        await goTest(['-tags', 'youyucheck', ...testPackages], ['TestFirstPaintConfirmation', 'TestNativeDeadline']);
      else if (testPackages.length > 0) go('test', '-tags', 'youyucheck', '-count=1', ...testPackages);
      if (buildOnlyPackages.length > 0) go('build', '-tags', 'youyucheck', ...buildOnlyPackages);
    }
    break;
  }
  default:
    throw new Error('未知桌面命令');
}
