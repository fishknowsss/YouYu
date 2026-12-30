import type { ActiveConnection } from '../../shared/ipc';
import { isNonRegionGroupName, isStrategyGroupName, matchRegion } from '../../shared/regionCatalog';

const aiSelectors = new Set(['AI', 'YouYu AI']);
const aiFallbackGroups = new Set(['AI 自动避坑', 'YouYu AI 自动避坑']);
const serviceSelectors = new Set([
  'FINAL',
  'YouYu AI',
  'YouYu 地区分流',
  'YouYu 备用地区',
  'YouYu 收藏节点',
  'YouYu GitHub 下载',
  '苹果服务',
  '微软服务'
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
  const first = clean[0];
  const last = clean[clean.length - 1];
  // Mihomo appends groups after the leaf. Legacy data may start at a selector.
  const terminal = /^(DIRECT|REJECT|直连)$/i;
  const groupFirst =
    !terminal.test(first) &&
    (first === '节点选择' ||
      isStrategyGroupName(first) ||
      (aiSelectors.has(first) && clean.length > 2 && aiFallbackGroups.has(clean[1])) ||
      ((serviceSelectors.has(first) || isNonRegionGroupName(first)) &&
        (terminal.test(last) || matchRegion(last) !== null)));
  if (!groupFirst) clean.reverse();
  return { exit: clean[clean.length - 1], fullChain: clean.join(' → ') };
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
