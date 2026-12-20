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
});
