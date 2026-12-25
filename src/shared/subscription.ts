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

export function hasActiveSubscriptionSource(snapshot: SubscriptionSourceSnapshot): boolean {
  return Boolean(snapshot.subscriptionUrl.trim() || getManualNodeLinks(snapshot));
}

export function getEffectiveSubscriptionSourceKey(snapshot: SubscriptionSourceSnapshot): string {
  const active = getActiveSubscription(snapshot);
  if (active && active.kind === 'manual' && active.nodeLinks?.trim()) {
    return `manual:${active.id}`;
  }
  return snapshot.subscriptionUrl.trim();
}

export { validSubscriptionURL } from './subscriptionUrl';
