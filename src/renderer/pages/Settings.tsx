import { memo, useId, useState } from 'react';
import type { AppSettingsInput, AppSnapshot, SubscriptionProfileInput } from '../../shared/ipc';
import type { ActionMessage, OperationKind } from '../actionMessages';
import { SettingsControlState } from '../desktop/SettingsControls';
import type { Preferences } from '../hooks/usePreferenceChanges';
import { WorkspaceHeader } from '../components/WorkspaceHeader';
import { GeneralTab } from '../components/settings/GeneralTab';
import { AdvancedTab } from '../components/settings/AdvancedTab';
import { NetworkTab } from '../components/settings/NetworkTab';
import { ruleProfileOptions, SubscriptionTab } from '../components/settings/SubscriptionTab';

export { ruleProfileOptions };

export type SettingsTabKey = 'general' | 'subscription' | 'network' | 'advanced';

export type SettingsProps = {
  snapshot: AppSnapshot;
  pending?: Preferences;
  busy: boolean;
  operationKind?: OperationKind;
  busyLabel?: string;
  message: ActionMessage;
  activeTab?: SettingsTabKey;
  takeNodeDraft?: () => string;
  subscriptionFocusNonce?: number;
  subscriptionFocusKind?: 'url' | 'manual';
  onTabChange?: (tab: SettingsTabKey) => void;
  onRepair: () => void;
  onSave: (settings: AppSettingsInput) => void;
  onResetSettings?: () => void;
  onCancelSave?: () => void;
  onExportDiagnostics: (includeConnections?: boolean) => void;
  onCheckUpdate: () => void;
  onInstallUpdate: () => void;
  onSetOpenAtLogin?: (enabled: boolean) => void;
  onSaveSubscriptionProfile?: (input: SubscriptionProfileInput) => Promise<boolean>;
  onRestoreSubscription?: (id: string) => void;
  onSelectSubscriptionProfile?: (id: string) => void;
  onDeleteSubscriptionProfile?: (id: string) => void;
  onRemoveUserRule?: (id: string) => void | Promise<boolean>;
};

const tabs: ReadonlyArray<{ key: SettingsTabKey; label: string }> = [
  { key: 'general', label: '常规' },
  { key: 'subscription', label: '订阅' },
  { key: 'network', label: '网络' },
  { key: 'advanced', label: '高级' }
];

export const Settings = memo(SettingsView, areSettingsPropsEqual);

function SettingsView({
  snapshot: saved,
  pending,
  busy,
  operationKind,
  message,
  activeTab,
  takeNodeDraft,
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
  onRestoreSubscription,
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
              role={topStatusIsError ? 'alert' : 'status'}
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
              takeNodeDraft={takeNodeDraft}
              focusNonce={subscriptionFocusNonce}
              focusKind={subscriptionFocusKind}
              onSave={onSave}
              onCancelSave={onCancelSave}
              onSaveProfile={onSaveSubscriptionProfile}
              onRestoreProfile={onRestoreSubscription}
              onSelectProfile={onSelectSubscriptionProfile}
              onDeleteProfile={onDeleteSubscriptionProfile}
            />
          )}
          {currentTab === 'advanced' && (
            <AdvancedTab
              snapshot={snapshot}
              busy={busy && (!pending || pending.customMixedPort !== undefined)}
              message={message}
              onSave={onSave}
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
    previous.takeNodeDraft === next.takeNodeDraft &&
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
    previous.onRestoreSubscription === next.onRestoreSubscription &&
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
    mode: snapshot.mode,
    network: {
      mixedPort: snapshot.network?.mixedPort ?? 0,
      lanAddresses: snapshot.network?.lanAddresses ?? []
    },
    features: snapshot.features,
    nodesRevision: snapshot.nodesRevision,
    currentNode: snapshot.currentNode,
    strategy: snapshot.strategy,
    exits: snapshot.network?.exits,
    subscriptionRevision: snapshot.subscriptionRevision,
    testEpoch: snapshot.testEpoch,
    routeEpoch: snapshot.routeEpoch,
    subscriptionDiff: snapshot.subscriptionDiff,
    recordingUntil: snapshot.diagnostics.recordingUntil,
    diagnostics: {
      hasError: Boolean(snapshot.diagnostics.lastError),
      issueKind: snapshot.diagnostics.issueKind ?? '',
      errorCount: snapshot.diagnostics.errorCount ?? 0
    },
    update: snapshot.update
  });
}
