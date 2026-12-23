import { describe, expect, it } from 'vitest';
import { createDevYouYuApi } from '../../site/demo-api';

describe('createDevYouYuApi', () => {
  it('previews the app flow in a browser without Electron preload', async () => {
    const api = createDevYouYuApi();

    expect(await api.getSnapshot()).toMatchObject({
      status: 'stopped',
      currentNode: '自动选择',
      subscriptionUrl: '',
      ruleProfile: 'ruleset',
      features: {
        dnsEnhanced: true,
        tunEnabled: false,
        strictRouteEnabled: true,
        subscriptionRefreshIntervalHours: 12
      }
    });

    await api.saveSettings({ subscriptionUrl: 'https://example.com/sub' }, 'advanced-save');
    const running = await api.start();

    expect(running.status).toBe('running');
    expect(running.subscriptionUrl).toBe('https://example.com/sub');
    expect(running.nodes.length).toBeGreaterThan(0);

    const selected = await api.selectNode('日本 01');

    expect(selected.currentNode).toBe('日本 01');
    expect(selected.nodes.find((node) => node.name === '日本 01')?.active).toBe(true);
    const connectivity = await api.testAllConnectivity();
    expect(connectivity).toHaveLength(15);
    expect(connectivity.map((result) => result.key)).not.toContain('github');
    await expect(api.cancelOperation('dev-operation')).resolves.toBe(false);
  });

  it('starts the preview flow when updating nodes from a saved subscription', async () => {
    const api = createDevYouYuApi();

    await api.saveSettings({ subscriptionUrl: ' https://example.com/sub ' }, 'advanced-save');
    await expect(api.updateSubscription()).resolves.toMatchObject({ status: 'stopped', subscriptionRevision: 1 });
    const updated = await api.updateSubscription(undefined, 'start');

    expect(updated.status).toBe('running');
    expect(updated.subscriptionUrl).toBe('https://example.com/sub');
    expect(updated.nodes.length).toBeGreaterThan(0);
  });

  it('requires a subscription before starting or updating nodes', async () => {
    const api = createDevYouYuApi();

    await expect(api.start()).rejects.toThrow('missing subscription url');
    await expect(api.updateSubscription()).rejects.toThrow('missing subscription url');
  });

  it('starts and refreshes a local subscription without registration', async () => {
    const api = createDevYouYuApi();

    await api.saveSettings({ subscriptionUrl: 'https://example.com/sub' }, 'advanced-save');

    await expect(api.start()).resolves.toMatchObject({ status: 'running' });
    const next = await api.updateSubscription();
    expect(next.trafficIdentity).toBeUndefined();
    expect(next.cloudEnabled).toBeFalsy();
    expect(next.subscriptionUrl).toBe('https://example.com/sub');
  });

  it('provides a safe and repeatable README screenshot preset', async () => {
    const api = createDevYouYuApi({ preset: 'readme' });
    const snapshot = await api.getSnapshot();
    const connectivity = await api.testAllConnectivity();

    expect(snapshot).toMatchObject({
      status: 'running',
      currentNode: '日本 01',
      subscriptionUrl: 'https://example.com/sub/demo-profile',
      cloudEnabled: false,
      traffic: { totalSource: 'local' }
    });
    expect(snapshot.trafficIdentity).toBeUndefined();
    await expect(api.registerTrafficIdentity({ name: '测试', passphrase: 'pass' })).rejects.toThrow(
      '演示环境不提供云服务'
    );
    expect(connectivity).toHaveLength(15);
    for (const result of connectivity) {
      expect(result.ip).toMatch(/^(192\.0\.2\.|198\.51\.100\.|203\.0\.113\.)/);
      expect(result.region).toBe('演示区域');
      expect(result.chains).toEqual(['DEMO', '日本 01']);
    }

    const installing = await createDevYouYuApi({ preset: 'readme', updateStatus: 'installing' }).getSnapshot();
    expect(installing.update).toMatchObject({
      status: 'installing',
      message: '已开始自动安装，无需操作'
    });

    const rerouting = await createDevYouYuApi({ preset: 'readme', updateStatus: 'rerouting' }).getSnapshot();
    expect(rerouting.update).toMatchObject({
      status: 'downloading',
      percent: 18,
      message: '线路不稳定，已自动切换重试'
    });

    const notice = await createDevYouYuApi({ preset: 'readme', noticeTone: 'warning' }).getSnapshot();
    expect(notice.userNotice).toMatchObject({
      revision: 1,
      tone: 'warning'
    });
    expect(Date.parse(notice.userNotice?.expiresAt ?? '')).toBeGreaterThan(Date.now());
  });

  it('keeps network overview synchronized across start, node switch, stop and repair', async () => {
    const api = createDevYouYuApi({ preset: 'readme' });
    const initial = await api.getSnapshot();
    expect(initial.network).toMatchObject({ region: '日本', colo: 'Tokyo' });

    const switched = await api.selectNode('新加坡 01');
    expect(switched.network).toMatchObject({ region: '新加坡', colo: 'SIN' });
    expect(switched.network?.publicIP).not.toBe(initial.network?.publicIP);

    const stopped = await api.stop();
    expect(stopped.network?.publicIP).toBeUndefined();
    expect(stopped.network?.region).toBeUndefined();
    expect(stopped.network?.colo).toBeUndefined();

    const restarted = await api.start();
    expect(restarted.network?.publicIP).toBeTruthy();

    const repaired = await api.repair();
    expect(repaired.network?.publicIP).toBeUndefined();
    expect(repaired.network?.region).toBeUndefined();
    expect(repaired.network?.colo).toBeUndefined();
  });

  it('supports connections, favorites, multi-subscription profiles, openAtLogin, and LAN/port settings', async () => {
    const api = createDevYouYuApi({ preset: 'readme' });
    const conns = await api.getConnections();
    expect(conns.connections.length).toBeGreaterThan(0);

    const firstId = conns.connections[0].id;
    await expect(api.closeConnection(firstId)).resolves.toBe(true);
    const afterOne = await api.getConnections();
    expect(afterOne.connections.find((item) => item.id === firstId)).toBeUndefined();

    const closedAll = await api.closeConnections();
    expect(closedAll.runtime.activeConnections).toBe(0);
    expect((await api.getConnections()).connections).toHaveLength(0);

    const toggled = await api.toggleFavoriteNode('新加坡 01');
    expect(toggled.favoriteNodes).toContain('新加坡 01');
    expect(toggled.nodes.find((n) => n.name === '新加坡 01')?.favorite).toBe(true);

    const savedManual = await api.saveSubscriptionProfile({
      name: '测试手填',
      kind: 'manual',
      nodeLinks: 'vless://a@example.com:443#NodeA',
      activate: true
    });
    const manualProfile = savedManual.subscriptions.find((s) => s.name === '测试手填');
    expect(manualProfile).toMatchObject({ kind: 'manual', nodeCount: 1 });
    expect(savedManual.activeSubscriptionId).toBe(manualProfile?.id);

    const switchedBack = await api.selectSubscriptionProfile('demo-main');
    expect(switchedBack.activeSubscriptionId).toBe('demo-main');

    const deleted = await api.deleteSubscriptionProfile(manualProfile!.id);
    expect(deleted.subscriptions.find((s) => s.id === manualProfile!.id)).toBeUndefined();

    const loginOn = await api.setOpenAtLogin(true);
    expect(loginOn.openAtLogin).toBe(true);

    const lanUpdated = await api.saveSettings(
      { allowLan: true, customMixedPort: 8899, themePreference: 'dark' },
      'advanced-save'
    );
    expect(lanUpdated.features.allowLan).toBe(true);
    expect(lanUpdated.features.customMixedPort).toBe(8899);
    expect(lanUpdated.features.themePreference).toBe('dark');
    expect(lanUpdated.network?.mixedPort).toBe(8899);
    expect(lanUpdated.network?.lanAddresses).toEqual(['192.168.1.24']);
  });

  it('supports user rules, offline rule matching, policy group selection, and flag/emoji nodes', async () => {
    const api = createDevYouYuApi({ preset: 'readme' });
    const initial = await api.getSnapshot();
    expect(initial.nodes.some((n) => n.name === '🇹🇼 台湾 01 🎞')).toBe(true);
    expect(initial.policyGroups.map((g) => g.name)).toEqual(['AI', '开发平台', 'Telegram', 'Discord', '国际媒体']);

    const added = await api.addUserRule({ type: 'DOMAIN-SUFFIX', value: 'Example.ORG', action: 'DIRECT' });
    const createdRule = added.userRules.find((r) => r.value === 'example.org');
    expect(createdRule).toMatchObject({ type: 'DOMAIN-SUFFIX', value: 'example.org', action: 'DIRECT' });

    // Deduplicates same type+value and updates action
    const updated = await api.addUserRule({ type: 'DOMAIN-SUFFIX', value: 'example.org', action: 'REJECT' });
    expect(updated.userRules.filter((r) => r.value === 'example.org')).toHaveLength(1);
    expect(updated.userRules.find((r) => r.value === 'example.org')?.action).toBe('REJECT');

    const matchedUser = await api.matchRule('https://api.example.org/v1');
    expect(matchedUser).toMatchObject({
      query: 'api.example.org',
      matched: true,
      ruleType: 'DOMAIN-SUFFIX',
      rulePayload: 'example.org',
      target: 'REJECT',
      source: 'user'
    });

    const matchedAi = await api.matchRule('openai.com');
    expect(matchedAi).toMatchObject({
      matched: true,
      target: 'AI',
      exitNode: '美国 01',
      source: 'ruleset'
    });

    const removed = await api.removeUserRule(createdRule!.id);
    expect(removed.userRules.find((r) => r.id === createdRule!.id)).toBeUndefined();

    const customGroup = await api.selectGroupNode('AI', '🇹🇼 台湾 01 🎞');
    expect(customGroup.policyGroups.find((g) => g.name === 'AI')).toMatchObject({
      current: '🇹🇼 台湾 01 🎞',
      isCustom: true,
      resolvedNode: '🇹🇼 台湾 01 🎞'
    });

    const resetGroup = await api.selectGroupNode('AI', '');
    expect(resetGroup.policyGroups.find((g) => g.name === 'AI')).toMatchObject({
      current: '节点选择',
      isCustom: false,
      resolvedNode: '日本 01'
    });

    const subProfile = await api.saveSettings({ ruleProfile: 'subscription' }, 'advanced-save');
    expect(subProfile.policyGroups).toEqual([]);
  });
});
