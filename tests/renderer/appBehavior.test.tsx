// @vitest-environment jsdom

import React from 'react';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { App } from '../../src/renderer/App';
import {
  createActionMessage,
  createNoticeMessage,
  createSuccessMessage,
  emptyActionMessage,
  type OperationKind
} from '../../src/renderer/actionMessages';
import { getActionErrorMessage, withTimeout } from '../../src/renderer/appActions';
import type { AppSnapshot } from '../../src/shared/ipc';
import { CloudTab } from '../../src/renderer/components/settings/CloudTab';
import { CloudConfigForm } from '../../src/renderer/desktop/CloudForms';
import { PowerButton } from '../../src/renderer/desktop/PowerButton';
import { AppShell } from '../../src/renderer/components/AppShell';
import { type AppController, useAppController } from '../../src/renderer/hooks/useAppController';
import { Home } from '../../src/renderer/pages/Home';
import { DemoMacTitlebar } from '../../site/demo-mac-titlebar';

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

// jsdom lacks modal dialog methods. Browser focus containment is exercised
// in the native WebView check, with no polyfill in the product.
if (!HTMLDialogElement.prototype.showModal) {
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  HTMLDialogElement.prototype.close = function () {
    this.open = false;
  };
}
let root: Root | undefined;

function findAction(container: HTMLElement, label: string) {
  const button = Array.from(container.querySelectorAll('button')).find((b) => b.textContent === label);
  if (!button) throw new Error('Missing action ' + label);
  return button;
}

afterEach(async () => {
  if (root) await act(async () => root?.unmount());
  root = undefined;
  document.body.replaceChildren();
  Object.defineProperty(window, 'youyu', { configurable: true, value: undefined });
  window.history.replaceState({}, '', '/');
});

describe('renderer action behavior', () => {
  afterEach(() => {
    vi.useRealTimers();
  });

  it('reports the operation that timed out and requests cancellation', async () => {
    vi.useFakeTimers();
    const onTimeout = vi.fn();
    const pending = withTimeout(new Promise<never>(() => undefined), 50, '同步', onTimeout);
    const rejection = expect(pending).rejects.toMatchObject({
      name: 'ActionTimeoutError',
      operation: '同步'
    });

    await vi.advanceTimersByTimeAsync(50);
    await rejection;

    expect(onTimeout).toHaveBeenCalledOnce();
    await expect(withTimeout(Promise.resolve('ok'), 50, '启动', onTimeout)).resolves.toBe('ok');
    expect(onTimeout).toHaveBeenCalledOnce();
  });

  it('keeps generic and operation-specific timeout copy separate', async () => {
    vi.useFakeTimers();
    const pending = withTimeout(new Promise<never>(() => undefined), 1, '修复');
    let timeoutError: unknown;
    void pending.catch((error) => {
      timeoutError = error;
    });

    await vi.advanceTimersByTimeAsync(1);

    expect(getActionErrorMessage(timeoutError)).toBe('修复超时');
    expect(getActionErrorMessage(new Error('operation timed out'))).toBe('操作超时');
    expect(getActionErrorMessage(new Error('remote config sync required'))).toBe('请先同步云端配置');
    expect(getActionErrorMessage(new Error('remote config update failed: 403'))).toBe('此账号未获配置修改权限');
  });

  async function runQuickStart(save: () => Promise<AppSnapshot>) {
    const stopped = { ...createRegisteredRendererSnapshot(), status: 'stopped' as const };
    stopped.features.tunEnabled = true;
    stopped.features.subscriptionRefreshIntervalHours = 0;
    const api = {
      getSnapshot: vi.fn(async () => stopped),
      onSnapshotUpdated: vi.fn(() => vi.fn()),
      saveSettings: vi.fn(save),
      repair: vi.fn(),
      start: vi.fn(),
      cancelOperation: vi.fn(async () => true),
      cancelNodeTests: vi.fn(async () => stopped),
      testAllNodes: vi.fn(),
      selectBestAutoNode: vi.fn()
    };
    Object.defineProperty(window, 'youyu', { configurable: true, value: api });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<App />));
    const button = container.querySelector<HTMLButtonElement>('.easy-power-button')!;
    await act(async () => button.click());
    return { api, button };
  }

  it('never starts a second operation if the window is closed during easy startup', async () => {
    const pending = deferred<AppSnapshot>();
    const { api } = await runQuickStart(() => pending.promise);
    await act(async () => root?.unmount());
    root = undefined;
    expect(api.cancelOperation).toHaveBeenCalledOnce();
    await act(async () => pending.resolve({ ...createRegisteredRendererSnapshot(), status: 'stopped' }));
    expect(api.getSnapshot).toHaveBeenCalledOnce();
    expect(api.start).not.toHaveBeenCalled();
    expect(api.repair).not.toHaveBeenCalled();
  });

  it('uses the running result from easy-start without another snapshot, start or batch of tests', async () => {
    const { api, button } = await runQuickStart(async () => createRegisteredRendererSnapshot());
    expect(api.getSnapshot).toHaveBeenCalledOnce();
    expect(api.saveSettings).toHaveBeenCalledExactlyOnceWith(
      { mode: 'rule', strategy: 'auto', selectedNode: null },
      'easy-start',
      expect.objectContaining({ requestId: expect.any(String) })
    );
    expect(api.start).not.toHaveBeenCalled();
    expect(api.testAllNodes).not.toHaveBeenCalled();
    expect(api.selectBestAutoNode).not.toHaveBeenCalled();
    expect(button.dataset.connectionPhase).toBe('running');
  });

  it('does not run a full repair or another start when the operation is replaced', async () => {
    const { api } = await runQuickStart(async () => {
      throw new Error('operation replaced');
    });
    expect(api.saveSettings).toHaveBeenCalledOnce();
    expect(api.repair).not.toHaveBeenCalled();
    expect(api.start).not.toHaveBeenCalled();
  });

  it('keeps registration single-flight across rapid duplicate submissions', async () => {
    const snapshot = createRegisteredRendererSnapshot();
    const firstRegistration = deferred<AppSnapshot>();
    const registerTrafficIdentity = vi
      .fn()
      .mockImplementationOnce(() => firstRegistration.promise)
      .mockResolvedValueOnce(snapshot);
    const api = {
      getSnapshot: vi.fn(async () => snapshot),
      registerTrafficIdentity,
      onSnapshotUpdated: vi.fn(() => () => undefined),
      cancelOperation: vi.fn(async () => undefined)
    } as unknown as NonNullable<Window['youyu']>;
    Object.defineProperty(window, 'youyu', { configurable: true, value: api });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    let controller: AppController | undefined;

    function RegistrationControllerProbe() {
      controller = useAppController();
      return <output data-busy={String(controller.busy)}>{controller.busyLabel}</output>;
    }

    await act(async () => root?.render(<RegistrationControllerProbe />));
    await act(async () => {
      await Promise.resolve();
      await Promise.resolve();
    });

    let firstSubmission: Promise<boolean> | undefined;
    await act(async () => {
      firstSubmission = controller?.registerTrafficIdentity({ name: 'Alice', passphrase: 'secret' });
      await controller?.registerTrafficIdentity({ name: 'Alice', passphrase: 'secret' });
      await Promise.resolve();
    });

    expect(registerTrafficIdentity).toHaveBeenCalledOnce();
    expect(container.querySelector('output')?.getAttribute('data-busy')).toBe('true');
    expect(container.querySelector('output')?.textContent).toBe('登记中');

    await act(async () => {
      firstRegistration.resolve(snapshot);
      await firstSubmission;
    });
    expect(container.querySelector('output')?.getAttribute('data-busy')).toBe('false');

    await act(async () => {
      await controller?.registerTrafficIdentity({ name: 'Alice', passphrase: 'secret' });
    });
    expect(registerTrafficIdentity).toHaveBeenCalledTimes(2);
  });

  it('connects locally only after an explicit, successful opt-out with no usable policy', async () => {
    const state: AppSnapshot = { ...createRegisteredRendererSnapshot(), status: 'stopped', remoteConfigReady: false };
    const local = { ...state, cloudEnabled: false, trafficIdentity: undefined };
    const api = {
      getSnapshot: vi.fn(async () => state),
      onSnapshotUpdated: vi.fn(() => () => undefined),
      setCloudEnabled: vi.fn(async () => local).mockRejectedValueOnce(new Error('无法保存云服务偏好')),
      start: vi.fn(async () => ({ ...local, status: 'running' as const }))
    };
    window.history.replaceState({}, '', '/?mode=advanced&page=settings');
    Object.defineProperty(window, 'youyu', { configurable: true, value: api });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<App />));
    expect(container.textContent).not.toContain('本机连接');
    await act(async () => clickVersionEntry(container.querySelector<HTMLButtonElement>('.version-chip')));
    expect(container.querySelector('.cloud-local-choice')?.textContent).toContain('停用云服务');
    expect(api.setCloudEnabled).not.toHaveBeenCalled();
    await act(async () => findAction(container, '本机连接').click());
    expect(api.start).not.toHaveBeenCalled();
    expect(container.querySelector('.cloud-status')?.textContent).toContain('无法保存');
    await act(async () => findAction(container, '本机连接').click());
    expect(api.setCloudEnabled).toHaveBeenLastCalledWith(false);
    expect(api.start).toHaveBeenCalledOnce();
    expect(container.querySelector('.settings-cloud-tab')).toBeNull();
  });

  it('allows opt-out during a slow sync and retains the newer pending state', async () => {
    const snapshot = createRegisteredRendererSnapshot();
    const sync = deferred<AppSnapshot>();
    const disable = deferred<AppSnapshot>();
    const api = {
      getSnapshot: vi.fn(async () => snapshot),
      syncRemoteConfig: vi.fn(() => sync.promise),
      setCloudEnabled: vi.fn(() => disable.promise),
      onSnapshotUpdated: vi.fn(() => () => undefined),
      cancelOperation: vi.fn(async () => true)
    };
    window.history.replaceState({}, '', '/?mode=advanced&page=settings');
    Object.defineProperty(window, 'youyu', { configurable: true, value: api });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<App />));
    await act(async () => clickVersionEntry(container.querySelector<HTMLButtonElement>('.version-chip')));
    const cloudTab = container.querySelector<HTMLElement>('.settings-cloud-tab');
    expect(cloudTab).toBeTruthy();
    const cloudAction = (label: string) => findAction(cloudTab!, label);
    await act(async () => cloudAction('同步').click());
    expect(cloudAction('同步').disabled).toBe(true);
    expect(cloudAction('切换用户').disabled).toBe(true);
    expect(cloudAction('停用').disabled).toBe(false);
    await act(async () => cloudAction('停用').click());
    expect(api.setCloudEnabled).toHaveBeenCalledWith(false);
    expect(cloudAction('停用').disabled).toBe(true);
    await act(async () => sync.reject(new Error('取消同步')));
    expect(container.querySelector('.cloud-status')?.textContent).toBe('停用中');
    expect(cloudAction('停用').disabled).toBe(true);
    expect(api.getSnapshot).toHaveBeenCalledOnce();
    await act(async () => disable.resolve({ ...snapshot, cloudEnabled: false }));
    expect(container.querySelector('.settings-cloud-tab')).toBeNull();
    expect(container.querySelector('[role="tab"][aria-selected="true"]')?.textContent).toBe('常规');
  });

  it('keeps the successful sync message out of the home diagnostics panel', async () => {
    vi.useFakeTimers();
    window.history.replaceState({}, '', '/?mode=advanced&page=settings');
    const snapshot = createRegisteredRendererSnapshot();
    snapshot.remoteConfigReady = true;
    const api = {
      getSnapshot: vi.fn(async () => snapshot),
      syncRemoteConfig: vi.fn(async () => snapshot),
      onSnapshotUpdated: vi.fn(() => () => undefined),
      cancelOperation: vi.fn(async () => undefined)
    } as unknown as NonNullable<Window['youyu']>;
    Object.defineProperty(window, 'youyu', { configurable: true, value: api });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<App />));
    await act(async () => Promise.resolve());
    await act(async () => clickVersionEntry(container.querySelector<HTMLButtonElement>('.version-chip')));
    const syncButton = findAction(container.querySelector<HTMLElement>('.settings-cloud-tab')!, '同步');
    await act(async () => syncButton.dispatchEvent(new MouseEvent('click', { bubbles: true })));
    expect(api.syncRemoteConfig).toHaveBeenCalledOnce();
    expect(container.querySelector('.cloud-status')?.textContent).toBe('已同步');

    await act(async () => {
      const homeButton = [...container.querySelectorAll('.nav-list button')].find(
        (button) => button.textContent === '首页'
      );
      homeButton?.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    });
    expect(container.querySelector('.diagnostics-status')?.textContent ?? '').not.toContain('已同步');

    await act(async () => vi.advanceTimersByTimeAsync(4000));

    expect(container.querySelector('.diagnostics-status')?.textContent ?? '').not.toContain('已同步');
  });

  it.each([
    { tab: '常规', action: 'switch', done: '已保存' },
    { tab: '网络与高级', action: '修复', done: '已修复' }
  ])('keeps the $done settings message out of the home diagnostics panel', async ({ tab, action, done }) => {
    window.history.replaceState({}, '', '/?mode=advanced&page=settings');
    const snapshot = createRegisteredRendererSnapshot();
    const saveSettings = vi.fn(async (_settings?: unknown, _intent?: unknown) => snapshot);
    const repair = vi.fn(async () => snapshot);
    const api = {
      getSnapshot: vi.fn(async () => snapshot),
      saveSettings,
      repair,
      onSnapshotUpdated: vi.fn(() => () => undefined),
      cancelOperation: vi.fn(async () => undefined)
    } as unknown as NonNullable<Window['youyu']>;
    Object.defineProperty(window, 'youyu', { configurable: true, value: api });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<App />));
    await act(async () => Promise.resolve());
    const tabButton = [...container.querySelectorAll<HTMLButtonElement>('[role="tab"]')].find(
      (candidate) => candidate.textContent === tab
    );
    await act(async () => tabButton?.click());

    if (action === 'switch') {
      const toggle = container.querySelector<HTMLButtonElement>('button[role="switch"][aria-label="启动时自动连接"]');
      expect(toggle).toBeTruthy();
      await act(async () => toggle?.click());
    } else {
      const actionButton = findAction(container, action);
      await act(async () => actionButton.click());
    }
    expect(container.textContent).toContain(done);

    await act(async () => {
      const homeButton = [...container.querySelectorAll('.nav-list button')].find(
        (candidate) => candidate.textContent === '首页'
      );
      homeButton?.dispatchEvent(new MouseEvent('click', { bubbles: true }));
    });

    expect(container.querySelector('.diagnostics-status')?.textContent ?? '').not.toContain(done);
    expect(action === 'switch' ? saveSettings : repair).toHaveBeenCalledOnce();
    if (action === 'switch') {
      expect(saveSettings.mock.calls[0]?.[0]).toEqual({ autoConnectOnLaunch: true });
      expect(saveSettings.mock.calls[0]?.[1]).toBe('advanced-save');
    }
  });

  it('exports diagnostics through the preload API and reports completion only after a saved file', async () => {
    window.history.replaceState({}, '', '/?mode=advanced&page=settings&tab=network');
    const snapshot = createRegisteredRendererSnapshot();
    const exportDiagnostics = vi.fn(async () => ({ canceled: false, exportedCount: 12 }));
    const api = {
      getSnapshot: vi.fn(async () => snapshot),
      exportDiagnostics,
      onSnapshotUpdated: vi.fn(() => () => undefined),
      cancelOperation: vi.fn(async () => undefined)
    } as unknown as NonNullable<Window['youyu']>;
    Object.defineProperty(window, 'youyu', { configurable: true, value: api });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<App />));
    await act(async () => Promise.resolve());
    const exportButton = findAction(container, '导出日志');

    await act(async () => {
      exportButton.dispatchEvent(new MouseEvent('click', { bubbles: true }));
      await Promise.resolve();
    });

    expect(exportDiagnostics).toHaveBeenCalledOnce();
    expect(container.textContent).toContain('已导出');
  });

  it('keeps the easy-mode recovery notice away from the seven-click advanced entry', async () => {
    const snapshot = createRegisteredRendererSnapshot();
    snapshot.status = 'stopped';
    snapshot.update = {
      ...snapshot.update,
      status: 'available',
      availableVersion: '1.6.10'
    };
    const api = {
      getSnapshot: vi.fn(async () => snapshot),
      saveSettings: vi.fn(async () => {
        throw new Error('Command failed: reg.exe query ProxyServer');
      }),
      repair: vi.fn(async () => snapshot),
      cancelNodeTests: vi.fn(async () => undefined),
      cancelOperation: vi.fn(async () => undefined),
      onSnapshotUpdated: vi.fn(() => () => undefined)
    } as unknown as NonNullable<Window['youyu']>;
    Object.defineProperty(window, 'youyu', { configurable: true, value: api });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<App />));
    await act(async () => Promise.resolve());
    const powerButton = container.querySelector<HTMLButtonElement>('.easy-power-button');
    expect(powerButton).toBeTruthy();

    await act(async () => {
      powerButton?.click();
      await new Promise((resolve) => setTimeout(resolve, 0));
    });

    const noticeStack = container.querySelector('.easy-notice-stack');
    const errorNotice = container.querySelector('.easy-error-notice');
    const updateNotice = container.querySelector('.easy-update-notice');
    expect(errorNotice?.parentElement).toBe(noticeStack);
    expect(errorNotice?.getAttribute('role')).toBe('alert');
    expect(errorNotice?.getAttribute('aria-atomic')).toBe('true');
    expect(updateNotice?.parentElement).toBe(noticeStack);
    expect(updateNotice?.getAttribute('role')).toBe('status');
    expect(updateNotice?.getAttribute('aria-live')).toBe('polite');
    expect(updateNotice?.getAttribute('aria-atomic')).toBe('true');

    const advancedEntry = container.querySelector<HTMLButtonElement>('.advanced-unlock-hotspot');
    expect(advancedEntry?.tabIndex).toBe(-1);
    await act(async () => {
      for (let count = 0; count < 7; count += 1) advancedEntry?.click();
    });

    expect(container.querySelector('.advanced-shell')).toBeTruthy();
    expect(container.querySelector('.easy-shell')).toBeNull();
  });

  it('navigates directly to the unified cloud settings tab after seven version clicks', async () => {
    window.history.replaceState({}, '', '/?mode=advanced&page=home');
    const snapshot = createRegisteredRendererSnapshot();
    const api = {
      getSnapshot: vi.fn(async () => snapshot),
      onSnapshotUpdated: vi.fn(() => () => undefined),
      cancelOperation: vi.fn(async () => undefined)
    } as unknown as NonNullable<Window['youyu']>;
    Object.defineProperty(window, 'youyu', { configurable: true, value: api });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<App />));
    await act(async () => Promise.resolve());
    const versionEntry = container.querySelector<HTMLButtonElement>('.version-chip');
    expect(versionEntry).toBeTruthy();

    await act(async () => clickVersionEntry(versionEntry));

    expect(container.querySelector('dialog')).toBeNull();
    expect(container.querySelector('.settings-workspace')).toBeTruthy();
    expect(container.querySelector('[role="tab"][aria-selected="true"]')?.textContent).toBe('云服务');
    expect(container.querySelector('.settings-cloud-tab')?.textContent).toContain('测试用户');
    expect(container.querySelector('.app-shell')?.hasAttribute('inert')).toBe(false);
  });

  it('offers a pending registration only after opt-in and prompts for the passphrase', async () => {
    window.history.replaceState({}, '', '/?mode=advanced');
    const snapshot = {
      ...createRegisteredRendererSnapshot(),
      cloudEnabled: true,
      trafficIdentity: undefined,
      registrationDraft: { name: '旧用户', deviceName: '旧设备' }
    };
    const registerTrafficIdentity = vi.fn();
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: { getSnapshot: async () => snapshot, onSnapshotUpdated: () => () => {}, registerTrafficIdentity }
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<App />));
    await act(async () => clickVersionEntry(container.querySelector<HTMLButtonElement>('.version-chip')));
    expect(container.querySelector<HTMLInputElement>('input[name=name]')?.value).toBe('旧用户');
    expect(container.querySelector<HTMLInputElement>('input[name=device-name]')?.value).toBe('旧设备');
    const password = container.querySelector<HTMLInputElement>('input[name=registration-passphrase]');
    expect(password?.value).toBe('');
    expect(document.activeElement).toBe(password);
    expect(registerTrafficIdentity).not.toHaveBeenCalled();
  });

  it('keeps the cloud user switch open and marks a rejected switch as an error', async () => {
    window.history.replaceState({}, '', '/?mode=advanced&page=settings');
    const snapshot = createRegisteredRendererSnapshot();
    const registerTrafficIdentity = vi.fn(async () => {
      throw new Error('traffic activation failed: 403');
    });
    const api = {
      getSnapshot: vi.fn(async () => snapshot),
      onSnapshotUpdated: vi.fn(() => () => undefined),
      cancelOperation: vi.fn(async () => undefined),
      registerTrafficIdentity
    } as unknown as NonNullable<Window['youyu']>;
    Object.defineProperty(window, 'youyu', { configurable: true, value: api });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<App />));
    await act(async () => Promise.resolve());
    await act(async () => clickVersionEntry(container.querySelector<HTMLButtonElement>('.version-chip')));

    await act(async () => findAction(container, '切换用户').click());
    const username = container.querySelector<HTMLInputElement>('input[name="name"]')!;
    expect(username.value).toBe('');
    expect(document.activeElement).toBe(username);
    await act(async () => setControlledInputValue(username, '其他用户'));
    const passphrase = container.querySelector<HTMLInputElement>('input[name="registration-passphrase"]')!;
    await act(async () => {
      setControlledInputValue(passphrase, 'wrong-passphrase');
    });
    const switchButton = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (button) => button.textContent === '切换'
    );
    expect(switchButton?.disabled).toBe(false);

    await act(async () => {
      switchButton?.click();
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(registerTrafficIdentity).toHaveBeenCalledOnce();
    expect(container.querySelector('.settings-cloud-tab')).toBeTruthy();
    const status = container.querySelector('.cloud-status');
    expect(status?.classList.contains('is-error')).toBe(true);
    expect(status?.textContent).toContain('口令不对');
    expect(username.value).toBe('其他用户');
    await act(async () => findAction(container, '取消').click());
    expect(container.querySelector('.cloud-account')?.textContent).toContain('测试用户');
    expect(container.querySelector('input[name="registration-passphrase"]')).toBeNull();
  });

  it('follows new diagnostics only while the reader remains at the bottom', async () => {
    window.history.replaceState({}, '', '/?mode=advanced');
    const snapshot = createRegisteredRendererSnapshot();
    snapshot.diagnostics = { logs: ['日志 1', '日志 2'], logCount: 2 };
    let listener: ((next: AppSnapshot) => void) | undefined;
    const api = {
      getSnapshot: vi.fn(async () => snapshot),
      onSnapshotUpdated: vi.fn((nextListener) => {
        listener = nextListener;
        return () => undefined;
      })
    } as unknown as NonNullable<Window['youyu']>;
    Object.defineProperty(window, 'youyu', { configurable: true, value: api });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<App />));

    const log = container.querySelector<HTMLElement>('.diagnostics-log')!;
    Object.defineProperties(log, {
      clientHeight: { configurable: true, value: 100 },
      scrollHeight: { configurable: true, value: 400 }
    });
    log.scrollTop = 300;
    await act(async () => log.dispatchEvent(new Event('scroll', { bubbles: true })));

    Object.defineProperty(log, 'scrollHeight', { configurable: true, value: 500 });
    await act(async () =>
      listener?.({ ...snapshot, diagnostics: { logs: ['日志 1', '日志 2', '日志 3'], logCount: 3 } })
    );
    expect(log.scrollTop).toBe(500);

    log.scrollTop = 100;
    await act(async () => log.dispatchEvent(new Event('scroll', { bubbles: true })));
    Object.defineProperty(log, 'scrollHeight', { configurable: true, value: 600 });
    await act(async () =>
      listener?.({ ...snapshot, diagnostics: { logs: ['日志 1', '日志 2', '日志 3', '日志 4'], logCount: 4 } })
    );

    expect(log.scrollTop).toBe(100);
    const jump = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (button) => button.textContent === '回到底部'
    );
    expect(jump).toBeTruthy();
    await act(async () => jump?.click());
    expect(log.scrollTop).toBe(600);
  });
});

function createRegisteredRendererSnapshot(): AppSnapshot {
  return {
    cloudEnabled: true,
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
      closeBehavior: 'tray',
      menuBarDisplay: 'icon',
      themePreference: 'system',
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
    trafficIdentity: {
      userId: 'user-1',
      deviceId: 'device-1',
      name: '测试用户',
      registeredAt: '2026-07-15T00:00:00.000Z'
    },
    subscriptionUrl: 'https://example.com/subscription',
    subscriptions: [],
    favoriteNodes: [],
    userRules: [],
    policyGroups: [],
    openAtLogin: false,
    update: {
      currentVersion: '1.5.11',
      buildChannel: 'standard',
      updateChannel: 'latest',
      status: 'idle'
    },
    diagnostics: { logs: ['运行正常'], logCount: 12 }
  };
}

function deferred<T>() {
  let resolve!: (value: T | PromiseLike<T>) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((resolvePromise, rejectPromise) => {
    resolve = resolvePromise;
    reject = rejectPromise;
  });
  return { promise, resolve, reject };
}

function setControlledInputValue(input: HTMLInputElement, value: string): void {
  const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set;
  setter?.call(input, value);
  input.dispatchEvent(new Event('input', { bubbles: true }));
}

function clickVersionEntry(entry: HTMLButtonElement | null | undefined): void {
  for (let count = 0; count < 7; count += 1) entry?.click();
}

describe('optional cloud settings tab', () => {
  const props = () => ({
    busy: false,
    message: emptyActionMessage,
    snapshot: { ...createRegisteredRendererSnapshot(), trafficIdentity: undefined },
    onRegister: vi.fn(async () => true),
    onEnable: vi.fn(async () => true),
    onUseLocal: vi.fn(async () => undefined),
    onSaveConfig: vi.fn(async () => true),
    onSync: vi.fn(async () => true),
    onCancel: vi.fn()
  });
  it('exposes no account, sync action or form before opting in', () => {
    const p = props();
    const html = renderToStaticMarkup(
      <CloudTab {...p} snapshot={{ ...createRegisteredRendererSnapshot(), cloudEnabled: false }} />
    );
    expect(html).toContain('>启用</button>');
    expect(html).not.toContain('测试用户');
    expect(html).not.toContain('>同步</button>');
    expect(html).not.toContain('<form');
  });
  it('provides a labelled form with name, optional device and password after opting in', async () => {
    const p = props();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<CloudTab {...p} />));
    expect(container.querySelector('dialog')).toBeNull();
    expect(container.querySelectorAll('input[required]')).toHaveLength(2);
    expect(container.querySelector<HTMLInputElement>('[name="device-name"]')?.maxLength).toBe(80);
    expect(container.querySelector<HTMLInputElement>('[name="registration-passphrase"]')?.maxLength).toBe(512);
    expect(container.querySelector('[type="password"]')?.getAttribute('autocomplete')).toBe('off');
    const name = container.querySelector<HTMLInputElement>('[name="name"]')!;
    expect(document.activeElement).toBe(name);
    await act(async () => setControlledInputValue(name, '测试'));
    expect(findAction(container, '登记').disabled).toBe(true);
    await act(async () =>
      setControlledInputValue(container.querySelector<HTMLInputElement>('[type="password"]')!, 'test')
    );
    expect(findAction(container, '登记').disabled).toBe(false);
    await act(async () => findAction(container, '登记').click());
    expect(p.onRegister).toHaveBeenCalledWith({ name: '测试', passphrase: 'test', deviceName: undefined });
    expect(name.value).toBe('');
  });
  it('keeps progress in an atomic live region and prevents duplicate actions', () => {
    const p = props();
    const html = renderToStaticMarkup(<CloudTab {...p} busy message={createActionMessage('登记中', 'neutral')} />);
    expect(html).toContain('aria-busy="true"');
    expect(html).toContain('aria-live="polite" aria-atomic="true">登记中');
    expect(html).toMatch(/<button[^>]*disabled=""[^>]*>登记<\/button>/);
  });

  it('recognizes active manual node subscriptions in CloudTab local fallback choice', () => {
    const p = props();
    const manualSnapshot: AppSnapshot = {
      ...createRegisteredRendererSnapshot(),
      status: 'stopped',
      remoteConfigReady: false,
      subscriptionUrl: '',
      activeSubscriptionId: 'manual-1',
      subscriptions: [
        { id: 'manual-1', name: '自建节点', kind: 'manual', nodeLinks: 'vless://demo@example.com:443#JP' }
      ]
    };
    const html = renderToStaticMarkup(<CloudTab {...p} snapshot={manualSnapshot} />);
    expect(html).toContain('使用本机订阅将停用云服务。');
    expect(html).toContain('>本机连接</button>');
  });

  it('refreshes CloudConfigForm on remote sync when clean, and protects unsaved drafts when dirty', async () => {
    const base: AppSnapshot = {
      ...createRegisteredRendererSnapshot(),
      remoteConfigReady: true,
      canEditManagedConfig: true,
      remoteSubscriptionUrl: 'https://cloud.example.com/v1',
      cloudRuleProfile: 'ruleset',
      configUpdatedAt: '2026-08-01T00:00:00.000Z'
    };
    const onSave = vi.fn(async () => true);
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root?.render(<CloudConfigForm snapshot={base} busy={false} onSave={onSave} onBack={vi.fn()} />)
    );
    const urlInput = container.querySelector<HTMLInputElement>('input[name="cloud-subscription"]')!;
    expect(urlInput.value).toBe('https://cloud.example.com/v1');

    // Clean form updates automatically when remote sync arrives
    await act(async () =>
      root?.render(
        <CloudConfigForm
          snapshot={{
            ...base,
            remoteSubscriptionUrl: 'https://cloud.example.com/v2',
            cloudRuleProfile: 'subscription',
            configUpdatedAt: '2026-08-01T00:05:00.000Z'
          }}
          busy={false}
          onSave={onSave}
          onBack={vi.fn()}
        />
      )
    );
    expect(urlInput.value).toBe('https://cloud.example.com/v2');

    // Once user edits draft, another remote sync must NOT overwrite the draft
    await act(async () => setControlledInputValue(urlInput, 'https://cloud.example.com/draft'));
    await act(async () =>
      root?.render(
        <CloudConfigForm
          snapshot={{
            ...base,
            remoteSubscriptionUrl: 'https://cloud.example.com/v3',
            configUpdatedAt: '2026-08-01T00:10:00.000Z'
          }}
          busy={false}
          onSave={onSave}
          onBack={vi.fn()}
        />
      )
    );
    expect(urlInput.value).toBe('https://cloud.example.com/draft');
  });

  it('keeps the background inert when the cloud dialog is modal', async () => {
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () =>
      root?.render(
        <AppShell page="home" usageMode="easy" inert onPageChange={() => undefined}>
          <main>受限内容</main>
        </AppShell>
      )
    );

    const shell = container.querySelector('.app-shell');
    expect(shell?.hasAttribute('inert')).toBe(true);
    expect(shell?.getAttribute('aria-hidden')).toBe('true');
  });

  it('marks only the selected advanced navigation item as the current page', async () => {
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () =>
      root?.render(
        <AppShell page="settings" usageMode="advanced" onPageChange={() => undefined}>
          <main>设置内容</main>
        </AppShell>
      )
    );

    const currentItems = container.querySelectorAll('.nav-list button[aria-current="page"]');
    expect(currentItems).toHaveLength(1);
    expect(currentItems[0]?.textContent).toBe('设置');
  });

  it('uses the advanced version chip as the sole cloud entry', async () => {
    const onCloudRequest = vi.fn();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () =>
      root?.render(
        <AppShell page="settings" usageMode="advanced" onPageChange={() => undefined} onCloudRequest={onCloudRequest}>
          <main>设置内容</main>
        </AppShell>
      )
    );

    const entry = container.querySelector<HTMLButtonElement>('.version-chip');
    expect(entry?.tagName).toBe('BUTTON');
    expect(entry?.getAttribute('aria-label')).toContain('当前版本 v');
    expect(entry?.getAttribute('aria-label')).not.toContain('重新登记');
    for (let count = 0; count < 6; count += 1) entry?.click();
    expect(onCloudRequest).not.toHaveBeenCalled();
    entry?.click();
    expect(onCloudRequest).toHaveBeenCalledOnce();
  });
});

describe('easy home connection feedback', () => {
  it('switches from startup activity to a completed running state as soon as the proxy is ready', () => {
    const snapshot = createRegisteredRendererSnapshot();
    snapshot.status = 'running';
    const html = renderToStaticMarkup(
      <Home
        usageMode="easy"
        snapshot={snapshot}
        busy
        operationKind="start"
        message={emptyActionMessage}
        onQuickStart={vi.fn()}
        onStart={vi.fn()}
        onStop={vi.fn()}
        onRepair={vi.fn()}
        onModeChange={vi.fn()}
        onStrategyChange={vi.fn()}
        onOpenNodes={vi.fn()}
        onUsageModeChange={vi.fn()}
        onInstallUpdate={vi.fn()}
      />
    );

    expect(html).toContain('easy-power-button running');
    expect(html).toContain('easy-connection-feedback is-running');
    expect(html).toContain('已连接');
    expect(html).not.toContain('is-starting');
    expect(html).not.toContain('startup-ring');
  });

  it('shows the stopped feedback immediately while the stop action is still busy', () => {
    const snapshot = createRegisteredRendererSnapshot();
    snapshot.status = 'stopped';
    const html = renderToStaticMarkup(
      <Home
        usageMode="easy"
        snapshot={snapshot}
        busy
        operationKind="stop"
        message={emptyActionMessage}
        onQuickStart={vi.fn()}
        onStart={vi.fn()}
        onStop={vi.fn()}
        onRepair={vi.fn()}
        onModeChange={vi.fn()}
        onStrategyChange={vi.fn()}
        onOpenNodes={vi.fn()}
        onUsageModeChange={vi.fn()}
        onInstallUpdate={vi.fn()}
      />
    );

    expect(html).toContain('easy-connection-feedback is-stopped');
    expect(html).toContain('未连接');
    expect(html).toMatch(
      /<button class="easy-power-button idle stopping"[^>]*data-connection-phase="stopped"[^>]*disabled=""/
    );
  });

  it.each<
    [
      phase: 'starting' | 'running' | 'stopping' | 'stopped' | 'failed',
      status: AppSnapshot['status'],
      busy: boolean,
      operationKind: OperationKind | undefined,
      label: string
    ]
  >([
    ['starting', 'stopped', true, 'start', '正在连接'],
    ['running', 'running', false, undefined, '已连接'],
    ['stopping', 'running', true, 'stop', '正在关闭'],
    ['stopped', 'stopped', false, undefined, '未连接'],
    ['failed', 'failed', false, undefined, '连接失败']
  ])('renders the %s state as an atomic polite status', (_phase, status, busy, operationKind, label) => {
    const snapshot = createRegisteredRendererSnapshot();
    snapshot.status = status;
    const html = renderToStaticMarkup(
      <Home
        usageMode="easy"
        snapshot={snapshot}
        busy={busy}
        operationKind={operationKind}
        message={emptyActionMessage}
        onQuickStart={vi.fn()}
        onStart={vi.fn()}
        onStop={vi.fn()}
        onRepair={vi.fn()}
        onModeChange={vi.fn()}
        onStrategyChange={vi.fn()}
        onOpenNodes={vi.fn()}
        onUsageModeChange={vi.fn()}
        onInstallUpdate={vi.fn()}
      />
    );

    expect(html).toContain(
      `class="easy-connection-feedback is-${_phase}" role="status" aria-live="polite" aria-atomic="true"`
    );
    expect(html).not.toContain('aria-busy');
    expect(html).toContain(label);
    if (_phase === 'starting') {
      expect(html).toMatch(
        /<button class="easy-power-button [^"]*" data-connection-phase="starting" aria-label="取消连接"/
      );
    }
    expect(html).toContain('class="easy-connection-announcement"');
    expect(html).not.toContain('easy-connection-label');
    expect(html).toContain('class="easy-power-button');
    expect(html).toContain('startup-mark');
  });

  it('shows a region fallback as information without a repair button', () => {
    const snapshot = createRegisteredRendererSnapshot();
    const html = renderToStaticMarkup(
      <Home
        usageMode="easy"
        snapshot={snapshot}
        busy={false}
        message={createNoticeMessage('日本节点均不可用，已自动切换至美国节点')}
        onQuickStart={vi.fn()}
        onStart={vi.fn()}
        onStop={vi.fn()}
        onRepair={vi.fn()}
        onModeChange={vi.fn()}
        onStrategyChange={vi.fn()}
        onOpenNodes={vi.fn()}
        onUsageModeChange={vi.fn()}
        onInstallUpdate={vi.fn()}
      />
    );

    expect(html).toContain('easy-info-notice');
    expect(html).toContain('日本节点均不可用，已自动切换至美国节点');
    expect(html).not.toContain('easy-error-notice');
    expect(html).not.toContain('修复');
  });
});

describe('advanced home diagnostics', () => {
  it('keeps raw registry commands and undecodable Windows output out of the visible diagnostics', () => {
    const snapshot = createRegisteredRendererSnapshot();
    const rawFailure =
      '2026-08-01 22:27:38 启动失败: Command failed: reg.exe query HKCU\\Software\\Microsoft\\Windows\\CurrentVersion\\Internet Settings /v ProxyServer ↩ ����: ϵͳ�Ҳ���ָ����ע������ֵ��';
    snapshot.status = 'failed';
    snapshot.diagnostics = { logs: [rawFailure], logCount: 1, lastError: rawFailure };

    const html = renderToStaticMarkup(
      <Home
        usageMode="advanced"
        snapshot={snapshot}
        busy={false}
        message={emptyActionMessage}
        onQuickStart={vi.fn()}
        onStart={vi.fn()}
        onStop={vi.fn()}
        onRepair={vi.fn()}
        onModeChange={vi.fn()}
        onStrategyChange={vi.fn()}
        onOpenNodes={vi.fn()}
        onUsageModeChange={vi.fn()}
        onInstallUpdate={vi.fn()}
      />
    );

    expect(html).toContain('启动失败: 系统代理设置读取失败');
    expect(html).not.toContain('Command failed: reg.exe');
    expect(html).not.toContain('ProxyServer');
    expect(html).not.toContain('����');
  });

  it('shows recent diagnostic entries without displaying the retained log total', () => {
    const snapshot = createRegisteredRendererSnapshot();
    snapshot.diagnostics = { logs: ['recent entry'], logCount: 200, errorCount: 3 };

    const html = renderToStaticMarkup(
      <Home
        usageMode="advanced"
        snapshot={snapshot}
        busy={false}
        message={emptyActionMessage}
        onQuickStart={vi.fn()}
        onStart={vi.fn()}
        onStop={vi.fn()}
        onRepair={vi.fn()}
        onModeChange={vi.fn()}
        onStrategyChange={vi.fn()}
        onOpenNodes={vi.fn()}
        onUsageModeChange={vi.fn()}
        onInstallUpdate={vi.fn()}
      />
    );

    expect(html).toContain('错误 3 条');
    expect(html).not.toContain('200 条');
    expect(html).toContain('recent entry');
  });

  it.each(['已同步', '已保存', '已修复'])('does not render %s above the diagnostic log', (message) => {
    const html = renderToStaticMarkup(
      <Home
        usageMode="advanced"
        snapshot={createRegisteredRendererSnapshot()}
        busy={false}
        message={createSuccessMessage(message)}
        onQuickStart={vi.fn()}
        onStart={vi.fn()}
        onStop={vi.fn()}
        onRepair={vi.fn()}
        onModeChange={vi.fn()}
        onStrategyChange={vi.fn()}
        onOpenNodes={vi.fn()}
        onUsageModeChange={vi.fn()}
        onInstallUpdate={vi.fn()}
      />
    );

    expect(html).not.toContain('diagnostics-status');
    expect(html).not.toContain(message);
  });

  it('keeps the diagnostics viewport on the latest log entry', async () => {
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const snapshot = {
      status: 'running',
      currentNode: '自动选择',
      traffic: {
        todayUpload: 0,
        todayDownload: 0,
        totalUpload: 0,
        totalDownload: 0,
        nodeUsage: {}
      },
      diagnostics: {
        logs: ['日志 1', '日志 2', '日志 3', '日志 4', '日志 5', '日志 6', '重复日志']
      },
      strategy: 'auto',
      mode: 'rule',
      nodeHealth: {
        delayStatus: 'untested',
        availability: { status: 'untested', totalCount: 10 }
      }
    } as AppSnapshot;
    const props = {
      usageMode: 'advanced' as const,
      snapshot,
      busy: false,
      message: emptyActionMessage,
      onQuickStart: vi.fn(),
      onStart: vi.fn(),
      onStop: vi.fn(),
      onRepair: vi.fn(),
      onModeChange: vi.fn(),
      onStrategyChange: vi.fn(),
      onOpenNodes: vi.fn(),
      onUsageModeChange: vi.fn(),
      onInstallUpdate: vi.fn()
    };

    await act(async () => root?.render(<Home {...props} />));
    expect(container.querySelector('.mode-strip button[aria-pressed="true"]')?.textContent).toBe('规则');
    expect(container.querySelector('.node-mode-toggle button[aria-pressed="true"]')?.textContent).toBe('自动');
    const log = container.querySelector<HTMLDivElement>('.diagnostics-log')!;
    Object.defineProperty(log, 'scrollHeight', { configurable: true, value: 240 });

    await act(async () =>
      root?.render(
        <Home
          {...props}
          snapshot={{
            ...snapshot,
            diagnostics: { logs: [...snapshot.diagnostics.logs, '重复日志'] }
          }}
        />
      )
    );

    expect(log.scrollTop).toBe(240);
    expect(log.lastElementChild?.textContent).toBe('重复日志');
  });

  it('uses a short status label when startup fails', async () => {
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const snapshot = {
      status: 'failed',
      currentNode: '自动选择',
      traffic: {
        todayUpload: 0,
        todayDownload: 0,
        totalUpload: 0,
        totalDownload: 0,
        nodeUsage: {}
      },
      diagnostics: { logs: [] },
      strategy: 'auto',
      mode: 'rule',
      nodeHealth: {
        delayStatus: 'untested',
        availability: { status: 'untested', totalCount: 0 }
      }
    } as unknown as AppSnapshot;

    await act(async () =>
      root?.render(
        <Home
          usageMode="advanced"
          snapshot={snapshot}
          busy={false}
          message={emptyActionMessage}
          onQuickStart={vi.fn()}
          onStart={vi.fn()}
          onStop={vi.fn()}
          onRepair={vi.fn()}
          onModeChange={vi.fn()}
          onStrategyChange={vi.fn()}
          onOpenNodes={vi.fn()}
          onUsageModeChange={vi.fn()}
          onInstallUpdate={vi.fn()}
        />
      )
    );

    expect(container.querySelector('.status-badge')?.textContent).toBe('异常');
  });

  it('routes cloud tab sync errors and success to the cloud status line', async () => {
    const snapshot = createRegisteredRendererSnapshot();
    const syncRemoteConfig = vi
      .fn()
      .mockRejectedValueOnce(new Error('无法连接远端配置'))
      .mockResolvedValueOnce(snapshot);
    const api = {
      getSnapshot: vi.fn(async () => snapshot),
      syncRemoteConfig,
      onSnapshotUpdated: vi.fn(() => () => undefined),
      cancelOperation: vi.fn(async () => true)
    };
    window.history.replaceState({}, '', '/?mode=advanced&page=settings&tab=cloud');
    Object.defineProperty(window, 'youyu', { configurable: true, value: api });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<App />));

    const syncButton = findAction(container.querySelector<HTMLElement>('.settings-cloud-tab')!, '同步');
    await act(async () => syncButton.click());
    const errorStatus = container.querySelector('.cloud-status');
    expect(errorStatus?.classList.contains('is-error')).toBe(true);
    expect(errorStatus?.textContent).toContain('无法连接远端配置');

    await act(async () => syncButton.click());
    const okStatus = container.querySelector('.cloud-status');
    expect(okStatus?.classList.contains('is-error')).toBe(false);
    expect(okStatus?.textContent).toContain('已同步');
  });

  it('keeps advanced home connection phases, power button state, and demo titlebar labels consistent', () => {
    const snapshot = createRegisteredRendererSnapshot();
    snapshot.runtime = {
      uploadPerSecond: Number.NaN,
      downloadPerSecond: -5,
      uploadTotal: 1024,
      downloadTotal: 2048,
      activeConnections: 7
    };
    const baseProps = {
      usageMode: 'advanced' as const,
      snapshot,
      busy: false,
      message: emptyActionMessage,
      onQuickStart: vi.fn(),
      onStart: vi.fn(),
      onStop: vi.fn(),
      onRepair: vi.fn(),
      onModeChange: vi.fn(),
      onStrategyChange: vi.fn(),
      onOpenNodes: vi.fn(),
      onUsageModeChange: vi.fn(),
      onInstallUpdate: vi.fn()
    };

    const stoppingHtml = renderToStaticMarkup(<Home {...baseProps} busy operationKind="stop" />);
    expect(stoppingHtml).toContain('connection-phase-stopping');
    expect(stoppingHtml).toContain('>正在关闭<');
    expect(stoppingHtml).toContain('0B/s');

    const unrelatedBusyHtml = renderToStaticMarkup(
      <Home {...baseProps} snapshot={{ ...snapshot, status: 'stopped' }} busy operationKind="repair" />
    );
    expect(unrelatedBusyHtml).toContain('connection-phase-stopped');
    expect(unrelatedBusyHtml).not.toContain('connection-phase-starting');

    const runningPowerHtml = renderToStaticMarkup(
      <PowerButton status="running" busy operationKind="start" onStart={vi.fn()} onStop={vi.fn()} />
    );
    expect(runningPowerHtml).toContain('data-connection-phase="running"');
    expect(runningPowerHtml).toContain('>停止代理<');

    const stoppedPowerHtml = renderToStaticMarkup(
      <PowerButton status="stopped" busy operationKind="stop" onStart={vi.fn()} onStop={vi.fn()} />
    );
    expect(stoppedPowerHtml).toContain('data-connection-phase="stopped"');
    expect(stoppedPowerHtml).toContain('>启动代理<');

    const container = document.createElement('div');
    container.innerHTML = renderToStaticMarkup(
      <DemoMacTitlebar usageMode="easy" onModeChange={vi.fn()} onPageChange={vi.fn()} />
    );
    const modeButton = container.querySelector<HTMLButtonElement>('.mac-mode-button');
    expect(modeButton?.getAttribute('aria-label')).toBe('切换为专业视图');
    expect(
      [...(modeButton?.querySelectorAll('span') ?? [])].every((span) => span.getAttribute('aria-hidden') === 'true')
    ).toBe(true);
  });
});
