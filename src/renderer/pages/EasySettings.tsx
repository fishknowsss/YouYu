import { NodeNameWithFlag } from '../components/FlagIcon';
import { themeOptions } from '../components/settings/GeneralTab';
import { SettingsControlState, SettingsSegmented, SettingsSwitch } from '../desktop/SettingsControls';
import { setThemePreference } from '../desktop/appearance';
import type { AppSnapshot, MihomoMode } from '../../shared/ipc';
import type { EasyActions } from './Home';

type Props = {
  actions: EasyActions;
  snapshot: AppSnapshot;
  currentNode: string;
  status: string;
  powerLabel: string;
  powerRef: React.Ref<HTMLButtonElement>;
  onPower?: () => void;
  onMode: (mode: MihomoMode) => void;
  busy: boolean;
  open: boolean;
};

const modes = [
  { value: 'rule', label: '规则' },
  { value: 'global', label: '全局' },
  { value: 'direct', label: '直连' }
] as const;

export function EasySettings({
  actions,
  snapshot,
  currentNode,
  status,
  powerLabel,
  powerRef,
  onPower,
  onMode,
  busy,
  open
}: Props) {
  const { pendingPreferences: pending, saveSettings, cancelRefresh } = actions;
  const features = snapshot.features;
  return (
    <SettingsControlState.Provider value={{ pending, locked: busy && !pending }}>
      <section className="easy-settings" aria-label="常用设置" inert={!open}>
        <strong className="easy-caption">设置</strong>
        <div className="easy-summary">
          <NodeNameWithFlag name={currentNode} />
          <span>{status}</span>
          <button ref={powerRef} className="secondary-button" disabled={!onPower} onClick={onPower}>
            {powerLabel}
          </button>
        </div>
        <div className="easy-group">
          <div>
            代理模式
            <SettingsSegmented
              label="代理模式"
              inline
              field="mode"
              toneOverride="purple"
              value={pending?.mode ?? snapshot.mode}
              options={modes}
              onChange={onMode}
            />
          </div>
          <div>
            当前订阅
            <button
              className="secondary-button"
              disabled={busy && !cancelRefresh}
              onClick={cancelRefresh ?? (() => actions.updateSubscription())}
            >
              {cancelRefresh ? '取消更新' : '更新订阅'}
            </button>
          </div>
        </div>
        <div className="easy-group">
          <div>
            开机自启
            <SettingsSwitch
              label="开机自启"
              field="openAtLogin"
              checked={pending?.openAtLogin ?? !!snapshot.openAtLogin}
              onChange={actions.setOpenAtLogin}
            />
          </div>
          <div>
            启动时自动连接
            <SettingsSwitch
              label="启动时自动连接"
              field="autoConnectOnLaunch"
              checked={pending?.autoConnectOnLaunch ?? !!features.autoConnectOnLaunch}
              onChange={(autoConnectOnLaunch) => saveSettings({ autoConnectOnLaunch })}
            />
          </div>
          <div>
            桌面宠物
            <SettingsSwitch
              label="桌面宠物"
              field="desktopPetEnabled"
              checked={pending?.desktopPetEnabled ?? features.desktopPetEnabled ?? true}
              onChange={(desktopPetEnabled) => saveSettings({ desktopPetEnabled })}
            />
          </div>
          <div>
            外观
            <SettingsSegmented
              label="外观"
              inline
              field="themePreference"
              toneOverride="purple"
              value={pending?.themePreference ?? features.themePreference ?? 'system'}
              options={themeOptions}
              onChange={(themePreference) => {
                setThemePreference(themePreference);
                saveSettings({ themePreference });
              }}
            />
          </div>
        </div>
        <button
          className="easy-full-settings"
          onClick={() => {
            actions.setSettingsTab('general');
            actions.changeUsageMode('advanced', 'settings');
          }}
        >
          完整设置
          <svg width="14" height="14" viewBox="0 0 14 14" aria-hidden="true">
            <path d="m5.5 4 3 3-3 3" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" fill="none" />
          </svg>
        </button>
      </section>
    </SettingsControlState.Provider>
  );
}
