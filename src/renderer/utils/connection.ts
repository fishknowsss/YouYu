import type { ActiveConnection } from '../../shared/ipc';

const aiSelectors = new Set(['AI', 'YouYu AI']);
const aiFallbackGroups = new Set(['AI 自动避坑', 'YouYu AI 自动避坑']);

export function isAIAutoAvoidanceConnection(conn: Pick<ActiveConnection, 'chains'>): boolean {
  // The fallback is an intermediate hop. A leaf may have the same name.
  const chain = conn.chains ?? [];
  for (let i = 1; i < chain.length - 1; i++) {
    if (aiFallbackGroups.has(chain[i].trim()) && aiSelectors.has(chain[i + 1].trim())) return true;
  }
  return false;
}

export function isDirectConnection(conn: Pick<ActiveConnection, 'chains' | 'rule'>): boolean {
  if (!conn.chains || conn.chains.length === 0) {
    return conn.rule.trim().toUpperCase() === 'DIRECT';
  }
  return conn.chains[0] === 'DIRECT';
}

export function resolveConnectionExit(chains: string[]): { exit: string; fullChain: string } {
  const clean = (chains ?? []).map((item) => item.trim()).filter(Boolean);
  if (clean.length === 0) return { exit: '—', fullChain: '暂无出口信息' };
  // Mihomo appends each enclosing group after the exit, even if a node has a group-like name.
  const exit = clean[0];
  return { exit, fullChain: clean.reverse().join(' → ') };
}

export function formatConnectionTarget(
  conn: Pick<ActiveConnection, 'host' | 'destinationIP' | 'destinationPort'>
): string {
  const host = conn.host.trim() || conn.destinationIP?.trim() || '未知目标';
  if (!conn.destinationPort) return host;
  const address = host.includes(':') && !host.startsWith('[') ? '[' + host + ']' : host;
  return `${address}:${conn.destinationPort}`;
}

export function formatConnectionRule(conn: Pick<ActiveConnection, 'rule' | 'rulePayload'>): string {
  const rule = conn.rule.trim();
  const payload = conn.rulePayload?.trim();
  if (!rule) return '—';
  return payload ? `${rule} ${payload}` : rule;
}
