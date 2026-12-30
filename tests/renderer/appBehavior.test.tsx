// @vitest-environment jsdom

import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { renderToStaticMarkup } from 'react-dom/server';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { App } from '../../src/renderer/App';
import {
  createNoticeMessage,
  createSuccessMessage,
  emptyActionMessage,
  type OperationKind
} from '../../src/renderer/actionMessages';
import { getActionErrorMessage, withTimeout } from '../../src/renderer/appActions';
import type { AppSnapshot, NodeTestChange, NodeDelayResult } from '../../src/shared/ipc';
import { PowerButton } from '../../src/renderer/desktop/PowerButton';
import { AppShell } from '../../src/renderer/components/AppShell';
import { type AppController, useAppController } from '../../src/renderer/hooks/useAppController';
import { Home } from '../../src/renderer/pages/Home';
import { liveBusiness } from '../../src/renderer/desktop/business';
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
  vi.restoreAllMocks();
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
  });

  async function runQuickStart(save: () => Promise<AppSnapshot>) {
    const stopped = { ...createRegisteredRendererSnapshot(), status: 'stopped' as const };
    stopped.mode = 'global';
    stopped.strategy = 'manual';
    stopped.currentNode = '东京 1';
    stopped.features.tunEnabled = true;
    stopped.features.subscriptionRefreshIntervalHours = 0;
    const api = {
      getSnapshot: vi.fn(async () => stopped),
      onSnapshotUpdated: vi.fn(() => vi.fn()),
      saveSettings: vi.fn(),
      repair: vi.fn(),
      start: vi.fn(save),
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
    const errors = vi.spyOn(console, 'error');
    const { api } = await runQuickStart(() => pending.promise);
    expect(errors).not.toHaveBeenCalled();
    await act(async () => root?.unmount());
    root = undefined;
    expect(api.cancelOperation).toHaveBeenCalledOnce();
    await act(async () => pending.resolve({ ...createRegisteredRendererSnapshot(), status: 'stopped' }));
    expect(api.getSnapshot).toHaveBeenCalledOnce();
    expect(api.start).toHaveBeenCalledOnce();
    expect(api.repair).not.toHaveBeenCalled();
  });

  it('reconnects from easy view without replacing saved mode or manual selection', async () => {
    const { api, button } = await runQuickStart(async () => createRegisteredRendererSnapshot());
    expect(api.getSnapshot).toHaveBeenCalledOnce();
    expect(api.saveSettings).not.toHaveBeenCalled();
    expect(api.start).toHaveBeenCalledOnce();
    expect(api.testAllNodes).not.toHaveBeenCalled();
    expect(api.selectBestAutoNode).not.toHaveBeenCalled();
    expect(button.dataset.connectionPhase).toBe('running');
  });

  it.each(['.easy-gear', '.easy-status-capsule'])(
    'prioritizes recovery over an open compact panel %s',
    async (trigger) => {
      const snapshot = createRegisteredRendererSnapshot();
      const stopped = { ...snapshot, status: 'stopped' as const };
      let notify!: (next: AppSnapshot) => void;
      const api = {
        getSnapshot: async () => snapshot,
        onSnapshotUpdated: (listener: typeof notify) => {
          notify = listener;
          return () => {};
        },
        stop: vi.fn(async () => stopped),
        start: vi.fn(),
        selectBestAutoNode: vi.fn()
      };
      Object.defineProperty(window, 'youyu', { configurable: true, value: api });
      const container = document.createElement('div');
      document.body.append(container);
      root = createRoot(container);
      await act(async () => root?.render(<App />));
      const button = (s: string) => container.querySelector<HTMLButtonElement>(s)!;
      await act(async () => button(trigger).click());
      expect(button(trigger).getAttribute('aria-expanded')).toBe('true');
      await act(async () =>
        notify({
          ...snapshot,
          status: 'failed',
          update: { ...snapshot.update, status: 'available', availableVersion: '9.9.9' }
        })
      );
      expect(container.querySelector('.easy-gear,.easy-picker,.easy-update-notice,.easy-settings')).toBeNull();
      const recover = button('.easy-recover button');
      expect(document.activeElement).toBe(recover);
      await act(async () => recover.click());
      expect(api.stop).toHaveBeenCalledOnce();
      expect(api.start).not.toHaveBeenCalled();
      expect(api.selectBestAutoNode).not.toHaveBeenCalled();
      expect(button('.easy-power-button').dataset.connectionPhase).toBe('stopped');
      expect(button(trigger).getAttribute('aria-expanded')).toBe('false');
    }
  );

  it('does not run a full repair or another start when the operation is replaced', async () => {
    const { api } = await runQuickStart(async () => {
      throw new Error('operation replaced');
    });
    expect(api.saveSettings).not.toHaveBeenCalled();
    expect(api.repair).not.toHaveBeenCalled();
    expect(api.start).toHaveBeenCalledOnce();
  });

  it.each([
    { tab: '常规', action: 'switch', done: '已保存' },
    { tab: '网络', action: '修复', done: '已修复' }
  ])('keeps the $done settings message out of the home diagnostics panel', async ({ tab, action, done }) => {
    window.history.replaceState({}, '', '/?mode=advanced&page=settings');
    const snapshot = createRegisteredRendererSnapshot();
    const saveSettings = vi.fn(async (_settings?: unknown, _intent?: unknown) => ({
      ...snapshot,
      features: { ...snapshot.features, autoConnectOnLaunch: true }
    }));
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
      expect(toggle?.getAttribute('aria-checked')).toBe('true');
      expect(container.querySelector('.settings-top-status')).toBeNull();
      expect(container.textContent).not.toContain(done);
      await act(async () => findAction(container, '网络').click());
      expect(container.querySelector('.settings-action-status')).toBeNull();
    } else {
      const actionButton = findAction(container, action);
      await act(async () => actionButton.click());
      expect(container.textContent).toContain(done);
    }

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

  it('keeps newer edits over late state, reports a failed field and commits the next edit', async () => {
    window.history.replaceState({}, '', '/?mode=advanced&page=settings');
    let current = createRegisteredRendererSnapshot();
    const first = deferred<AppSnapshot>();
    const second = deferred<AppSnapshot>();
    const saveSettings = vi
      .fn()
      .mockReturnValueOnce(first.promise)
      .mockReturnValueOnce(second.promise)
      .mockImplementation(async (input) => ({ ...current, features: { ...current.features, ...input } }));
    let publish!: (s: AppSnapshot) => void;
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot: async () => current,
        saveSettings,
        onSnapshotUpdated: (handler: typeof publish) => {
          publish = handler;
          return () => {};
        }
      }
    });
    root = createRoot(document.body.appendChild(document.createElement('div')));
    await act(async () => root?.render(<App />));
    const [, connect, pet] = document.querySelectorAll<HTMLButtonElement>('[role=switch]');
    const click = (button: HTMLButtonElement) => act(async () => button.click());
    const states = () => [connect, pet].map((b) => b.getAttribute('aria-checked'));
    await click(connect);
    expect(states()).toEqual(['true', 'true']);
    await click(pet);
    await click(connect);
    await click(connect);
    await click(connect);
    expect(saveSettings).toHaveBeenCalledOnce();
    expect(states()).toEqual(['false', 'false']);
    current = { ...current, features: { ...current.features, autoConnectOnLaunch: true } };
    await act(async () => publish(current));
    expect(states()).toEqual(['false', 'false']);
    await act(async () => first.resolve(current));
    expect(states()).toEqual(['false', 'false']);
    await act(async () => second.reject(new Error('无法调整桌宠')));
    expect(states()).toEqual(['false', 'true']);
    expect(document.querySelector('.settings-top-status.is-error')).toBeTruthy();
    expect(saveSettings.mock.calls.map(([input]) => input)).toEqual([
      { autoConnectOnLaunch: true },
      { desktopPetEnabled: false },
      { autoConnectOnLaunch: false }
    ]);
    expect(document.querySelector('[aria-busy=true]')).toBeNull();
  });

  it('keeps the advanced controls live while a rejected automatic port change restores the actual port', async () => {
    window.history.replaceState({}, '', '/?mode=advanced&page=settings&tab=network');
    const saved = createRegisteredRendererSnapshot();
    saved.features.customMixedPort = 7890;
    const first = deferred<AppSnapshot>();
    const saveSettings = vi
      .fn()
      .mockReturnValueOnce(first.promise)
      .mockImplementation(async (input) => ({
        ...saved,
        features: { ...saved.features, ...input }
      }));
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: { getSnapshot: async () => saved, saveSettings, onSnapshotUpdated: () => () => {} }
    });
    root = createRoot(document.body.appendChild(document.createElement('div')));
    await act(async () => root?.render(<App />));
    await act(async () => findAction(document.body, '高级').click());
    const mode = document.querySelector<HTMLButtonElement>('.settings-port-mode [role=radio]')!;
    const sniff = document.querySelector<HTMLButtonElement>('[aria-label="流量嗅探"]')!;
    mode.focus();
    await act(async () => mode.click());
    expect(mode.getAttribute('aria-checked')).toBe('true');
    expect(document.activeElement).toBe(mode);
    await act(async () => sniff.click());
    const next = !saved.features.snifferEnabled;
    expect(sniff.getAttribute('aria-checked')).toBe(String(next));
    expect(saveSettings).toHaveBeenCalledOnce();
    await act(async () => first.reject(new Error('端口切换失败')));
    expect(saveSettings.mock.calls.map(([input]) => input)).toEqual([{ customMixedPort: 0 }, { snifferEnabled: next }]);
    expect(document.querySelector<HTMLInputElement>('.settings-port-input')?.value).toBe('7890');
    expect(document.querySelector('.settings-top-status[role=alert]')).toBeTruthy();
    expect(sniff.getAttribute('aria-checked')).toBe(String(next));
  });

  it('keeps the latest mode selected across earlier replies and exposes a failed switch', async () => {
    window.history.replaceState({}, '', '/?mode=advanced');
    const current = createRegisteredRendererSnapshot();
    const first = deferred<AppSnapshot>();
    const second = deferred<AppSnapshot>();
    const setMode = vi.fn().mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise);
    const applied = { ...current, mode: 'global' as const };
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot: vi.fn().mockResolvedValueOnce(current).mockResolvedValue(applied),
        setMode,
        onSnapshotUpdated: () => () => {}
      }
    });
    root = createRoot(document.body.appendChild(document.createElement('div')));
    await act(async () => root?.render(<App />));
    const [, globalMode, direct] = document.querySelectorAll<HTMLButtonElement>('.mode-strip button');
    await act(async () => globalMode.click());
    expect(globalMode.getAttribute('aria-pressed')).toBe('true');
    await act(async () => direct.click());
    expect(direct.getAttribute('aria-pressed')).toBe('true');
    await act(async () => first.resolve(applied));
    expect(direct.getAttribute('aria-pressed')).toBe('true');
    await act(async () => second.reject(new Error('模式切换失败')));
    expect(globalMode.getAttribute('aria-pressed')).toBe('true');
    expect(document.querySelector('.pro-utility-trigger.has-issue')).toBeTruthy();
    expect(setMode.mock.calls).toEqual([['global'], ['direct']]);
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
    const exportButton = findAction(container, '导出诊断');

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
      dnsSystemFallback: false,
      snifferEnabled: true,
      ipv6Enabled: false,
      tunEnabled: false,
      strictRouteEnabled: true,
      allowLan: false,
      customMixedPort: 0,
      closeConnectionsOnNodeSwitch: true,
      updateProxyOnly: false,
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
      nodeUsage: {}
    },
    subscriptionUrl: 'https://example.com/subscription',
    subscriptions: [],
    favoriteNodes: [],
    userRules: [],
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

describe('app shell navigation and inert state', () => {
  it('keeps the background inert when an overlay is modal', async () => {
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

  it('renders the advanced version chip as a static label without cloud entry', async () => {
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

    const entry = container.querySelector<HTMLElement>('.version-chip');
    expect(entry?.tagName).toBe('SPAN');
    expect(entry?.getAttribute('aria-label')).toContain('当前版本 v');
    expect(entry?.getAttribute('aria-label')).not.toContain('重新登记');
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
    ['failed', 'failed', false, undefined, '待恢复网络']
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
      ...createRegisteredRendererSnapshot(),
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
      onOpenNodes: vi.fn(),
      onUsageModeChange: vi.fn(),
      onInstallUpdate: vi.fn()
    };

    await act(async () => root?.render(<Home {...props} />));
    expect(container.querySelector('.mode-strip button[aria-pressed="true"]')?.textContent).toBe('规则');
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

  it('identifies pending network recovery and offers a retry', async () => {
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    const snapshot = {
      ...createRegisteredRendererSnapshot(),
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
          onOpenNodes={vi.fn()}
          onUsageModeChange={vi.fn()}
          onInstallUpdate={vi.fn()}
        />
      )
    );

    expect(container.querySelector('.status-badge')?.textContent).toBe('待恢复网络');
    expect(container.querySelector('.power-button')?.textContent).toContain('重试恢复');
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
      onOpenNodes: vi.fn(),
      onUsageModeChange: vi.fn(),
      onInstallUpdate: vi.fn()
    };

    const stoppingHtml = renderToStaticMarkup(<Home {...baseProps} busy operationKind="stop" />);
    expect(stoppingHtml).toContain('data-connection-phase="stopping"');
    expect(stoppingHtml).toContain('0B/s');

    const unrelatedBusyHtml = renderToStaticMarkup(
      <Home {...baseProps} snapshot={{ ...snapshot, status: 'stopped' }} busy operationKind="repair" />
    );
    expect(unrelatedBusyHtml).toContain('data-connection-phase="stopped"');
    expect(unrelatedBusyHtml).not.toContain('data-connection-phase="starting"');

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

it('isolates per-node requests, batch progress, replacement and unmount even when names repeat', async () => {
  const old: AppSnapshot = {
    ...createRegisteredRendererSnapshot(),
    testEpoch: 0,
    currentNode: 'JP',
    nodes: [
      { name: 'JP', delay: 51, testState: 'tested' },
      { name: 'HK', delay: 25, testState: 'tested' }
    ]
  };
  const a = deferred<NodeDelayResult>();
  const b = deferred<NodeDelayResult>();
  const all = deferred<AppSnapshot>();
  const single = vi
    .fn()
    .mockReturnValueOnce(a.promise)
    .mockReturnValueOnce(b.promise)
    .mockReturnValue(new Promise(() => {}));
  const batch = vi.fn().mockReturnValue(all.promise);
  let replace!: (snapshot: AppSnapshot) => void;
  const cancelOperation = vi.fn(async () => true);
  Object.defineProperty(window, 'youyu', {
    configurable: true,
    value: {
      getSnapshot: async () => old,
      onSnapshotUpdated(fn: typeof replace) {
        replace = fn;
        return () => {};
      },
      testNode: single,
      testAllNodes: batch,
      cancelOperation
    }
  });
  let app!: AppController;
  function Probe() {
    app = useAppController();
    return null;
  }
  root = createRoot(document.createElement('div'));
  await act(async () => root?.render(<Probe />));
  await act(async () => {
    app.testNode('JP');
    app.testNode('HK');
    app.testAllNodes();
  });
  expect(app.busy).toBe(false);
  expect(batch).not.toHaveBeenCalled();
  await act(async () => {
    b.resolve({ name: 'HK', delay: 82, testState: 'tested' });
    app.setPage('home');
  });
  expect(app.snapshot.nodes[0].testState).toBe('testing');
  expect(app.snapshot.nodes[1].delay).toBe(82);
  await act(async () => {
    app.testNode('JP');
    a.resolve({ name: 'JP', delay: 8, testState: 'tested' });
  });
  expect(cancelOperation).toHaveBeenCalledExactlyOnceWith(single.mock.calls[0][1].requestId);
  expect(app.snapshot.nodes[0].delay).toBe(51);
  await act(async () => {
    app.testAllNodes();
    app.testAllNodes();
  });
  expect(batch).toHaveBeenCalledOnce();
  expect(app.snapshot.nodes.every((node) => !node.delay && !node.testState)).toBe(true);
  const progress: (changes: NodeTestChange[]) => void = batch.mock.calls[0][1];
  await act(async () => replace({ ...old, subscriptionRevision: 122 }));
  expect(app.testingAllNodes).toBeTruthy();
  await act(async () => progress([{ name: 'JP', index: 0, delay: 77, testState: 'tested' }]));
  const firstResult = app.snapshot.nodes;
  await act(async () =>
    progress([
      { name: 'JP', index: 0, testState: 'testing' },
      { name: 'JP', index: 0, delay: 39, testState: 'tested' }
    ])
  );
  expect(app.snapshot.nodes).toBe(firstResult);
  expect(app.snapshot.nodes[0].delay).toBe(77);
  const next = { ...old, subscriptionRevision: 123, activeSubscriptionId: 'second' };
  await act(async () => replace(next));
  await act(async () => {
    progress([{ name: 'JP', index: 0, delay: 97, testState: 'tested' }]);
    all.resolve({ ...old, nodes: [{ name: 'JP', delay: 7 }] });
  });
  expect(app.snapshot.nodes).toEqual(next.nodes);
  expect(app.testingAllNodes).toBe(false);
  expect(cancelOperation).toHaveBeenCalledWith(batch.mock.calls[0][0].requestId);
  await act(async () => app.testNode('HK'));
  await act(async () => root?.unmount());
  root = undefined;
  expect(cancelOperation).toHaveBeenCalledTimes(3);
  expect(cancelOperation).toHaveBeenLastCalledWith(single.mock.calls[2][1].requestId);
});

it('preserves completed probes across delayed snapshots without refreshing or replaying old actions after a stop', async () => {
  vi.useFakeTimers();
  const dispose: Array<() => void> = [];
  const start = createRegisteredRendererSnapshot();
  const old: AppSnapshot = {
    ...start,
    currentNode: 'JP',
    nodeHealth: { ...start.nodeHealth, nodeName: 'JP' },
    nodesRevision: 10,
    nodes: [{ name: 'JP', delay: 40, testState: 'tested' }, { name: 'HK' }]
  };
  const lateRead = deferred<AppSnapshot>();
  const lateFavorite = deferred<AppSnapshot>();
  const selection = deferred<AppSnapshot>();
  const staleFavorite = deferred<AppSnapshot>();
  const batch = deferred<AppSnapshot>();
  const single = deferred<NodeDelayResult>();
  const call = vi
    .fn()
    .mockResolvedValueOnce(old)
    .mockReturnValueOnce(single.promise)
    .mockResolvedValueOnce({ ...old, nodes: [] })
    .mockReturnValueOnce(lateRead.promise)
    .mockReturnValueOnce(batch.promise)
    .mockReturnValueOnce(lateFavorite.promise)
    .mockReturnValueOnce(selection.promise)
    .mockReturnValueOnce(staleFavorite.promise)
    .mockResolvedValueOnce({ ...old, nodesRevision: undefined, status: 'stopped', nodes: [] });
  const sessionRead = vi.fn(async () => ({}));
  const api = liveBusiness(
    (name, ...args) => (name === 'getTestSession' ? sessionRead() : call(name, ...args)),
    dispose
  );
  Object.defineProperty(window, 'youyu', { configurable: true, value: api });
  let app!: AppController;
  function Probe() {
    app = useAppController();
    return null;
  }
  try {
    root = createRoot(document.createElement('div'));
    await act(async () => root?.render(<Probe />));
    await act(async () => {
      app.testNode('JP');
      await api.getSnapshot();
    });
    expect(app.snapshot.nodes[0].testState).toBe('testing');
    await act(async () => {
      void api.getSnapshot();
      single.resolve({ name: 'JP', delay: 14, testState: 'tested' });
    });
    expect(app.snapshot.nodes[0].delay).toBe(14);
    await act(async () => lateRead.resolve({ ...old, nodes: [] }));
    expect(app.snapshot.nodes[0].delay).toBe(14);
    expect(app.snapshot.nodeHealth.delay).toBe(14);
    expect(old.nodes[0].delay).toBe(40);
    await act(async () => {
      app.testAllNodes();
      void app.toggleFavoriteNode('HK');
      batch.resolve({
        ...old,
        nodesRevision: 13,
        nodes: [
          { name: 'JP', testState: 'failed' },
          { name: 'HK', testState: 'tested', delay: 23 }
        ]
      });
    });
    expect(app.snapshot.nodes[1].delay).toBe(23);
    await act(async () =>
      lateFavorite.resolve({
        ...old,
        nodesRevision: 12,
        nodes: [old.nodes[0], { name: 'HK', favorite: true }]
      })
    );
    expect(app.snapshot.nodes[0].delay).toBeUndefined();
    expect(app.snapshot.nodeHealth.delayStatus).toBe('failed');
    expect(app.snapshot.nodes[1]).toMatchObject({ delay: 23, favorite: true });
    await act(async () => vi.advanceTimersByTimeAsync(500));
    expect(call).toHaveBeenCalledTimes(6);
    expect(sessionRead).toHaveBeenCalled();
    await act(async () => {
      void app.selectNode('HK');
      void app.toggleFavoriteNode('JP');
      await api.stop();
    });
    await act(async () => {
      staleFavorite.resolve(old);
      selection.resolve({ ...old, currentNode: 'HK' });
    });
    expect(app.snapshot.status).toBe('stopped');
    expect(app.snapshot.nodes).toEqual([]);
    expect(app.switchingNode).toBe('');
  } finally {
    dispose.forEach((off) => off());
    vi.useRealTimers();
  }
});

it('prevents selectNode and exportDiagnostics from racing with stop, repair, or deleteSubscriptionProfile', async () => {
  const initial: AppSnapshot = {
    ...createRegisteredRendererSnapshot(),
    status: 'running',
    currentNode: 'JP',
    nodes: [
      { name: 'JP', active: true },
      { name: 'HK', active: false }
    ],
    subscriptions: [{ id: 'sub-1', name: '主力订阅', kind: 'url', url: 'https://example.com/sub' }],
    activeSubscriptionId: 'sub-1'
  };
  const selectPending = deferred<AppSnapshot>();
  const stopPending = deferred<AppSnapshot>();
  const deletePending = deferred<AppSnapshot>();
  const exportPending = deferred<{ canceled: boolean; exportedCount?: number }>();
  const selectNode = vi.fn(() => selectPending.promise);
  const stop = vi.fn(() => stopPending.promise);
  const deleteSubscriptionProfile = vi.fn(() => deletePending.promise);
  const exportDiagnostics = vi.fn(() => exportPending.promise);

  Object.defineProperty(window, 'youyu', {
    configurable: true,
    value: {
      getSnapshot: vi.fn(async () => initial),
      onSnapshotUpdated: vi.fn(() => () => undefined),
      selectNode,
      stop,
      deleteSubscriptionProfile,
      exportDiagnostics,
      cancelOperation: vi.fn(async () => true)
    }
  });

  let app!: AppController;
  function Probe() {
    app = useAppController();
    return null;
  }
  root = createRoot(document.createElement('div'));
  await act(async () => root?.render(<Probe />));

  // 1. selectNode starts first, then stop begins -> selectNode is aborted before it can bump generation or overwrite stop
  await act(async () => {
    void app.selectNode('HK');
    app.stop();
  });
  expect(app.busy).toBe(true);
  expect(app.operationKind).toBe('stop');
  expect(app.switchingNode).toBe('');

  // Stale selectNode resolves BEFORE stop resolves -> must be discarded so stop still commits cleanly
  await act(async () => {
    selectPending.resolve({ ...initial, status: 'running', currentNode: 'HK' });
    await Promise.resolve();
  });
  await act(async () => {
    stopPending.resolve({ ...initial, status: 'stopped', nodes: [] });
    await Promise.resolve();
  });
  expect(app.snapshot.status).toBe('stopped');
  expect(app.snapshot.nodes).toEqual([]);
  expect(app.busy).toBe(false);

  // 2. While deleteSubscriptionProfile is active, concurrent selectNode and exportDiagnostics are rejected without mutating state
  await act(async () => {
    app.deleteSubscriptionProfile('sub-1');
  });
  expect(app.busy).toBe(true);
  expect(app.operationKind).toBe('delete-subscription');

  await act(async () => {
    await app.selectNode('HK');
    await app.exportDiagnostics();
  });
  expect(selectNode).toHaveBeenCalledTimes(1);
  expect(exportDiagnostics).not.toHaveBeenCalled();

  await act(async () => {
    deletePending.resolve({ ...initial, status: 'stopped', subscriptions: [], activeSubscriptionId: undefined });
    await Promise.resolve();
  });
  expect(app.busy).toBe(false);
  expect(app.snapshot.subscriptions).toEqual([]);

  // 3. exportDiagnostics runs cleanly through operationRunner when idle and sets busy/operationKind
  await act(async () => {
    void app.exportDiagnostics();
  });
  expect(exportDiagnostics).toHaveBeenCalledOnce();
  expect(app.busy).toBe(true);
  expect(app.operationKind).toBe('export-diagnostics');
  expect(app.busyLabel).toBe('导出中');

  await act(async () => {
    exportPending.resolve({ canceled: false, exportedCount: 4 });
    await Promise.resolve();
  });
  expect(app.busy).toBe(false);
  expect(app.operationKind).toBeUndefined();
  expect(app.settingsMessage.text).toBe('已导出');
});

it.each([false, true])(
  'carries a whole clipboard draft once and waits for confirmation (base64 %s)',
  async (encoded) => {
    window.history.replaceState({}, '', '/?mode=easy');
    const links =
      '# example\nsocks://test-token@127.0.0.1:12345#one\nvless://00000000-0000-0000-0000-000000000000@127.0.0.1:23456#two';
    const state = {
      ...createRegisteredRendererSnapshot(),
      status: 'stopped' as const,
      subscriptionUrl: '',
      subscriptions: [],
      activeSubscriptionId: undefined
    };
    const saveSubscriptionProfile = vi.fn(async () => ({
      ...state,
      subscriptions: [{ id: 'demo', kind: 'manual' as const, name: '剪贴板节点', nodeLinks: links }],
      activeSubscriptionId: 'demo'
    }));
    const api = {
      getSnapshot: async () => state,
      onSnapshotUpdated: () => () => {},
      saveSubscriptionProfile,
      start: vi.fn()
    };
    Object.defineProperty(window, 'youyu', { configurable: true, value: api });
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { readText: async () => (encoded ? btoa(links) : links) }
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    try {
      await act(async () => root?.render(<App />));
      await act(async () => findAction(container, '识别剪贴板').click());
      expect(container.querySelector('textarea')?.value).toBe(links);
      expect(saveSubscriptionProfile).not.toHaveBeenCalled();
      const form = container.querySelector('form.subscription-editor')!;
      await act(async () => {
        form.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
      });
      expect(saveSubscriptionProfile).toHaveBeenCalledWith(
        expect.objectContaining({ kind: 'manual', nodeLinks: links, activate: true }),
        expect.anything()
      );
      expect(api.start).not.toHaveBeenCalled();
      expect(container.querySelector('[title*="test-token"]')).toBeNull();
      await act(async () => findAction(container, '常规').click());
      await act(async () => findAction(container, '订阅').click());
      expect(container.querySelector('.subscription-editor')).toBeNull();
      expect(saveSubscriptionProfile).toHaveBeenCalledOnce();
    } finally {
      Reflect.deleteProperty(navigator, 'clipboard');
    }
  }
);

it('never attributes direct traffic to the remembered proxy or implies local ports took over the system', async () => {
  window.history.replaceState({}, '', '/?mode=easy');
  const original = createRegisteredRendererSnapshot();
  const snapshot = {
    ...original,
    status: 'running',
    mode: 'direct',
    currentNode: 'sensitive-node',
    features: { ...original.features, tunEnabled: false, systemProxyEnabled: false },
    nodeHealth: { ...original.nodeHealth, delayStatus: 'measured', delay: 123 }
  };
  Object.defineProperty(window, 'youyu', {
    configurable: true,
    value: { getSnapshot: async () => snapshot, onSnapshotUpdated: () => () => {} }
  });
  const container = document.createElement('div');
  document.body.append(container);
  root = createRoot(container);
  await act(async () => root?.render(<App />));
  expect(container.textContent).toContain('仅本地端口');
  expect(container.textContent).toContain('直连');
  expect(container.textContent).not.toMatch(/123ms|sensitive-node/);
});
