import { describe, expect, it } from 'vitest';
import {
  getActiveSubscription,
  getEffectiveSubscriptionSourceKey,
  getManualNodeLinks,
  hasActiveSubscriptionSource
} from '../../src/shared/subscription';

describe('shared subscription source semantics', () => {
  it('recognizes local url, remote url, and active manual node links aligned with Go HasActiveSource()', () => {
    expect(
      hasActiveSubscriptionSource({
        subscriptionUrl: 'https://example.com/sub',
        subscriptions: [],
        activeSubscriptionId: ''
      })
    ).toBe(true);

    expect(
      hasActiveSubscriptionSource({
        subscriptionUrl: '',
        remoteSubscriptionUrl: 'https://cloud.example.com/sub',
        subscriptions: [],
        activeSubscriptionId: ''
      })
    ).toBe(true);

    const manualSnapshot = {
      subscriptionUrl: '',
      subscriptions: [
        { id: 'manual-1', name: '自建节点', kind: 'manual' as const, nodeLinks: 'vless://demo@example.com:443#JP' }
      ],
      activeSubscriptionId: 'manual-1'
    };
    expect(hasActiveSubscriptionSource(manualSnapshot)).toBe(true);
    expect(getManualNodeLinks(manualSnapshot)).toBe('vless://demo@example.com:443#JP');
    expect(getEffectiveSubscriptionSourceKey(manualSnapshot)).toBe('manual:manual-1');
  });

  it('rejects blank manual links and orphan profiles when activeSubscriptionId is empty', () => {
    expect(
      hasActiveSubscriptionSource({
        subscriptionUrl: '',
        subscriptions: [{ id: 'manual-empty', name: '空节点', kind: 'manual', nodeLinks: '   \n  ' }],
        activeSubscriptionId: 'manual-empty'
      })
    ).toBe(false);

    expect(
      hasActiveSubscriptionSource({
        subscriptionUrl: '',
        subscriptions: [
          { id: 'manual-1', name: '自建节点', kind: 'manual', nodeLinks: 'vless://demo@example.com:443#JP' }
        ],
        activeSubscriptionId: ''
      })
    ).toBe(false);

    expect(
      hasActiveSubscriptionSource({
        subscriptionUrl: '',
        subscriptions: [{ id: 'url-1', name: '订阅 A', kind: 'url', url: 'https://example.com/a' }],
        activeSubscriptionId: 'missing-id'
      })
    ).toBe(false);
  });

  it('gives remoteSubscriptionUrl precedence over local activeSubscriptionId', () => {
    const snapshot = {
      subscriptionUrl: '',
      remoteSubscriptionUrl: 'https://cloud.example.com/sub',
      subscriptions: [
        { id: 'manual-1', name: '自建节点', kind: 'manual' as const, nodeLinks: 'vless://demo@example.com:443#JP' }
      ],
      activeSubscriptionId: 'manual-1'
    };
    expect(getActiveSubscription(snapshot)).toBeUndefined();
    expect(getManualNodeLinks(snapshot)).toBe('');
    expect(getEffectiveSubscriptionSourceKey(snapshot)).toBe('https://cloud.example.com/sub');
  });
});
