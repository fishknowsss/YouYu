import { execFileSync } from 'node:child_process';
import { createHash, createPrivateKey, sign } from 'node:crypto';
import {
  createReadStream,
  existsSync,
  mkdirSync,
  mkdtempSync,
  readFileSync,
  rmSync,
  statSync,
  symlinkSync,
  writeFileSync
} from 'node:fs';
import { tmpdir } from 'node:os';
import { basename, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = fileURLToPath(new URL('../', import.meta.url));
const root = resolve(here, '../..');
const dist = join(root, 'mac-builds');
const app = join(dist, 'YouYu.app');
const version = JSON.parse(readFileSync(join(here, 'product/version.json'), 'utf8')).version;
const rebuild = process.argv.includes('--rebuild');
const notarize = process.argv.includes('--notarize') || Boolean(process.env.YOUYU_APPLE_NOTARY_PROFILE);

if (process.platform !== 'darwin' || process.arch !== 'arm64') {
  throw new Error('Mac 分发打包需要在 Apple Silicon Mac 上运行');
}

const run = (cmd, args, opts = {}) => execFileSync(cmd, args, { cwd: here, stdio: 'inherit', ...opts });

async function sha256File(filePath) {
  const hash = createHash('sha256');
  for await (const chunk of createReadStream(filePath)) hash.update(chunk);
  return hash.digest();
}

function loadEd25519PrivateKey() {
  const raw = process.env.YOUYU_MAC_UPDATE_PRIVATE_KEY?.trim();
  if (!raw) return null;
  const pem = raw.includes('BEGIN ') ? raw : readFileSync(raw, 'utf8');
  return createPrivateKey(pem);
}

mkdirSync(dist, { recursive: true });
if (rebuild || !existsSync(app)) {
  run(process.execPath, [join(here, 'product/package.mjs')]);
}

run('/usr/bin/codesign', ['--verify', '--deep', '--strict', app]);

const dmgName = `YouYu-${version}-arm64.dmg`;
const dmgPath = join(dist, dmgName);
const updateName = `YouYu-${version}-arm64-update.tar.gz`;
const updatePath = join(dist, updateName);
const feedPath = join(dist, 'latest-mac-arm64.json');
const sumsPath = join(dist, 'SHA256SUMS-mac.txt');

const stage = mkdtempSync(join(tmpdir(), 'youyu-mac-dmg-'));
try {
  // Stage clean app copy + /Applications symlink for drag-and-drop DMG install.
  run('/usr/bin/ditto', [app, join(stage, 'YouYu.app')]);
  symlinkSync('/Applications', join(stage, 'Applications'));
  rmSync(dmgPath, { force: true });
  run('/usr/bin/hdiutil', [
    'create',
    '-volname',
    `YouYu ${version}`,
    '-srcfolder',
    stage,
    '-ov',
    '-format',
    'UDZO',
    '-imagekey',
    'zlib-level=9',
    dmgPath
  ]);
} finally {
  rmSync(stage, { recursive: true, force: true });
}

if (notarize) {
  const profile = process.env.YOUYU_APPLE_NOTARY_PROFILE?.trim();
  if (!profile) {
    throw new Error('启用公证需设置 YOUYU_APPLE_NOTARY_PROFILE（xcrun notarytool store-credentials 配置名）');
  }
  run('/usr/bin/xcrun', ['notarytool', 'submit', dmgPath, '--keychain-profile', profile, '--wait']);
  run('/usr/bin/xcrun', ['stapler', 'staple', dmgPath]);
}

rmSync(updatePath, { force: true });
run('/usr/bin/tar', ['--no-xattrs', '--no-mac-metadata', '-czf', updatePath, '-C', dist, 'YouYu.app']);

const dmgDigest = await sha256File(dmgPath);
const updateDigest = await sha256File(updatePath);
const mihomoPath = join(app, 'Contents/Resources/mihomo');
const mihomoDigest = existsSync(mihomoPath) ? await sha256File(mihomoPath) : null;

const dmgSize = statSync(dmgPath).size;
const updateSize = statSync(updatePath).size;

const privateKey = loadEd25519PrivateKey();
const signature = privateKey ? sign(null, updateDigest, privateKey).toString('base64') : '';
const baseUrl = (
  process.env.YOUYU_MAC_RELEASE_BASE_URL ||
  `https://github.com/fishknowsss/YouYu/releases/download/mac-v${version}`
).replace(/\/+$/, '');

const feed = {
  version,
  size: updateSize,
  sha256: updateDigest.toString('hex'),
  url: `${baseUrl}/${updateName}`,
  signature,
  signed: Boolean(signature),
  releasedAt: new Date().toISOString()
};
writeFileSync(feedPath, JSON.stringify(feed, null, 2) + '\n');

const sumLines = [
  `${dmgDigest.toString('hex')}  ${dmgName}`,
  `${updateDigest.toString('hex')}  ${updateName}`
];
if (mihomoDigest) {
  sumLines.push(`${mihomoDigest.toString('hex')}  YouYu.app/Contents/Resources/mihomo`);
}
writeFileSync(sumsPath, sumLines.join('\n') + '\n');

const mb = (bytes) => (bytes / 1024 / 1024).toFixed(2) + ' MiB';
console.log('Mac 正式分发资产已生成：');
console.log(`- ${basename(dmgPath)} (${mb(dmgSize)})`);
console.log(`- ${basename(updatePath)} (${mb(updateSize)})`);
console.log(`- ${basename(feedPath)} (${feed.signed ? 'Ed25519 已签名' : '未提供私钥，待签名预览'})`);
console.log(`- ${basename(sumsPath)}`);
