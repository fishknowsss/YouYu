// URL has already checked and canonicalized this bracketed host.
export function ipv6Words(host: string) {
  const [left, right] = host.slice(1, -1).split('::');
  const head = left ? left.split(':') : [];
  const tail = right ? right.split(':') : [];
  return [...head, ...Array(8 - head.length - tail.length).fill('0'), ...tail].map((hex) => Number.parseInt(hex, 16));
}

export function ipBytes(value: string): number[] | undefined {
  if (!value.includes(':')) {
    const parts = value.split('.');
    if (parts.length !== 4 || !parts.every((p) => /^(?:0|[1-9]\d{0,2})$/.test(p) && Number(p) <= 255)) return;
    return parts.map(Number);
  }
  if (/[^0-9a-f:.]/i.test(value)) return;
  try {
    const host = new URL(`http://[${value}]/`).hostname;
    const words = ipv6Words(host);
    const mapped = words[5] === 0xffff && words.slice(0, 5).every((word) => word === 0);
    return (mapped ? words.slice(6) : words).flatMap((word) => [word >> 8, word & 255]);
  } catch {
    return;
  }
}

export function formatIp(bytes: number[]): string {
  if (bytes.length === 4) return bytes.join('.');
  const words = [];
  for (let i = 0; i < bytes.length; i += 2) words.push(((bytes[i] << 8) | bytes[i + 1]).toString(16));
  return new URL(`http://[${words.join(':')}]/`).hostname.slice(1, -1);
}
