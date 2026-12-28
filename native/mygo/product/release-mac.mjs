import { execFileSync, spawnSync } from 'node:child_process';
import { readFileSync, writeFileSync, mkdirSync, mkdtempSync, rmSync, symlinkSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join, resolve } from 'node:path';
import { setTimeout as sleep } from 'node:timers/promises';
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
  const contents = join(stage, 'volume');
  let source = join(stage, 'source.dmg');
  mkdirSync(contents);
  run('/usr/bin/ditto', app, join(contents, 'YouYu.app'));
  symlinkSync('/Applications', join(contents, 'Applications'));
  const create = ['create', '-volname', 'YouYu ' + version, '-srcfolder', contents, '-nospotlight', '-format', 'UDRO'];
  try {
    execFileSync('/usr/bin/hdiutil', [...create, source], { cwd: native, stdio: ['ignore', 'inherit', 'pipe'] });
  } catch (error) {
    if (error.stderr) process.stderr.write(error.stderr);
    if (error.stderr?.toString().trim() !== 'hdiutil: create failed - Resource busy') throw error;
    console.warn('DMG 创建遇到资源占用，等待一秒后换用新路径再创建一次');
    await sleep(1000);
    source = join(stage, 'retry.dmg');
    run('/usr/bin/hdiutil', ...create, source);
  }
  // Separate conversion avoids unused space between compressed extents.
  run('/usr/bin/hdiutil', 'convert', source, '-format', 'ULMO', '-o', dmg);
} finally {
  rmSync(stage, { recursive: true, force: true });
}
run('/usr/bin/codesign', '--sign', '-', '--timestamp=none', dmg);
run('/usr/bin/codesign', '--verify', '--strict', dmg);
run('/usr/bin/codesign', '--verify', '--deep', '--strict', app);
verifyProduct(app, version, archive);
const cdhash = (path) => {
  const info = spawnSync('/usr/bin/codesign', ['-d', '--verbose=4', path], { encoding: 'utf8' });
  const hash = info.stderr?.match(/^CDHash=([a-f0-9]{40})$/m)?.[1];
  if (info.status || !hash) throw new Error('无法核验 TUN 签名');
  return hash;
};
const receipt = JSON.parse(readFileSync(join(app, 'Contents/Resources/YouYu.json'), 'utf8'));
receipt.tunnel = {
  host: cdhash(app),
  helper: cdhash(join(app, 'Contents/Library/LaunchServices/studio.youyu.mac.tunnel'))
};
writeFileSync(join(target, 'YouYu.json'), JSON.stringify(receipt) + '\n');
