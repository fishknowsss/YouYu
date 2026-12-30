import type { ActiveConnection } from '../../shared/ipc';

const aiSelectors = new Set(['AI', 'YouYu AI']);
const aiFallbackGroups = new Set(['AI 自动避坑', 'YouYu AI 自动避坑']);
const groupLikeNames = new Set([
  '自动节点',
  '自动选择',
  '节点选择',
  '故障转移',
  '负载均衡',
  ...aiSelectors,
  'YouYu 地区分流',
  'YouYu 备用地区',
  'YouYu 收藏节点',
  'YouYu GitHub 下载',
  '苹果服务',
  '微软服务',
  '开发平台',
  'Telegram',
  'Discord',
  '国际媒体',
  'PROXY',
  'GLOBAL',
  'FINAL'
]);

export function isAIAutoAvoidanceConnection(conn: Pick<ActiveConnection, 'chains'>): boolean {
  // The fallback is an intermediate hop. A leaf may have the same name.
  const chain = conn.chains ?? [];
  for (let i = 1; i < chain.length - 1; i++) {
    if (!aiFallbackGroups.has(chain[i].trim())) continue;
    if (aiSelectors.has(chain[i - 1].trim()) || aiSelectors.has(chain[i + 1].trim())) return true;
  }
  return false;
}

export function isDirectConnection(conn: Pick<ActiveConnection, 'chains' | 'rule'>): boolean {
  if (!conn.chains || conn.chains.length === 0) {
    return conn.rule.trim().toUpperCase() === 'DIRECT';
  }
  return conn.chains.some((item) => /^(DIRECT|直连)$/i.test(item.trim()));
}

export function resolveConnectionExit(chains: string[]): { exit: string; fullChain: string } {
  const clean = (chains ?? []).map((item) => item.trim()).filter(Boolean);
  if (clean.length === 0) return { exit: '—', fullChain: '暂无出口信息' };
  if (clean.length === 1) return { exit: clean[0], fullChain: clean[0] };
  const firstIsGroup = groupLikeNames.has(clean[0]);
  const lastIsGroup = groupLikeNames.has(clean[clean.length - 1]);
  if (firstIsGroup && !lastIsGroup) {
    return { exit: clean[clean.length - 1], fullChain: clean.join(' → ') };
  }
  return { exit: clean[0], fullChain: clean.slice().reverse().join(' → ') };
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
