// @vitest-environment jsdom

import React, { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createDevYouYuApi } from '../../site/demo-api';
import { App } from '../../src/renderer/App';
import { emptyActionMessage, type OperationKind } from '../../src/renderer/actionMessages';
import { Home } from '../../src/renderer/pages/Home';
import { Settings } from '../../src/renderer/pages/Settings';
import type { AppSnapshot, AppSnapshotPatch } from '../../src/shared/ipc';

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | undefined;

afterEach(async () => {
  if (root) await act(async () => root?.unmount());
  root = undefined;
  document.body.replaceChildren();
  Object.defineProperty(window, 'youyu', { configurable: true, value: undefined });
  window.history.replaceState({}, '', '/');
});

describe('silent update installation notice', () => {
  it.each([EasyInstallGapHarness, SettingsInstallGapHarness])(
    'makes a native update offer actionable before download on %s',
    async (Surface) => {
      const container = document.createElement('div');
      document.body.append(container);
      root = createRoot(container);
      const snapshot = await createDevYouYuApi().getSnapshot();
      snapshot.update = { ...snapshot.update, status: 'available', availableVersion: '2.0.1' };
      await act(async () => root?.render(<Surface snapshot={snapshot} />));
      expect(container.textContent).toContain('可更新至 2.0.1');
      const button = findButton(container, '安装');
      expect(button?.disabled).toBe(false);
      await act(async () => button?.click());
      expect(container.textContent).toContain('正在确认最新版');
    }
  );

  it.each([EasyInstallGapHarness, SettingsInstallGapHarness])(
    'keeps interrupted downloads user-initiated and resumable on %s',
    async (Surface) => {
      const container = document.createElement('div');
      document.body.append(container);
      root = createRoot(container);
      const snapshot = await createDevYouYuApi({ updateStatus: 'resume' }).getSnapshot();
      await act(async () => root?.render(<Surface snapshot={snapshot} />));
      expect(container.textContent).toContain('可继续更新至');
      const button = findButton(container, '继续');
      expect(button?.disabled).toBe(false);
      await act(async () => button?.click());
      expect(container.textContent).toContain('正在确认最新版');
    }
  );

  it('transitions smoothly from fast async installUpdate RPC through downloading patches to installing and native Go failures', async () => {
    const base = await createDevYouYuApi().getSnapshot();
    const initial: AppSnapshot = {
      ...base,
      update: {
        currentVersion: '2.1.0',
        buildChannel: 'standard',
        updateChannel: 'mac-arm64',
        status: 'available',
        availableVersion: '2.1.1'
      }
    };
    const downloading: AppSnapshot = {
      ...initial,
      update: {
        ...initial.update,
        status: 'downloading',
        totalBytes: 24 * 1024 * 1024
      }
    };
    let emitPatch: ((patch: AppSnapshotPatch) => void) | undefined;
    const installUpdate = vi.fn(async () => downloading);
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        ...createDevYouYuApi(),
        getSnapshot: vi.fn(async () => initial),
        onSnapshotUpdated: vi.fn(() => () => undefined),
        onSnapshotPatch: vi.fn((listener: (patch: AppSnapshotPatch) => void) => {
          emitPatch = listener;
          return () => undefined;
        }),
        installUpdate
      }
    });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<App />));

    const installBtn = findButton(container, '安装');
    expect(installBtn?.disabled).toBe(false);
    await act(async () => installBtn?.click());

    expect(installUpdate).toHaveBeenCalledOnce();
    expect(container.textContent).toContain('正在下载更新包 2.1.1');
    expect(container.textContent).toContain('准备下载');
    const initialProgress = container.querySelector('.easy-update-copy [role="progressbar"]');
    expect(initialProgress?.getAttribute('aria-valuetext')).toBe('准备下载');
    expect(initialProgress?.hasAttribute('aria-valuenow')).toBe(false);

    await act(async () => {
      emitPatch?.({
        update: {
          ...downloading.update,
          status: 'downloading',
          transferredBytes: 12 * 1024 * 1024,
          totalBytes: 24 * 1024 * 1024,
          percent: 50
        }
      });
    });
    expect(container.textContent).toContain('正在下载更新包 2.1.1 50%');
    expect(container.textContent).toContain('12.0MB / 24.0MB');
    const easyProgress = container.querySelector('.easy-update-copy [role="progressbar"]');
    expect(easyProgress?.getAttribute('aria-valuenow')).toBe('50');
    expect(easyProgress?.getAttribute('aria-valuetext')).toBe('50%，12.0MB / 24.0MB');

    await act(async () => {
      emitPatch?.({
        update: {
          ...downloading.update,
          status: 'failed',
          message: '更新文件不完整或已损坏'
        }
      });
    });
    expect(container.textContent).toContain('更新文件不完整或已损坏');
    expect(container.textContent).not.toContain('失败：请稍后重试');
    expect(findButton(container, '重新检查')?.disabled).toBe(false);

    await act(async () => {
      emitPatch?.({
        update: {
          ...downloading.update,
          status: 'installing',
          message: ''
        }
      });
    });
    expect(container.textContent).toContain('已开始自动安装，无需操作');
    expect(container.textContent).toContain('即将重启');
  });

  it('marks synchronous EasyHome installUpdate errors as non-repairable without showing a network repair button', async () => {
    const base = await createDevYouYuApi().getSnapshot();
    const initial: AppSnapshot = {
      ...base,
      update: {
        currentVersion: '2.1.0',
        buildChannel: 'standard',
        updateChannel: 'mac-arm64',
        status: 'available',
        availableVersion: '2.1.1'
      }
    };
    Object.defineProperty(window, 'youyu', {
      configurable: true,
      value: {
        ...createDevYouYuApi(),
        getSnapshot: vi.fn(async () => initial),
        onSnapshotUpdated: vi.fn(() => () => undefined),
        installUpdate: vi.fn(async () => {
          throw new Error('请先安装 YouYu，再使用自动更新');
        })
      }
    });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root?.render(<App />));

    const installBtn = findButton(container, '安装');
    await act(async () => installBtn?.click());

    const errorNotice = container.querySelector('.easy-error-notice');
    expect(errorNotice?.textContent).toContain('请先安装 YouYu，再使用自动更新');
    expect(findButton(errorNotice as HTMLElement, '修复')).toBeUndefined();
  });

  it('shows the install freshness check before easy mode reports a real installation', async () => {
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<EasyInstallGapHarness snapshot={await createDownloadedSnapshot()} />));

    const installButton = findButton(container, '安装');
    expect(installButton?.disabled).toBe(false);
    expect(container.querySelector('.update-activity-spinner')).toBeNull();

    await act(async () => installButton?.click());

    expect(container.textContent).toContain('正在确认最新版');
    expect(container.textContent).toContain('确认中');
    expect(container.textContent).not.toContain('已开始自动安装');
    const spinner = container.querySelector('.update-activity-spinner');
    expect(spinner?.getAttribute('aria-hidden')).toBe('true');
    expect(spinner?.parentElement?.classList.contains('easy-update-action')).toBe(true);
    expect(findButton(container, '安装')).toBeUndefined();
  });

  it('shows the install freshness check before settings reports a real installation', async () => {
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<SettingsInstallGapHarness snapshot={await createDownloadedSnapshot()} />));

    const installButton = findButton(container, '安装');
    expect(installButton?.disabled).toBe(false);

    await act(async () => installButton?.click());

    expect(container.textContent).toContain('正在确认最新版');
    expect(container.textContent).not.toContain('已开始自动安装');
    const confirmingButton = findButton(container, '确认中');
    expect(confirmingButton?.disabled).toBe(true);
    const spinner = confirmingButton?.querySelector('.update-activity-spinner');
    expect(spinner?.getAttribute('aria-hidden')).toBe('true');
    expect(confirmingButton?.firstElementChild).toBe(spinner);
  });

  it('does not mistake another busy operation for update installation', async () => {
    const snapshot = await createDownloadedSnapshot();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<Home {...createHomeProps(snapshot)} busy operationKind="repair" />));

    expect(findButton(container, '安装')?.disabled).toBe(true);
    expect(container.querySelector('.update-activity-spinner')).toBeNull();
    expect(container.textContent).not.toContain('已开始自动安装');

    await act(async () =>
      root?.render(
        <Settings
          snapshot={snapshot}
          busy
          operationKind="repair"
          message={emptyActionMessage}
          onRepair={() => undefined}
          onSave={() => undefined}
          onExportDiagnostics={() => undefined}
          onCheckUpdate={() => undefined}
          onInstallUpdate={() => undefined}
        />
      )
    );

    expect(findButton(container, '安装')?.disabled).toBe(true);
    expect(container.querySelector('.update-activity-spinner')).toBeNull();
    expect(container.textContent).not.toContain('已开始自动安装');
  });

  it('keeps a clear no-action-required message visible in easy mode', async () => {
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<Home {...createHomeProps(await createInstallingSnapshot())} />));

    expect(container.textContent).toContain('已开始自动安装');
    expect(container.textContent).toContain('无需操作');
    expect(container.textContent).toContain('即将重启');
    const spinner = container.querySelector('.update-activity-spinner');
    expect(spinner?.getAttribute('aria-hidden')).toBe('true');
    expect(spinner?.parentElement?.classList.contains('easy-update-action')).toBe(true);
    expect(findButton(container, '安装')).toBeUndefined();
  });

  it('shows the same handoff message in the settings update row', async () => {
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root?.render(
        <Settings
          snapshot={await createInstallingSnapshot()}
          busy
          operationKind="update-install"
          message={emptyActionMessage}
          onRepair={() => undefined}
          onSave={() => undefined}
          onExportDiagnostics={() => undefined}
          onCheckUpdate={() => undefined}
          onInstallUpdate={() => undefined}
        />
      )
    );

    expect(container.textContent).toContain('已开始自动安装，无需操作');
    const installingButton = findButton(container, '安装中');
    expect(installingButton?.disabled).toBe(true);
    const spinner = installingButton?.querySelector('.update-activity-spinner');
    expect(spinner?.getAttribute('aria-hidden')).toBe('true');
    expect(installingButton?.firstElementChild).toBe(spinner);
  });

  it.each([
    ['checking', undefined],
    ['downloading', 'verifying']
  ] as const)(
    'keeps %s activity immediately beside the action on both update surfaces',
    async (status, downloadPhase) => {
      const snapshot = await createDownloadedSnapshot();
      snapshot.update = {
        ...snapshot.update,
        status,
        availableVersion: '1.6.10',
        downloadedVersion: undefined,
        downloadPhase,
        percent: status === 'downloading' ? 100 : undefined
      };
      const container = document.createElement('div');
      document.body.append(container);
      root = createRoot(container);

      await act(async () =>
        root?.render(<Home {...createHomeProps(snapshot)} busy={false} operationKind={undefined} />)
      );

      const easySpinner = container.querySelector('.update-activity-spinner');
      expect(easySpinner?.parentElement?.classList.contains('easy-update-action')).toBe(true);
      expect(container.querySelector('button .update-activity-spinner')).toBeNull();

      await act(async () =>
        root?.render(
          <Settings
            snapshot={snapshot}
            busy={false}
            message={emptyActionMessage}
            onRepair={() => undefined}
            onSave={() => undefined}
            onExportDiagnostics={() => undefined}
            onCheckUpdate={() => undefined}
            onInstallUpdate={() => undefined}
          />
        )
      );

      const settingsSpinner = container.querySelector('button.settings-action-update .update-activity-spinner');
      expect(settingsSpinner?.getAttribute('aria-hidden')).toBe('true');
      expect(settingsSpinner?.parentElement?.tagName).toBe('BUTTON');
    }
  );

  it('shows an immediate animated check state after manually requesting an update', async () => {
    const snapshot = await createDownloadedSnapshot();
    snapshot.update = { ...snapshot.update, status: 'idle', downloadedVersion: undefined };
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root?.render(
        <Settings
          snapshot={snapshot}
          busy
          operationKind="update-check"
          message={emptyActionMessage}
          onRepair={() => undefined}
          onSave={() => undefined}
          onExportDiagnostics={() => undefined}
          onCheckUpdate={() => undefined}
          onInstallUpdate={() => undefined}
        />
      )
    );

    expect(container.querySelector('.update-row')?.getAttribute('aria-busy')).toBe('true');
    const checkingButton = findButton(container, '检查中');
    expect(checkingButton?.disabled).toBe(true);
    const spinner = checkingButton?.querySelector('.update-activity-spinner');
    expect(spinner?.getAttribute('aria-hidden')).toBe('true');
    expect(checkingButton?.firstElementChild).toBe(spinner);
  });

  it('restores an actionable install button when the silent handoff fails', async () => {
    const snapshot = await createInstallingSnapshot();
    snapshot.update = {
      ...snapshot.update,
      status: 'downloaded',
      downloadedVersion: '1.6.5',
      message: '启动安装器失败: spawn failed',
      failureKind: 'installer-launch-failed'
    };
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<Home {...createHomeProps(snapshot)} busy={false} operationKind={undefined} />));

    expect(container.textContent).toContain('安装器未能启动，请重试');
    expect(findButton(container, '安装')?.disabled).toBe(false);
  });

  it('shows real Go updater Chinese errors verbatim on both update surfaces', async () => {
    const snapshot = await createDownloadedSnapshot();
    snapshot.update = {
      ...snapshot.update,
      status: 'failed',
      downloadedVersion: undefined,
      message: '更新信息签名无效'
    };
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<Home {...createHomeProps(snapshot)} busy={false} operationKind={undefined} />));
    expect(container.textContent).toContain('更新信息签名无效');
    expect(findButton(container, '重新检查')?.disabled).toBe(false);

    await act(async () =>
      root?.render(
        <Settings
          snapshot={snapshot}
          busy={false}
          message={emptyActionMessage}
          onRepair={() => undefined}
          onSave={() => undefined}
          onExportDiagnostics={() => undefined}
          onCheckUpdate={() => undefined}
          onInstallUpdate={() => undefined}
        />
      )
    );
    expect(container.textContent).toContain('更新信息签名无效');
  });

  it('shows a concise actionable recovery after the app reopens from an incomplete install', async () => {
    const snapshot = await createDownloadedSnapshot();
    snapshot.update = {
      ...snapshot.update,
      status: 'failed',
      downloadedVersion: undefined,
      message: '更新安装未完成，已重新打开当前版本，请重新检查并安装'
    };
    let checks = 0;
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root?.render(
        <Home
          {...createHomeProps(snapshot)}
          busy={false}
          operationKind={undefined}
          onCheckUpdate={() => {
            checks += 1;
          }}
        />
      )
    );

    expect(container.textContent).toContain('安装未完成，请重新检查');
    expect(container.textContent).not.toContain('已重新打开当前版本');
    const checkButton = findButton(container, '重新检查');
    expect(checkButton?.disabled).toBe(false);
    await act(async () => checkButton?.click());
    expect(checks).toBe(1);

    await act(async () =>
      root?.render(
        <Settings
          snapshot={snapshot}
          busy={false}
          message={emptyActionMessage}
          onRepair={() => undefined}
          onSave={() => undefined}
          onExportDiagnostics={() => undefined}
          onCheckUpdate={() => {
            checks += 1;
          }}
          onInstallUpdate={() => undefined}
        />
      )
    );

    expect(container.textContent).toContain('安装未完成，请重新检查');
    expect(container.textContent).not.toContain('已重新打开当前版本');
    const settingsCheckButton = findButton(container, '重新检查');
    expect(settingsCheckButton?.disabled).toBe(false);
    await act(async () => settingsCheckButton?.click());
    expect(checks).toBe(2);
  });

  it('shows the automatic download route switch on both update surfaces', async () => {
    const snapshot = await createDownloadedSnapshot();
    snapshot.update = {
      ...snapshot.update,
      status: 'downloading',
      downloadedVersion: undefined,
      availableVersion: '1.7.4',
      percent: 18,
      transferredBytes: 18 * 1024 * 1024,
      totalBytes: 100 * 1024 * 1024,
      message: '线路不稳定，已自动切换重试'
    };
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<Home {...createHomeProps(snapshot)} busy={false} operationKind={undefined} />));
    expect(container.textContent).toContain('线路不稳定，已自动切换重试');
    expect(container.textContent).toContain('18.0MB / 100.0MB');

    await act(async () =>
      root?.render(
        <Settings
          snapshot={snapshot}
          busy={false}
          message={emptyActionMessage}
          onRepair={() => undefined}
          onSave={() => undefined}
          onExportDiagnostics={() => undefined}
          onCheckUpdate={() => undefined}
          onInstallUpdate={() => undefined}
        />
      )
    );
    expect(container.textContent).toContain('线路不稳定，已自动切换重试');
  });

  it('distinguishes a freshness-check failure from an installer launch failure', async () => {
    const snapshot = await createDownloadedSnapshot();
    snapshot.update = {
      ...snapshot.update,
      message: '检查新版失败: net::ERR_CONNECTION_TIMED_OUT',
      failureKind: 'refresh-check-failed'
    };
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<Home {...createHomeProps(snapshot)} busy={false} operationKind={undefined} />));
    expect(container.textContent).toContain('未能确认最新版，请重试');
    expect(container.textContent).not.toContain('安装未开始');

    await act(async () =>
      root?.render(
        <Settings
          snapshot={snapshot}
          busy={false}
          message={emptyActionMessage}
          onRepair={() => undefined}
          onSave={() => undefined}
          onExportDiagnostics={() => undefined}
          onCheckUpdate={() => undefined}
          onInstallUpdate={() => undefined}
        />
      )
    );
    expect(container.textContent).toContain('未能确认最新版，请重试');
    expect(container.textContent).not.toContain('安装未开始');
  });

  it('saves the update route independently and requires a connection for proxy-only checks', async () => {
    window.history.replaceState({}, '', '/?mode=advanced&page=settings');
    const api = createDevYouYuApi();
    const save = vi.spyOn(api, 'saveSettings');
    Object.defineProperty(window, 'youyu', { configurable: true, value: api });
    const container = document.body.appendChild(document.createElement('div'));
    root = createRoot(container);
    await act(async () => root?.render(<App />));

    const proxy = findButton(container, '仅代理')!;
    expect(proxy.getAttribute('aria-checked')).toBe('false');
    await act(async () => proxy.click());
    expect(save.mock.calls[0]?.[0]).toEqual({ updateProxyOnly: true });
    expect(proxy.getAttribute('aria-checked')).toBe('true');
    expect((await api.getSnapshot()).status).toBe('stopped');
    await act(async () => findButton(container, '检查更新')!.click());
    expect(container.querySelector('.update-row')?.textContent).toContain('先连接代理');
    await act(async () => {
      proxy.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowLeft', bubbles: true }));
    });
    expect(save.mock.calls[1]?.[0]).toEqual({ updateProxyOnly: false });
    expect(proxy.getAttribute('aria-checked')).toBe('false');
    await act(async () => findButton(container, '重新检查')!.click());
    expect(container.querySelector('.update-row')?.textContent).toContain('已是最新版本');
  });

  it('embeds determinate and indeterminate progress inside .update-copy without shifting or duplicating actions', async () => {
    const base = await createDevYouYuApi().getSnapshot();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    const renderSettings = (update: AppSnapshot['update'], busy = false, operationKind?: OperationKind) =>
      act(async () =>
        root?.render(
          <Settings
            snapshot={{ ...base, update }}
            activeTab="general"
            busy={busy}
            operationKind={operationKind}
            message={emptyActionMessage}
            onRepair={() => undefined}
            onSave={() => undefined}
            onExportDiagnostics={() => undefined}
            onCheckUpdate={() => undefined}
            onInstallUpdate={() => undefined}
          />
        )
      );

    await renderSettings({ ...base.update, status: 'idle' });
    expect(container.querySelector('.update-copy [role="progressbar"]')).toBeNull();
    expect(container.querySelectorAll('.update-action-group button')).toHaveLength(1);
    expect(findButton(container, '检查更新')?.disabled).toBe(false);

    await renderSettings({ ...base.update, status: 'checking' }, true, 'update-check');
    const checkingCopy = container.querySelector('.update-copy')!;
    const checkingBar = checkingCopy.querySelector('[role="progressbar"]');
    expect(checkingBar).not.toBeNull();
    expect(checkingBar?.classList.contains('is-indeterminate')).toBe(true);
    expect(checkingBar?.getAttribute('aria-valuemin')).toBe('0');
    expect(checkingBar?.getAttribute('aria-valuemax')).toBe('100');
    expect(checkingBar?.hasAttribute('aria-valuenow')).toBe(false);
    expect(container.querySelectorAll('[role="progressbar"]')).toHaveLength(1);
    expect(container.querySelectorAll('.update-action-group button')).toHaveLength(1);
    expect(findButton(container, '检查中')?.disabled).toBe(true);

    await renderSettings({
      ...base.update,
      status: 'downloading',
      availableVersion: '2.3.0',
      percent: 50,
      transferredBytes: 12 * 1024 * 1024,
      totalBytes: 24 * 1024 * 1024,
      bytesPerSecond: 3.5 * 1024 * 1024
    });
    const dlCopy = container.querySelector('.update-copy')!;
    const dlBar = dlCopy.querySelector('[role="progressbar"]');
    const dlFill = dlBar?.querySelector<HTMLElement>('.update-progress-fill');
    expect(dlBar).not.toBeNull();
    expect(dlBar?.classList.contains('is-indeterminate')).toBe(false);
    expect(dlBar?.getAttribute('aria-valuenow')).toBe('50');
    expect(dlFill?.style.width).toBe('50%');
    expect(dlCopy.querySelector('.update-copy-meta')?.textContent).toBe('12.0MB / 24.0MB 3.5MB/s');
    expect(dlCopy.querySelector('strong')?.textContent).toBe('2.3.0 50%');
    expect(dlCopy.querySelector('strong')?.title).toContain('正在下载更新包');
    expect(container.querySelectorAll('.update-action-group button')).toHaveLength(1);
    expect(findButton(container, '下载中')?.disabled).toBe(true);
    expect(findButton(container, '仅代理')?.disabled).toBe(true);
    expect(findButton(container, '配置备份')?.disabled).toBe(false);

    await renderSettings({ ...base.update, status: 'downloading', percent: 55 });
    expect(container.querySelector('[role="progressbar"]')?.getAttribute('aria-valuetext')).toBe('55%');

    await renderSettings({
      ...base.update,
      status: 'downloading',
      availableVersion: '2.3.0',
      downloadPhase: 'verifying',
      percent: 100
    });
    const verifyBar = container.querySelector('.update-copy [role="progressbar"]');
    expect(verifyBar?.classList.contains('is-indeterminate')).toBe(true);
    expect(verifyBar?.classList.contains('is-verifying')).toBe(true);
    expect(verifyBar?.hasAttribute('aria-valuenow')).toBe(false);
    expect(container.querySelectorAll('.update-action-group button')).toHaveLength(1);
    expect(findButton(container, '校验中')?.disabled).toBe(true);

    await renderSettings({ ...base.update, status: 'installing' }, true, 'update-install');
    const installBar = container.querySelector('.update-copy [role="progressbar"]');
    expect(installBar?.classList.contains('is-indeterminate')).toBe(true);
    expect(container.querySelectorAll('.update-action-group button')).toHaveLength(1);
    expect(findButton(container, '安装中')?.disabled).toBe(true);

    await renderSettings({ ...base.update, status: 'downloaded', downloadedVersion: '2.3.0' });
    expect(container.querySelector('.update-copy [role="progressbar"]')).toBeNull();
    expect(container.querySelectorAll('.update-action-group button')).toHaveLength(1);
    expect(findButton(container, '仅代理')?.disabled).toBe(false);
    expect(findButton(container, '安装')?.disabled).toBe(false);
  });
});

async function createInstallingSnapshot(): Promise<AppSnapshot> {
  const snapshot = await createDevYouYuApi().getSnapshot();
  return {
    ...snapshot,
    update: {
      ...snapshot.update,
      status: 'installing',
      message: '已开始自动安装，无需操作'
    }
  };
}

async function createDownloadedSnapshot(): Promise<AppSnapshot> {
  const snapshot = await createDevYouYuApi().getSnapshot();
  return {
    ...snapshot,
    update: {
      ...snapshot.update,
      status: 'downloaded',
      downloadedVersion: '1.6.9',
      message: undefined
    }
  };
}

function EasyInstallGapHarness({ snapshot }: { snapshot: AppSnapshot }) {
  const [installRequested, setInstallRequested] = React.useState(false);
  return (
    <Home
      {...createHomeProps(snapshot)}
      busy={installRequested}
      operationKind={installRequested ? 'update-install' : undefined}
      onInstallUpdate={() => setInstallRequested(true)}
    />
  );
}

function SettingsInstallGapHarness({ snapshot }: { snapshot: AppSnapshot }) {
  const [installRequested, setInstallRequested] = React.useState(false);
  return (
    <Settings
      snapshot={snapshot}
      busy={installRequested}
      operationKind={installRequested ? 'update-install' : undefined}
      message={emptyActionMessage}
      onRepair={() => undefined}
      onSave={() => undefined}
      onExportDiagnostics={() => undefined}
      onCheckUpdate={() => undefined}
      onInstallUpdate={() => setInstallRequested(true)}
    />
  );
}

function findButton(container: HTMLElement, text: string): HTMLButtonElement | undefined {
  return [...container.querySelectorAll<HTMLButtonElement>('button')].find((button) => button.textContent === text);
}

function createHomeProps(snapshot: AppSnapshot) {
  return {
    usageMode: 'easy' as const,
    snapshot,
    busy: true,
    operationKind: 'update-install' as OperationKind | undefined,
    message: emptyActionMessage,
    onQuickStart: () => undefined,
    onStart: () => undefined,
    onStop: () => undefined,
    onRepair: () => undefined,
    onModeChange: () => undefined,
    onStrategyChange: () => undefined,
    onOpenNodes: () => undefined,
    onUsageModeChange: () => undefined,
    onCheckUpdate: () => undefined,
    onInstallUpdate: () => undefined
  };
}
