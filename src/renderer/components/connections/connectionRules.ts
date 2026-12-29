import type { ActiveConnection, UserRuleAction, UserRuleInput, UserRuleType } from '../../../shared/ipc';
import { isValidRuleDomain, normalizeIpCidr, validateUserRuleInput } from '../../../shared/ruleInput';
import { isDirectConnection } from '../../utils/connection';

export { validateUserRuleInput };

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
