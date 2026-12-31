import { execFileSync, spawn } from 'node:child_process';
import { createHash } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { text } from 'node:stream/consumers';
import { runtimeFiles } from '../native/mygo/product/runtime.mjs';

// Only the Go suite can start before site generation. Bind it to the actual
// checkout and packaged core, not a previous success file or a Git ref alone.
export function goInputs(root) {
  const paths = execFileSync(
    'git',
    [
      'ls-files',
      '-z',
      '--cached',
      '--others',
      '--exclude-standard',
      '--',
      'native',
      'resources',
      'scripts',
      'package.json',
      'package-lock.json',
      'src',
      'tests'
    ],
    { cwd: root, encoding: 'utf8' }
  )
    .split('\0')
    .filter(Boolean);
  const cache = 'native/mygo/.cache/';
  const win = process.platform === 'win32';
  const app = cache + (win ? 'windows/resources/' : 'mac/YouYu.app/Contents/Resources/');
  paths.push(...['YouYu.json', 'Mihomo-source.json', win ? 'mihomo.exe' : 'mihomo'].map((name) => app + name));
  paths.push(...runtimeFiles.map((name) => cache + 'runtime/' + name));
  const digest = createHash('sha256');
  for (const path of paths.sort()) {
    const bytes = readFileSync(join(root, path));
    digest.update(path + '\0' + bytes.length + '\0').update(bytes);
  }
  return digest.digest('hex');
}

export async function overlapGo(check, fingerprint, ready = text(process.stdin)) {
  const initial = fingerprint();
  const first = check();
  if ((await ready) !== 'ready\n') {
    await first;
    throw new Error('发布候选未就绪');
  }
  const current = fingerprint();
  return async () => {
    let result = await first;
    if (result.ok && current !== initial) {
      console.log('发布输入变动，重新执行 Go 检查');
      result = await check();
    }
    if (!result.ok) return result;
    if (!result.output.includes('Mihomo: packaged') || fingerprint() !== current)
      throw new Error('发布检查的打包内核缺失或验证期间输入变化');
    return result;
  };
}

export async function withEarlyChecks(work) {
  const child = spawn(process.execPath, ['scripts/verify-local.mjs', '--await-site'], {
    stdio: ['pipe', 'inherit', 'inherit']
  });
  const done = new Promise((resolve) => {
    child.once('error', () => resolve(false));
    child.once('close', (code) => resolve(code === 0));
  });
  child.stdin.on('error', () => {}); // A failed checker may close its pipe before the site is ready.
  let sent = false;
  try {
    const value = await work(async () => {
      if (sent) throw new Error('候选检查不能重复使用');
      sent = true;
      child.stdin.end('ready\n');
      if (!(await done)) throw new Error('本轮 check:fast 未通过');
    });
    if (!sent) throw new Error('发布提交前必须完成检查');
    return value;
  } finally {
    if (!sent) child.stdin.end();
    await done;
  }
}
