import { copySDK, desktopQuantization } from './webview.mjs';
import { execFileSync } from 'node:child_process';
import { copyFileSync, chmodSync, writeFileSync, mkdtempSync, readFileSync, rmSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';

// Run on a Mac with font smoothing enabled. This emits single-glyph
// coverage only from the bundled OFL Inter face. Review changes to the
// macOS or MyGo rasterizer before accepting a new digest in webview.mjs.
if (process.platform !== 'darwin') throw new Error('请在 macOS 上生成 Inter 字形');
const root = resolve(import.meta.dirname, '..');
const cmd = (...args) => execFileSync('go', args, { cwd: root, encoding: 'utf8' }).trim();
const source = cmd('list', '-m', '-f', '{{.Dir}}', 'github.com/egoist/mygo');
const temp = mkdtempSync(join(tmpdir(), 'youyu-inter-'));
try {
  const sdk = join(temp, 'mygo');
  copySDK(source, sdk);
  for (const name of ['typography.go', 'inter.go', 'inter_generate_darwin_test.go']) {
    copyFileSync(join(import.meta.dirname, '_mygo', name), join(sdk, 'internal/text', 'youyu_' + name));
  }
  const driver = join(sdk, 'internal/text/coretext_darwin.go');
  let sourceText = readFileSync(driver, 'utf8');
  for (const [from, to] of desktopQuantization) {
    if (sourceText.split(from).length !== 2) throw new Error('请复核 MyGo Core Text 栅格路径');
    sourceText = sourceText.replace(from, to);
  }
  chmodSync(driver, 0o644);
  writeFileSync(driver, sourceText);
  const target = join(root, 'assets/inter-1x.bin');
  const output = join(temp, 'inter-1x.bin');
  execFileSync('go', ['test', '-count=1', '-run', '^TestGenerateInterMasks$', './internal/text'], {
    cwd: sdk,
    stdio: 'inherit',
    env: { ...process.env, YOUYU_INTER_FILE: join(root, 'assets/InterVariable.ttf'), YOUYU_INTER_OUTPUT: output }
  });
  if (process.argv.includes('--check')) {
    if (!readFileSync(target).equals(readFileSync(output)))
      throw new Error('当前系统的栅格输出与已验收的 Inter 字形不同');
  } else copyFileSync(output, target);
} finally {
  rmSync(temp, { recursive: true, force: true });
}
