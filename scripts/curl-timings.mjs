// Never log raw curl stderr, URLs, addresses or proxy credentials.
export const curlFields =
  '%{http_code} %{time_namelookup} %{time_connect} %{time_appconnect} %{time_starttransfer} %{time_total} %{speed_download} %{http_version}';

export function curlTimings(fields) {
  const [dns, connect, tls, first, total, rate] = fields.slice(1, 7).map(Number);
  if (![dns, connect, tls, first, total, rate].every((n) => Number.isFinite(n) && n >= 0)) return {};
  const split = (end, start) => (end > 0 && end >= start ? Math.round((end - start) * 1000) : undefined);
  return {
    dnsMs: split(dns, 0),
    tcpMs: split(connect, dns),
    tlsMs: split(tls, connect),
    firstByteMs: split(first, 0),
    transferMs: first ? split(total, first) : undefined,
    curlMs: Math.round(total * 1000),
    bytesPerSecond: Math.round(rate),
    http: /^(?:1\.[01]|2|3)$/.test(fields[7]) ? fields[7] : undefined
  };
}
