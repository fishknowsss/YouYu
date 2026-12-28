import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { relative, resolve } from 'node:path';

// Go runs each test binary in its package directory. Only split the long
// loopback case, keeping both groups on the same race-instrumented binary.
const [binary, ...args] = process.argv.slice(2);
const recovery = '^TestLiveReleaseRecovery$';
const groups =
  relative(resolve(import.meta.dirname, '../native/mygo/internal/biz'), process.cwd()) === ''
    ? [['-test.run=' + recovery], ['-test.skip=' + recovery]]
    : [[]];
await Promise.all(
  groups.map(async (group) => {
    const child = spawn(binary, [...args, ...group], { stdio: 'inherit', windowsHide: true });
    const [code] = await once(child, 'exit');
    if (code !== 0) process.exitCode = 1;
  })
);
