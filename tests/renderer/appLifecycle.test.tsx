// @vitest-environment jsdom

import React from 'react';
import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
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
    await act(async () => vi.advanceTimersByTimeAsync(120000).then(() => {}));
    const retry = document.querySelector<HTMLButtonElement>('.renderer-snapshot-actions button');
    expect(retry).not.toBeNull();
    await act(async () => retry?.click());
    expect(document.querySelector('.app-shell')).not.toBeNull();
    await act(async () =>
      resolve({
        ...snapshot,
        userNotice: {
          revision: 4,
          message: 'late',
          tone: 'info',
          updatedAt: new Date().toISOString(),
          expiresAt: '2099-01-01T00:00:00.000Z'
        }
      })
    );
    expect(document.querySelector('.user-notice-banner')).toBeNull();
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

  it('fetches the initial snapshot once under React StrictMode', async () => {
    const snapshot = createRegisteredRendererSnapshot();
    const getSnapshot = vi.fn(async () => snapshot);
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
  });

  it('offers the desktop notice action from the main window', async () => {
    const snapshot = {
      ...createRegisteredRendererSnapshot(),
      userNotice: {
        revision: 7,
        tone: 'warning' as const,
        message: '请确认维护通知',
        expiresAt: new Date(Date.now() + 60_000).toISOString(),
        updatedAt: new Date().toISOString()
      }
    };
    const acknowledgeUserNotice = vi.fn(async () => ({ ...snapshot, userNotice: undefined }));
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot: vi.fn(async () => snapshot),
        acknowledgeUserNotice,
        onSnapshotUpdated: vi.fn(() => vi.fn())
      } as unknown as NonNullable<Window['youyu']>
    });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<App />));

    const layer = container.querySelector('.user-notice-layer.main');
    expect(layer?.textContent).toContain('请确认维护通知');
    const confirm = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (button) => button.textContent === '知道了'
    );
    await act(async () => confirm?.click());

    expect(acknowledgeUserNotice).toHaveBeenCalledWith(7);
    expect(container.querySelector('.user-notice-banner')).toBeNull();
  });

  it('keeps repair overlay inert and shortcuts paused while allowing concurrent notice acknowledgement without preempting repair', async () => {
    document.documentElement.dataset.platform = 'darwin';
    window.history.replaceState({}, '', '/?mode=advanced&page=settings&tab=network');
    const baseSnapshot = {
      ...createRegisteredRendererSnapshot(),
      status: 'failed' as const,
      diagnostics: { logs: ['异常'], logCount: 1, issueKind: 'dns' as const },
      userNotice: {
        revision: 9,
        tone: 'info' as const,
        message: '维护公告',
        expiresAt: new Date(Date.now() + 60_000).toISOString(),
        updatedAt: new Date().toISOString()
      }
    };
    let resolveRepair!: (value: AppSnapshot) => void;
    const repair = vi.fn(
      () =>
        new Promise<AppSnapshot>((resolve) => {
          resolveRepair = resolve;
        })
    );
    const acknowledgeUserNotice = vi.fn(async () => ({ ...baseSnapshot, userNotice: undefined }));
    const updateSubscription = vi.fn(async () => baseSnapshot);
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot: vi.fn(async () => baseSnapshot),
        onSnapshotUpdated: vi.fn(() => vi.fn()),
        repair,
        acknowledgeUserNotice,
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

    // Acknowledging the z-index:30 user notice during repair must NOT preempt repair or hide the overlay
    const confirmNotice = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (b) => b.textContent === '知道了'
    );
    await act(async () => confirmNotice?.click());
    expect(acknowledgeUserNotice).toHaveBeenCalledWith(9);
    expect(container.querySelector('.user-notice-banner')).toBeNull();
    expect(container.querySelector('.busy-overlay')).not.toBeNull();
    expect(container.querySelector('.app-shell')?.hasAttribute('inert')).toBe(true);
    expect(container.querySelector('.mac-titlebar')?.hasAttribute('inert')).toBe(true);

    // Resolving repair commits its snapshot, shows 已修复, and releases inert & overlay
    await act(async () => {
      resolveRepair({
        ...baseSnapshot,
        status: 'running',
        userNotice: undefined,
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

  it('does not overwrite a newer userNotice when an older acknowledgeUserNotice settles late', async () => {
    const baseSnapshot = {
      ...createRegisteredRendererSnapshot(),
      userNotice: {
        revision: 9,
        message: '旧通知',
        tone: 'info' as const,
        expiresAt: '2099-01-01T00:00:00.000Z',
        updatedAt: '2026-04-12T00:00:00.000Z'
      }
    };
    let resolveAck!: (value: AppSnapshot) => void;
    let pushSnapshot!: (value: AppSnapshot) => void;
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        getSnapshot: vi.fn(async () => baseSnapshot),
        onSnapshotUpdated: vi.fn((listener: (value: AppSnapshot) => void) => {
          pushSnapshot = listener;
          return vi.fn();
        }),
        acknowledgeUserNotice: vi.fn(
          () =>
            new Promise<AppSnapshot>((resolve) => {
              resolveAck = resolve;
            })
        )
      } as unknown as NonNullable<Window['youyu']>
    });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<App />));

    const confirmBtn = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (b) => b.textContent === '知道了'
    );
    await act(async () => {
      confirmBtn?.click();
    });

    // Newer notice revision 10 arrives before old ack for revision 9 settles.
    await act(async () => {
      pushSnapshot({
        ...baseSnapshot,
        userNotice: {
          revision: 10,
          message: '新通知',
          tone: 'warning' as const,
          expiresAt: '2099-01-01T00:00:00.000Z',
          updatedAt: '2026-04-12T00:01:00.000Z'
        }
      });
    });
    expect(container.textContent).toContain('新通知');

    // Old ack settles with userNotice: undefined -> revision guard must keep revision 10 visible.
    await act(async () => {
      resolveAck({ ...baseSnapshot, userNotice: undefined });
      await Promise.resolve();
    });
    expect(container.textContent).toContain('新通知');
    await act(async () => container.querySelector<HTMLButtonElement>('.user-notice-confirm')?.click());
    await act(async () => pushSnapshot({ ...baseSnapshot, userNotice: undefined }));
    await act(async () => resolveAck({ ...baseSnapshot, userNotice: { ...baseSnapshot.userNotice, revision: 11 } }));
    expect(container.querySelector('.user-notice-banner')).toBeNull();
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
    trafficIdentity: {
      userId: 'user-1',
      deviceId: 'device-1',
      name: '测试用户',
      registeredAt: '2026-07-15T00:00:00.000Z'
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
