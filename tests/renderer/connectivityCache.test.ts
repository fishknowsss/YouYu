import { beforeEach, describe, expect, it } from 'vitest';
import { createDevYouYuApi } from '../../site/demo-api';
import {
  getConnectivityTestServiceKeysForTests,
  getConnectivityCacheKey,
  getConnectivityCacheKeysForTests,
  resetConnectivityCacheForTests,
  touchConnectivityCacheForTests
} from '../../src/renderer/pages/TestPage';

describe('connectivity test cache context', () => {
  beforeEach(resetConnectivityCacheForTests);

  it('uses the upgraded 15-site catalog with GitHub, Google AI API, Google Search, YouTube and t.co', () => {
    const keys = getConnectivityTestServiceKeysForTests();
    expect(keys).toHaveLength(15);
    expect(keys).toEqual(expect.arrayContaining(['github', 'googleAiApi', 'googleSearch', 'youtube', 'tco']));
    for (const removed of ['steamCloud', 'microsoftStore', 'recaptcha', 'hcaptcha']) {
      expect(keys).not.toContain(removed);
    }
  });
  it('does not share same-name node results across subscriptions', async () => {
    const snapshot = await createDevYouYuApi().getSnapshot();
    const base = {
      ...snapshot,
      currentNode: '自动选择',
      subscriptionUrl: 'https://example.com/a'
    };

    expect(getConnectivityCacheKey({ ...base, subscriptionUrl: 'https://example.com/b' })).not.toBe(
      getConnectivityCacheKey(base)
    );
    expect(
      getConnectivityCacheKey({
        ...base,
        subscriptionUrl: '',
        activeSubscriptionId: 'manual-a'
      })
    ).not.toBe(
      getConnectivityCacheKey({
        ...base,
        subscriptionUrl: '',
        activeSubscriptionId: 'manual-b'
      })
    );
  });

  it('invalidates results when routing configuration or node roster changes', async () => {
    const snapshot = await createDevYouYuApi().getSnapshot();
    const baseKey = getConnectivityCacheKey(snapshot);

    expect(
      getConnectivityCacheKey({
        ...snapshot,
        ruleProfile: snapshot.ruleProfile === 'subscription' ? 'ruleset' : 'subscription'
      })
    ).not.toBe(baseKey);
    expect(getConnectivityCacheKey({ ...snapshot, subscriptionRevision: 1 })).not.toBe(baseKey);
    for (const key of ['dnsSystemFallback', 'ipv6Enabled'] as const) {
      expect(
        getConnectivityCacheKey({ ...snapshot, features: { ...snapshot.features, [key]: !snapshot.features[key] } })
      ).not.toBe(baseKey);
    }
    expect(getConnectivityCacheKey({ ...snapshot, routeEpoch: 1 })).not.toBe(baseKey);
    expect(getConnectivityCacheKey({ ...snapshot, testEpoch: 1 })).not.toBe(baseKey);
    expect(
      getConnectivityCacheKey({
        ...snapshot,
        nodes: [...snapshot.nodes, { name: '新增节点' }]
      })
    ).not.toBe(baseKey);
    expect(
      getConnectivityCacheKey({
        ...snapshot,
        features: { ...snapshot.features, tunEnabled: !snapshot.features.tunEnabled }
      })
    ).not.toBe(baseKey);
    expect(
      getConnectivityCacheKey({
        ...snapshot,
        features: { ...snapshot.features, systemProxyEnabled: !snapshot.features.systemProxyEnabled }
      })
    ).not.toBe(baseKey);
    expect(
      getConnectivityCacheKey({
        ...snapshot,
        features: { ...snapshot.features, adBlockEnabled: false }
      })
    ).not.toBe(baseKey);
  });

  it('keeps recently read contexts when the LRU reaches its capacity', async () => {
    const snapshot = await createDevYouYuApi().getSnapshot();
    for (let revision = 0; revision < 12; revision += 1) {
      touchConnectivityCacheForTests(getConnectivityCacheKey({ ...snapshot, subscriptionRevision: revision }));
    }
    const firstKey = getConnectivityCacheKey({ ...snapshot, subscriptionRevision: 0 });
    const secondKey = getConnectivityCacheKey({ ...snapshot, subscriptionRevision: 1 });
    touchConnectivityCacheForTests(firstKey);
    touchConnectivityCacheForTests(getConnectivityCacheKey({ ...snapshot, subscriptionRevision: 12 }));

    expect(getConnectivityCacheKeysForTests()).toHaveLength(12);
    expect(getConnectivityCacheKeysForTests()).toContain(firstKey);
    expect(getConnectivityCacheKeysForTests()).not.toContain(secondKey);
  });

  it('keeps the cache stable for traffic counters and node delay refreshes', async () => {
    const snapshot = await createDevYouYuApi().getSnapshot();
    const baseKey = getConnectivityCacheKey(snapshot);

    expect(
      getConnectivityCacheKey({
        ...snapshot,
        runtime: { ...snapshot.runtime, uploadTotal: snapshot.runtime.uploadTotal + 1024 },
        nodes: snapshot.nodes.map((node) => ({ ...node, delay: (node.delay ?? 0) + 10 }))
      })
    ).toBe(baseKey);
  });
});
