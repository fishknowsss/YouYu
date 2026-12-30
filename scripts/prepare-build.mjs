import { spawn } from 'node:child_process';
import { once } from 'node:events';

const { GH_TOKEN, ...clean } = process.env;
const node = process.execPath;
const target = process.argv[2];
if (!GH_TOKEN || !['windows-x64', 'mac-arm64'].includes(target) || !process.env.npm_execpath)
  throw new Error('需要正式构建输入');

async function run(cmd, args, env = clean) {
  const started = performance.now();
  const child = spawn(cmd, args, { env, stdio: 'inherit', windowsHide: true });
  const [code, signal] = await once(child, 'exit');
  if (code !== 0) throw new Error(args.at(-1) + ' failed: ' + (signal ?? code));
  console.log('Prepared', args.at(-1), Math.round(performance.now() - started), 'ms');
}

// Use each runner's native toolchain. Git Bash changes Windows tar and sh resolution.
const results = await Promise.allSettled([
  run(node, ['scripts/desktop.mjs', 'core'], process.env),
  run(node, ['scripts/update-deltas.mjs', target, '--prefetch'], process.env),
  run('go', ['-C', 'native/mygo', 'mod', 'download']),
  run(node, [process.env.npm_execpath, 'ci'])
]);
for (const result of results) if (result.status === 'rejected') throw result.reason;
