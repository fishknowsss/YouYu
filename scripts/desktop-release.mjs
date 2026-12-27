import { createPublicKey, sign, verify } from 'node:crypto';
import channel from '../native/mygo/product/update-channel.json' with { type: 'json' };
import mihomo from '../resources/mihomo/manifest.json' with { type: 'json' };
import { publishedDownloads } from './publication.mjs';

export const publicKey = channel.publicKey;
export const sourceAsset = (version) => 'YouYu-' + version + '-Mihomo-v' + mihomo.version + '-source.tar.gz';

export function desktopFiles(version) {
  const links = publishedDownloads({ version });
  if (version.split('.').some((part) => Number(part) > 65535)) throw new Error('版本超出 Windows 版本号范围');
  const files = [
    { target: 'windows-x64', url: links.winFile },
    { target: 'mac-arm64', url: links.macFile.replace(/\.dmg$/, '-update.tar.gz') }
  ].map(({ target, url }) => ({ target, url, file: url.split('/').at(-1), feed: 'latest-' + target + '.json' }));
  return { files, dmg: links.macFile.split('/').at(-1) };
}

function keyFromBase64(key) {
  if (!/^[A-Za-z0-9+/]{43}=$/.test(key)) throw new Error('更新公钥无效');
  return createPublicKey({
    type: 'spki',
    format: 'der',
    key: Buffer.concat([Buffer.from('302a300506032b6570032100', 'hex'), Buffer.from(key, 'base64')])
  });
}

// Keep this canonical form in sync with internal/update.Release.signedBytes.
function canonical({ version, target, url, size, sha256 }) {
  return Buffer.from(['YouYu Desktop Update v2', version, target, url, String(size), sha256, ''].join('\n'));
}

// This signature is independent of v2 metadata and binds a patch to one
// installed version and one authenticated output on a single platform.
export function validBaseVersion(from, version) {
  if (typeof from !== 'string' || !/^[1-9]\d{0,4}\.(?:0|[1-9]\d{0,4})\.(?:0|[1-9]\d{0,4})$/.test(from)) return false;
  const parts = from.split('.').map(Number);
  if (parts[0] < 2 || parts.some((n) => n > 65535)) return false;
  const next = version.split('.').map(Number);
  const diff = parts.findIndex((n, i) => n !== next[i]);
  return diff >= 0 && parts[diff] < next[diff];
}

function deltaBytes({ version, target, sha256 }, delta) {
  if (
    !delta ||
    !validBaseVersion(delta.from, version) ||
    !Number.isSafeInteger(delta.size) ||
    delta.size < 1 ||
    delta.size > 16 * 1024 * 1024 ||
    typeof delta.sha256 !== 'string' ||
    !/^[a-f0-9]{64}$/.test(delta.sha256)
  )
    throw new Error('增量更新描述无效');
  return Buffer.from(
    ['YouYu Desktop Delta v1', delta.from, version, target, sha256, delta.size, delta.sha256, ''].join('\n')
  );
}

export function verifyBase(metadata, target, from, digest, key = publicKey) {
  const url = desktopFiles(from).files.find((f) => f.target === target)?.url;
  if (
    !url ||
    metadata?.url !== url ||
    metadata.version !== from ||
    metadata.target !== target ||
    metadata.size !== digest.size ||
    metadata.sha256 !== digest.sha256 ||
    !verify(null, canonical(metadata), keyFromBase64(key), Buffer.from(metadata.metadataSignature, 'base64'))
  ) {
    throw new Error('旧版安装包验签失败');
  }
}

export function processFeeds({ version, digests, signingKey, tunnel, publicKey: key = publicKey, deltas }) {
  const pub = keyFromBase64(key);
  if (signingKey && (signingKey.asymmetricKeyType !== 'ed25519' || !pub.equals(createPublicKey(signingKey))))
    throw new Error('私钥和内置更新公钥不匹配');
  const grant = ({ sha256, tunnelHost, tunnelHelper }) => {
    if (![tunnelHost, tunnelHelper].every((x) => typeof x === 'string' && /^[a-f0-9]{40}$/.test(x)))
      throw new Error('TUN 身份无效');
    return Buffer.from(['YouYu TUN grant v1', sha256, tunnelHost, tunnelHelper, ''].join('\n'));
  };
  const output = new Map();
  for (const { target, url, file, feed } of desktopFiles(version).files) {
    const { size, sha256 } = digests.get(file);
    if (size < 1 || size > 128 * 1024 * 1024) throw new Error('超出更新包大小范围 ' + file);
    const metadata = { version, target, url, size, sha256 };
    const bytes = canonical(metadata);
    const legacy = target === 'mac-arm64' ? Buffer.from(sha256, 'hex') : null;
    if (signingKey) {
      metadata.metadataSignature = sign(null, bytes, signingKey).toString('base64');
      const patch = deltas?.get(target);
      if (patch) {
        if (patch.size * 4 > size * 3) throw new Error('增量更新包过大');
        metadata.delta = {
          ...patch,
          signature: sign(null, deltaBytes(metadata, patch), signingKey).toString('base64')
        };
      }
      if (legacy) {
        if (tunnel) {
          metadata.tunnelHost = tunnel.host;
          metadata.tunnelHelper = tunnel.helper;
          metadata.tunnelSignature = sign(null, grant(metadata), signingKey).toString('base64');
        }
        metadata.signed = true;
        metadata.signature = sign(null, legacy, signingKey).toString('base64');
      }
      output.set(feed, Buffer.from(JSON.stringify(metadata, null, 2) + '\n'));
    } else {
      const actual = JSON.parse(digests.get(feed).data.toString('utf8'));
      const valid = (payload, signature) =>
        typeof signature === 'string' &&
        /^[A-Za-z0-9+/]{86}==$/.test(signature) &&
        verify(null, payload, pub, Buffer.from(signature, 'base64'));
      if (
        Object.entries(metadata).some(([name, value]) => actual?.[name] !== value) ||
        !valid(bytes, actual.metadataSignature) ||
        ('delta' in actual &&
          (!valid(deltaBytes(metadata, actual.delta), actual.delta.signature) || actual.delta.size * 4 > size * 3)) ||
        (legacy &&
          ('tunnelHost' in actual || 'tunnelSignature' in actual || 'tunnelHelper' in actual) &&
          !valid(grant(actual), actual.tunnelSignature)) ||
        (legacy && (actual.signed !== true || !valid(legacy, actual.signature)))
      )
        throw new Error('更新描述或签名与文件不符 ' + feed);
    }
  }
  return output;
}
