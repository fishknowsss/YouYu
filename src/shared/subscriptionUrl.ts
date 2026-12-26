const textEncoder = new TextEncoder();
const internalDomain = /(?:^|\.)(?:localhost|local|localdomain|internal|home\.arpa|lan|home|intranet|corp|private)$/;
const domainLabel = /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/;

function publicIPv4(a: number, b: number): boolean {
  return !(
    a === 0 ||
    a === 10 ||
    a === 127 ||
    a >= 224 ||
    (a === 100 && b >= 64 && b <= 127) ||
    (a === 169 && b === 254) ||
    (a === 172 && b >= 16 && b <= 31) ||
    (a === 192 && b === 168) ||
    (a === 198 && (b === 18 || b === 19))
  );
}

// URL has already checked and canonicalized the bracketed IPv6 address.
function publicIPv6(host: string): boolean {
  const [left, right] = host.slice(1, -1).split('::');
  const head = left ? left.split(':') : [];
  const tail = right ? right.split(':') : [];
  const [a, b, c, d, e, f, g] = [...head, ...Array(8 - head.length - tail.length).fill('0'), ...tail].map((hex) =>
    Number.parseInt(hex, 16)
  );
  if (
    (a >= 0xfc00 && a < 0xfe00) ||
    a >= 0xfe80 ||
    (a === 0x100 && !(b || c || d)) ||
    (a === 0x64 && b === 0xff9b && c === 1)
  )
    return false;
  if (a === 0x2002) return publicIPv4(b >> 8, b & 255);
  if (!(a || b || c || d || e || f)) return false;
  if ((!(a || b || c || d || e) && f === 0xffff) || (a === 0x64 && b === 0xff9b && !(c || d || e || f))) {
    return publicIPv4(g >> 8, g & 255);
  }
  return true;
}

export function validSubscriptionURL(value: string): boolean {
  if (value.length > 8192 || textEncoder.encode(value).length > 8192 || /[\s\p{Cc}#\\]|%(?![\da-f]{2})/iu.test(value)) {
    return false;
  }
  const authority = /^https:\/\/([^/?]+)/i.exec(value)?.[1];
  if (!authority || /[@%]|:$/.test(authority) || /:\d{6,}$/.test(authority)) return false;
  try {
    const url = new URL(value);
    if (url.port === '0') return false;
    const host = url.hostname.replace(/\.$/, '');
    if (host.startsWith('[')) return publicIPv6(host);
    if (/^\d+(?:\.\d+){3}$/.test(host)) {
      const raw = authority.split(':')[0].replace(/\.$/, '');
      const [a, b] = host.split('.').map(Number);
      return raw === host && publicIPv4(a, b);
    }
    return (
      host.includes('.') &&
      host.length <= 253 &&
      !internalDomain.test(host) &&
      host
        .split('.')
        .every((label) => domainLabel.test(label) && (label.slice(2, 4) !== '--' || label.startsWith('xn--')))
    );
  } catch {
    return false;
  }
}

export function validLocalSubscriptionURL(value: string): boolean {
  if (
    !value ||
    value.length > 8192 ||
    textEncoder.encode(value).length > 8192 ||
    /[\s\p{Cc}#\\]|%(?![\da-f]{2})/iu.test(value)
  ) {
    return false;
  }
  const authority = /^https?:\/\/([^/?]+)/i.exec(value)?.[1];
  if (!authority || /[@%]|:$/.test(authority) || /:\d{6,}$/.test(authority)) return false;
  try {
    const url = new URL(value);
    if (url.protocol !== 'http:' && url.protocol !== 'https:') return false;
    if (url.port === '0') return false;
    const host = url.hostname.replace(/\.$/, '');
    if (!host || host.length > 253) return false;
    if (host.startsWith('[')) {
      const inner = host.slice(1, -1);
      return inner !== '::' && !/^ff/i.test(inner);
    }
    if (/^\d+(?:\.\d+){3}$/.test(host)) {
      const [a] = host.split('.').map(Number);
      return a !== 0 && a < 224;
    }
    return host.split('.').every((label) => domainLabel.test(label));
  } catch {
    return false;
  }
}

export type SubscriptionURLKind = 'public-https' | 'local-or-http' | 'invalid';

export function classifySubscriptionURL(value: string): SubscriptionURLKind {
  const trimmed = value.trim();
  if (!trimmed) return 'invalid';
  if (validSubscriptionURL(trimmed)) return 'public-https';
  if (validLocalSubscriptionURL(trimmed)) return 'local-or-http';
  return 'invalid';
}
