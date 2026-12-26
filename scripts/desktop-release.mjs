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

export function processFeeds({ version, digests, signingKey, tunnel, publicKey: key = publicKey }) {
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
