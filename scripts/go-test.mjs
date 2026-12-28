import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { createInterface } from 'node:readline';
import { resolve } from 'node:path';

// Only a test's own pass event counts. The package and parent can pass when a
// selected subtest is missing or skipped.
export async function checkGoEvents(lines, required, write) {
  const pending = new Set(required);
  let failed = false;
  for await (const line of lines) {
    const event = JSON.parse(line);
    if (event.Output) write(event.Output);
    if (event.Action === 'pass' && event.Test) pending.delete(event.Test);
    if (event.Action === 'fail' || event.Action === 'build-fail') failed = true;
  }
  if (failed) throw new Error('Go 检查失败');
  if (pending.size) throw new Error('必检用例未通过或被跳过 ' + [...pending].join(', '));
}

export async function goTest(args, required, { cwd = resolve(import.meta.dirname, '../native/mygo'), env } = {}) {
  const child = spawn('go', ['test', '-json', '-count=1', ...args], {
    cwd,
    env,
    stdio: ['ignore', 'pipe', 'inherit'],
    windowsHide: true
  });
  try {
    const [[code, signal]] = await Promise.all([
      once(child, 'close'),
      checkGoEvents(createInterface({ input: child.stdout }), required, (text) => process.stdout.write(text))
    ]);
    if (code !== 0) throw new Error('go test 失败 ' + (signal || code));
  } catch (error) {
    if (child.exitCode === null) child.kill();
    throw error;
  }
}
