import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import type { AppSnapshot } from '../../src/shared/ipc';
import { Settings } from '../../src/renderer/pages/Settings';

describe('settings diagnostic export', () => {
  it('keeps permission recovery in the running app', () => {
    const snapshot = createSnapshot(0);
    snapshot.diagnostics.issueKind = 'permission';
    const html = renderSettings('', snapshot);
    expect(html).toContain('权限不足，请重试');
    expect(html).not.toMatch(/管理员|重启|重新打开/);
  });

  it('renders cloud-managed fields as read-only when the account lacks permission', () => {
    const snapshot = createSnapshot(0);
    snapshot.trafficIdentity = {
      userId: 'user-1',
      deviceId: 'device-1',
      name: '测试用户',
      registeredAt: '2026-08-11T00:00:00.000Z'
    };
    snapshot.configSource = 'global';
    snapshot.remoteSubscriptionUrl = snapshot.subscriptionUrl;
    snapshot.remoteConfigReady = true;
    snapshot.cloudRuleProfile = 'subscription';
    snapshot.canEditManagedConfig = false;

    const html = renderSettings('', snapshot);

    expect(html).toContain('订阅（跟随全局，只读）');
    expect(html).toContain('规则来源（只读）');
    const editable = renderSettings('', { ...snapshot, canEditManagedConfig: true });
    expect(editable).toContain('跟随全局，请在云服务中编辑');
    expect(editable).toContain('规则来源（云端管理）');
    expect(editable).not.toContain('同步');
    expect(editable).toMatch(/<input[^>]*type="password"[^>]*disabled/);
    expect(html).toMatch(/<input[^>]*disabled=""[^>]*placeholder="https:\/\/\.\.\."/);
  });

  it('keeps the local subscription editable if a registered user has no cloud configuration', () => {
    const snapshot = createSnapshot(0);
    snapshot.trafficIdentity = {
      userId: 'user-1',
      deviceId: 'device-1',
      name: '测试用户',
      registeredAt: '2026-08-11T00:00:00.000Z'
    };
    snapshot.remoteConfigReady = false;

    const html = renderSettings('', snapshot);
    expect(html).toContain('订阅（仅本机）');
    expect(html).not.toMatch(/<input[^>]*disabled/);
    expect(html).not.toContain('同步');
  });

  it('has no embedded source or external sync button in either distribution', () => {
    const html = renderSettings('', createSnapshot(0));
    expect(html).not.toContain('内置');
    expect(html).not.toContain('同步');
    expect(html).toContain('订阅（仅本机）');
  });

  it('places the diagnostic label to the left of a concise export button', () => {
    const html = renderToStaticMarkup(
      <Settings
        snapshot={createSnapshot(37)}
        busy={false}
        busyLabel=""
        message=""
        onRepair={vi.fn()}
        onSave={vi.fn()}
        onExportDiagnostics={vi.fn()}
        onCheckUpdate={vi.fn()}
        onInstallUpdate={vi.fn()}
      />
    );

    expect(html).toContain('class="settings-diagnostics-bar"');
    expect(html).toContain('class="settings-diagnostics-summary" role="status" aria-live="polite" aria-atomic="true"');
    expect(html).toContain('错误 0 条');
    expect(html).not.toContain('37 条');
    expect(html).toContain(
      'class="secondary-button settings-footer-action settings-diagnostics-export settings-action-export"'
    );
    expect(html).toContain('>导出</button>');
    expect(html).toContain('class="secondary-button settings-footer-action settings-action-update"');
    expect(html).toContain('>检查更新</button>');
    expect(html).toContain('class="settings-action-status is-error"');
    expect(html).toContain('DNS 异常，点击修复');
  });

  it('shows a disabled in-progress export action', () => {
    const html = renderToStaticMarkup(
      <Settings
        snapshot={createSnapshot(37)}
        busy
        busyLabel="导出中"
        message=""
        onRepair={vi.fn()}
        onSave={vi.fn()}
        onExportDiagnostics={vi.fn()}
        onCheckUpdate={vi.fn()}
        onInstallUpdate={vi.fn()}
      />
    );

    expect(html).toMatch(
      /<button class="secondary-button settings-footer-action settings-diagnostics-export settings-action-export" disabled="">导出中<\/button>/
    );
  });

  it.each([0, 200])('omits the session log count: %s', (logCount) => {
    const snapshot = createSnapshot(logCount);
    snapshot.diagnostics.issueKind = undefined;
    snapshot.diagnostics.errorCount = 2;

    const html = renderSettings('', snapshot);
    expect(html).toContain('错误 2 条');
    expect(html).not.toContain(`${logCount} 条`);
  });

  it('keeps long diagnostic messages visible alongside the export action', () => {
    const longMessage = `无法连接后台：${'网络路径仍不可用'.repeat(12)}`;
    const html = renderSettings(longMessage, createSnapshot(200));

    expect(html).toContain(longMessage);
    expect(html).not.toContain('200 条');
    expect(html).toContain('>导出</button>');
  });

  it.each(['请重新登记', '没有可用节点'])('shows the current action error before a diagnostic issue: %s', (message) => {
    const html = renderSettings(message, createSnapshot(37));

    expect(html).toContain('class="settings-action-status is-error"');
    expect(html).toContain(message);
    expect(html).not.toContain('DNS 异常，点击修复');
  });

  it('shows the diagnostic issue before a successful action status', () => {
    const html = renderSettings('已同步', createSnapshot(37));

    expect(html).toContain('class="settings-action-status is-error"');
    expect(html).toContain('DNS 异常，点击修复');
    expect(html).not.toContain('已同步');
  });

  it('shows a successful action status when there is no diagnostic issue', () => {
    const snapshot = createSnapshot(37);
    snapshot.diagnostics.issueKind = undefined;
    const html = renderSettings('已修复', snapshot);

    expect(html).toContain('class="settings-action-status"');
    expect(html).toContain('已修复');
    expect(html).not.toContain('class="settings-action-status is-error"');
  });

  it.each([
    ['global', '跟随全局'],
    ['user', '单独配置'],
    ['local', '仅本机']
  ] as const)('only permits changes to local fields outside the cloud module: %s', (configSource, label) => {
    const snapshot = createSnapshot(0);
    snapshot.configSource = configSource;
    snapshot.remoteSubscriptionUrl = configSource === 'local' ? undefined : snapshot.subscriptionUrl;
    const html = renderSettings('', snapshot);

    const managed = configSource !== 'local';
    expect(html).toContain('订阅（' + label + (managed ? '，只读' : '') + '）');
    const input = html.match(/<input[^>]*>/)?.[0];
    expect(input).toContain('value="' + snapshot.subscriptionUrl + '"');
    expect(input?.includes('disabled=""')).toBe(managed);
    expect(input?.includes('type="password"')).toBe(managed);
    expect(html).not.toContain('同步');
  });

  it.each(['net::ERR_NAME_NOT_RESOLVED', 'fetch failed (ENOTFOUND)'])(
    'shows a concise GitHub connection failure for update transport error: %s',
    (message) => {
      const snapshot = createSnapshot(0);
      snapshot.diagnostics.issueKind = undefined;
      snapshot.update = {
        ...snapshot.update,
        status: 'failed',
        message
      };

      expect(renderSettings('', snapshot)).toContain('下载失败，请检查网络后重试');
    }
  );

  it('announces update progress without making the rest of the page wait for visual polling', () => {
    const snapshot = createSnapshot(0);
    snapshot.update = {
      ...snapshot.update,
      status: 'downloading',
      availableVersion: '1.6.0',
      percent: 37,
      downloadPhase: 'downloading'
    };

    const html = renderSettings('', snapshot);
    expect(html).toContain('aria-busy="true"');
    expect(html).toContain('class="update-copy" role="status" aria-live="polite" aria-atomic="true"');
    expect(html).toContain('正在下载更新包 1.6.0 37%');
  });
});

function renderSettings(message: string, snapshot: AppSnapshot): string {
  return renderToStaticMarkup(
    <Settings
      snapshot={snapshot}
      busy={false}
      busyLabel=""
      message={message}
      onRepair={vi.fn()}
      onSave={vi.fn()}
      onExportDiagnostics={vi.fn()}
      onCheckUpdate={vi.fn()}
      onInstallUpdate={vi.fn()}
    />
  );
}

function createSnapshot(logCount: number): AppSnapshot {
  return {
    status: 'running',
    currentNode: '自动选择',
    nodes: [],
    nodeHealth: {
      nodeName: '自动选择',
      delayStatus: 'untested',
      availability: { status: 'untested', totalCount: 0 }
    },
    strategies: [],
    mode: 'rule',
    strategy: 'auto',
    ruleProfile: 'ruleset',
    features: {
      systemProxyEnabled: true,
      dnsEnhanced: true,
      snifferEnabled: true,
      tunEnabled: false,
      strictRouteEnabled: true,
      allowLan: false,
      subscriptionRefreshIntervalHours: 12
    },
    runtime: { activeConnections: 0, uploadTotal: 0, downloadTotal: 0 },
    traffic: {
      totalUpload: 0,
      totalDownload: 0,
      todayUpload: 0,
      todayDownload: 0,
      pendingUpload: 0,
      pendingDownload: 0,
      nodeUsage: {},
      reportStatus: 'idle'
    },
    subscriptionUrl: 'https://example.com/subscription',
    update: { currentVersion: '1.5.11', buildChannel: 'standard', updateChannel: 'latest', status: 'idle' },
    diagnostics: { logs: ['可见日志'], logCount, issueKind: 'dns' }
  };
}
