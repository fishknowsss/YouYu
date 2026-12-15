import { execFileSync } from 'node:child_process';
import { createHash, createPublicKey, verify } from 'node:crypto';
import { createReadStream, existsSync, readFileSync, statSync } from 'node:fs';
import { join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';

const here = fileURLToPath(new URL('../', import.meta.url));
const root = resolve(here, '../..');
const dist = join(root, 'mac-builds');
const version = JSON.parse(readFileSync(join(import.meta.dirname, '../../../package.json'), 'utf8')).version;
const channel = JSON.parse(readFileSync(join(here, 'product/update-channel.json'), 'utf8'));

async function sha256File(filePath) {
  const hash = createHash('sha256');
  for await (const chunk of createReadStream(filePath)) hash.update(chunk);
  return hash.digest();
}

function publicKeyFromRawBase64(rawBase64) {
  const raw = Buffer.from(rawBase64, 'base64');
  if (raw.length !== 32) throw new Error('update-channel.json 中的 Ed25519 公钥长度无效');
  const spkiPrefix = Buffer.from('302a300506032b6570032100', 'hex');
  return createPublicKey({ key: Buffer.concat([spkiPrefix, raw]), format: 'der', type: 'spki' });
}

const appPath = join(dist, 'YouYu.app');
const dmgName = `YouYu-${version}-arm64.dmg`;
const dmgPath = join(dist, dmgName);
const updateName = `YouYu-${version}-arm64-update.tar.gz`;
const updatePath = join(dist, updateName);
const feedPath = join(dist, 'latest-mac-arm64.json');
const sumsPath = join(dist, 'SHA256SUMS-mac.txt');

for (const p of [appPath, dmgPath, updatePath, feedPath, sumsPath]) {
  if (!existsSync(p)) throw new Error(`缺少 Mac 发布产物: ${p}`);
}

execFileSync('/usr/bin/codesign', ['--verify', '--deep', '--strict', appPath], { stdio: 'ignore' });

const feed = JSON.parse(readFileSync(feedPath, 'utf8'));
if (feed.version !== version) throw new Error(`feed version 不匹配: ${feed.version} !== ${version}`);
if (!feed.signed || !feed.signature) throw new Error('latest-mac-arm64.json 尚未完成 Ed25519 签名');

const updateDigest = await sha256File(updatePath);
const updateSize = statSync(updatePath).size;
if (feed.size !== updateSize) throw new Error(`update 大小不匹配: ${feed.size} !== ${updateSize}`);
if (feed.sha256 !== updateDigest.toString('hex')) throw new Error('update SHA256 与 feed 不匹配');

const pubKey = publicKeyFromRawBase64(channel.publicKey);
const sigValid = verify(null, updateDigest, pubKey, Buffer.from(feed.signature, 'base64'));
if (!sigValid) throw new Error('latest-mac-arm64.json 的 Ed25519 签名校验失败');

const pagesFeedPath = join(root, 'docs', 'mac', 'latest-mac-arm64.json');
if (!existsSync(pagesFeedPath)) throw new Error(`缺少 GitHub Pages 更新清单: ${pagesFeedPath}`);
if (readFileSync(pagesFeedPath, 'utf8') !== readFileSync(feedPath, 'utf8')) {
  throw new Error('docs/mac/latest-mac-arm64.json 与 mac-builds/latest-mac-arm64.json 内容不一致');
}

const sumMap = new Map(
  readFileSync(sumsPath, 'utf8')
    .trim()
    .split(/\r?\n/)
    .map((line) => {
      const [hex, name] = line.trim().split(/\s{2,}/);
      return [name, hex];
    })
);

const dmgDigest = await sha256File(dmgPath);
if (sumMap.get(dmgName) !== dmgDigest.toString('hex')) throw new Error(`${dmgName} SHA256 校验失败`);
if (sumMap.get(updateName) !== updateDigest.toString('hex')) throw new Error(`${updateName} SHA256 校验失败`);

const mihomoPath = join(appPath, 'Contents/Resources/mihomo');
const mihomoDigest = await sha256File(mihomoPath);
if (sumMap.get('YouYu.app/Contents/Resources/mihomo') !== mihomoDigest.toString('hex')) {
  throw new Error('内置 mihomo SHA256 与 SHA256SUMS-mac.txt 不匹配');
}

console.log(`Mac 发布产物闭环校验通过：v${version} DMG + Update tar.gz + SHA256 + Ed25519 签名 + codesign 全部有效。`);
