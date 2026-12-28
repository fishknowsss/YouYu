import { execFileSync } from 'node:child_process';
import { chmodSync, copyFileSync, cpSync, mkdirSync, rmSync } from 'node:fs';
import { join, resolve } from 'node:path';

// MyGo exposes only the HWND. Compile the native extensions against its pinned
// source without changing the module cache or relying on private struct offsets.
export function withBrowserEvents(build) {
  const cwd = resolve(import.meta.dirname, '..');
  const go = (...args) => execFileSync('go', args, { cwd, encoding: 'utf8' }).trim();
  const module = 'github.com/egoist/mygo';
  const source = go('list', '-m', '-f', '{{.Dir}}', module);
  if (!source) throw new Error('未找到 MyGo 源码');
  // Go records the replacement path in the executable even with -trimpath.
  const relative = './.cache/mygo-browser-events';
  const stage = join(cwd, relative);
  mkdirSync(join(cwd, '.cache'), { recursive: true });
  mkdirSync(stage);
  try {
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
    copyFileSync(join(cwd, 'go.mod'), modfile);
    copyFileSync(join(cwd, 'go.sum'), join(stage, 'build.sum'));
    go('mod', 'edit', '-modfile=' + modfile, '-replace=' + module + '=' + relative + '/mygo');
    return build('-modfile=' + modfile);
  } finally {
    rmSync(stage, { recursive: true, force: true });
  }
}
