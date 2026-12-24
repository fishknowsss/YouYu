import React from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { describe, expect, it, vi } from 'vitest';
import type { AppSnapshot } from '../../src/shared/ipc';
import {
  createErrorMessage,
  createSuccessMessage,
  emptyActionMessage,
  type ActionMessage
} from '../../src/renderer/actionMessages';
import { Settings, type SettingsTabKey } from '../../src/renderer/pages/Settings';

describe('settings diagnostic export', () => {
  it('keeps permission recovery in the running app', () => {
    const snapshot = createSnapshot(0);
    snapshot.diagnostics.issueKind = 'permission';
    const html = renderSettings('', snapshot, 'network');
    expect(html).toContain('权限不足，请重试');
    expect(html).not.toMatch(/管理员|重启|重新打开/);
  });

  it('renders cloud-managed fields as read-only when the account lacks permission', () => {
    const snapshot = createSnapshot(0);
    snapshot.cloudEnabled = true;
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

    const html = renderSettings('', snapshot, 'subscription');

    expect(html).toContain('当前订阅由云端托管');
    expect(html).toContain('跟随全局，只读');
    expect(html).toContain('前往云服务');
    expect(html).toContain('规则来源（只读）');
    const editable = renderSettings('', { ...snapshot, canEditManagedConfig: true }, 'subscription');
    expect(editable).toContain('跟随全局，请在云服务中编辑');
    expect(editable).toContain('规则来源（云端管理）');
    expect(editable).not.toContain('>同步</button>');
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

    const html = renderSettings('', snapshot, 'subscription');
    expect(html).not.toContain('当前订阅由云端托管');
    expect(html).toContain('新增订阅');
    expect(html).not.toContain('>同步</button>');
  });

  it('has no embedded source or external sync button in default local state', () => {
    const html = renderSettings('', createSnapshot(0), 'subscription');
    expect(html).not.toContain('内置');
    expect(html).not.toContain('>同步</button>');
    expect(html).not.toContain('>云服务</button>');
  });

  it('places the diagnostic label to the left of concise repair and export buttons', () => {
    const html = renderSettings('', createSnapshot(37), 'network');

    expect(html).toContain('class="settings-diagnostics-bar"');
    expect(html).toContain('class="settings-diagnostics-summary" role="status" aria-live="polite" aria-atomic="true"');
    expect(html).toContain('错误 0 条');
    expect(html).not.toContain('37 条');
    expect(html).toContain(
      'class="secondary-button settings-footer-action settings-diagnostics-export settings-action-export"'
    );
    expect(html).toContain('>导出日志</button>');
    expect(html).toContain('>修复</button>');
    expect(html).toContain('class="settings-action-status is-error"');
    expect(html).toContain('DNS 异常，点击修复');

    const generalHtml = renderSettings('', createSnapshot(37), 'general');
    expect(generalHtml).toContain('class="secondary-button settings-footer-action settings-action-update"');
    expect(generalHtml).toContain('>检查更新</button>');
    expect(generalHtml).toContain('class="secondary-button settings-footer-action settings-action-reset"');
    expect(generalHtml).toContain('>恢复推荐默认</button>');
    expect(generalHtml).toContain('桌面宠物');
    expect(generalHtml).toContain('<dialog class="settings-confirm-dialog"');
    expect(generalHtml).not.toContain('role="dialog"');
    expect(generalHtml).not.toContain('aria-modal');

    expect(html).toContain('测速目标');
    expect(html).toContain('测速超时');
    expect(html).not.toContain('自定义规则');
  });

  it('shows a disabled in-progress reset action on general settings', () => {
    const html = renderToStaticMarkup(
      <Settings
        snapshot={createSnapshot(0)}
        activeTab="general"
        busy
        operationKind="reset-settings"
        message={emptyActionMessage}
        onRepair={vi.fn()}
        onSave={vi.fn()}
        onResetSettings={vi.fn()}
        onExportDiagnostics={vi.fn()}
        onCheckUpdate={vi.fn()}
        onInstallUpdate={vi.fn()}
      />
    );

    expect(html).toMatch(
      /<button type="button" class="secondary-button settings-footer-action settings-action-reset" disabled="">恢复中<\/button>/
    );
  });

  it('shows a disabled in-progress export action', () => {
    const html = renderToStaticMarkup(
      <Settings
        snapshot={createSnapshot(37)}
        activeTab="network"
        busy
        operationKind="export-diagnostics"
        message={emptyActionMessage}
        onRepair={vi.fn()}
        onSave={vi.fn()}
        onExportDiagnostics={vi.fn()}
        onCheckUpdate={vi.fn()}
        onInstallUpdate={vi.fn()}
      />
    );

    expect(html).toMatch(
      /<button type="button" class="secondary-button settings-footer-action settings-diagnostics-export settings-action-export" disabled="">导出中<\/button>/
    );
  });

  it.each([0, 200])('omits the session log count: %s', (logCount) => {
    const snapshot = createSnapshot(logCount);
    snapshot.diagnostics.issueKind = undefined;
    snapshot.diagnostics.errorCount = 2;

    const html = renderSettings('', snapshot, 'network');
    expect(html).toContain('错误 2 条');
    expect(html).not.toContain(`${logCount} 条`);
  });

  it('keeps long diagnostic messages visible alongside the export action', () => {
    const longMessage = `无法连接后台：${'网络路径仍不可用'.repeat(12)}`;
    const html = renderSettings(createErrorMessage(longMessage), createSnapshot(200), 'network');

    expect(html).toContain(longMessage);
    expect(html).not.toContain('200 条');
    expect(html).toContain('>导出日志</button>');
  });

  it.each(['请重新登记', '没有可用节点', '自定义错误不依赖正则'])(
    'shows the current action error before a diagnostic issue: %s',
    (message) => {
      const html = renderSettings(createErrorMessage(message), createSnapshot(37), 'network');

      expect(html).toContain('class="settings-action-status is-error"');
      expect(html).toContain(message);
      expect(html).not.toContain('DNS 异常，点击修复');
    }
  );

  it('shows the diagnostic issue before a successful action status', () => {
    const html = renderSettings(createSuccessMessage('已同步'), createSnapshot(37), 'network');

    expect(html).toContain('class="settings-action-status is-error"');
    expect(html).toContain('DNS 异常，点击修复');
    expect(html).not.toContain('已同步');
  });

  it('shows a successful action status when there is no diagnostic issue', () => {
    const snapshot = createSnapshot(37);
    snapshot.diagnostics.issueKind = undefined;
    const html = renderSettings(createSuccessMessage('已修复'), snapshot, 'network');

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
    const html = renderSettings('', snapshot, 'subscription');

    const managed = configSource !== 'local';
    if (managed) {
      expect(html).toContain('当前订阅由云端托管');
      expect(html).toContain(`${label}，只读`);
      expect(html).not.toContain('新增订阅');
    } else {
      expect(html).not.toContain('当前订阅由云端托管');
      expect(html).toContain('新增订阅');
    }
    expect(html).not.toContain('>同步</button>');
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

      expect(renderSettings('', snapshot, 'general')).toContain('下载失败，请检查网络后重试');
    }
  );

  it('shows native Go update failure copy verbatim in general settings', () => {
    const snapshot = createSnapshot(0);
    snapshot.diagnostics.issueKind = undefined;
    snapshot.update = {
      ...snapshot.update,
      status: 'failed',
      message: '无法连接更新服务'
    };

    expect(renderSettings('', snapshot, 'general')).toContain('无法连接更新服务');
  });

  it('announces update progress without making the rest of the page wait for visual polling', () => {
    const snapshot = createSnapshot(0);
    snapshot.update = {
      ...snapshot.update,
      status: 'downloading',
      availableVersion: '1.6.0',
      percent: 37,
      downloadPhase: 'downloading'
    };

    const html = renderSettings('', snapshot, 'general');
    expect(html).toContain('aria-busy="true"');
    expect(html).toContain('class="update-copy" role="status" aria-live="polite" aria-atomic="true"');
    expect(html).toContain('正在下载更新包 1.6.0 37%');
  });
});

function renderSettings(
  message: ActionMessage | string,
  snapshot: AppSnapshot,
  activeTab: SettingsTabKey = 'general'
): string {
  const structured =
    typeof message === 'string' ? (message ? createSuccessMessage(message) : emptyActionMessage) : message;
  return renderToStaticMarkup(
    <Settings
      snapshot={snapshot}
      activeTab={activeTab}
      busy={false}
      message={structured}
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
      customMixedPort: 0,
      closeConnectionsOnNodeSwitch: true,
      autoConnectOnLaunch: false,
      desktopPetEnabled: true,
      closeBehavior: 'tray',
      menuBarDisplay: 'icon',
      themePreference: 'system',
      subscriptionRefreshIntervalHours: 12,
      delayTestTarget: 'auto',
      delayTestTimeoutMs: 2000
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
    subscriptions: [],
    favoriteNodes: [],
    userRules: [],
    openAtLogin: false,
    update: { currentVersion: '1.5.11', buildChannel: 'standard', updateChannel: 'latest', status: 'idle' },
    diagnostics: { logs: ['可见日志'], logCount, issueKind: 'dns' }
  };
}
