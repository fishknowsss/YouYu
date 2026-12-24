// @vitest-environment jsdom

import { act } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createDevYouYuApi } from '../../site/demo-api';
import { App } from '../../src/renderer/App';
import { createErrorMessage, emptyActionMessage, type ActionMessage } from '../../src/renderer/actionMessages';
import { followSystemTheme, getThemePreference, setThemePreference } from '../../src/renderer/desktop/appearance';
import { Settings } from '../../src/renderer/pages/Settings';
import type { AppSnapshot } from '../../src/shared/ipc';

(globalThis as typeof globalThis & { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let root: Root | undefined;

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

describe('Settings tabs, dynamic Cloud tab, and controls', () => {
  it('defaults to 3 tabs, hides Cloud until 7 version clicks, and hides it again on cancel or disable', async () => {
    const devApi = createDevYouYuApi({ preset: 'readme' });
    const base = await devApi.getSnapshot();
    const api = {
      ...devApi,
      getSnapshot: vi.fn(async () => base),
      onSnapshotUpdated: vi.fn(() => () => undefined),
      setCloudEnabled: vi.fn(async (enabled: boolean) => ({ ...base, cloudEnabled: enabled }))
    };
    window.history.replaceState({}, '', '/?mode=advanced&page=settings');
    Object.defineProperty(window, 'youyu', { configurable: true, value: api });

    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    await act(async () => root?.render(<App />));
    const tabLabels = () =>
      [...container.querySelectorAll<HTMLButtonElement>('[role="tab"]')].map((btn) => btn.textContent);

    expect(tabLabels()).toEqual(['常规', '订阅', '网络与高级']);

    // 7 clicks on version chip dynamically reveals and selects 云服务 tab
    const versionChip = container.querySelector<HTMLButtonElement>('.version-chip')!;
    await act(async () => {
      for (let i = 0; i < 7; i += 1) versionChip.click();
    });
    expect(tabLabels()).toEqual(['常规', '订阅', '网络与高级', '云服务']);
    expect(container.querySelector('[role="tab"][aria-selected="true"]')?.textContent).toBe('云服务');
    expect(container.querySelector('dialog')).toBeNull();

    // Cancel returns to 常规 and hides 云服务 tab
    const cancelBtn = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (b) => b.textContent === '取消'
    );
    await act(async () => cancelBtn?.click());
    expect(tabLabels()).toEqual(['常规', '订阅', '网络与高级']);
    expect(container.querySelector('[role="tab"][aria-selected="true"]')?.textContent).toBe('常规');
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
    expect(container.textContent).toContain('192.168.1.24:7890');
    const copyBtn = container.querySelector<HTMLButtonElement>('.settings-inline-copy');
    await act(async () => copyBtn?.click());
    expect(writeText).toHaveBeenCalledWith('192.168.1.24:7890');

    const customPortRadio = [...container.querySelectorAll<HTMLButtonElement>('button[role="radio"]')].find(
      (btn) => btn.textContent === '自定义'
    );
    await act(async () => customPortRadio?.click());
    const portInput = container.querySelector<HTMLInputElement>('input[aria-label="自定义端口"]')!;
    const applyBtn = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (btn) => btn.textContent === '应用'
    );

    await act(async () => setInputValue(portInput, '80'));
    await act(async () => applyBtn?.click());
    expect(container.textContent).toContain('1024–65535');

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
            activeTab="network"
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

  it('does not bounce back to custom when switching to auto after editing a dirty custom port', async () => {
    const base = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const savedCustom: AppSnapshot = {
      ...base,
      features: { ...base.features, customMixedPort: 7890 }
    };
    const onSave = vi.fn();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    const renderNet = (snap: AppSnapshot, busy = false, msg: ActionMessage = emptyActionMessage) =>
      act(async () =>
        root?.render(
          <Settings
            snapshot={snap}
            activeTab="network"
            busy={busy}
            operationKind={busy ? 'save-settings' : undefined}
            message={msg}
            onRepair={vi.fn()}
            onSave={onSave}
            onExportDiagnostics={vi.fn()}
            onCheckUpdate={vi.fn()}
            onInstallUpdate={vi.fn()}
          />
        )
      );

    await renderNet(savedCustom);
    const portInput = container.querySelector<HTMLInputElement>('input[aria-label="自定义端口"]')!;
    await act(async () => setInputValue(portInput, '9099'));

    const autoRadio = [...container.querySelectorAll<HTMLButtonElement>('button[role="radio"]')].find(
      (btn) => btn.textContent === '自动'
    )!;
    await act(async () => autoRadio.click());

    expect(onSave).toHaveBeenCalledExactlyOnceWith({ customMixedPort: 0 });
    expect(autoRadio.getAttribute('aria-checked')).toBe('true');
    expect(container.querySelector('input[aria-label="自定义端口"]')).toBeNull();

    // Still saving in flight (savedPort still 7890) -> must remain in auto mode
    await renderNet(savedCustom, true);
    expect(autoRadio.getAttribute('aria-checked')).toBe('true');

    // Save completes -> stays in auto mode cleanly
    await renderNet({ ...base, features: { ...base.features, customMixedPort: 0 } }, false);
    expect(autoRadio.getAttribute('aria-checked')).toBe('true');
  });

  it('reverts port mode back to custom with persisted port when switching to auto fails', async () => {
    const base = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const savedCustom: AppSnapshot = {
      ...base,
      features: { ...base.features, customMixedPort: 7890 }
    };
    const onSave = vi.fn();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    const renderNet = (snap: AppSnapshot, busy = false, msg: ActionMessage = emptyActionMessage) =>
      act(async () =>
        root?.render(
          <Settings
            snapshot={snap}
            activeTab="network"
            busy={busy}
            operationKind={busy ? 'save-settings' : undefined}
            message={msg}
            onRepair={vi.fn()}
            onSave={onSave}
            onExportDiagnostics={vi.fn()}
            onCheckUpdate={vi.fn()}
            onInstallUpdate={vi.fn()}
          />
        )
      );

    await renderNet(savedCustom);
    const autoRadio = [...container.querySelectorAll<HTMLButtonElement>('button[role="radio"]')].find(
      (btn) => btn.textContent === '自动'
    )!;
    const customRadio = [...container.querySelectorAll<HTMLButtonElement>('button[role="radio"]')].find(
      (btn) => btn.textContent === '自定义'
    )!;

    await act(async () => autoRadio.click());
    expect(onSave).toHaveBeenCalledExactlyOnceWith({ customMixedPort: 0 });
    expect(autoRadio.getAttribute('aria-checked')).toBe('true');

    // Save transitions busy true -> false without changing customMixedPort (failed save)
    await renderNet(savedCustom, true);
    await renderNet(savedCustom, false, createErrorMessage('保存失败'));

    expect(customRadio.getAttribute('aria-checked')).toBe('true');
    expect(container.querySelector<HTMLInputElement>('input[aria-label="自定义端口"]')?.value).toBe('7890');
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
    expect(container.textContent).toContain('仅智能规则模式生效');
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
          activeTab="network"
          busy={false}
          message={emptyActionMessage}
          onRepair={vi.fn()}
          onSave={onSave}
          onRemoveUserRule={vi.fn(async () => true)}
          onExportDiagnostics={vi.fn()}
          onCheckUpdate={vi.fn()}
          onInstallUpdate={vi.fn()}
        />
      )
    );

    // Duplicate custom rules block is completely removed from NetworkTab
    expect(container.textContent).not.toContain('自定义规则');
    expect(container.textContent).not.toContain('internal.corp');
    expect(container.querySelector('button[aria-label="删除规则 internal.corp"]')).toBeNull();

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
      (btn) => btn.textContent === '3s'
    )!;
    await act(async () => timeout3sRadio.click());
    expect(onSave).toHaveBeenCalledWith({ delayTestTimeoutMs: 3000 });

    // Cloud-managed SubscriptionTab keeps 前往云服务 compact
    await act(async () =>
      root?.render(
        <Settings
          snapshot={{ ...base, cloudEnabled: true, remoteSubscriptionUrl: base.subscriptionUrl }}
          activeTab="subscription"
          showCloudTab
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
    const cloudBtn = [...container.querySelectorAll<HTMLButtonElement>('button')].find(
      (btn) => btn.textContent === '前往云服务'
    );
    expect(cloudBtn?.classList.contains('is-compact')).toBe(true);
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
      '将常规、外观、网络与桌宠设置恢复为推荐默认值（桌宠恢复默认开启），不会清空订阅、收藏节点、流量记录与云端绑定'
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

  it('wires tab aria-controls to tabpanel and renders unified CloudTab footer across opt-in and account views', async () => {
    const base = await createDevYouYuApi({ preset: 'readme' }).getSnapshot();
    const container = document.createElement('div');
    document.body.append(container);
    root = createRoot(container);

    // Opt-in state: cloud unlocked but not yet enabled -> unified footer holds 取消 / 启用
    await act(async () =>
      root?.render(
        <Settings
          snapshot={{ ...base, cloudEnabled: false }}
          activeTab="cloud"
          showCloudTab
          busy={false}
          message={emptyActionMessage}
          onCancelCloud={vi.fn()}
          onRepair={vi.fn()}
          onSave={vi.fn()}
          onExportDiagnostics={vi.fn()}
          onCheckUpdate={vi.fn()}
          onInstallUpdate={vi.fn()}
        />
      )
    );

    const activeTabBtn = container.querySelector<HTMLButtonElement>('[role="tab"][aria-selected="true"]')!;
    const tabPanel = container.querySelector<HTMLElement>('[role="tabpanel"]')!;
    expect(activeTabBtn.getAttribute('aria-controls')).toBe(tabPanel.id);
    expect(tabPanel.getAttribute('aria-labelledby')).toBe(activeTabBtn.id);
    expect(container.querySelector('.cloud-tab-main .cloud-optin-card')).not.toBeNull();
    const optinFooterButtons = [...container.querySelectorAll('.cloud-tab-footer button')].map((b) => b.textContent);
    expect(optinFooterButtons).toEqual(['取消', '启用']);

    // Account summary state -> unified footer holds 停用 / 切换用户 / 同步
    await act(async () =>
      root?.render(
        <Settings
          snapshot={{
            ...base,
            cloudEnabled: true,
            remoteConfigReady: true,
            trafficIdentity: {
              userId: 'u1',
              deviceId: 'd1',
              name: '测试账号',
              deviceName: 'MacBook',
              registeredAt: '2026-01-01T00:00:00Z'
            }
          }}
          activeTab="cloud"
          showCloudTab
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
    expect(container.querySelector('.cloud-tab-main .cloud-account')).not.toBeNull();
    const summaryFooterButtons = [...container.querySelectorAll('.cloud-tab-footer button')].map((b) => b.textContent);
    expect(summaryFooterButtons).toEqual(['停用', '切换用户', '同步']);
  });
});
