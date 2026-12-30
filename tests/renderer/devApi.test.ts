import { describe, expect, it } from 'vitest';
import { createDevYouYuApi } from '../../site/demo-api';

describe('createDevYouYuApi', () => {
  it('keeps domain shortcuts within registrable sites, including private suffixes', async () => {
    const api = createDevYouYuApi();
    expect(await api.getRuleDomain('www.example.co.jp')).toBe('example.co.jp');
    expect(await api.getRuleDomain('cdn.a.example.co.uk')).toBe('example.co.uk');
    expect(await api.getRuleDomain('docs.project.github.io')).toBe('project.github.io');
    for (const host of ['co.jp', 'github.io', '1.1.1.1', 'bad host']) expect(await api.getRuleDomain(host)).toBe('');
  });

  it('requires the same subscription confirmation at the demo API boundary', async () => {
    const api = createDevYouYuApi();
    const input = { kind: 'url' as const, name: 'sample', url: 'http://127.0.0.1/sub' };
    for (const url of [input.url, 'https://example.org/sub#x', 'https://example.org:0/sub']) {
      await expect(api.saveSubscriptionProfile({ ...input, url })).rejects.toThrow();
      await expect(api.saveSettings({ subscriptionUrl: url }, 'easy-start')).rejects.toThrow();
    }
    const result = await api.saveSubscriptionProfile({ ...input, allowLocal: true, activate: true });
    expect(result.subscriptionUrl).toBe(input.url);
  });

  it.each([
    ['192.0.2.129/24', '192.0.2.0/24'],
    ['2001:0DB8:ffff:abcd::42/33', '2001:db8:8000::/33'],
    ['::ffff:192.0.2.129', '192.0.2.129/32']
  ])('updates one canonical IP rule for %s', async (value, canonical) => {
    const api = createDevYouYuApi();
    const created = await api.addUserRule({ type: 'IP-CIDR', value, action: 'DIRECT' });
    const updated = await api.addUserRule({ type: 'IP-CIDR', value: canonical, action: 'REJECT' });
    expect(created.userRules[0].value).toBe(canonical);
    expect(updated.userRules).toEqual([{ ...created.userRules[0], action: 'REJECT' }]);
  });

  it('rejects explicit IPv4-mapped IPv6 prefixes', async () => {
    const api = createDevYouYuApi();
    await expect(
      api.addUserRule({ type: 'IP-CIDR', value: '::ffff:c000:281/120', action: 'DIRECT' })
    ).rejects.toThrow();
  });

  it('keeps IP targets out of domain matching and unmapped for network rules', async () => {
    const api = createDevYouYuApi();
    await api.addUserRule({ type: 'IP-CIDR', value: '192.0.2.0/24', action: 'DIRECT' });
    await api.addUserRule({ type: 'DOMAIN-SUFFIX', value: '1', action: 'REJECT' });
    expect((await api.testRuleMatch({ target: '1.1.1.1' })).source).toBe('builtin');
    expect(await api.testRuleMatch({ target: '[::ffff:192.0.2.1]:443' })).toMatchObject({
      target: '192.0.2.1',
      ruleType: 'IP-CIDR',
      policy: 'DIRECT'
    });
  });

  it('respects CIDR boundaries, host labels, and the selected rule source', async () => {
    const api = createDevYouYuApi({ preset: 'readme' });
    const probe = (target: string) => api.testRuleMatch({ target });
    await api.addUserRule({ type: 'IP-CIDR', value: '1.1.1.128/25', action: 'DIRECT' });
    await api.addUserRule({ type: 'IP-CIDR', value: '2001:db8::/33', action: 'REJECT' });
    expect(await probe('1.1.1.128:443')).toMatchObject({ source: 'user', policy: 'DIRECT' });
    expect(await probe('[2001:db8:7fff::1]:443')).toMatchObject({ source: 'user', policy: 'REJECT' });
    expect(await probe('https://[2001:db8::1]/')).toMatchObject({ source: 'user', policy: 'REJECT' });
    for (const input of ['1.1.1.127', '2001:db8:8000::1', 'notopenai.com', 'notqq.com']) {
      expect((await probe(input)).source).toBe('builtin');
    }
    expect((await probe('https://api.openai.com/path')).source).toBe('ruleset');
    await api.saveSettings({ ruleProfile: 'subscription' }, 'advanced-save');
    expect((await probe('api.openai.com')).source).not.toBe('ruleset');
    expect((await probe('2001:db8::1')).source).toBe('user');
  });

  it('previews the app flow in a browser without Electron preload', async () => {
    const api = createDevYouYuApi();

    expect(await api.getSnapshot()).toMatchObject({
      status: 'stopped',
      currentNode: '自动节点',
      subscriptionUrl: '',
      ruleProfile: 'ruleset',
      features: {
        dnsEnhanced: true,
        tunEnabled: false,
        strictRouteEnabled: true,
        desktopPetEnabled: true,
        delayTestTarget: 'auto',
        delayTestTimeoutMs: 2000,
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
    const keys = connectivity.map((result) => result.key);
    expect(keys).toEqual(expect.arrayContaining(['github', 'googleAiApi', 'googleSearch', 'youtube', 'tco']));
    for (const removed of ['steamCloud', 'microsoftStore', 'recaptcha', 'hcaptcha']) {
      expect(keys).not.toContain(removed);
    }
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
    const measured = await api.testConnectivity('steam');
    const next = await api.updateSubscription();
    expect(next.subscriptionUrl).toBe('https://example.com/sub');
    expect((await api.getTestSession('sites')).sites).toEqual([measured]);
  });

  it('provides a safe and repeatable README screenshot preset with non-stale live throughput', async () => {
    const api = createDevYouYuApi({ preset: 'readme', liveTraffic: true });
    const snapshot = await api.getSnapshot();
    const connectivity = await api.testAllConnectivity();
    const throughput = await api.getThroughput();

    expect(snapshot).toMatchObject({
      status: 'running',
      currentNode: '日本 01',
      subscriptionUrl: 'https://example.com/sub/demo-profile'
    });
    expect(throughput.length).toBeGreaterThan(0);
    expect(Date.now() - throughput[throughput.length - 1].at).toBeLessThanOrEqual(1500);
    expect(throughput[throughput.length - 1].down).toBeGreaterThan(0);
    expect(connectivity).toHaveLength(15);
    for (const result of connectivity) {
      expect(result.ip).toMatch(/^(192\.0\.2\.|198\.51\.100\.|203\.0\.113\.)/);
      expect(result.region).toBe('演示区域');
      expect(result.chains).toEqual([snapshot.currentNode, 'DEMO']);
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
  });

  it('keeps network overview synchronized across start, node switch, stop and repair', async () => {
    const api = createDevYouYuApi({ preset: 'readme' });
    const initial = await api.getSnapshot();
    expect(initial.network).toMatchObject({ region: '日本', colo: 'Tokyo' });

    const switched = await api.selectNode('新加坡 01');
    expect(switched.network).toMatchObject({ region: '新加坡', colo: 'SIN' });
    expect(switched.network?.publicIP).not.toBe(initial.network?.publicIP);
    expect((await api.testConnectivity('steam')).chains).toEqual([switched.currentNode, 'DEMO']);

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
    await api.testConnectivity('steam');
    await api.saveSubscriptionProfile({
      id: manualProfile!.id,
      name: '测试手填',
      kind: 'manual',
      nodeLinks: 'vless://b@example.com:443#NodeA'
    });
    expect((await api.getTestSession('sites')).sites).toEqual([]);

    const switchedBack = await api.selectSubscriptionProfile('demo-main');
    expect(switchedBack.activeSubscriptionId).toBe('demo-main');

    const deleted = await api.deleteSubscriptionProfile(manualProfile!.id);
    expect(deleted.subscriptions.find((s) => s.id === manualProfile!.id)).toBeUndefined();

    const loginOn = await api.setOpenAtLogin(true);
    expect(loginOn.openAtLogin).toBe(true);

    const lanUpdated = await api.saveSettings(
      {
        allowLan: true,
        customMixedPort: 8899,
        themePreference: 'dark',
        desktopPetEnabled: false,
        delayTestTarget: 'cloudflare',
        delayTestTimeoutMs: 5000
      },
      'advanced-save'
    );
    expect(lanUpdated.features.allowLan).toBe(true);
    expect(lanUpdated.features.customMixedPort).toBe(8899);
    expect(lanUpdated.features.themePreference).toBe('dark');
    expect(lanUpdated.features.desktopPetEnabled).toBe(false);
    expect(lanUpdated.features.delayTestTarget).toBe('cloudflare');
    expect(lanUpdated.features.delayTestTimeoutMs).toBe(5000);
    expect(lanUpdated.network?.mixedPort).toBe(8899);
    expect(lanUpdated.network?.lanAddresses).toEqual(['192.168.1.24']);

    const reset = await api.resetSettings();
    expect(reset.features).toMatchObject({
      allowLan: false,
      customMixedPort: 0,
      themePreference: 'system',
      desktopPetEnabled: true,
      delayTestTarget: 'auto',
      delayTestTimeoutMs: 2000
    });
    expect(reset.subscriptions.length).toBeGreaterThan(0);
    expect(reset.favoriteNodes).toContain('新加坡 01');
  });

  it('supports user rules and flag/emoji nodes', async () => {
    const api = createDevYouYuApi({ preset: 'readme' });
    const initial = await api.getSnapshot();
    expect(initial.nodes.some((n) => n.name === '🇹🇼 台湾 01 🎞')).toBe(true);

    const added = await api.addUserRule({ type: 'DOMAIN-SUFFIX', value: 'Example.ORG', action: 'DIRECT' });
    const createdRule = added.userRules.find((r) => r.value === 'example.org');
    expect(createdRule).toMatchObject({ type: 'DOMAIN-SUFFIX', value: 'example.org', action: 'DIRECT' });

    // Deduplicates same type+value and updates action
    const updated = await api.addUserRule({ type: 'DOMAIN-SUFFIX', value: 'example.org', action: 'REJECT' });
    expect(updated.userRules.filter((r) => r.value === 'example.org')).toHaveLength(1);
    expect(updated.userRules.find((r) => r.value === 'example.org')?.action).toBe('REJECT');

    const removed = await api.removeUserRule(createdRule!.id);
    expect(removed.userRules.find((r) => r.id === createdRule!.id)).toBeUndefined();
  });
});
