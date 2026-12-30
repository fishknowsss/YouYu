import { ConfigBackup } from './ConfigBackup';
import { useEffect, useId, useRef } from 'react';
import type {
  AppSettingsInput,
  AppSnapshot,
  CloseBehavior,
  MenuBarDisplay,
  ThemePreference
} from '../../../shared/ipc';
import type { OperationKind } from '../../actionMessages';
import { setThemePreference } from '../../desktop/appearance';
import { SettingsSegmented, SettingsSwitch } from '../../desktop/SettingsControls';
import { UpdateControl } from '../../desktop/UpdateControl';
import { updatePresentation } from '../../desktop/updatePresentation';

type GeneralTabProps = {
  snapshot: AppSnapshot;
  busy: boolean;
  operationKind?: OperationKind;
  onSave: (settings: AppSettingsInput) => void;
  onResetSettings?: () => void;
  onSetOpenAtLogin?: (enabled: boolean) => void;
  onCheckUpdate: () => void;
  onInstallUpdate: () => void;
};

const menuBarOptions: ReadonlyArray<{ value: MenuBarDisplay; label: string }> = [
  { value: 'icon', label: '仅图标' },
  { value: 'speed', label: '实时速率' },
  { value: 'region', label: '地区短标' }
];

export const themeOptions: ReadonlyArray<{ value: ThemePreference; label: string }> = [
  { value: 'system', label: '跟随系统' },
  { value: 'light', label: '浅色' },
  { value: 'dark', label: '深色' }
];

export function GeneralTab({
  snapshot,
  busy,
  operationKind,
  onSave,
  onResetSettings,
  onSetOpenAtLogin,
  onCheckUpdate,
  onInstallUpdate
}: GeneralTabProps) {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const cancelButtonRef = useRef<HTMLButtonElement>(null);
  const resetTitleId = useId();
  const resetDescId = useId();

  useEffect(() => {
    // React's autoFocus runs only on mount; mirror the HTML attribute so native showModal()
    // focuses the safe cancel button every time the modal opens.
    cancelButtonRef.current?.setAttribute('autofocus', '');
  }, []);

  const isDarwin = typeof document !== 'undefined' && document.documentElement.dataset.platform === 'darwin';
  const closeBehaviorOptions: ReadonlyArray<{ value: CloseBehavior; label: string }> = [
    { value: 'tray', label: isDarwin ? '隐藏到菜单栏' : '最小化到托盘' },
    { value: 'quit', label: '退出应用' }
  ];
  const desktopPetEnabled = snapshot.features.desktopPetEnabled ?? true;
  const update = updatePresentation(snapshot.update, busy, operationKind);
  const resetting = busy && operationKind === 'reset-settings';

  function handleThemeChange(next: ThemePreference) {
    setThemePreference(next);
    onSave({ themePreference: next });
  }

  function openResetDialog() {
    if (busy || update.active || !onResetSettings) return;
    const dialog = dialogRef.current;
    if (!dialog) return;
    dialog.returnValue = '';
    if (typeof dialog.showModal === 'function') {
      if (!dialog.open) dialog.showModal();
    } else {
      dialog.setAttribute('open', '');
      cancelButtonRef.current?.focus();
    }
  }

  function closeDialogFallback(event: React.MouseEvent<HTMLButtonElement>, choice: 'cancel' | 'confirm') {
    const dialog = dialogRef.current;
    if (!dialog || typeof dialog.close === 'function') return;
    event.preventDefault();
    dialog.returnValue = choice;
    dialog.removeAttribute('open');
    dialog.dispatchEvent(new Event('close'));
  }

  function handleDialogClose() {
    const dialog = dialogRef.current;
    const choice = dialog?.returnValue ?? '';
    if (dialog) dialog.returnValue = '';
    if (choice === 'confirm' && !update.active) {
      onResetSettings?.();
    }
  }

  return (
    <div className="settings-tab-stack settings-general-tab">
      <div className="settings-group">
        <div className="settings-item-row">
          <div className="settings-item-copy">
            <strong>开机自启</strong>
            <span>登录系统后自动启动</span>
          </div>
          <div className="settings-item-control">
            <SettingsSwitch
              label="开机自启"
              checked={Boolean(snapshot.openAtLogin)}
              field="openAtLogin"
              disabled={!onSetOpenAtLogin}
              onChange={(next) => onSetOpenAtLogin?.(next)}
            />
          </div>
        </div>

        <div className="settings-item-row">
          <div className="settings-item-copy">
            <strong>启动时自动连接</strong>
            <span>打开应用后自动启动代理</span>
          </div>
          <div className="settings-item-control">
            <SettingsSwitch
              label="启动时自动连接"
              checked={Boolean(snapshot.features.autoConnectOnLaunch)}
              field="autoConnectOnLaunch"
              onChange={(next) => onSave({ autoConnectOnLaunch: next })}
            />
          </div>
        </div>

        <div className="settings-item-row">
          <div className="settings-item-copy">
            <strong>桌面宠物</strong>
            <span>默认在桌面显示桌宠</span>
          </div>
          <div className="settings-item-control">
            <SettingsSwitch
              label="桌面宠物"
              checked={desktopPetEnabled}
              field="desktopPetEnabled"
              onChange={(next) => onSave({ desktopPetEnabled: next })}
            />
          </div>
        </div>

        <div className="settings-item-row">
          <div className="settings-item-copy">
            <strong>关闭主窗</strong>
            <span>点击关闭按钮时的默认行为</span>
          </div>
          <div className="settings-item-control is-wide">
            <SettingsSegmented<CloseBehavior>
              label="关闭主窗"
              inline
              toneOverride="neutral"
              value={snapshot.features.closeBehavior ?? 'tray'}
              options={closeBehaviorOptions}
              field="closeBehavior"
              onChange={(next) => onSave({ closeBehavior: next })}
            />
          </div>
        </div>

        {isDarwin && (
          <div className="settings-item-row">
            <div className="settings-item-copy">
              <strong>菜单栏显示</strong>
              <span>顶部菜单栏图标旁的附加信息</span>
            </div>
            <div className="settings-item-control is-wide">
              <SettingsSegmented<MenuBarDisplay>
                label="菜单栏显示"
                inline
                toneOverride="neutral"
                value={snapshot.features.menuBarDisplay ?? 'icon'}
                options={menuBarOptions}
                field="menuBarDisplay"
                onChange={(next) => onSave({ menuBarDisplay: next })}
              />
            </div>
          </div>
        )}

        <div className="settings-item-row">
          <div className="settings-item-copy">
            <strong>外观</strong>
            <span>界面明暗主题风格</span>
          </div>
          <div className="settings-item-control is-wide">
            <SettingsSegmented<ThemePreference>
              label="外观"
              inline
              toneOverride="purple"
              value={snapshot.features.themePreference ?? 'system'}
              options={themeOptions}
              field="themePreference"
              onChange={handleThemeChange}
            />
          </div>
        </div>

        <div className="settings-item-row">
          <div className="settings-item-copy">
            <strong>更新线路</strong>
            <span>
              {snapshot.features.updateProxyOnly ? '检查和下载官方更新前需连接代理' : '仅对官方更新自动选择直连或代理'}
            </span>
          </div>
          <div className="settings-item-control is-wide">
            <SettingsSegmented
              label="更新线路"
              inline
              toneOverride="neutral"
              value={snapshot.features.updateProxyOnly ? 'proxy' : 'auto'}
              options={[
                { value: 'auto', label: '自动' },
                { value: 'proxy', label: '仅代理' }
              ]}
              field="updateProxyOnly"
              disabled={update.active}
              onChange={(next) => onSave({ updateProxyOnly: next === 'proxy' })}
            />
          </div>
        </div>
      </div>

      <div className="settings-update-footer">
        <UpdateControl state={update} busy={busy} onCheckUpdate={onCheckUpdate} onInstallUpdate={onInstallUpdate} />
        <ConfigBackup busy={busy} updating={update.active} stopped={snapshot.status === 'stopped'} />
        <button
          type="button"
          className="secondary-button settings-footer-action settings-action-reset"
          disabled={busy || update.active || !onResetSettings}
          onClick={openResetDialog}
        >
          {resetting ? '恢复中' : '恢复推荐默认'}
        </button>
      </div>

      <dialog
        ref={dialogRef}
        className="settings-confirm-dialog"
        aria-labelledby={resetTitleId}
        aria-describedby={resetDescId}
        onClose={handleDialogClose}
      >
        <h1 id={resetTitleId} className="settings-confirm-title">
          恢复推荐默认设置
        </h1>
        <p id={resetDescId} className="settings-confirm-body">
          将常规、外观、网络与桌宠设置恢复为推荐默认值（桌宠恢复默认开启），不会清空订阅、收藏节点与流量记录。
          {snapshot.features.updateProxyOnly && '更新线路将恢复为自动，可能直连官方更新源。'}
        </p>
        <form method="dialog" className="settings-confirm-actions">
          <button
            ref={cancelButtonRef}
            type="submit"
            value="cancel"
            autoFocus
            className="secondary-button is-compact"
            onClick={(event) => closeDialogFallback(event, 'cancel')}
          >
            取消
          </button>
          <button
            type="submit"
            value="confirm"
            disabled={update.active}
            className="secondary-button is-compact settings-confirm-danger"
            onClick={(event) => closeDialogFallback(event, 'confirm')}
          >
            确认恢复
          </button>
        </form>
      </dialog>
    </div>
  );
}
