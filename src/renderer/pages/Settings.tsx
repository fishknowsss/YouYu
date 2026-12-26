import { memo, useId, useState } from 'react';
import type { AppSettingsInput, AppSnapshot, SubscriptionProfileInput } from '../../shared/ipc';
import type { ActionMessage, OperationKind } from '../actionMessages';
import { SettingsControlState } from '../desktop/SettingsControls';
import type { Preferences } from '../hooks/usePreferenceChanges';
import { WorkspaceHeader } from '../components/WorkspaceHeader';
import { GeneralTab } from '../components/settings/GeneralTab';
import { NetworkTab } from '../components/settings/NetworkTab';
import { ruleProfileOptions, SubscriptionTab } from '../components/settings/SubscriptionTab';

export { ruleProfileOptions };

export type SettingsTabKey = 'general' | 'subscription' | 'network';

export type SettingsProps = {
  snapshot: AppSnapshot;
  pending?: Preferences;
  busy: boolean;
  operationKind?: OperationKind;
  busyLabel?: string;
  message: ActionMessage;
  activeTab?: SettingsTabKey;
  subscriptionFocusNonce?: number;
  subscriptionFocusKind?: 'url' | 'manual';
  onTabChange?: (tab: SettingsTabKey) => void;
  onRepair: () => void;
  onSave: (settings: AppSettingsInput) => void;
  onResetSettings?: () => void;
  onCancelSave?: () => void;
  onExportDiagnostics: () => void;
  onCheckUpdate: () => void;
  onInstallUpdate: () => void;
  onSetOpenAtLogin?: (enabled: boolean) => void;
  onSaveSubscriptionProfile?: (input: SubscriptionProfileInput) => Promise<boolean>;
  onSelectSubscriptionProfile?: (id: string) => void;
  onDeleteSubscriptionProfile?: (id: string) => void;
  onRemoveUserRule?: (id: string) => void | Promise<boolean>;
};

const tabs: ReadonlyArray<{ key: SettingsTabKey; label: string }> = [
  { key: 'general', label: '常规' },
  { key: 'subscription', label: '订阅' },
  { key: 'network', label: '网络' }
];

export const Settings = memo(SettingsView, areSettingsPropsEqual);

function SettingsView({
  snapshot: saved,
  pending,
  busy,
  operationKind,
  message,
  activeTab,
  subscriptionFocusNonce = 0,
  subscriptionFocusKind = 'url',
  onTabChange,
  onRepair,
  onSave,
  onResetSettings,
  onCancelSave,
  onExportDiagnostics,
  onCheckUpdate,
  onInstallUpdate,
  onSetOpenAtLogin,
  onSaveSubscriptionProfile,
  onSelectSubscriptionProfile,
  onDeleteSubscriptionProfile,
  onRemoveUserRule: _onRemoveUserRule
}: SettingsProps) {
  const [uncontrolledTab, setUncontrolledTab] = useState<SettingsTabKey>('general');
  const tabIdPrefix = useId();

  // The port editor owns its draft and must reconcile it with the actual listener.
  const { openAtLogin, ruleProfile, mode: _mode, customMixedPort: _port, ...features } = pending ?? {};
  const snapshot = pending
    ? {
        ...saved,
        features: { ...saved.features, ...features },
        ruleProfile: ruleProfile ?? saved.ruleProfile,
        openAtLogin: openAtLogin ?? saved.openAtLogin
      }
    : saved;
  const currentTab: SettingsTabKey = activeTab ?? uncontrolledTab;
  const activeIndex = Math.max(
    0,
    tabs.findIndex((tab) => tab.key === currentTab)
  );

  function selectTab(next: SettingsTabKey) {
    if (activeTab === undefined) setUncontrolledTab(next);
    onTabChange?.(next);
  }

  function handleTabKeyDown(event: React.KeyboardEvent<HTMLDivElement>) {
    const tabButtons = event.currentTarget.querySelectorAll<HTMLButtonElement>('button[role="tab"]');
    if (!tabButtons.length) return;
    const last = tabButtons.length - 1;
    const keyMap: Record<string, number> = {
      ArrowLeft: activeIndex === 0 ? last : activeIndex - 1,
      ArrowRight: activeIndex === last ? 0 : activeIndex + 1,
      Home: 0,
      End: last
    };
    const nextIndex = keyMap[event.key];
    if (typeof nextIndex !== 'number') return;
    event.preventDefault();
    tabButtons[nextIndex].focus();
    const target = tabs[nextIndex];
    if (target && target.key !== currentTab) selectTab(target.key);
  }

  const showTopStatus = currentTab !== 'network' && Boolean(message.text);
  const topStatusIsError = message.tone === 'error';

  const content = (
    <div className="workspace settings-workspace" data-applying={pending ? '' : undefined}>
      <WorkspaceHeader title="设置" description="应用与代理配置" />
      <section className="panel settings-panel">
        <div className="settings-top-bar">
          <div
            className="settings-tabs"
            role="tablist"
            aria-label="设置分类"
            style={
              {
                '--tab-count': tabs.length,
                '--tab-index': activeIndex
              } as React.CSSProperties
            }
            onKeyDown={handleTabKeyDown}
          >
            <span className="settings-tabs-thumb" aria-hidden="true" />
            {tabs.map((tab) => {
              const selected = tab.key === currentTab;
              return (
                <button
                  key={tab.key}
                  id={`${tabIdPrefix}-tab-${tab.key}`}
                  type="button"
                  role="tab"
                  aria-selected={selected}
                  aria-controls={`${tabIdPrefix}-panel-${tab.key}`}
                  tabIndex={selected ? 0 : -1}
                  className={`settings-tab-btn${selected ? ' active' : ''}`}
                  onClick={() => selectTab(tab.key)}
                >
                  {tab.label}
                </button>
              );
            })}
          </div>
          {showTopStatus && (
            <span
              className={`settings-top-status${topStatusIsError ? ' is-error' : ''}`}
              role="status"
              aria-live="polite"
              aria-atomic="true"
            >
              {message.text}
            </span>
          )}
        </div>

        <div
          id={`${tabIdPrefix}-panel-${currentTab}`}
          className="settings-tab-body"
          role="tabpanel"
          aria-labelledby={`${tabIdPrefix}-tab-${currentTab}`}
        >
          {currentTab === 'general' && (
            <GeneralTab
              snapshot={snapshot}
              busy={busy}
              operationKind={operationKind}
              onSave={onSave}
              onResetSettings={onResetSettings}
              onSetOpenAtLogin={onSetOpenAtLogin}
              onCheckUpdate={onCheckUpdate}
              onInstallUpdate={onInstallUpdate}
            />
          )}
          {currentTab === 'subscription' && (
            <SubscriptionTab
              snapshot={snapshot}
              busy={busy}
              operationKind={operationKind}
              focusNonce={subscriptionFocusNonce}
              focusKind={subscriptionFocusKind}
              onSave={onSave}
              onCancelSave={onCancelSave}
              onSaveProfile={onSaveSubscriptionProfile}
              onSelectProfile={onSelectSubscriptionProfile}
              onDeleteProfile={onDeleteSubscriptionProfile}
            />
          )}
          {currentTab === 'network' && (
            <NetworkTab
              snapshot={snapshot}
              busy={busy}
              operationKind={operationKind}
              message={message}
              onSave={onSave}
              onRepair={onRepair}
              onExportDiagnostics={onExportDiagnostics}
            />
          )}
        </div>
      </section>
    </div>
  );
  return (
    <SettingsControlState.Provider value={{ pending, locked: busy && !pending }}>
      {content}
    </SettingsControlState.Provider>
  );
}

function sameActionMessage(a?: ActionMessage, b?: ActionMessage): boolean {
  if (a === b) return true;
  if (!a || !b) return false;
  return (
    a.text === b.text &&
    a.tone === b.tone &&
    a.detail === b.detail &&
    Boolean(a.repairable) === Boolean(b.repairable) &&
    Boolean(a.notice) === Boolean(b.notice)
  );
}

function areSettingsPropsEqual(previous: SettingsProps, next: SettingsProps): boolean {
  return (
    previous.pending === next.pending &&
    previous.busy === next.busy &&
    previous.operationKind === next.operationKind &&
    previous.busyLabel === next.busyLabel &&
    sameActionMessage(previous.message, next.message) &&
    previous.activeTab === next.activeTab &&
    previous.subscriptionFocusNonce === next.subscriptionFocusNonce &&
    previous.subscriptionFocusKind === next.subscriptionFocusKind &&
    previous.onTabChange === next.onTabChange &&
    previous.onRepair === next.onRepair &&
    previous.onSave === next.onSave &&
    previous.onResetSettings === next.onResetSettings &&
    previous.onCancelSave === next.onCancelSave &&
    previous.onExportDiagnostics === next.onExportDiagnostics &&
    previous.onCheckUpdate === next.onCheckUpdate &&
    previous.onInstallUpdate === next.onInstallUpdate &&
    previous.onSetOpenAtLogin === next.onSetOpenAtLogin &&
    previous.onSaveSubscriptionProfile === next.onSaveSubscriptionProfile &&
    previous.onSelectSubscriptionProfile === next.onSelectSubscriptionProfile &&
    previous.onDeleteSubscriptionProfile === next.onDeleteSubscriptionProfile &&
    previous.onRemoveUserRule === next.onRemoveUserRule &&
    getSettingsRenderKey(previous.snapshot) === getSettingsRenderKey(next.snapshot)
  );
}

export function getSettingsRenderKey(snapshot: AppSnapshot): string {
  return JSON.stringify({
    status: snapshot.status,
    openAtLogin: snapshot.openAtLogin,
    subscriptionUrl: snapshot.subscriptionUrl,
    activeSubscriptionId: snapshot.activeSubscriptionId ?? '',
    subscriptions: snapshot.subscriptions ?? [],
    userRules: snapshot.userRules ?? [],
    subscriptionUserinfo: snapshot.subscriptionUserinfo ?? null,
    ruleProfile: snapshot.ruleProfile,
    network: {
      mixedPort: snapshot.network?.mixedPort ?? 0,
      lanAddresses: snapshot.network?.lanAddresses ?? []
    },
    features: {
      systemProxyEnabled: snapshot.features.systemProxyEnabled,
      adBlockEnabled: snapshot.features.adBlockEnabled ?? true,
      dnsEnhanced: snapshot.features.dnsEnhanced,
      dnsSystemFallback: snapshot.features.dnsSystemFallback,
      snifferEnabled: snapshot.features.snifferEnabled,
      ipv6Enabled: snapshot.features.ipv6Enabled,
      tunEnabled: snapshot.features.tunEnabled,
      allowLan: snapshot.features.allowLan,
      customMixedPort: snapshot.features.customMixedPort,
      closeConnectionsOnNodeSwitch: snapshot.features.closeConnectionsOnNodeSwitch,
      autoConnectOnLaunch: snapshot.features.autoConnectOnLaunch,
      desktopPetEnabled: snapshot.features.desktopPetEnabled,
      closeBehavior: snapshot.features.closeBehavior,
      menuBarDisplay: snapshot.features.menuBarDisplay,
      themePreference: snapshot.features.themePreference,
      subscriptionRefreshIntervalHours: snapshot.features.subscriptionRefreshIntervalHours,
      delayTestTarget: snapshot.features.delayTestTarget,
      delayTestTimeoutMs: snapshot.features.delayTestTimeoutMs
    },
    diagnostics: {
      hasError: Boolean(snapshot.diagnostics.lastError),
      issueKind: snapshot.diagnostics.issueKind ?? '',
      errorCount: snapshot.diagnostics.errorCount ?? 0
    },
    update: snapshot.update
  });
}
