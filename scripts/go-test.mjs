import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { createInterface } from 'node:readline';
import { resolve } from 'node:path';

// Only a test's own pass event counts. The package and parent can pass when a
// selected subtest is missing or skipped.
export async function checkGoEvents(lines, required, write, observe) {
  const pending = new Set(required);
  let failed = false;
  for await (const line of lines) {
    const event = JSON.parse(line);
    if (event.Output) write(event.Output);
    if (event.Test) observe?.(event);
    if (event.Action === 'pass' && event.Test) pending.delete(event.Test);
    if (event.Action === 'fail' || event.Action === 'build-fail') failed = true;
  }
  if (failed) throw new Error('Go 检查失败');
  if (pending.size) throw new Error('必检用例未通过或被跳过 ' + [...pending].join(', '));
}

export function goTest(args, required, options) {
  return goEvents(['test', '-json', '-count=1', ...args], required, options);
}

// Execute the prepared binary in its package directory, just like go test.
// Each process gets its own Go event stream and must prove its selected cases ran.
export function testBinary(binary, filter, required, pkg = '.', env) {
  return goEvents(
    [
      'tool',
      'test2json',
      '-t',
      binary,
      '-test.v=test2json',
      '-test.paniconexit0',
      '-test.count=1',
      '-test.timeout=10m',
      filter
    ],
    required,
    {
      env,
      cwd: resolve(import.meta.dirname, '../native/mygo', pkg)
    }
  );
}

async function goEvents(args, required, { cwd = resolve(import.meta.dirname, '../native/mygo'), env } = {}) {
  const child = spawn('go', args, {
    cwd,
    env,
    stdio: ['ignore', 'pipe', 'inherit'],
    windowsHide: true
  });
  const stats = { passed: 0, skipped: 0, seconds: 0 };
  const observe = ({ Action, Test, Elapsed }) => {
    if (Action === 'skip') stats.skipped++;
    if (Action !== 'pass') return;
    stats.passed++;
    if (Elapsed > stats.seconds) {
      stats.slowest = Test;
      stats.seconds = Elapsed;
    }
  };
  try {
    const [[code, signal]] = await Promise.all([
      once(child, 'close'),
      checkGoEvents(createInterface({ input: child.stdout }), required, (text) => process.stdout.write(text), observe)
    ]);
    if (code !== 0) throw new Error('go test 失败 ' + (signal || code));
    return stats;
  } catch (error) {
    if (child.exitCode === null) child.kill();
    throw error;
  }
}
