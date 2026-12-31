import { execFileSync } from 'node:child_process';
import { mkdtempSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { goTest } from './go-test.mjs';
import { verifiedRuntime } from '../native/mygo/product/runtime.mjs';

export async function testArchive(source, runPackages) {
  const work = mkdtempSync(join(tmpdir(), 'youyu-mihomo-tests-'));
  try {
    execFileSync('tar', ['-xzf', source, '-C', work]);
    const testDir = join(work, 'mihomo', 'test');
    const options = { cwd: testDir, stdio: 'inherit', env: { ...process.env, CGO_ENABLED: '0', GOWORK: 'off' } };
    await goTest(['-mod=readonly', '.'], ['TestYouYuDocker'], options);
    execFileSync(
      'go',
      ['test', '-mod=readonly', '-tags=integration', '-c', '-o', join(work, 'integration.test'), '.'],
      options
    );
    if (runPackages)
      await goTest(
        [
          '-tags',
          'with_gvisor',
          '-mod=readonly',
          '-trimpath',
          '-run',
          '^TestYouYu',
          './adapter/outboundgroup',
          './component/fakeip',
          './dns',
          './hub/route',
          './tunnel',
          './tunnel/statistic',
          './config'
        ],
        [
          'TestYouYuNetworkDNSFlush',
          'TestYouYuSystemTimeout',
          'TestYouYuInFlightAnswerAfterNetworkChange',
          'TestYouYuDirectSystemPriority',
          'TestYouYuPersistentPairs',
          'TestYouYuActiveSessions',
          'TestYouYuUpdate',
          'TestYouYuAnyTLS',
          'TestYouYuAnyTLSPrefaceCancellation',
          'TestYouYuAnyTLSStreamClose',
          'TestYouYuAnyTLSImmediateDisconnect',
          'TestYouYuAnyTLSRapidReuse',
          'TestYouYuDialFailures',
          'TestYouYuMemory',
          'TestYouYuWireGuard',
          'TestYouYuPolicy'
        ],
        { cwd: join(work, 'mihomo'), env: options.env }
      );
  } finally {
    rmSync(work, { recursive: true, force: true });
  }
}

if (import.meta.main) {
  verifiedRuntime(false);
  await testArchive(resolve(import.meta.dirname, '../native/mygo/.cache/runtime/mihomo-source.tar.gz'), true);
}
