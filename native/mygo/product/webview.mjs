import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { chmodSync, copyFileSync, cpSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join, resolve } from 'node:path';

const cwd = resolve(import.meta.dirname, '..');

// Both the packager and win:cross own their staging directory.
export function stageBrowserEvents(directory, env = process.env) {
  const go = (...args) => execFileSync('go', args, { cwd, env, encoding: 'utf8', windowsHide: true }).trim();
  const module = 'github.com/egoist/mygo';
  const source = go('list', '-m', '-f', '{{.Dir}}', module);
  if (!source) throw new Error('未找到 MyGo 源码');
  const stage = resolve(cwd, directory);
  const copy = join(stage, 'mygo');
  const modfile = join(stage, 'build.mod');
  cpSync(source, copy, { recursive: true });
  for (const [file, dir] of [
    ['observe_windows.go', copy],
    ['browser_windows.go', join(copy, 'internal', 'windows')]
  ]) {
    chmodSync(dir, 0o755);
    copyFileSync(join(import.meta.dirname, '_mygo', file), join(dir, 'youyu_' + file));
  }
  // beta.20 retains the last path rasterizer and mask atlas through the
  // closed engine. Only release it at disposal, never when hiding the window.
  const windowFile = join(copy, 'ui/window.go');
  const window = readFileSync(windowFile, 'utf8').replaceAll('\r\n', '\n');
  if (
    createHash('sha256').update(window).digest('hex') !==
    '4cc8509eda3f9a0663119a0adb8cd9fb9f28451ca682a9f4c026082d0b18a6b5'
  ) {
    throw new Error('MyGo 窗口实现已变化，请复核销毁时的路径缓存释放');
  }
  const close = 'e.styles = styleTable{}\n\te.painter = Painter{}';
  chmodSync(windowFile, 0o644);
  writeFileSync(windowFile, window.replace(close, close + '\n\te.paths = nil'));

  copyFileSync(join(cwd, 'go.mod'), modfile);
  copyFileSync(join(cwd, 'go.sum'), join(stage, 'build.sum'));
  go('mod', 'edit', '-modfile=' + modfile, '-replace=' + module + '=' + directory.replaceAll('\\', '/') + '/mygo');
  return '-modfile=' + modfile;
}

export function withBrowserEvents(build) {
  // Go records the replacement path in the executable even with -trimpath.
  const relative = './.cache/mygo-browser-events';
  const stage = join(cwd, relative);
  mkdirSync(join(cwd, '.cache'), { recursive: true });
  mkdirSync(stage);
  try {
    return build(stageBrowserEvents(relative));
  } finally {
    rmSync(stage, { recursive: true, force: true });
  }
}
