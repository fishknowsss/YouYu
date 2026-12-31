import { spawn } from 'node:child_process';
import { once } from 'node:events';

const { GH_TOKEN, ...clean } = process.env;
const node = process.execPath;
const target = process.argv[2];
const tunnel = target === 'mac-tunnel';
const npm = process.env.npm_execpath;
if (!npm || (!GH_TOKEN && (!tunnel || process.env.GITHUB_ACTIONS === 'true'))) throw new Error('需要正式构建输入');
if (tunnel) {
  if (process.platform !== 'darwin' || process.arch !== 'arm64') throw new Error('需要 Apple Silicon Mac');
} else if (!['windows-x64', 'mac-arm64'].includes(target)) throw new Error('需要正式构建输入');

async function run(cmd, args, env = clean) {
  const started = performance.now();
  const child = spawn(cmd, args, { env, stdio: 'inherit', windowsHide: true });
  const [code, signal] = await once(child, 'exit');
  if (code !== 0) throw new Error(args.at(-1) + ' failed: ' + (signal ?? code));
  console.log('Prepared', args.at(-1), Math.round(performance.now() - started), 'ms');
}

async function together(...tasks) {
  const results = await Promise.allSettled(tasks);
  for (const result of results) if (result.status === 'rejected') throw result.reason;
}

// Use each runner's native toolchain. Git Bash changes Windows tar and sh resolution.
const inputs = [
  run(node, ['scripts/desktop.mjs', 'core'], process.env),
  run('go', ['-C', 'native/mygo', 'mod', 'download']),
  run(node, [npm, 'ci'])
];
if (!tunnel) inputs.push(run(node, ['scripts/update-deltas.mjs', target, '--prefetch'], process.env));
await together(...inputs);
if (tunnel) {
  // Read the same finished runtime in separate scratch directories. Both
  // processes must exit successfully before the workflow prepares the XPC caller.
  await together(run(node, [npm, 'run', 'validate:mihomo']), run(node, [npm, 'run', 'dist:desktop']));
}
