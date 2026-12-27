import type { AppSnapshot, ProxyNode, WritableFeatureSettings } from '../../src/shared/ipc';
import { describe, expect, it } from 'vitest';
import preferences from '../../native/mygo/testdata/preferences.json';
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
    const fields = {
      name: '日本 02',
      delay: 80,
      delayCheckedAt: '2026-12-28T10:00:00Z',
      bandwidthMbps: 42,
      bandwidthCheckedAt: '2026-12-28T10:00:00Z',
      active: true,
      favorite: true,
      unstable: true,
      testState: 'testing'
    } satisfies Required<ProxyNode>;
    const node = { name: '日本 01', favorite: false };
    const before = { ...snapshot, nodes: [node] };
    expect(sameNodeView(before, { ...snapshot, nodes: [{ ...node }] })).toBe(true);
    for (const [field, value] of Object.entries(fields)) {
      const after = { ...snapshot, nodes: [{ ...node, [field]: value }] };
      expect(sameNodeView(before, after), field).toBe(false);
      expect(sameNodeView(after, before), field).toBe(false);
    }
    expect(
      same({
        ...snapshot,
        subscriptionUserinfo: { upload: 10, download: 20, total: 100 }
      })
    ).toBe(true);
  });

  it('round-trips all writable preferences in the demo and refreshes each changed setting', async () => {
    const api = createDevYouYuApi();
    const snapshot = await api.getSnapshot();
    const saved = await api.saveSettings(preferences as WritableFeatureSettings, 'advanced-save');
    expect(saved.features).toMatchObject(preferences);
    const baseKey = getSettingsRenderKey(snapshot);
    for (const [key, value] of Object.entries(preferences)) {
      const features = { ...snapshot.features, [key]: value };
      expect(getSettingsRenderKey({ ...snapshot, features }), key).not.toBe(baseKey);
    }
  });

  it('ignores traffic-only snapshots on settings but tracks settings, diagnostics and updates', async () => {
    const snapshot = await createDevYouYuApi().getSnapshot();
    const baseKey = getSettingsRenderKey(snapshot);
    for (const change of [
      { routeEpoch: 9 },
      { testEpoch: 11 },
      { currentNode: '新节点' },
      { subscriptionRevision: 99 }
    ]) {
      expect(getSettingsRenderKey({ ...snapshot, ...change })).not.toBe(baseKey);
    }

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
        update: { ...snapshot.update, status: 'checking' }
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
        network: { ...snapshot.network, mixedPort: 7890, lanAddresses: ['192.168.1.24'] }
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
