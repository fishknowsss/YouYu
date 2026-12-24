import type { AppSnapshot } from '../../src/shared/ipc';
import { describe, expect, it } from 'vitest';
import { createDevYouYuApi } from '../../site/demo-api';
import { sameNodeView } from '../../src/renderer/pages/NodeSelect';
import { getSettingsRenderKey } from '../../src/renderer/pages/Settings';

describe('renderer page render keys', () => {
  it('ignores traffic-only snapshots on the node page but tracks node-visible state', async () => {
    const snapshot = await createDevYouYuApi().getSnapshot();
    const same = (other: AppSnapshot) => sameNodeView(snapshot, other);
    expect(same({ ...snapshot, nodes: snapshot.nodes.map((x) => ({ ...x })) })).toBe(true);
    expect(same({ ...snapshot, subscriptionRevision: (snapshot.subscriptionRevision ?? 0) + 1 })).toBe(false);

    expect(
      same({
        ...snapshot,
        traffic: { ...snapshot.traffic, totalDownload: snapshot.traffic.totalDownload + 1024 },
        runtime: { ...snapshot.runtime, activeConnections: snapshot.runtime.activeConnections + 1 }
      })
    ).toBe(true);
    expect(same({ ...snapshot, currentNode: '另一个节点' })).toBe(false);
    expect(
      same({
        ...snapshot,
        nodes: [...snapshot.nodes, { name: '新增节点', delay: 80 }]
      })
    ).toBe(false);
    expect(
      sameNodeView(
        { ...snapshot, nodes: [{ name: '日本 01', delay: 80, favorite: false }] },
        { ...snapshot, nodes: [{ name: '日本 01', delay: 80, favorite: false }] }
      )
    ).toBe(true);
    expect(
      sameNodeView(
        { ...snapshot, nodes: [{ name: '日本 01', delay: 80, favorite: false }] },
        { ...snapshot, nodes: [{ name: '日本 01', delay: 80, favorite: true }] }
      )
    ).toBe(false);
    expect(
      same({
        ...snapshot,
        subscriptionUserinfo: { upload: 10, download: 20, total: 100 }
      })
    ).toBe(true);
  });

  it('ignores traffic-only snapshots on settings but tracks settings, diagnostics and updates', async () => {
    const snapshot = await createDevYouYuApi().getSnapshot();
    const baseKey = getSettingsRenderKey(snapshot);

    expect(
      getSettingsRenderKey({
        ...snapshot,
        diagnostics: { ...snapshot.diagnostics, logs: ['例行日志'], logCount: 200 }
      })
    ).toBe(baseKey);

    expect(
      getSettingsRenderKey({
        ...snapshot,
        diagnostics: { ...snapshot.diagnostics, errorCount: 2 }
      })
    ).not.toBe(baseKey);
    expect(
      getSettingsRenderKey({
        ...snapshot,
        traffic: { ...snapshot.traffic, totalUpload: snapshot.traffic.totalUpload + 1024 },
        runtime: { ...snapshot.runtime, uploadTotal: snapshot.runtime.uploadTotal + 1024 }
      })
    ).toBe(baseKey);
    expect(
      getSettingsRenderKey({
        ...snapshot,
        features: { ...snapshot.features, tunEnabled: !snapshot.features.tunEnabled }
      })
    ).not.toBe(baseKey);
    expect(
      getSettingsRenderKey({
        ...snapshot,
        features: { ...snapshot.features, systemProxyEnabled: !snapshot.features.systemProxyEnabled }
      })
    ).not.toBe(baseKey);
    expect(
      getSettingsRenderKey({
        ...snapshot,
        features: { ...snapshot.features, adBlockEnabled: false }
      })
    ).not.toBe(baseKey);
    expect(
      getSettingsRenderKey({
        ...snapshot,
        update: { ...snapshot.update, status: 'checking' }
      })
    ).not.toBe(baseKey);
    expect(
      getSettingsRenderKey({
        ...snapshot,
        cloudEnabled: !snapshot.cloudEnabled
      })
    ).not.toBe(baseKey);
    expect(
      getSettingsRenderKey({
        ...snapshot,
        openAtLogin: !snapshot.openAtLogin
      })
    ).not.toBe(baseKey);
    expect(
      getSettingsRenderKey({
        ...snapshot,
        features: { ...snapshot.features, customMixedPort: 7891 }
      })
    ).not.toBe(baseKey);
    expect(
      getSettingsRenderKey({
        ...snapshot,
        features: { ...snapshot.features, themePreference: 'dark' }
      })
    ).not.toBe(baseKey);
    expect(
      getSettingsRenderKey({
        ...snapshot,
        features: { ...snapshot.features, desktopPetEnabled: false }
      })
    ).not.toBe(baseKey);
    expect(
      getSettingsRenderKey({
        ...snapshot,
        features: { ...snapshot.features, delayTestTarget: 'cloudflare' }
      })
    ).not.toBe(baseKey);
    expect(
      getSettingsRenderKey({
        ...snapshot,
        features: { ...snapshot.features, delayTestTimeoutMs: 5000 }
      })
    ).not.toBe(baseKey);
    expect(
      getSettingsRenderKey({
        ...snapshot,
        network: { ...snapshot.network, mixedPort: 7890, lanAddresses: ['192.168.1.24'] }
      })
    ).not.toBe(baseKey);
    expect(
      getSettingsRenderKey({
        ...snapshot,
        trafficIdentity: {
          userId: 'user-1',
          deviceId: 'device-1',
          name: '测试用户',
          registeredAt: '2026-08-11T00:00:00.000Z'
        }
      })
    ).not.toBe(baseKey);
    expect(
      getSettingsRenderKey({
        ...snapshot,
        userRules: [{ id: 'r1', type: 'DOMAIN-SUFFIX', value: 'example.com', action: 'DIRECT' }]
      })
    ).not.toBe(baseKey);
  });
});
