import type { AppSnapshot, SubscriptionProfile } from './ipc';

export type SubscriptionSourceSnapshot = Pick<
  AppSnapshot,
  'subscriptionUrl' | 'subscriptions' | 'activeSubscriptionId'
>;

export function getActiveSubscription(snapshot: SubscriptionSourceSnapshot): SubscriptionProfile | undefined {
  const activeId = snapshot.activeSubscriptionId?.trim();
  if (!activeId) return undefined;
  return snapshot.subscriptions?.find((item) => item.id === activeId);
}

export function getManualNodeLinks(snapshot: SubscriptionSourceSnapshot): string {
  const active = getActiveSubscription(snapshot);
  if (!active || active.kind !== 'manual') return '';
  return active.nodeLinks?.trim() ?? '';
}

export function hasLocalYamlSubscription(snapshot: SubscriptionSourceSnapshot): boolean {
  const active = getActiveSubscription(snapshot);
  return Boolean(active && active.kind === 'yaml' && active.id.trim());
}

export function hasActiveSubscriptionSource(snapshot: SubscriptionSourceSnapshot): boolean {
  return Boolean(snapshot.subscriptionUrl.trim() || getManualNodeLinks(snapshot) || hasLocalYamlSubscription(snapshot));
}

export function getEffectiveSubscriptionSourceKey(snapshot: SubscriptionSourceSnapshot): string {
  const active = getActiveSubscription(snapshot);
  if (active && active.kind === 'manual' && active.nodeLinks?.trim()) {
    return `manual:${active.id}`;
  }
  if (active && active.kind === 'yaml' && active.id.trim()) {
    return `yaml:${active.id}`;
  }
  return snapshot.subscriptionUrl.trim();
}

export {
  classifySubscriptionURL,
  validLocalSubscriptionURL,
  validSubscriptionURL,
  type SubscriptionURLKind
} from './subscriptionUrl';

// Only identify a draft here. Saving still requires native validation of every line.
export function clipboardNodeLinks(raw: string): string {
  if (raw.length > 200 * 1024) return '';
  let links = raw;
  if (!raw.includes('://')) {
    try {
      const bytes = atob(raw.replace(/\s/g, '').replace(/-/g, '+').replace(/_/g, '/'));
      links = new TextDecoder('utf-8', { fatal: true }).decode(Uint8Array.from(bytes, (c) => c.charCodeAt(0)));
    } catch {
      return '';
    }
  }
  const first = links
    .split(/\r?\n/)
    .map((s) => s.trim())
    .find((s) => s && !s.startsWith('#'));
  return first &&
    /^(?:ss|ssr|vmess|vless|trojan|hysteria|(?:hysteria2|hy2)(?:\+realm)?|tuic|socks(?:5h?)?|wireguard|anytls|mierus):\/\/\S/i.test(
      first
    )
    ? links.trim()
    : '';
}
