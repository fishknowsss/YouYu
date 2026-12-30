// @vitest-environment jsdom

import React from 'react';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { useAppController } from '../../src/renderer/hooks/useAppController';
import { App } from '../../src/renderer/App';
import type { AppSnapshot, OperationRequest } from '../../src/shared/ipc';

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | undefined;

afterEach(async () => {
  if (root) await act(async () => root?.unmount());
  root = undefined;
  document.body.replaceChildren();
  Object.defineProperty(window, 'youyu', { configurable: true, value: undefined });
  window.history.replaceState({}, '', '/');
  vi.useRealTimers();
  vi.restoreAllMocks();
});

describe('App renderer lifecycle', () => {
  it('announces a changed automatic port once across snapshot refreshes', async () => {
    const snapshot = createRegisteredRendererSnapshot();
    snapshot.network = { ...snapshot.network, portChange: { previous: 7890, id: 1 }, mixedPort: 27891 };
    let update!: (patch: Partial<AppSnapshot>) => void;
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot: async () => snapshot,
        onSnapshotUpdated: (fn: typeof update) => {
          update = fn;
          return () => {};
        }
      }
    });
    root = createRoot(document.body.appendChild(document.createElement('div')));
    await act(async () => root?.render(<App />));
    const notice = document.querySelector('.port-change-notice');
    expect(notice?.textContent).toMatch(/7890.*27891/);
    await act(async () => notice?.querySelector('button')?.click());
    await act(async () => update(snapshot));
    expect(document.querySelector('.port-change-notice')).toBeNull();
    await act(async () => root?.unmount());
    root = createRoot(document.body.appendChild(document.createElement('div')));
    await act(async () => root?.render(<App />));
    expect(document.querySelector('.port-change-notice')).toBeNull();
    await act(async () =>
      update({ ...snapshot, network: { ...snapshot.network, portChange: { previous: 7890, id: 2 } } })
    );
    expect(document.querySelector('.port-change-notice')).not.toBeNull();
    localStorage.removeItem('youyu:acknowledged-port-change');
  });

  it('offers a retry if the first read stalls and ignores its late result', async () => {
    vi.useFakeTimers();
    let resolve!: (snapshot: AppSnapshot) => void;
    const snapshot = createRegisteredRendererSnapshot();
    const getSnapshot = vi
      .fn()
      .mockImplementationOnce(
        () =>
          new Promise((done) => {
            resolve = done;
          })
      )
      .mockResolvedValue(snapshot);
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: { getSnapshot, onSnapshotUpdated: () => () => {} }
    });
    root = createRoot(document.body.appendChild(document.createElement('div')));
    await act(async () => root?.render(<App />));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(119999);
    });
    expect(document.querySelector('.renderer-snapshot-actions button, .app-shell')).toBeNull();
    expect(getSnapshot).toHaveBeenCalledOnce();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1);
    });
    const retry = document.querySelector<HTMLButtonElement>('.renderer-snapshot-actions button');
    expect(retry).not.toBeNull();
    await act(async () => retry?.click());
    expect(document.querySelector('.app-shell')).not.toBeNull();
    await act(async () =>
      resolve({
        ...snapshot,
        currentNode: '迟到的节点'
      })
    );
    expect(document.body.textContent).not.toContain('迟到的节点');
  });

  it('retains traffic while settings stay idle and renders the latest sample on return home', async () => {
    const snapshot = createRegisteredRendererSnapshot();
    let patch!: (patch: Partial<AppSnapshot>) => void;
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot: async () => snapshot,
        onSnapshotUpdated: () => () => {},
        onSnapshotPatch: (listener: typeof patch) => {
          patch = listener;
          return () => {};
        }
      }
    });
    const rendered = vi.fn();
    function Screen() {
      const app = useAppController();
      rendered(app.page, app.snapshot.runtime.downloadPerSecond);
      return <button onClick={() => app.setPage('home')}>首页</button>;
    }
    window.history.replaceState({}, '', '/?mode=advanced&page=settings');
    root = createRoot(document.body.appendChild(document.createElement('div')));
    await act(async () => root?.render(<Screen />));
    rendered.mockClear();
    const sample = (speed: number) => patch({ runtime: { ...snapshot.runtime, downloadPerSecond: speed } });
    await act(async () => sample(100));
    await act(async () => sample(200));
    expect(rendered).not.toHaveBeenCalled();
    await act(async () => document.querySelector('button')?.click());
    expect(rendered).toHaveBeenLastCalledWith('home', 200);
    await act(async () => sample(300));
    expect(rendered).toHaveBeenLastCalledWith('home', 300);
  });

  it('never revives an interrupted download through an older snapshot or progress event', async () => {
    const snapshot = createRegisteredRendererSnapshot();
    const progress = { ...snapshot.update, status: 'downloading' as const, revision: 2 };
    const failed = { ...snapshot.update, status: 'failed' as const, revision: 3 };
    let patch!: (patch: Partial<AppSnapshot>) => void;
    let full!: (snapshot: AppSnapshot) => void;
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot: async () => snapshot,
        onSnapshotUpdated: (listener: typeof full) => {
          full = listener;
          return () => {};
        },
        onSnapshotPatch: (listener: typeof patch) => {
          patch = listener;
          return () => {};
        }
      }
    });
    window.history.replaceState({}, '', '/?mode=advanced&page=settings&tab=general');
    root = createRoot(document.body.appendChild(document.createElement('div')));
    await act(async () => root?.render(<App />));
    await act(async () => patch({ update: failed }));
    const assertRetry = () =>
      expect.soft(document.querySelector<HTMLButtonElement>('.settings-action-update')?.disabled).toBe(false);
    await act(async () => full({ ...snapshot, update: progress }));
    assertRetry();
    await act(async () => full({ ...snapshot, update: failed }));
    await act(async () => patch({ update: progress }));
    assertRetry();
  });

  it('waits for a full snapshot across progress events, errors and retry', async () => {
    const snapshot = createRegisteredRendererSnapshot();
    let reject!: (err: Error) => void;
    let patch!: (patch: Partial<AppSnapshot>) => void;
    const getSnapshot = vi
      .fn()
      .mockImplementationOnce(
        () =>
          new Promise((_, fail) => {
            reject = fail;
          })
      )
      .mockResolvedValue(snapshot);
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot,
        onSnapshotUpdated: () => () => {},
        onSnapshotPatch: (listener: typeof patch) => {
          patch = listener;
          return () => {};
        }
      }
    });
    root = createRoot(document.body.appendChild(document.createElement('div')));
    await act(async () => root?.render(<App />));
    await act(async () => patch({ update: { ...snapshot.update, status: 'downloading' } }));
    expect.soft(document.body.textContent).toContain('正在读取状态');
    await act(async () => reject(new Error('unavailable')));
    await act(async () => patch({ update: { ...snapshot.update, status: 'failed' } }));
    const retry = document.querySelector<HTMLButtonElement>('.renderer-snapshot-actions button');
    expect(retry).not.toBeNull();
    await act(async () => retry?.click());
    expect(getSnapshot).toHaveBeenCalledTimes(2);
    expect(document.querySelector('.app-shell')).not.toBeNull();
  });

  it('rolls a failed theme preview back to the saved preference', async () => {
    window.history.replaceState({}, '', '/?mode=advanced&page=settings&tab=general');
    const snapshot = createRegisteredRendererSnapshot();
    snapshot.features.themePreference = 'light';
    const saveSettings = vi.fn().mockRejectedValue(new Error('write failed'));
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot: async () => snapshot,
        onSnapshotUpdated: () => () => {},
        saveSettings
      }
    });
    root = createRoot(document.body.appendChild(document.createElement('div')));
    await act(async () => root?.render(<App />));
    const button = [...document.querySelectorAll('button')].find((b) => b.textContent === '深色');
    await act(async () => button?.click());
    expect(saveSettings).toHaveBeenCalledOnce();
    expect(document.documentElement.dataset.theme).toBe('light');
  });

  it('accepts a slow initial snapshot once under React StrictMode', async () => {
    vi.useFakeTimers();
    const snapshot = createRegisteredRendererSnapshot();
    const getSnapshot = vi.fn(() => new Promise<AppSnapshot>((done) => setTimeout(() => done(snapshot), 119999)));
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot,
        onSnapshotUpdated: vi.fn(() => vi.fn())
      } as unknown as NonNullable<Window['youyu']>
    });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => {
      root?.render(
        <React.StrictMode>
          <App />
        </React.StrictMode>
      );
    });

    expect(getSnapshot).toHaveBeenCalledTimes(1);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(120001);
    });
    expect(container.querySelector('.app-shell')).not.toBeNull();
    expect(container.querySelector('.renderer-snapshot-actions')).toBeNull();
    expect(getSnapshot).toHaveBeenCalledOnce();
  });

  it('keeps repair overlay inert and shortcuts paused while repair is active', async () => {
    document.documentElement.dataset.platform = 'darwin';
    window.history.replaceState({}, '', '/?mode=advanced&page=settings&tab=network');
    const baseSnapshot = {
      ...createRegisteredRendererSnapshot(),
      status: 'failed' as const,
      diagnostics: { logs: ['异常'], logCount: 1, issueKind: 'dns' as const }
    };
    let resolveRepair!: (value: AppSnapshot) => void;
    const repair = vi.fn(
      () =>
        new Promise<AppSnapshot>((resolve) => {
          resolveRepair = resolve;
        })
    );
    const updateSubscription = vi.fn(async () => baseSnapshot);
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot: vi.fn(async () => baseSnapshot),
        onSnapshotUpdated: vi.fn(() => vi.fn()),
        repair,
        updateSubscription,
        cancelOperation: vi.fn(async () => true)
      } as unknown as NonNullable<Window['youyu']>
    });

    const TestTitlebar = ({ inert }: { inert?: boolean }) => (
      <header className="mac-titlebar" inert={inert} aria-hidden={inert || undefined}>
        <button type="button" className="mac-mode-button">
          简洁视图
        </button>
      </header>
    );

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<App Titlebar={TestTitlebar} />));

    expect(container.querySelector('.mac-titlebar')?.hasAttribute('inert')).toBe(false);

    const repairBtn = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (b) => b.textContent === '修复'
    );
    await act(async () => {
      repairBtn?.click();
      await Promise.resolve();
    });

    const shell = container.querySelector('.app-shell');
    const titlebar = container.querySelector('.mac-titlebar');
    const overlay = container.querySelector<HTMLElement>('.busy-overlay');
    expect(overlay).not.toBeNull();
    expect(overlay?.getAttribute('role')).toBe('dialog');
    expect(overlay?.getAttribute('aria-modal')).toBe('true');
    expect(document.activeElement).toBe(overlay);
    expect(shell?.hasAttribute('inert')).toBe(true);
    expect(shell?.getAttribute('aria-hidden')).toBe('true');
    expect(titlebar?.hasAttribute('inert')).toBe(true);
    expect(titlebar?.getAttribute('aria-hidden')).toBe('true');

    // Global shortcuts must be paused while the blocking overlay is active
    await act(async () => {
      window.dispatchEvent(new KeyboardEvent('keydown', { key: '2', metaKey: true, cancelable: true }));
      window.dispatchEvent(new KeyboardEvent('keydown', { key: 'r', metaKey: true, cancelable: true }));
      window.dispatchEvent(new CustomEvent('youyu:shortcut', { detail: 'page:1' }));
    });
    expect(container.querySelector('.settings-workspace')).not.toBeNull();
    expect(updateSubscription).not.toHaveBeenCalled();

    // Resolving repair commits its snapshot, shows 已修复, and releases inert & overlay
    await act(async () => {
      resolveRepair({
        ...baseSnapshot,
        status: 'running',
        diagnostics: { logs: ['已恢复'], logCount: 1 }
      });
      await Promise.resolve();
    });
    expect(container.querySelector('.busy-overlay')).toBeNull();
    expect(container.querySelector('.app-shell')?.hasAttribute('inert')).toBe(false);
    expect(container.querySelector('.mac-titlebar')?.hasAttribute('inert')).toBe(false);
    expect(container.querySelector('.mac-titlebar')?.getAttribute('aria-hidden')).toBeNull();
    expect(container.textContent).toContain('已修复');
  });

  it('marks the desktop Titlebar inert while a blocking overlay is active', async () => {
    window.history.replaceState({}, '', '/?mode=advanced&page=settings&tab=network');
    const baseSnapshot = {
      ...createRegisteredRendererSnapshot(),
      status: 'failed' as const,
      diagnostics: { logs: ['异常'], logCount: 1, issueKind: 'dns' as const }
    };
    let resolveRepair!: (value: AppSnapshot) => void;
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot: vi.fn(async () => baseSnapshot),
        onSnapshotUpdated: vi.fn(() => vi.fn()),
        repair: vi.fn(
          () =>
            new Promise<AppSnapshot>((resolve) => {
              resolveRepair = resolve;
            })
        ),
        cancelOperation: vi.fn(async () => true)
      } as unknown as NonNullable<Window['youyu']>
    });

    vi.resetModules();
    try {
      const [{ App: FreshApp }, { installDesktopShell }] = await Promise.all([
        import('../../src/renderer/App'),
        import('../../src/renderer/desktop/shell')
      ]);
      installDesktopShell('advanced', 1, async () => true);

      const container = document.createElement('div');
      document.body.append(container);
      root = createRoot(container);
      await act(async () => root?.render(<FreshApp />));

      const titlebarBefore = container.querySelector('header.mac-titlebar');
      expect(titlebarBefore).not.toBeNull();
      expect(titlebarBefore?.hasAttribute('inert')).toBe(false);

      const repairBtn = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
        (b) => b.textContent === '修复'
      );
      await act(async () => {
        repairBtn?.click();
        await Promise.resolve();
      });

      const titlebarDuring = container.querySelector('header.mac-titlebar');
      expect(container.querySelector('.busy-overlay')).not.toBeNull();
      expect(titlebarDuring?.hasAttribute('inert')).toBe(true);
      expect(titlebarDuring?.getAttribute('aria-hidden')).toBe('true');

      await act(async () => {
        resolveRepair({
          ...baseSnapshot,
          status: 'running',
          diagnostics: { logs: ['已恢复'], logCount: 1 }
        });
        await Promise.resolve();
      });

      const titlebarAfter = container.querySelector('header.mac-titlebar');
      expect(container.querySelector('.busy-overlay')).toBeNull();
      expect(titlebarAfter?.hasAttribute('inert')).toBe(false);
      expect(titlebarAfter?.getAttribute('aria-hidden')).toBeNull();
    } finally {
      if (root) await act(async () => root?.unmount());
      root = undefined;
      document.documentElement.classList.remove('youyu-desktop');
      delete document.documentElement.dataset.youyuMode;
      document.documentElement.style.removeProperty('--mac-professional-scale');
      vi.resetModules();
    }
  });

  it('does not show a stopped state before the first snapshot arrives', async () => {
    let resolveSnapshot: ((snapshot: AppSnapshot) => void) | undefined;
    const snapshot = createRegisteredRendererSnapshot();
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot: vi.fn(
          () =>
            new Promise<AppSnapshot>((resolve) => {
              resolveSnapshot = resolve;
            })
        ),
        onSnapshotUpdated: vi.fn(() => vi.fn())
      } as unknown as NonNullable<Window['youyu']>
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<App />));

    expect(container.textContent).toContain('正在读取状态');
    expect(container.textContent).not.toContain('已停止');

    await act(async () => resolveSnapshot?.(snapshot));
    expect(container.textContent).not.toContain('正在读取状态');
  });

  it('shows a retryable state instead of a registration or stopped state when the first snapshot fails', async () => {
    const snapshot = createRegisteredRendererSnapshot();
    const getSnapshot = vi
      .fn()
      .mockRejectedValueOnce(new Error('initial snapshot failed'))
      .mockResolvedValueOnce(snapshot);
    const exportDiagnostics = vi.fn(async () => ({ canceled: true }));
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot,
        exportDiagnostics,
        onSnapshotUpdated: vi.fn(() => vi.fn())
      } as unknown as NonNullable<Window['youyu']>
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => {
      root?.render(
        <React.StrictMode>
          <App />
        </React.StrictMode>
      );
    });

    expect(getSnapshot).toHaveBeenCalledOnce();
    expect(container.textContent).toContain('状态读取失败');
    expect(container.querySelector('.registration-gate')).toBeNull();
    expect(container.textContent).not.toContain('已停止');

    const save = container.querySelector<HTMLButtonElement>('.renderer-snapshot-actions .secondary-button')!;
    const status = container.querySelector('[role=status]');
    await act(async () => save.click());
    expect(status?.textContent).toBe('');
    exportDiagnostics.mockRejectedValueOnce(new Error('failed'));
    await act(async () => save.click());
    expect(status?.textContent).toBe('导出失败');
    exportDiagnostics.mockResolvedValueOnce({ canceled: false });
    await act(async () => save.click());
    expect(status?.textContent).toBe('已导出');
    expect(getSnapshot).toHaveBeenCalledOnce();
    const retry = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (button) => button.textContent === '重试'
    );
    await act(async () => retry?.click());

    expect(getSnapshot).toHaveBeenCalledTimes(2);
    expect(container.textContent).not.toContain('状态读取失败');
  });

  it('keeps at most one snapshot subscription and releases it on unmount', async () => {
    const snapshot = createRegisteredRendererSnapshot();
    let activeSubscriptions = 0;
    let maximumActiveSubscriptions = 0;
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot: vi.fn(async () => snapshot),
        onSnapshotUpdated: vi.fn(() => {
          activeSubscriptions += 1;
          maximumActiveSubscriptions = Math.max(maximumActiveSubscriptions, activeSubscriptions);
          return () => {
            activeSubscriptions -= 1;
          };
        })
      } as unknown as NonNullable<Window['youyu']>
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => {
      root?.render(
        <React.StrictMode>
          <App />
        </React.StrictMode>
      );
    });

    expect(maximumActiveSubscriptions).toBe(1);
    expect(activeSubscriptions).toBe(1);

    await act(async () => root?.unmount());
    root = undefined;
    expect(activeSubscriptions).toBe(0);
  });

  it('keeps one global shortcut listener across usage-mode changes and removes it on unmount', async () => {
    const snapshot = createRegisteredRendererSnapshot();
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot: vi.fn(async () => snapshot),
        onSnapshotUpdated: vi.fn(() => vi.fn())
      } as unknown as NonNullable<Window['youyu']>
    });
    const addEventListener = vi.spyOn(window, 'addEventListener');
    const removeEventListener = vi.spyOn(window, 'removeEventListener');
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<App />));

    await act(async () => {
      for (const code of [
        'ArrowUp',
        'ArrowUp',
        'ArrowDown',
        'ArrowDown',
        'ArrowLeft',
        'ArrowRight',
        'ArrowLeft',
        'ArrowRight',
        'KeyB',
        'KeyA'
      ]) {
        window.dispatchEvent(new KeyboardEvent('keydown', { code }));
      }
    });

    expect(addEventListener.mock.calls.filter(([type]) => type === 'keydown')).toHaveLength(1);

    await act(async () => root?.unmount());
    root = undefined;
    expect(removeEventListener.mock.calls.filter(([type]) => type === 'keydown')).toHaveLength(1);
  });

  it('cancels an active cancellable action when the renderer unmounts', async () => {
    window.history.replaceState({}, '', '/?mode=advanced');
    const snapshot = { ...createRegisteredRendererSnapshot(), status: 'stopped' as const };
    let resolveStart: ((value: AppSnapshot) => void) | undefined;
    let startRequest: OperationRequest | undefined;
    const start = vi.fn(
      (request?: OperationRequest) =>
        new Promise<AppSnapshot>((resolve) => {
          startRequest = request;
          resolveStart = resolve;
        })
    );
    const cancelOperation = vi.fn(async () => true);
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot: vi.fn(async () => snapshot),
        onSnapshotUpdated: vi.fn(() => vi.fn()),
        start,
        cancelOperation
      } as unknown as NonNullable<Window['youyu']>
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<App />));

    await act(async () => {
      container.querySelector<HTMLButtonElement>('.power-button')?.click();
      await Promise.resolve();
    });
    expect(start).toHaveBeenCalledOnce();
    const requestId = startRequest?.requestId;

    await act(async () => root?.unmount());
    root = undefined;

    expect(cancelOperation).toHaveBeenCalledOnce();
    expect(cancelOperation).toHaveBeenCalledWith(requestId);
    await act(async () => {
      resolveStart?.({ ...snapshot, status: 'running' });
      await Promise.resolve();
    });
  });

  it('does not recover or update from an action that rejects after unmount', async () => {
    window.history.replaceState({}, '', '/?mode=advanced');
    const snapshot = { ...createRegisteredRendererSnapshot(), status: 'stopped' as const };
    let rejectStart: ((reason: Error) => void) | undefined;
    const start = vi.fn(
      () =>
        new Promise<AppSnapshot>((_resolve, reject) => {
          rejectStart = reject;
        })
    );
    const getSnapshot = vi.fn(async () => snapshot);
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot,
        onSnapshotUpdated: vi.fn(() => vi.fn()),
        start,
        cancelOperation: vi.fn(async () => true)
      } as unknown as NonNullable<Window['youyu']>
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<App />));

    await act(async () => {
      container.querySelector<HTMLButtonElement>('.power-button')?.click();
      await Promise.resolve();
    });
    await act(async () => root?.unmount());
    root = undefined;
    await act(async () => {
      rejectStart?.(new Error('late failure'));
      await Promise.resolve();
      await Promise.resolve();
    });

    expect(getSnapshot).toHaveBeenCalledOnce();
  });

  it('clears an active action timeout when the renderer unmounts', async () => {
    vi.useFakeTimers();
    window.history.replaceState({}, '', '/?mode=advanced');
    const snapshot = { ...createRegisteredRendererSnapshot(), status: 'stopped' as const };
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot: vi.fn(async () => snapshot),
        onSnapshotUpdated: vi.fn(() => vi.fn()),
        start: vi.fn(() => new Promise<AppSnapshot>(() => undefined)),
        cancelOperation: vi.fn(async () => true)
      } as unknown as NonNullable<Window['youyu']>
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<App />));
    const baselineTimerCount = vi.getTimerCount();

    await act(async () => {
      container.querySelector<HTMLButtonElement>('.power-button')?.click();
      await Promise.resolve();
    });
    expect(vi.getTimerCount()).toBe(baselineTimerCount + 1);

    await act(async () => root?.unmount());
    root = undefined;
    expect(vi.getTimerCount()).toBe(baselineTimerCount);
  });

  it('cancels only the pending quick-start request when unmounted', async () => {
    vi.useFakeTimers();
    const snapshot = { ...createRegisteredRendererSnapshot(), status: 'stopped' as const };
    let saveRequest: OperationRequest | undefined;
    const start = vi.fn((request?: OperationRequest) => {
      saveRequest = request;
      return new Promise<AppSnapshot>(() => undefined);
    });
    const cancelOperation = vi.fn(async () => true);
    const cancelNodeTests = vi.fn(async () => snapshot);
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot: vi.fn(async () => snapshot),
        onSnapshotUpdated: vi.fn(() => vi.fn()),
        start,
        cancelOperation,
        cancelNodeTests
      } as unknown as NonNullable<Window['youyu']>
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<App />));
    const baselineTimerCount = vi.getTimerCount();

    await act(async () => {
      container.querySelector<HTMLButtonElement>('.easy-power-button')?.click();
      await Promise.resolve();
    });
    expect(start).toHaveBeenCalledOnce();
    expect(start.mock.calls[0]?.[0]).toEqual({ requestId: expect.any(String) });
    expect(vi.getTimerCount()).toBe(baselineTimerCount + 1);

    await act(async () => root?.unmount());
    root = undefined;

    expect(cancelOperation).toHaveBeenCalledOnce();
    expect(cancelOperation).toHaveBeenCalledWith(saveRequest?.requestId);
    expect(cancelNodeTests).not.toHaveBeenCalled();
    expect(vi.getTimerCount()).toBe(baselineTimerCount);
  });

  it('requests cancellation once when a cancellable action times out', async () => {
    vi.useFakeTimers();
    window.history.replaceState({}, '', '/?mode=advanced');
    const snapshot = { ...createRegisteredRendererSnapshot(), status: 'stopped' as const };
    let startRequest: OperationRequest | undefined;
    const start = vi.fn((request?: OperationRequest) => {
      startRequest = request;
      return new Promise<AppSnapshot>(() => undefined);
    });
    const cancelOperation = vi.fn(async () => true);
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot: vi.fn(async () => snapshot),
        onSnapshotUpdated: vi.fn(() => vi.fn()),
        start,
        cancelOperation
      } as unknown as NonNullable<Window['youyu']>
    });
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<App />));

    await act(async () => {
      container.querySelector<HTMLButtonElement>('.power-button')?.click();
      await Promise.resolve();
    });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(120000);
    });

    expect(cancelOperation).toHaveBeenCalledOnce();
    expect(cancelOperation).toHaveBeenCalledWith(startRequest?.requestId);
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
    subscriptionRevision: 1,
    subscriptions: [],
    favoriteNodes: [],
    userRules: [],
    openAtLogin: false,
    update: {
      currentVersion: '1.6.5',
      buildChannel: 'standard',
      updateChannel: 'latest',
      status: 'idle'
    },
    diagnostics: { logs: ['运行正常'], logCount: 1 }
  };
}

// Real timers exercise Vitest's hook and test deadlines, including the default 10 s and 5 s limits.
if (process.platform === 'win32' || process.env.YOUYU_VERIFY_COLD === '1') {
  describe('cold renderer with a slow desktop bridge', () => {
    const getSnapshot = vi.fn(async () => {
      await new Promise((done) => setTimeout(done, getSnapshot.mock.calls.length === 1 ? 10500 : 5500));
      return createRegisteredRendererSnapshot();
    });

    async function start() {
      const container = document.body.appendChild(document.createElement('div'));
      root = createRoot(container);
      await act(async () => root?.render(<App />));
      const pending = getSnapshot.mock.results.at(-1)?.value;
      expect(pending).toBeDefined();
      await act(async () => {
        await pending;
      });
      expect(container.querySelector('.app-shell')).not.toBeNull();
    }

    beforeAll(async () => {
      Object.defineProperty(window, 'youyu', {
        configurable: true,
        value: { getSnapshot, onSnapshotUpdated: () => () => {} }
      });
      await start();
    });

    it('mounts again after a slow first launch', async () => {
      await act(async () => root?.unmount());
      await start();
      expect(getSnapshot).toHaveBeenCalledTimes(2);
    });
  });
}
