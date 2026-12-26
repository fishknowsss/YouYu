import type { ActiveConnection, UserRuleAction, UserRuleInput, UserRuleType } from '../../../shared/ipc';
import { isDirectConnection } from '../../utils/connection';

export type ConnectionFilter = 'all' | 'proxy' | 'direct';
export type ConnectionsSubTab = 'active' | 'rules';

export const subTabOptions: ReadonlyArray<{ key: ConnectionsSubTab; label: string }> = [
  { key: 'active', label: '活动连接' },
  { key: 'rules', label: '自定义规则' }
];

export const ruleTypeOptions: ReadonlyArray<{ value: UserRuleType; label: string; placeholder: string }> = [
  { value: 'DOMAIN-SUFFIX', label: '域名后缀', placeholder: '例如 example.com' },
  { value: 'DOMAIN', label: '精确域名', placeholder: '例如 api.example.com' },
  { value: 'PROCESS-NAME', label: '进程名', placeholder: '例如 Chrome 或 Steam.exe' }
];

export const quickRuleActions: ReadonlyArray<{ action: UserRuleAction; label: string }> = [
  { action: 'DIRECT', label: '直连' },
  { action: 'PROXY', label: '代理' },
  { action: 'REJECT', label: '拦截' }
];

export const filterOptions: ReadonlyArray<{ key: ConnectionFilter; label: string }> = [
  { key: 'all', label: '全部' },
  { key: 'proxy', label: '代理' },
  { key: 'direct', label: '直连' }
];

function isIpLiteral(value: string): boolean {
  if (/^\d{1,3}(?:\.\d{1,3}){3}$/.test(value)) return true;
  return value.includes(':');
}

function isValidRuleDomain(host: string): boolean {
  if (!host || host.length > 253 || host.startsWith('.') || host.endsWith('.') || isIpLiteral(host)) {
    return false;
  }
  const labels = host.split('.');
  for (const label of labels) {
    if (!label || label.length > 63 || label.startsWith('-') || label.endsWith('-')) return false;
    if (!/^[a-z0-9_-]+$/.test(label)) return false;
  }
  return true;
}

export function formatUserRuleType(type: UserRuleType): string {
  if (type === 'DOMAIN') return '精确域名';
  if (type === 'PROCESS-NAME') return '进程名';
  return '域名后缀';
}

function hasControlChar(value: string): boolean {
  for (let i = 0; i < value.length; i += 1) {
    const code = value.charCodeAt(i);
    if (code <= 0x1f || code === 0x7f) return true;
  }
  return false;
}

export function validateUserRuleInput(
  input: UserRuleInput
): { ok: true; input: UserRuleInput } | { ok: false; error: string } {
  const trimmed = input.value.trim();
  if (!trimmed) {
    return { ok: false, error: input.type === 'PROCESS-NAME' ? '请输入进程名' : '请输入域名' };
  }
  if (trimmed.length > 256 || hasControlChar(trimmed)) {
    return { ok: false, error: '规则匹配内容无效' };
  }
  if (/[,;]/.test(trimmed)) {
    return { ok: false, error: '规则匹配内容不能包含逗号或分号' };
  }
  if (input.type === 'PROCESS-NAME') {
    if (/[/\\:]/.test(trimmed)) {
      return { ok: false, error: '进程名不能包含路径分隔符' };
    }
    return { ok: true, input: { type: input.type, value: trimmed, action: input.action } };
  }
  if (/\s/.test(trimmed)) {
    return { ok: false, error: '域名不能包含空格' };
  }
  let normalized = trimmed.toLowerCase();
  if (input.type === 'DOMAIN-SUFFIX') {
    normalized = normalized.replace(/^\*\./, '').replace(/^\.+/, '');
  }
  normalized = normalized.replace(/\.+$/, '');
  if (!isValidRuleDomain(normalized)) {
    return { ok: false, error: isIpLiteral(normalized) ? '请输入有效的域名（不支持 IP 地址）' : '请输入有效的域名' };
  }
  return { ok: true, input: { type: input.type, value: normalized, action: input.action } };
}

export function deriveRuleInputForConnection(
  conn: Pick<ActiveConnection, 'host' | 'destinationIP' | 'process'>,
  action: UserRuleAction
): UserRuleInput | null {
  const rawHost = conn.host?.trim().replace(/\.+$/, '');
  if (rawHost && !isIpLiteral(rawHost)) {
    const lower = rawHost.toLowerCase();
    const parts = lower.split('.');
    const value = parts.length >= 3 && parts[0] === 'www' ? parts.slice(1).join('.') : lower;
    return { type: 'DOMAIN-SUFFIX', value, action };
  }
  const processName = conn.process?.trim();
  if (processName && !/^mihomo(?:\.exe)?$/i.test(processName)) {
    return { type: 'PROCESS-NAME', value: processName, action };
  }
  return null;
}

export function formatUserRuleAction(action: UserRuleAction): string {
  if (action === 'DIRECT') return '直连';
  if (action === 'REJECT') return '拦截';
  return '代理';
}

export function ruleMatchKey(target: Pick<UserRuleInput, 'type' | 'value'>): string {
  return target.type + ':' + (target.type === 'PROCESS-NAME' ? target.value : target.value.toLowerCase());
}

const ruleNames: Record<string, string> = {
  MATCH: '默认',
  DOMAIN: '精确域名',
  DOMAINSUFFIX: '域名后缀',
  DOMAINKEYWORD: '域名关键词',
  DOMAINREGEX: '域名正则',
  IPCIDR: 'IP 网段',
  IPCIDR6: 'IPv6 网段',
  RULESET: '规则集',
  PROCESSNAME: '进程名',
  PROCESSPATH: '进程路径',
  NETWORK: '网络类型',
  DSTPORT: '目标端口',
  SRCPORT: '来源端口'
};

export function ruleKind(rule: string): string {
  return ruleNames[rule.replace(/[-_]/g, '').toUpperCase()] || rule || '—';
}

export function formatConnectionDuration(start: string, nowMs: number): string {
  const startedAt = Date.parse(start);
  if (!Number.isFinite(startedAt)) return '—';
  const elapsedSec = Math.max(0, Math.floor((nowMs - startedAt) / 1000));
  if (elapsedSec < 60) return `${elapsedSec}s`;
  const minutes = Math.floor(elapsedSec / 60);
  const seconds = elapsedSec % 60;
  if (minutes < 60) return `${minutes}m ${String(seconds).padStart(2, '0')}s`;
  const hours = Math.floor(minutes / 60);
  if (hours >= 100) return `${Math.floor(hours / 24)}d ${hours % 24}h`;
  const remMinutes = minutes % 60;
  return `${hours}h ${String(remMinutes).padStart(2, '0')}m`;
}

export function filterConnections(
  connections: ActiveConnection[],
  filter: ConnectionFilter,
  query: string
): ActiveConnection[] {
  const q = query.trim().toLowerCase();
  if (!q && filter === 'all') return connections;
  const matches = (value?: string) => value?.toLowerCase().includes(q);
  const multiple = q.includes(' ');
  const displayQuery = /[\u0080-\uffff]/.test(q);
  return connections.filter((conn) => {
    if (filter !== 'all' && (filter === 'direct') !== isDirectConnection(conn)) return false;
    return (
      !q ||
      matches(conn.host) ||
      matches(conn.process) ||
      matches(conn.rule) ||
      matches(conn.rulePayload) ||
      matches(conn.destinationIP) ||
      matches(conn.destinationPort) ||
      matches(conn.network) ||
      matches(conn.sourceIP) ||
      conn.chains?.some(matches) ||
      (displayQuery && (matches(ruleKind(conn.rule)) || (q === '直连' && isDirectConnection(conn)))) ||
      (multiple &&
        matches(
          [
            conn.host,
            conn.destinationIP,
            conn.destinationPort,
            conn.process,
            conn.rule,
            conn.rulePayload,
            ...(conn.chains ?? [])
          ].join(' ')
        ))
    );
  });
}
