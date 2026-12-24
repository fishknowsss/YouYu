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

type GeneralTabProps = {
  snapshot: AppSnapshot;
  busy: boolean;
  operationKind?: OperationKind;
  onSave: (settings: AppSettingsInput) => void;
  onSetOpenAtLogin?: (enabled: boolean) => void;
  onCheckUpdate: () => void;
  onInstallUpdate: () => void;
};

const menuBarOptions: ReadonlyArray<{ value: MenuBarDisplay; label: string }> = [
  { value: 'icon', label: '仅图标' },
  { value: 'speed', label: '实时速率' },
  { value: 'region', label: '地区短标' }
];

const themeOptions: ReadonlyArray<{ value: ThemePreference; label: string }> = [
  { value: 'system', label: '跟随系统' },
  { value: 'light', label: '浅色' },
  { value: 'dark', label: '深色' }
];

export function GeneralTab({
  snapshot,
  busy,
  operationKind,
  onSave,
  onSetOpenAtLogin,
  onCheckUpdate,
  onInstallUpdate
}: GeneralTabProps) {
  const isDarwin = typeof document !== 'undefined' && document.documentElement.dataset.platform === 'darwin';
  const closeBehaviorOptions: ReadonlyArray<{ value: CloseBehavior; label: string }> = [
    { value: 'tray', label: isDarwin ? '隐藏到菜单栏' : '最小化到托盘' },
    { value: 'quit', label: '退出应用' }
  ];

  function handleThemeChange(next: ThemePreference) {
    setThemePreference(next);
    onSave({ themePreference: next });
  }

  return (
    <div className="settings-tab-stack settings-general-tab">
      <div className="settings-group">
        <div className="settings-item-row">
          <div className="settings-item-copy">
            <strong>开机自启</strong>
            <span>登录系统后自动启动有鱼</span>
          </div>
          <div className="settings-item-control">
            <SettingsSwitch
              label="开机自启"
              checked={Boolean(snapshot.openAtLogin)}
              disabled={busy || !onSetOpenAtLogin}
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
              disabled={busy}
              onChange={(next) => onSave({ autoConnectOnLaunch: next })}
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
              disabled={busy}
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
                disabled={busy}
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
              disabled={busy}
              onChange={handleThemeChange}
            />
          </div>
        </div>
      </div>

      <div className="settings-update-footer">
        <UpdateControl
          snapshot={snapshot}
          busy={busy}
          operationKind={operationKind}
          onCheckUpdate={onCheckUpdate}
          onInstallUpdate={onInstallUpdate}
        />
      </div>
    </div>
  );
}
