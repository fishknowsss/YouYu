import { execFileSync } from 'node:child_process';
import { copyFileSync, mkdirSync, mkdtempSync, rmSync, symlinkSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { desktopFiles } from '../../../scripts/desktop-release.mjs';
import manifest from '../../../package.json' with { type: 'json' };
import { verifyProduct } from './runtime.mjs';

if (process.platform !== 'darwin' || process.arch !== 'arm64') throw new Error('需要 Apple Silicon Mac');
const { version } = manifest;
const native = resolve(import.meta.dirname, '..');
const app = join(native, '.cache/mac-release/YouYu.app');
const output = resolve(native, '../../out/desktop');
const target = join(output, 'mac-arm64');
const files = desktopFiles(version);
const dmg = join(target, files.dmg);
const archive = join(target, files.files.find((item) => item.target === 'mac-arm64').file);
const run = (cmd, ...args) => execFileSync(cmd, args, { cwd: native, stdio: 'inherit' });
mkdirSync(output, { recursive: true });
mkdirSync(target);
run(process.execPath, 'product/package.mjs', '--release');

const stage = mkdtempSync(join(tmpdir(), 'youyu-mac-dmg-'));
try {
  run('/usr/bin/ditto', app, join(stage, 'YouYu.app'));
  symlinkSync('/Applications', join(stage, 'Applications'));
  run(
    '/usr/bin/hdiutil',
    'create',
    '-volname',
    'YouYu ' + version,
    '-srcfolder',
    stage,
    '-format',
    'UDZO',
    '-imagekey',
    'zlib-level=9',
    dmg
  );
} finally {
  rmSync(stage, { recursive: true, force: true });
}
run('/usr/bin/codesign', '--sign', '-', '--timestamp=none', dmg);
run('/usr/bin/codesign', '--verify', '--strict', dmg);
run('/usr/bin/codesign', '--verify', '--deep', '--strict', app);
verifyProduct(app, version, archive);
copyFileSync(join(app, 'Contents/Resources/YouYu.json'), join(target, 'YouYu.json'));
