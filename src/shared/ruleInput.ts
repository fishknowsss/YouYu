import type { UserRuleInput } from './ipc';
import { formatIp, ipBytes } from './ip';

function isIpLiteral(value: string): boolean {
  if (/^\d{1,3}(?:\.\d{1,3}){3}$/.test(value)) return true;
  return value.includes(':');
}

export function isValidRuleDomain(host: string): boolean {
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

export function normalizeIpCidr(value: string): string | null {
  const [ip, prefix, ...extra] = value.split('/');
  const bytes = ipBytes(ip);
  if (!bytes || extra.length) return null;
  // Only bare IPv4-mapped IPv6 addresses can be converted to IPv4.
  if (prefix !== undefined && ip.includes(':') && bytes.length === 4) return null;
  const bits = Number(prefix ?? bytes.length * 8);
  if (prefix !== undefined && (!/^(?:0|[1-9]\d{0,2})$/.test(prefix) || bits > bytes.length * 8)) return null;
  for (let i = 0; i < bytes.length; i++) {
    const keep = Math.min(8, Math.max(0, bits - i * 8));
    bytes[i] &= 0xff << (8 - keep);
  }
  return `${formatIp(bytes)}/${bits}`;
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
