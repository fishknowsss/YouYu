import { execFileSync } from 'node:child_process';
import { createHash, createPrivateKey, createPublicKey, sign, verify } from 'node:crypto';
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
import { homedir, tmpdir } from 'node:os';
import { basename, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = fileURLToPath(new URL('../', import.meta.url));
const root = resolve(here, '../..');
const dist = join(root, 'mac-builds');
const app = join(dist, 'YouYu.app');
const version = JSON.parse(readFileSync(join(import.meta.dirname, '../../../package.json'), 'utf8')).version;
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
  if (raw) {
    const pem = raw.includes('BEGIN ') ? raw : readFileSync(raw, 'utf8');
    return createPrivateKey(pem);
  }
  const defaultKeyPath = join(homedir(), '.config', 'youyu', 'mac-update-ed25519.pem');
  if (existsSync(defaultKeyPath)) {
    return createPrivateKey(readFileSync(defaultKeyPath, 'utf8'));
  }
  return null;
}

function publicKeyFromRawBase64(rawBase64) {
  const raw = Buffer.from(rawBase64, 'base64');
  if (raw.length !== 32) throw new Error('无效的 Ed25519 公钥长度');
  // ASN.1 SPKI prefix for Ed25519 (OID 1.3.101.112)
  const spkiPrefix = Buffer.from('302a300506032b6570032100', 'hex');
  return createPublicKey({ key: Buffer.concat([spkiPrefix, raw]), format: 'der', type: 'spki' });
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
const requireSignature = process.argv.includes('--require-signature');
if (requireSignature && !privateKey) {
  throw new Error('缺少 Ed25519 更新签名私钥（设置 YOUYU_MAC_UPDATE_PRIVATE_KEY 或放置于 ~/.config/youyu/mac-update-ed25519.pem）');
}
const signature = privateKey ? sign(null, updateDigest, privateKey).toString('base64') : '';
const channelPath = join(here, 'product/update-channel.json');
if (signature && existsSync(channelPath)) {
  const channel = JSON.parse(readFileSync(channelPath, 'utf8'));
  if (channel.publicKey) {
    const pubKey = publicKeyFromRawBase64(channel.publicKey);
    const ok = verify(null, updateDigest, pubKey, Buffer.from(signature, 'base64'));
    if (!ok) {
      throw new Error('Ed25519 私钥与 product/update-channel.json 中的公钥不匹配，已终止发布产物生成');
    }
  }
}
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
const feedJson = JSON.stringify(feed, null, 2) + '\n';
writeFileSync(feedPath, feedJson);
const pagesMacDir = join(root, 'docs', 'mac');
mkdirSync(pagesMacDir, { recursive: true });
writeFileSync(join(pagesMacDir, 'latest-mac-arm64.json'), feedJson);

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
