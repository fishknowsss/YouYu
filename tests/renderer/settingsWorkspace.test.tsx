// @vitest-environment jsdom

import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createDevYouYuApi } from '../../site/demo-api';
import { App } from '../../src/renderer/App';
import { ConfigBackup } from '../../src/renderer/components/settings/ConfigBackup';
import { emptyActionMessage } from '../../src/renderer/actionMessages';
import { followSystemTheme, getThemePreference, setThemePreference } from '../../src/renderer/desktop/appearance';
import { Settings } from '../../src/renderer/pages/Settings';
import type { AppSnapshot } from '../../src/shared/ipc';

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | undefined;

async function openAdvanced(container: HTMLElement) {
  const button = [...container.querySelectorAll<HTMLButtonElement>('.settings-tabs [role=tab]')].find(
    (t) => t.textContent === '高级'
  )!;
  await act(async () => button.click());
  expect(container.querySelector('.settings-advanced-tab')).toBeTruthy();
}

function setInputValue(input: HTMLInputElement | HTMLTextAreaElement, value: string) {
  const proto = input instanceof HTMLTextAreaElement ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
  Object.getOwnPropertyDescriptor(proto, 'value')?.set?.call(input, value);
  input.dispatchEvent(new Event('input', { bubbles: true }));
}

afterEach(async () => {
  if (root) await act(async () => root?.unmount());
  root = undefined;
  document.body.replaceChildren();
  delete document.documentElement.dataset.platform;
  delete document.documentElement.dataset.theme;
  Object.defineProperty(window, 'youyu', { configurable: true, value: undefined });
  window.history.replaceState({}, '', '/');
  setThemePreference('system');
});

describe('Settings tabs and controls', () => {
  it('always shows the 4 local tabs and never opens a retired cloud tab on repeated version clicks', async () => {
    const devApi = createDevYouYuApi({ preset: 'readme' });
    const base = await devApi.getSnapshot();
    const api = {
      ...devApi,
      getSnapshot: vi.fn(async () => base),
      onSnapshotUpdated: vi.fn(() => () => undefined)
    };
    window.history.replaceState({}, '', '/?mode=advanced&page=settings');
    Object.defineProperty(window, 'youyu', { configurable: true, value: api });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<App />));
    const tabLabels = () =>
      [...container.querySelectorAll<HTMLButtonElement>('[role="tab"]')].map((btn) => btn.textContent);

    expect(tabLabels()).toEqual(['常规', '订阅', '网络', '高级']);

    const versionChip = container.querySelector<HTMLElement>('.version-chip')!;
    await act(async () => {
      for (let i = 0; i < 7; i += 1) versionChip.click();
    });
    expect(tabLabels()).toEqual(['常规', '订阅', '网络', '高级']);
    expect(container.querySelector('[role="tab"][aria-selected="true"]')?.textContent).toBe('常规');
    expect(container.querySelector('.settings-cloud-tab')).toBeNull();
  });

  it('supports keyboard tab navigation and platform-specific General controls', async () => {
    const snapshot = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const onSave = vi.fn();
    const onSetOpenAtLogin = vi.fn();

    document.documentElement.dataset.platform = 'darwin';
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root?.render(
        <Settings
          snapshot={snapshot}
          busy={false}
          message={emptyActionMessage}
          onRepair={vi.fn()}
          onSave={onSave}
          onSetOpenAtLogin={onSetOpenAtLogin}
          onExportDiagnostics={vi.fn()}
          onCheckUpdate={vi.fn()}
          onInstallUpdate={vi.fn()}
        />
      )
    );

    expect(container.textContent).toContain('隐藏到菜单栏');
    expect(container.textContent).toContain('菜单栏显示');

    // Toggle 开机自启
    const loginSwitch = container.querySelector<HTMLButtonElement>('button[role="switch"][aria-label="开机自启"]');
    await act(async () => loginSwitch?.click());
    expect(onSetOpenAtLogin).toHaveBeenCalledWith(true);

    // 桌面宠物 defaults to enabled and saves toggle changes
    const petSwitch = container.querySelector<HTMLButtonElement>('button[role="switch"][aria-label="桌面宠物"]')!;
    expect(petSwitch.getAttribute('aria-checked')).toBe('true');
    await act(async () => petSwitch.click());
    expect(onSave).toHaveBeenCalledWith({ desktopPetEnabled: false });

    // Switch theme to dark updates document dataset immediately and saves
    const darkOption = [...container.querySelectorAll<HTMLButtonElement>('button[role="radio"]')].find(
      (btn) => btn.textContent === '深色'
    );
    await act(async () => darkOption?.click());
    expect(document.documentElement.dataset.theme).toBe('dark');
    expect(getThemePreference()).toBe('dark');
    expect(onSave).toHaveBeenCalledWith({ themePreference: 'dark' });

    // ArrowRight on tablist moves to 订阅 tab
    const generalTab = container.querySelector<HTMLButtonElement>('[role="tab"][aria-selected="true"]')!;
    generalTab.focus();
    await act(async () => {
      generalTab.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight', bubbles: true }));
    });
    expect(container.querySelector('[role="tab"][aria-selected="true"]')?.textContent).toBe('订阅');

    // Windows platform hides 菜单栏显示 and uses 最小化到托盘
    document.documentElement.dataset.platform = 'windows';
    await act(async () =>
      root?.render(
        <Settings
          snapshot={snapshot}
          activeTab="general"
          busy={false}
          message={emptyActionMessage}
          onRepair={vi.fn()}
          onSave={onSave}
          onSetOpenAtLogin={onSetOpenAtLogin}
          onExportDiagnostics={vi.fn()}
          onCheckUpdate={vi.fn()}
          onInstallUpdate={vi.fn()}
        />
      )
    );
    expect(container.textContent).toContain('最小化到托盘');
    expect(container.textContent).not.toContain('菜单栏显示');
  });

  it('manages multi-subscriptions, manual node links validation, and LAN/port controls', async () => {
    const base = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const snapshot: AppSnapshot = {
      ...base,
      features: { ...base.features, allowLan: true },
      network: { ...base.network, mixedPort: 7890, lanAddresses: ['192.168.1.24'] }
    };
    const onSave = vi.fn();
    const onSaveProfile = vi.fn(async () => true);
    const onSelectProfile = vi.fn();
    const onDeleteProfile = vi.fn();
    const writeText = vi.fn(async () => undefined);
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    // Subscription tab: displays multi-profiles, quota, activate & paste-nodes editor
    await act(async () =>
      root?.render(
        <Settings
          snapshot={snapshot}
          activeTab="subscription"
          busy={false}
          message={emptyActionMessage}
          onRepair={vi.fn()}
          onSave={onSave}
          onSaveSubscriptionProfile={onSaveProfile}
          onSelectSubscriptionProfile={onSelectProfile}
          onDeleteSubscriptionProfile={onDeleteProfile}
          onExportDiagnostics={vi.fn()}
          onCheckUpdate={vi.fn()}
          onInstallUpdate={vi.fn()}
        />
      )
    );
    expect(container.textContent).toContain('主线路订阅');
    expect(container.textContent).toContain('自建备用节点');
    expect(container.textContent).toContain('剩余 57.5GB / 100GB');
    expect(container.querySelector<HTMLElement>('.subscription-quota-bar > span')?.style.width).toBe('57%');

    const activateSecondary = container.querySelector<HTMLButtonElement>('button[aria-label="启用 自建备用节点"]');
    await act(async () => activateSecondary?.click());
    expect(onSelectProfile).toHaveBeenCalledWith('demo-manual');

    // Open paste-nodes editor and validate empty submit
    const pasteBtn = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (btn) => btn.textContent === '粘贴节点'
    );
    await act(async () => pasteBtn?.click());
    const saveBtn = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (btn) => btn.textContent === '保存'
    );
    await act(async () => saveBtn?.click());
    expect(container.querySelector('.subscription-editor-error')?.textContent).toContain('请填写订阅名称');

    const nameInput = container.querySelector<HTMLInputElement>('input[name="subscription-name"]')!;
    const linksInput = container.querySelector<HTMLTextAreaElement>('textarea[name="subscription-links"]')!;
    await act(async () => {
      setInputValue(nameInput, '自建专线');
      setInputValue(linksInput, 'vless://demo@example.com:443#JP');
    });
    await act(async () => saveBtn?.click());
    expect(onSaveProfile).toHaveBeenCalledWith({
      id: undefined,
      name: '自建专线',
      kind: 'manual',
      nodeLinks: 'vless://demo@example.com:443#JP',
      activate: true
    });

    // Network tab: LAN address + copy + custom port validation
    await act(async () =>
      root?.render(
        <Settings
          snapshot={snapshot}

          busy={false}
          message={emptyActionMessage}
          onRepair={vi.fn()}
          onSave={onSave}
          onExportDiagnostics={vi.fn()}
          onCheckUpdate={vi.fn()}
          onInstallUpdate={vi.fn()}
        />
      )
    );
    await act(async () => container.querySelectorAll<HTMLButtonElement>('.settings-tabs [role=tab]')[2].click());
    expect(container.textContent).toContain('192.168.1.24:7890');
    const copyBtn = container.querySelector<HTMLButtonElement>('.settings-inline-copy');
    await act(async () => copyBtn?.click());
    expect(writeText).toHaveBeenCalledWith('192.168.1.24:7890');

    await openAdvanced(container);
    const pinPort = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (btn) => btn.textContent === '固定'
    );
    await act(async () => pinPort!.click());
    expect(onSave).toHaveBeenCalledWith({ customMixedPort: 7890 });
    const customPortRadio = [...container.querySelectorAll<HTMLButtonElement>('button[role="radio"]')].find(
      (btn) => btn.textContent === '自定义'
    );
    await act(async () => customPortRadio?.click());
    const portInput = container.querySelector<HTMLInputElement>('input[aria-label="自定义端口"]')!;
    expect(portInput.value).toBe('7890');
    const applyBtn = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (btn) => btn.textContent === '应用'
    );

    for (const invalid of ['0', '80']) {
      await act(async () => setInputValue(portInput, invalid));
      await act(async () => applyBtn?.click());
      expect(container.textContent).toContain('1024–65535');
      expect(onSave).not.toHaveBeenCalledWith({ customMixedPort: Number(invalid) });
    }

    await act(async () => setInputValue(portInput, '8899'));
    await act(async () => applyBtn?.click());
    expect(onSave).toHaveBeenCalledWith({ customMixedPort: 8899 });
  });

  it('requires inline confirmation before deleting a subscription profile and supports cancel/Escape', async () => {
    const snapshot = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const onDeleteProfile = vi.fn();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root?.render(
        <Settings
          snapshot={snapshot}
          activeTab="subscription"
          busy={false}
          message={emptyActionMessage}
          onRepair={vi.fn()}
          onSave={vi.fn()}
          onDeleteSubscriptionProfile={onDeleteProfile}
          onExportDiagnostics={vi.fn()}
          onCheckUpdate={vi.fn()}
          onInstallUpdate={vi.fn()}
        />
      )
    );

    const deleteBtn = container.querySelector<HTMLButtonElement>('button[aria-label="删除 自建备用节点"]');
    await act(async () => deleteBtn?.click());
    expect(onDeleteProfile).not.toHaveBeenCalled();
    expect(container.textContent).toContain('确认删除？');

    const cancelBtn = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (btn) => btn.textContent === '取消'
    );
    expect(document.activeElement).toBe(cancelBtn);
    await act(async () => cancelBtn?.click());
    expect(onDeleteProfile).not.toHaveBeenCalled();
    expect(container.textContent).not.toContain('确认删除？');

    // Re-open -> focus lands on 取消 button so Escape directly cancels without extra tabbing
    await act(async () =>
      container.querySelector<HTMLButtonElement>('button[aria-label="删除 自建备用节点"]')?.click()
    );
    const activeCancel = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (btn) => btn.textContent === '取消'
    )!;
    expect(document.activeElement).toBe(activeCancel);
    await act(async () => {
      activeCancel.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    });
    expect(container.querySelector('.subscription-item.is-confirming-delete')).toBeNull();

    // Confirm deletion
    await act(async () =>
      container.querySelector<HTMLButtonElement>('button[aria-label="删除 自建备用节点"]')?.click()
    );
    const confirmDeleteBtn = container.querySelector<HTMLButtonElement>('button[aria-label="确认删除 自建备用节点"]');
    await act(async () => confirmDeleteBtn?.click());
    expect(onDeleteProfile).toHaveBeenCalledExactlyOnceWith('demo-manual');
  });

  it('breaks orphan deadlock when activeSubscriptionId is empty by showing 启用 on every profile', async () => {
    const base = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const orphanSnapshot: AppSnapshot = {
      ...base,
      subscriptionUrl: '',
      activeSubscriptionId: ''
    };
    const onSelectProfile = vi.fn();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root?.render(
        <Settings
          snapshot={orphanSnapshot}
          activeTab="subscription"
          busy={false}
          message={emptyActionMessage}
          onRepair={vi.fn()}
          onSave={vi.fn()}
          onSelectSubscriptionProfile={onSelectProfile}
          onExportDiagnostics={vi.fn()}
          onCheckUpdate={vi.fn()}
          onInstallUpdate={vi.fn()}
        />
      )
    );

    expect(container.querySelector('.subscription-active-tag')).toBeNull();
    const activateFirst = container.querySelector<HTMLButtonElement>('button[aria-label="启用 主线路订阅"]');
    expect(activateFirst).toBeTruthy();
    await act(async () => activateFirst?.click());
    expect(onSelectProfile).toHaveBeenCalledExactlyOnceWith('demo-main');
  });

  it('preserves unsaved subscription editor and custom port drafts across background snapshot refreshes', async () => {
    const base = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    const renderSub = (snap: AppSnapshot) =>
      act(async () =>
        root?.render(
          <Settings
            snapshot={snap}
            activeTab="subscription"
            busy={false}
            message={emptyActionMessage}
            onRepair={vi.fn()}
            onSave={vi.fn()}
            onSaveSubscriptionProfile={vi.fn(async () => true)}
            onExportDiagnostics={vi.fn()}
            onCheckUpdate={vi.fn()}
            onInstallUpdate={vi.fn()}
          />
        )
      );

    await renderSub(base);
    const addBtn = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (btn) => btn.textContent === '新增订阅'
    );
    await act(async () => addBtn?.click());

    const nameInput = container.querySelector<HTMLInputElement>('input[name="subscription-name"]')!;
    const urlInput = container.querySelector<HTMLInputElement>('input[name="subscription-url"]')!;
    urlInput.focus();
    await act(async () => {
      setInputValue(nameInput, '草稿订阅');
      setInputValue(urlInput, 'https://draft.example.com/sub');
    });
    // Typing in URL input must not yank focus back to name input
    expect(document.activeElement).toBe(urlInput);

    // Background snapshot update with changed userinfo/errorCount must not wipe editor draft
    await renderSub({
      ...base,
      diagnostics: { ...base.diagnostics, errorCount: 5 },
      subscriptionUserinfo: { upload: 100, download: 200, total: 1000 }
    });
    expect(container.querySelector<HTMLInputElement>('input[name="subscription-name"]')?.value).toBe('草稿订阅');
    expect(container.querySelector<HTMLInputElement>('input[name="subscription-url"]')?.value).toBe(
      'https://draft.example.com/sub'
    );

    // NetworkTab custom port draft protection
    const renderNet = (snap: AppSnapshot) =>
      act(async () =>
        root?.render(
          <Settings
            snapshot={snap}
            activeTab="advanced"
            busy={false}
            message={emptyActionMessage}
            onRepair={vi.fn()}
            onSave={vi.fn()}
            onExportDiagnostics={vi.fn()}
            onCheckUpdate={vi.fn()}
            onInstallUpdate={vi.fn()}
          />
        )
      );

    await renderNet(base);
    expect(container.querySelector('.settings-advanced-tab')).toBeTruthy();
    const customRadio = [...container.querySelectorAll<HTMLButtonElement>('button[role="radio"]')].find(
      (btn) => btn.textContent === '自定义'
    );
    await act(async () => customRadio?.click());
    const portInput = container.querySelector<HTMLInputElement>('input[aria-label="自定义端口"]')!;
    await act(async () => setInputValue(portInput, '9099'));

    // Background snapshot refresh changes saved port externally -> dirty draft stays intact
    await renderNet({
      ...base,
      features: { ...base.features, customMixedPort: 7891 },
      diagnostics: { ...base.diagnostics, errorCount: 9 }
    });
    expect(container.querySelector<HTMLInputElement>('input[aria-label="自定义端口"]')?.value).toBe('9099');
  });

  it.each([true, false])(
    'follows the actual automatic port save while editing a custom port (success=%s)',
    async (success) => {
      window.history.replaceState({}, '', '/?mode=advanced&page=settings&tab=advanced');
      const api = createDevYouYuApi({ preset: 'readme' });
      await api.saveSettings({ customMixedPort: 7890 }, 'advanced-save');
      let finish!: () => void;
      const pending = new Promise<void>((resolve) => {
        finish = resolve;
      });
      const saveSettings = vi.fn<typeof api.saveSettings>(async (...args) => {
        await pending;
        if (!success) throw new Error('端口切换失败');
        return api.saveSettings(...args);
      });
      Object.defineProperty(window, 'youyu', { configurable: true, value: { ...api, saveSettings } });
      const container = document.body.appendChild(document.createElement('div'));
      root = createRoot(container);
      await act(async () => root?.render(<App />));
      const editor = () => container.querySelector<HTMLInputElement>('input[aria-label="自定义端口"]');
      const [auto, custom] = container.querySelectorAll<HTMLButtonElement>('.settings-port-mode [role=radio]');
      await act(async () => setInputValue(editor()!, '9099'));
      await act(async () => auto.click());
      expect(saveSettings).toHaveBeenCalledOnce();
      expect(saveSettings.mock.calls[0][0]).toEqual({ customMixedPort: 0 });
      expect(auto.getAttribute('aria-checked')).toBe('true');
      expect(editor()).toBeNull();
      expect(container.querySelector('.settings-port-mode [aria-busy=true]')).toBeTruthy();

      await act(async () => finish());
      expect(container.querySelector('.settings-port-mode [aria-busy=true]')).toBeNull();
      expect(auto.getAttribute('aria-checked')).toBe(String(success));
      expect(custom.getAttribute('aria-checked')).toBe(String(!success));
      if (success) expect(editor()).toBeNull();
      else expect(editor()?.value).toBe('7890');
    }
  );

  it('previews a backup while connected but requires an idle, disconnected session to restore it', async () => {
    const previewBackup = vi.fn(async () => ({ token: 'preview', profiles: 1, favorites: 2, rules: 3 }));
    const restoreBackup = vi.fn(async () => ({}));
    Object.defineProperty(window, 'youyu', { configurable: true, value: { previewBackup, restoreBackup } });
    const container = document.body.appendChild(document.createElement('div'));
    root = createRoot(container);
    const render = (stopped: boolean, updating = false) =>
      act(async () => root?.render(<ConfigBackup stopped={stopped} updating={updating} busy={false} />));
    await render(false);
    await act(async () => container.querySelector('button')!.click());
    const restore = [...container.querySelectorAll<HTMLButtonElement>('[role=radio]')].find(
      (b) => b.textContent === '恢复'
    )!;
    await act(async () => restore.click());
    const submit = () => container.querySelector<HTMLButtonElement>('button[type=submit]')!;
    expect(container.querySelector('[role=status]')?.textContent).toContain('断开');
    expect(submit().disabled).toBe(false);
    await act(async () => setInputValue(container.querySelector('input')!, 'test-secret'));
    await act(async () => submit().click());
    expect(previewBackup).toHaveBeenCalledOnce();
    expect(submit().disabled).toBe(true);
    await render(true, true);
    expect(submit().disabled).toBe(true);
    expect(restoreBackup).not.toHaveBeenCalled();
    await render(true);
    expect(submit().disabled).toBe(false);
    await act(async () => submit().click());
    expect(restoreBackup).toHaveBeenCalledExactlyOnceWith('preview');
    expect(previewBackup).toHaveBeenCalledOnce();
  });

  it('keeps manual theme override when OS color scheme changes until restored to system', () => {
    let changeHandler: (() => void) | undefined;
    let systemDark = false;
    vi.stubGlobal('matchMedia', (query: string) => ({
      get matches() {
        return query.includes('dark') ? systemDark : false;
      },
      addEventListener: (_event: string, listener: () => void) => {
        if (query.includes('dark')) changeHandler = listener;
      },
      removeEventListener: vi.fn()
    }));

    const stop = followSystemTheme();
    expect(document.documentElement.dataset.theme).toBe('light');

    setThemePreference('dark');
    expect(document.documentElement.dataset.theme).toBe('dark');

    // OS changes to light -> explicit dark override stays locked
    systemDark = false;
    changeHandler?.();
    expect(document.documentElement.dataset.theme).toBe('dark');

    // Restoring system follows OS again
    setThemePreference('system');
    expect(document.documentElement.dataset.theme).toBe('light');
    systemDark = true;
    changeHandler?.();
    expect(document.documentElement.dataset.theme).toBe('dark');

    stop();
    vi.unstubAllGlobals();
  });

  it('exposes system proxy and ad-block switches with contextual hints in NetworkTab', async () => {
    const base = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const onSave = vi.fn();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    const renderNet = (snap: AppSnapshot) =>
      act(async () =>
        root?.render(
          <Settings
            snapshot={snap}
            activeTab="network"
            busy={false}
            message={emptyActionMessage}
            onRepair={vi.fn()}
            onSave={onSave}
            onExportDiagnostics={vi.fn()}
            onCheckUpdate={vi.fn()}
            onInstallUpdate={vi.fn()}
          />
        )
      );

    await renderNet(base);
    const sysProxySwitch = container.querySelector<HTMLButtonElement>('button[role="switch"][aria-label="系统代理"]')!;
    const adBlockSwitch = container.querySelector<HTMLButtonElement>(
      'button[role="switch"][aria-label="广告与追踪拦截"]'
    )!;
    expect(sysProxySwitch.getAttribute('aria-checked')).toBe('true');
    expect(adBlockSwitch.getAttribute('aria-checked')).toBe('true');
    expect(container.textContent).toContain('自动写入系统代理，关闭后可仅用 TUN 或本地端口');
    expect(container.textContent).toContain('拦截常见广告与追踪域名');

    await act(async () => sysProxySwitch.click());
    expect(onSave).toHaveBeenCalledWith({ systemProxyEnabled: false });

    await act(async () => adBlockSwitch.click());
    expect(onSave).toHaveBeenCalledWith({ adBlockEnabled: false });

    // TUN-only hint when system proxy is off and TUN is on
    await renderNet({
      ...base,
      features: { ...base.features, systemProxyEnabled: false, tunEnabled: true, adBlockEnabled: false }
    });
    expect(container.textContent).toContain('已关闭，当前仅通过 TUN 接管流量');
    expect(adBlockSwitch.getAttribute('aria-checked')).toBe('false');

    // Local-port-only hint + subscription-profile ad-block note
    await renderNet({
      ...base,
      ruleProfile: 'subscription',
      features: { ...base.features, systemProxyEnabled: false, tunEnabled: false, adBlockEnabled: true }
    });
    expect(container.textContent).toContain('已关闭，当前仅监听本地端口供手动配置');
    expect(adBlockSwitch.disabled).toBe(true);
    expect(container.textContent).toContain('智能规则');
  });

  it('removes duplicate custom rules from NetworkTab, exposes delay test target/timeout controls, and keeps cloud-managed button compact', async () => {
    const base = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const onSave = vi.fn();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root?.render(
        <Settings
          snapshot={base}

          busy={false}
          message={emptyActionMessage}
          onRepair={vi.fn()}
          onSave={onSave}
          onExportDiagnostics={vi.fn()}
          onCheckUpdate={vi.fn()}
          onInstallUpdate={vi.fn()}
        />
      )
    );

    await act(async () => container.querySelectorAll<HTMLButtonElement>('.settings-tabs [role=tab]')[2].click());
    // Duplicate custom rules block is completely removed from NetworkTab
    expect(container.textContent).not.toContain('自定义规则');
    expect(container.textContent).not.toContain('internal.corp');
    expect(container.querySelector('button[aria-label="删除规则 internal.corp"]')).toBeNull();

    await openAdvanced(container);
    // Delay test target & timeout controls reflect snapshot and call onSave
    const targetGroup = container.querySelector<HTMLElement>('[role="radiogroup"][aria-label="测速目标"]')!;
    const timeoutGroup = container.querySelector<HTMLElement>('[role="radiogroup"][aria-label="测速超时"]')!;
    expect(targetGroup).toBeTruthy();
    expect(timeoutGroup).toBeTruthy();

    const cloudflareRadio = [...targetGroup.querySelectorAll<HTMLButtonElement>('button[role="radio"]')].find(
      (btn) => btn.textContent === 'Cloudflare'
    )!;
    await act(async () => cloudflareRadio.click());
    expect(onSave).toHaveBeenCalledWith({ delayTestTarget: 'cloudflare' });

    const timeout3sRadio = [...timeoutGroup.querySelectorAll<HTMLButtonElement>('button[role="radio"]')].find(
      (btn) => btn.textContent === '3 秒'
    )!;
    await act(async () => timeout3sRadio.click());
    expect(onSave).toHaveBeenCalledWith({ delayTestTimeoutMs: 3000 });
  });

  it('confirms reset-to-defaults using a native modal dialog with safe cancel focus and showModal fallback', async () => {
    const base = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const onResetSettings = vi.fn();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root?.render(
        <Settings
          snapshot={base}
          activeTab="general"
          busy={false}
          message={emptyActionMessage}
          onRepair={vi.fn()}
          onSave={vi.fn()}
          onResetSettings={onResetSettings}
          onExportDiagnostics={vi.fn()}
          onCheckUpdate={vi.fn()}
          onInstallUpdate={vi.fn()}
        />
      )
    );

    const dialog = container.querySelector<HTMLDialogElement>('dialog.settings-confirm-dialog')!;
    expect(dialog).toBeTruthy();
    expect(dialog.hasAttribute('open')).toBe(false);
    expect(dialog.getAttribute('role')).toBeNull();
    expect(dialog.getAttribute('aria-modal')).toBeNull();
    expect(dialog.getAttribute('aria-labelledby')).toBeTruthy();
    expect(dialog.getAttribute('aria-describedby')).toBeTruthy();
    expect(dialog.textContent).toContain(
      '将常规、外观、网络与桌宠设置恢复为推荐默认值（桌宠恢复默认开启），不会清空订阅、收藏节点与流量记录'
    );

    const triggerBtn = container.querySelector<HTMLButtonElement>('button.settings-action-reset')!;
    const cancelBtn = [...dialog.querySelectorAll<HTMLButtonElement>('button')].find(
      (btn) => btn.textContent === '取消'
    )!;
    const confirmBtn = [...dialog.querySelectorAll<HTMLButtonElement>('button')].find(
      (btn) => btn.textContent === '确认恢复'
    )!;
    expect(cancelBtn.hasAttribute('autofocus')).toBe(true);

    // Fallback path (jsdom without showModal): opens modal, focuses safe cancel button, cancel does not reset
    await act(async () => triggerBtn.click());
    expect(dialog.hasAttribute('open')).toBe(true);
    expect(document.activeElement).toBe(cancelBtn);

    await act(async () => cancelBtn.click());
    expect(dialog.hasAttribute('open')).toBe(false);
    expect(onResetSettings).not.toHaveBeenCalled();

    // Confirm path invokes onResetSettings once and resets returnValue
    await act(async () => triggerBtn.click());
    await act(async () => confirmBtn.click());
    expect(dialog.hasAttribute('open')).toBe(false);
    expect(dialog.returnValue).toBe('');
    expect(onResetSettings).toHaveBeenCalledTimes(1);

    // Native showModal/close path: Esc-style close with empty returnValue must not trigger reset
    const showModalSpy = vi.fn(() => {
      dialog.setAttribute('open', '');
    });
    const closeSpy = vi.fn((val?: string) => {
      if (val !== undefined) dialog.returnValue = val;
      dialog.removeAttribute('open');
      dialog.dispatchEvent(new Event('close'));
    });
    dialog.showModal = showModalSpy;
    dialog.close = closeSpy;

    await act(async () => triggerBtn.click());
    expect(showModalSpy).toHaveBeenCalledTimes(1);

    await act(async () => {
      dialog.removeAttribute('open');
      dialog.dispatchEvent(new Event('close'));
    });
    expect(onResetSettings).toHaveBeenCalledTimes(1);
  });

  it('wires tab aria-controls to tabpanel across the four local settings tabs', async () => {
    const base = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () =>
      root?.render(
        <Settings
          snapshot={base}
          activeTab="subscription"
          busy={false}
          message={emptyActionMessage}
          onRepair={vi.fn()}
          onSave={vi.fn()}
          onExportDiagnostics={vi.fn()}
          onCheckUpdate={vi.fn()}
          onInstallUpdate={vi.fn()}
        />
      )
    );

    const tabs = [...container.querySelectorAll<HTMLButtonElement>('[role="tab"]')];
    expect(tabs.map((tab) => tab.textContent)).toEqual(['常规', '订阅', '网络', '高级']);
    const activeTabBtn = container.querySelector<HTMLButtonElement>('[role="tab"][aria-selected="true"]')!;
    const tabPanel = container.querySelector<HTMLElement>('[role="tabpanel"]')!;
    expect(activeTabBtn.getAttribute('aria-controls')).toBe(tabPanel.id);
    expect(tabPanel.getAttribute('aria-labelledby')).toBe(activeTabBtn.id);
  });
});
