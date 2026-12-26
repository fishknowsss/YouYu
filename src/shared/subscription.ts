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
