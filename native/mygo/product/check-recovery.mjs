import { execFileSync, spawn } from 'node:child_process';
import { once } from 'node:events';
import { createWriteStream } from 'node:fs';
import { mkdtemp, readFile, rm } from 'node:fs/promises';
import { homedir, tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { setTimeout as delay } from 'node:timers/promises';

const here = resolve(import.meta.dirname, '..');
const work = await mkdtemp(join(tmpdir(), 'youyu-recovery-'));
const app = join(work, 'YouYu.app');
const executable = join(app, 'Contents/MacOS/YouYu');
const env = { ...process.env, PATH: `${join(homedir(), '.local/bin')}:${process.env.PATH || ''}` };
try {
  execFileSync('/usr/bin/ditto', [resolve(here, '../../mac-builds/YouYu.app'), app]);
  const { version } = JSON.parse(await readFile(join(import.meta.dirname, '../../../package.json'), 'utf8'));
  execFileSync(
    'go',
    [
      'build','-tags','youyucheck',
      '-ldflags',
      '-X main.productVersion=' +
        version +
        ' -X main.recoveryFixture=1 -X github.com/egoist/mygo.production=1 -X github.com/egoist/mygo.packageIdentifier=studio.youyu.recoveryfixture',
      '-o',
      executable,
      '.'
    ],
    { cwd: here, env }
  );
  execFileSync('/usr/bin/plutil', [
    '-replace',
    'CFBundleIdentifier',
    '-string',
    'studio.youyu.recoveryfixture',
    join(app, 'Contents/Info.plist')
  ]);
  execFileSync('/usr/bin/codesign', ['--force', '--sign', '-', app], { stdio: 'ignore' });
  const log = join(work, 'window.log');
  const output = createWriteStream(log);
  await once(output, 'open');
  const child = spawn(executable, ['-verify-window'], {
    cwd: work,
    env: { ...env, YOUYU_RECOVERY_CHECK: work },
    stdio: ['ignore', output, output],
    timeout: 60000
  });
  const [code] = await once(child, 'exit');
  output.end();
  if (code !== 0) throw new Error((await readFile(log, 'utf8')).slice(-500));
  const deadline = Date.now() + 30000;
  for (;;) {
    const message = await readFile(log, 'utf8');
    if (message.includes('Recovery passed:')) {
      await delay(500);
      console.log('签名应用通过首屏服务退出、使用中服务中断、按钮重开和账户恢复验收（纯 Go 进程内模式）。');
      break;
    }
    if (message.includes('native check failed') || Date.now() >= deadline) throw new Error(message.slice(-500));
    await delay(100);
  }
} finally {
  try {
    execFileSync('/usr/bin/pkill', ['-f', work], { stdio: 'ignore' });
  } catch {
    /* no remaining fixture process */
  }
  await delay(150);
  await rm(work, { recursive: true, force: true, maxRetries: 6, retryDelay: 150 }).catch(() => {});
}
