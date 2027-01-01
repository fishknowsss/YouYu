import { execFileSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { chmodSync, copyFileSync, cpSync, mkdirSync, readdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { join, relative, resolve } from 'node:path';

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
  if (process.platform === 'darwin') {
    // Go module directories are read-only. Keep permissions on the source
    // intact and create writable directories for this disposable copy.
    mkdirSync(copy);
    for (const entry of readdirSync(source, { recursive: true, withFileTypes: true })) {
      const file = join(entry.parentPath, entry.name);
      const target = join(copy, relative(source, file));
      if (entry.isDirectory()) mkdirSync(target);
      else if (entry.isFile()) copyFileSync(file, target);
      else throw new Error('MyGo 模块内出现未知文件类型');
    }
  } else cpSync(source, copy, { recursive: true });
  for (const [file, dir] of [
    ['observe_windows.go', copy],
    ['browser_windows.go', join(copy, 'internal', 'windows')]
  ]) {
    chmodSync(dir, 0o755);
    copyFileSync(join(import.meta.dirname, '_mygo', file), join(dir, 'youyu_' + file));
  }
  function patch(name, digest, before, after) {
    const file = join(copy, name);
    const src = readFileSync(file, 'utf8').replaceAll('\r\n', '\n');
    if (createHash('sha256').update(src).digest('hex') !== digest || src.split(before).length !== 2)
      throw new Error('MyGo 源码已变化，请复核 ' + name);
    chmodSync(file, 0o644);
    writeFileSync(file, src.replace(before, after));
  }
  // beta.20 retains the last path rasterizer and mask atlas through the
  // closed engine. Only release it at disposal, never when hiding the window.
  const close = 'e.styles = styleTable{}\n\te.painter = Painter{}';
  patch(
    'ui/window.go',
    '4cc8509eda3f9a0663119a0adb8cd9fb9f28451ca682a9f4c026082d0b18a6b5',
    close,
    close + '\n\te.paths = nil'
  );

  // Closing the last window leaves its pointer in the backing array in
  // beta.20. Delete also clears that slot under the existing registry lock.
  patch(
    'window.go',
    '935b0cb2367741a33d70771d7899bc33afc29618fdebbc3efa6ed86fc2944d1b',
    'windows.list = append(windows.list[:i:i], windows.list[i+1:]...)',
    'windows.list = slices.Delete(windows.list, i, i+1)'
  );
  const raster = join(copy, 'internal/raster');
  chmodSync(raster, 0o755);
  copyFileSync(join(import.meta.dirname, '_mygo/canvas.go'), join(raster, 'youyu_canvas.go'));
  patch(
    'internal/raster/canvas.go',
    '170b6e54c77fd4d973e9aa9992061344dd51af60d93051de8bc0b322a37fffae',
    'for i := 0; i+3 < len(scratch.image.Pix); i += 4 {\n\t\t\tp := scratch.image.Pix[i : i+4]\n\t\t\tc.Pix[i], c.Pix[i+1], c.Pix[i+2], c.Pix[i+3] = p[2], p[1], p[0], p[3]\n\t\t}',
    'canvasRGBA(c.Pix, scratch.image.Pix)'
  );
  copyFileSync(join(import.meta.dirname, '_mygo/composite.go'), join(raster, 'youyu_composite.go'));
  patch(
    'internal/raster/image.go',
    '8f3e33a077d3add6ee7b3aaa8ad62642e20054ecfebdbebc9d9509a1be174849',
    'for i := 0; i < len(sf); i += 4 {\n\t\t\t\t\tp := sf[i : i+4 : i+4]\n\t\t\t\t\tif p[3] == 0 {\n\t\t\t\t\t\tcontinue\n\t\t\t\t\t}\n\t\t\t\t\tblend(st[i:i+4:i+4], [4]float32{float32(p[0]) / 255, float32(p[1]) / 255, float32(p[2]) / 255, float32(p[3]) / 255}, opacity)\n\t\t\t\t}',
    'compositeSpan(st, sf, opacity)'
  );
  const text = join(copy, 'internal/text');
  chmodSync(text, 0o755);
  copyFileSync(join(import.meta.dirname, '_mygo/typography.go'), join(text, 'youyu_typography.go'));
  const shape = 'if lines := e.shapeASCII(text, style, spans, width, rtl); lines != nil {';
  for (const [name, digest] of [
    ['coretext_darwin.go', 'a45069d5d12082e138f766a25021b9ab4d5c9fd28172501d607c8f103a9dc939'],
    ['dwrite_windows.go', '6f560fa68b64319a2df739577d6b049cb5b76bf565431bcddcefb7aec797ca37']
  ])
    patch('internal/text/' + name, digest, shape, 'spans = desktopRuns(text, style, spans)\n\t' + shape);
  // Subpixel RGB coverage makes colour fringes on white and changes the
  // text when an opaque control starts fading into a transparent layer.
  const lcd = 'lcd := p.lcd()\n\tif len(l.Lines) > 0 {';
  patch(
    'ui/paint.go',
    '82c8da4edc74dc21b040a2870750ebf990ae75f9428e8a51e55f3dec33b506d7',
    lcd,
    'lcd := p.lcd()\n\tif text.DesktopText(l.Params.Style) {\n\t\tlcd = false\n\t\tif !p.xf.Set { x, y = text.DesktopPen(l, x, y, s) }\n\t}\n\tif len(l.Lines) > 0 {'
  );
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
    rmSync(stage, { recursive: true, force: true, maxRetries: 3, retryDelay: 100 });
  }
}
