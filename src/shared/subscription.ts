import type { AppSnapshot, SubscriptionProfile } from './ipc';

export type SubscriptionSourceSnapshot = Pick<
  AppSnapshot,
  'subscriptionUrl' | 'remoteSubscriptionUrl' | 'subscriptions' | 'activeSubscriptionId'
>;

export function getActiveSubscription(snapshot: SubscriptionSourceSnapshot): SubscriptionProfile | undefined {
  if (snapshot.remoteSubscriptionUrl?.trim()) return undefined;
  const activeId = snapshot.activeSubscriptionId?.trim();
  if (!activeId) return undefined;
  return snapshot.subscriptions?.find((item) => item.id === activeId);
}

export function getManualNodeLinks(snapshot: SubscriptionSourceSnapshot): string {
  const active = getActiveSubscription(snapshot);
  if (!active || active.kind !== 'manual') return '';
  return active.nodeLinks?.trim() ?? '';
}

export function hasActiveSubscriptionSource(snapshot: SubscriptionSourceSnapshot): boolean {
  return Boolean(
    snapshot.subscriptionUrl.trim() || snapshot.remoteSubscriptionUrl?.trim() || getManualNodeLinks(snapshot)
  );
}

export function getEffectiveSubscriptionSourceKey(snapshot: SubscriptionSourceSnapshot): string {
  const remote = snapshot.remoteSubscriptionUrl?.trim();
  if (remote) return remote;
  const active = getActiveSubscription(snapshot);
  if (active && active.kind === 'manual' && active.nodeLinks?.trim()) {
    return `manual:${active.id}`;
  }
  return snapshot.subscriptionUrl.trim();
}

export function validSubscriptionURL(value: string): boolean {
  if (!/^https:\/\/\S+$/i.test(value) || new TextEncoder().encode(value).length > 8192) return false;
  try {
    const url = new URL(value);
    return Boolean(url.hostname && !url.username && !url.password && !url.hash);
  } catch {
    return false;
  }
}
