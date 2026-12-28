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
  { value: 'DOMAIN-KEYWORD', label: '域名关键词', placeholder: '例如 openai 或 internal' },
  { value: 'IP-CIDR', label: 'IP 网段', placeholder: '例如 10.0.0.0/8 或 1.1.1.1' },
  { value: 'PROCESS-NAME', label: '进程名', placeholder: '例如 Chrome 或 Steam.exe' },
  { value: 'PROCESS-PATH', label: '进程路径', placeholder: '例如 /Applications/App.app/Contents/MacOS/App' }
];

export const quickRuleActions: ReadonlyArray<{ action: UserRuleAction; label: string }> = [
  { action: 'DIRECT', label: '直连' },
  { action: 'PROXY', label: '代理' },
  { action: 'REJECT', label: '拦截' }
];

export const filterOptions: ReadonlyArray<{ value: ConnectionFilter; label: string }> = [
  { value: 'all', label: '全部' },
  { value: 'proxy', label: '代理' },
  { value: 'direct', label: '直连' }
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

function isValidIPv4(value: string): boolean {
  const parts = value.split('.');
  if (parts.length !== 4) return false;
  return parts.every((part) => /^\d{1,3}$/.test(part) && Number(part) >= 0 && Number(part) <= 255);
}

function isValidIPv6(value: string): boolean {
  if (!value.includes(':') || /[^0-9a-f:.]/i.test(value)) return false;
  try {
    new URL(`http://[${value}]/`);
    return true;
  } catch {
    return false;
  }
}

function normalizeIpCidr(value: string): string | null {
  const slash = value.indexOf('/');
  if (slash >= 0) {
    const ip = value.slice(0, slash);
    const maskText = value.slice(slash + 1);
    if (!/^\d{1,3}$/.test(maskText)) return null;
    const mask = Number(maskText);
    if (isValidIPv4(ip) && mask >= 0 && mask <= 32) return `${ip}/${mask}`;
    if (isValidIPv6(ip) && mask >= 0 && mask <= 128) return `${ip.toLowerCase()}/${mask}`;
    return null;
  }
  if (isValidIPv4(value)) return `${value}/32`;
  if (isValidIPv6(value)) return `${value.toLowerCase()}/128`;
  return null;
}

export function formatUserRuleType(type: UserRuleType): string {
  switch (type) {
    case 'DOMAIN':
      return '精确域名';
    case 'DOMAIN-KEYWORD':
      return '域名关键词';
    case 'IP-CIDR':
      return 'IP 网段';
    case 'PROCESS-NAME':
      return '进程名';
    case 'PROCESS-PATH':
      return '进程路径';
    default:
      return '域名后缀';
  }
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
    if (input.type === 'PROCESS-NAME') return { ok: false, error: '请输入进程名' };
    if (input.type === 'PROCESS-PATH') return { ok: false, error: '请输入进程路径' };
    if (input.type === 'IP-CIDR') return { ok: false, error: '请输入 IP 或 CIDR 网段' };
    if (input.type === 'DOMAIN-KEYWORD') return { ok: false, error: '请输入域名关键词' };
    return { ok: false, error: '请输入域名' };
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
  if (input.type === 'PROCESS-PATH') {
    if (!/[/\\]/.test(trimmed)) {
      return { ok: false, error: '请输入包含路径分隔符的完整进程路径' };
    }
    return { ok: true, input: { type: input.type, value: trimmed, action: input.action } };
  }
  if (input.type === 'IP-CIDR') {
    if (/\s/.test(trimmed)) {
      return { ok: false, error: 'IP 网段不能包含空格' };
    }
    const normalized = normalizeIpCidr(trimmed);
    if (!normalized) {
      return { ok: false, error: '请输入有效的 IP 或 CIDR 网段' };
    }
    return { ok: true, input: { type: input.type, value: normalized, action: input.action } };
  }
  if (input.type === 'DOMAIN-KEYWORD') {
    if (/\s/.test(trimmed)) {
      return { ok: false, error: '域名关键词不能包含空格' };
    }
    return { ok: true, input: { type: input.type, value: trimmed.toLowerCase(), action: input.action } };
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
  const host = conn.host.trim().toLowerCase().replace(/\.+$/, '');
  if (isValidRuleDomain(host)) return { type: 'DOMAIN', value: host, action };
  const ip = normalizeIpCidr((conn.destinationIP || host).trim().replace(/^\[|\]$/g, ''));
  return ip ? { type: 'IP-CIDR', value: ip, action } : null;
}

export function ruleScope(input: UserRuleInput) {
  switch (input.type) {
    case 'DOMAIN':
      return '仅 ' + input.value;
    case 'DOMAIN-SUFFIX':
      return input.value + ' 及其所有子域';
    case 'PROCESS-NAME':
      return '所有名为 ' + input.value + ' 的进程';
    case 'IP-CIDR':
      return '仅目标 IP ' + input.value.split('/')[0];
    default:
      return input.value;
  }
}

export function quickScopes(conn: ActiveConnection, root: string) {
  const list: { label: string; input: UserRuleInput }[] = [];
  const add = (label: string, type: UserRuleType, value: string) => {
    const result = validateUserRuleInput({ type, value, action: 'DIRECT' });
    if (result.ok) list.push({ label, input: result.input });
  };
  const initial = deriveRuleInputForConnection(conn, 'DIRECT');
  if (initial?.type === 'DOMAIN') {
    add('精确域名', 'DOMAIN', initial.value);
    add('域名后缀', 'DOMAIN-SUFFIX', initial.value);
    if (root && initial.value.endsWith('.' + root)) add('根域名及子域', 'DOMAIN-SUFFIX', root);
  }
  if (initial?.type === 'IP-CIDR') add('目标 IP', 'IP-CIDR', initial.value);
  else if (conn.destinationIP) add('目标 IP', 'IP-CIDR', conn.destinationIP);
  if (conn.process && !/^mihomo(?:\.exe)?$/i.test(conn.process)) add('整个应用', 'PROCESS-NAME', conn.process);
  return list;
}

export function sortByMeasure<T>(rows: readonly T[], measure: (row: T) => number, factor: number): T[] {
  return rows
    .map((row) => ({ row, key: measure(row) }))
    .sort((a, b) => factor * (a.key - b.key))
    .map((item) => item.row);
}

export function formatUserRuleAction(action: UserRuleAction): string {
  if (action === 'DIRECT') return '直连';
  if (action === 'REJECT') return '拦截';
  return '代理';
}

export function ruleMatchKey(target: Pick<UserRuleInput, 'type' | 'value'>): string {
  return target.type + ':' + target.value.toLowerCase();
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
