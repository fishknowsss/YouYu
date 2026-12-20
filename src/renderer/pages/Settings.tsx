import { UpdateControl } from '../desktop/UpdateControl';
import { memo, useEffect, useRef, useState } from 'react';
import type { AppSettingsInput, AppSnapshot, RuleProfile } from '../../shared/ipc';
import { SettingsSegmented as SettingsSelect, TunSegmented } from '../desktop/SettingsControls';
import { WorkspaceHeader } from '../components/WorkspaceHeader';
import { isActionErrorMessage } from '../actionMessages';

type SettingsProps = {
  snapshot: AppSnapshot;
  busy: boolean;
  busyLabel: string;
  message: string;
  onRepair: () => void;
  onSave: (settings: AppSettingsInput) => void;
  onCancelSave?: () => void;
  onExportDiagnostics: () => void;
  onCheckUpdate: () => void;
  onInstallUpdate: () => void;
  onSyncCloud?: () => void;
};

export const ruleProfileOptions = [
  { value: 'ruleset', label: '智能规则' },
  { value: 'subscription', label: '机场规则' }
] as const;

const refreshIntervalOptions = [
  { value: 0, label: '关闭' },
  { value: 6, label: '6 小时' },
  { value: 12, label: '12 小时' },
  { value: 24, label: '24 小时' }
] as const;

export const Settings = memo(SettingsView, areSettingsPropsEqual);

function SettingsView({
  snapshot,
  busy,
  busyLabel,
  message,
  onRepair,
  onSave,
  onCancelSave,
  onExportDiagnostics,
  onCheckUpdate,
  onInstallUpdate,
  onSyncCloud
}: SettingsProps) {
  const [subscriptionUrl, setSubscriptionUrl] = useState(snapshot.subscriptionUrl);
  const [ruleProfile, setRuleProfile] = useState<RuleProfile>(snapshot.ruleProfile);
  const [tunEnabled, setTunEnabled] = useState(snapshot.features.tunEnabled);
  const [subscriptionRefreshIntervalHours, setSubscriptionRefreshIntervalHours] = useState(
    snapshot.features.subscriptionRefreshIntervalHours
  );
  const [settingsDirty, setSettingsDirty] = useState(false);
  const pendingSettingsKey = useRef<string | undefined>(undefined);
  const saving = busy && busyLabel === '保存中';
  const repairing = busy && busyLabel === '修复中';
  const exporting = busy && busyLabel === '导出中';
  const diagnosticIssue = getDiagnosticIssueCopy(snapshot.diagnostics.issueKind);
  const actionMessageIsError = isActionErrorMessage(message);
  const actionStatus = actionMessageIsError ? message : diagnosticIssue || message;
  const actionStatusIsError = actionMessageIsError || Boolean(diagnosticIssue);
  const snapshotSettingsKey = getSnapshotSettingsKey(snapshot);
  const snapshotSubscriptionUrl = snapshot.subscriptionUrl;
  const snapshotRuleProfile = snapshot.ruleProfile;
  const snapshotTunEnabled = snapshot.features.tunEnabled;
  const snapshotRefreshIntervalHours = snapshot.features.subscriptionRefreshIntervalHours;
  const managedConfigLocked = Boolean(snapshot.remoteSubscriptionUrl);
  const ruleLocked = Boolean(snapshot.cloudRuleProfile);

  useEffect(() => {
    if (managedConfigLocked || ruleLocked) {
      if (managedConfigLocked) setSubscriptionUrl(snapshotSubscriptionUrl);
      if (ruleLocked) setRuleProfile(snapshotRuleProfile);
      const hasLocalDraft =
        tunEnabled !== snapshotTunEnabled ||
        subscriptionRefreshIntervalHours !== snapshotRefreshIntervalHours ||
        (!managedConfigLocked && subscriptionUrl !== snapshotSubscriptionUrl) ||
        (!ruleLocked && ruleProfile !== snapshotRuleProfile);
      if (!hasLocalDraft) {
        setSettingsDirty(false);
        pendingSettingsKey.current = undefined;
      }
      if (hasLocalDraft && settingsDirty) return;
    }
    const saved = message === '已保存' && pendingSettingsKey.current !== undefined;
    if (settingsDirty && !saved && pendingSettingsKey.current !== snapshotSettingsKey) {
      return;
    }

    setSubscriptionUrl(snapshotSubscriptionUrl);
    setRuleProfile(snapshotRuleProfile);
    setTunEnabled(snapshotTunEnabled);
    setSubscriptionRefreshIntervalHours(snapshotRefreshIntervalHours);
    setSettingsDirty(false);
    pendingSettingsKey.current = undefined;
  }, [
    managedConfigLocked,
    ruleLocked,
    ruleProfile,
    subscriptionUrl,
    message,
    settingsDirty,
    subscriptionRefreshIntervalHours,
    snapshotRefreshIntervalHours,
    snapshotRuleProfile,
    snapshotSettingsKey,
    snapshotSubscriptionUrl,
    snapshotTunEnabled,
    tunEnabled
  ]);

  function save() {
    const nextSettings: AppSettingsInput = {
      systemProxyEnabled: true,
      dnsEnhanced: true,
      snifferEnabled: true,
      tunEnabled,
      strictRouteEnabled: true,
      subscriptionRefreshIntervalHours
    };
    if (!managedConfigLocked && subscriptionUrl.trim() !== snapshotSubscriptionUrl) {
      nextSettings.subscriptionUrl = subscriptionUrl.trim();
    }
    if (!ruleLocked && ruleProfile !== snapshotRuleProfile) nextSettings.ruleProfile = ruleProfile;
    pendingSettingsKey.current = getInputSettingsKey({
      ...nextSettings,
      subscriptionUrl: subscriptionUrl.trim(),
      ruleProfile
    });
    onSave(nextSettings);
  }

  return (
    <div className="workspace settings-workspace">
      <WorkspaceHeader title="设置" description="订阅与网络开关" />
      <section className="panel settings-panel">
        <div className={`settings-form-grid${snapshot.cloudEnabled ? ' has-cloud' : ''}`}>
          {snapshot.cloudEnabled && (
            <div className="settings-row settings-cloud-row">
              <div className="network-status-item settings-cloud-status" role="status" aria-live="polite">
                <span>云服务</span>
                <strong>{snapshot.remoteConfigReady ? '已连接' : '待同步'}</strong>
              </div>
              <button
                type="button"
                className="wide-button settings-cloud-sync"
                disabled={busy || !snapshot.trafficIdentity}
                onClick={onSyncCloud}
              >
                {busy && busyLabel === '同步中' ? '同步中' : '同步'}
              </button>
            </div>
          )}
          <div className="settings-row settings-subscription-row">
            <label className="field settings-subscription-field">
              <span>订阅（{formatManagedConfigState(snapshot)}）</span>
              <input
                autoComplete="off"
                spellCheck={false}
                type={managedConfigLocked ? 'password' : 'text'}
                value={subscriptionUrl}
                disabled={busy || managedConfigLocked}
                onChange={(event) => {
                  setSettingsDirty(true);
                  setSubscriptionUrl(event.target.value);
                }}
                placeholder="https://..."
              />
            </label>
          </div>

          <div className="settings-row settings-control-row">
            <SettingsSelect<RuleProfile>
              label={
                ruleLocked
                  ? snapshot.canEditManagedConfig && snapshot.remoteConfigReady
                    ? '规则来源（云端管理）'
                    : '规则来源（只读）'
                  : '规则来源'
              }
              value={ruleProfile}
              options={ruleProfileOptions}
              disabled={busy || ruleLocked}
              onChange={(nextRuleProfile) => {
                setSettingsDirty(true);
                setRuleProfile(nextRuleProfile);
              }}
            />
            <NetworkStatus label="系统代理" value={formatEnabled(snapshot.features.systemProxyEnabled)} />
            <button
              className="wide-button settings-save-button settings-action-save"
              disabled={busy && !onCancelSave}
              onClick={onCancelSave ?? save}
            >
              {onCancelSave ? '取消保存' : saving ? '保存中' : '保存'}
            </button>
          </div>

          <div className="settings-row settings-control-row">
            <SettingsSelect
              label="后台刷新"
              value={subscriptionRefreshIntervalHours}
              options={refreshIntervalOptions}
              disabled={busy}
              onChange={(nextRefreshInterval) => {
                setSettingsDirty(true);
                setSubscriptionRefreshIntervalHours(nextRefreshInterval);
              }}
            />
            <NetworkStatus label="DNS 增强" value={formatEnabled(snapshot.features.dnsEnhanced)} />
          </div>

          <div className="settings-row settings-control-row">
            <TunSegmented
              checked={tunEnabled}
              disabled={busy}
              onChange={(next) => {
                setSettingsDirty(true);
                setTunEnabled(next);
              }}
            />
            <NetworkStatus label="流量识别" value={formatEnabled(snapshot.features.snifferEnabled)} />
            <button
              className="secondary-button settings-control-button settings-action-repair"
              disabled={busy}
              onClick={onRepair}
            >
              {repairing ? '修复中' : '修复'}
            </button>
          </div>

          <div className="settings-row settings-diagnostics-row">
            <div className="settings-diagnostics-bar">
              <div className="settings-diagnostics-summary" role="status" aria-live="polite" aria-atomic="true">
                {actionStatus ? (
                  <span className={`settings-action-status${actionStatusIsError ? ' is-error' : ''}`}>
                    {actionStatus}
                  </span>
                ) : (
                  <span className="settings-diagnostics-title">诊断日志</span>
                )}
                <span className="diagnostic-error-count">错误 {snapshot.diagnostics.errorCount ?? 0} 条</span>
              </div>
              <button
                className="secondary-button settings-footer-action settings-diagnostics-export settings-action-export"
                disabled={busy}
                onClick={onExportDiagnostics}
              >
                {exporting ? '导出中' : '导出'}
              </button>
            </div>
          </div>

          <div className="settings-row settings-update-track">
            <UpdateControl
              snapshot={snapshot}
              busy={busy}
              busyLabel={busyLabel}
              onCheckUpdate={onCheckUpdate}
              onInstallUpdate={onInstallUpdate}
            />
          </div>
        </div>
      </section>
    </div>
  );
}

function areSettingsPropsEqual(previous: SettingsProps, next: SettingsProps): boolean {
  return (
    previous.busy === next.busy &&
    previous.busyLabel === next.busyLabel &&
    previous.message === next.message &&
    previous.onRepair === next.onRepair &&
    previous.onSave === next.onSave &&
    previous.onCancelSave === next.onCancelSave &&
    previous.onExportDiagnostics === next.onExportDiagnostics &&
    previous.onCheckUpdate === next.onCheckUpdate &&
    previous.onInstallUpdate === next.onInstallUpdate &&
    previous.onSyncCloud === next.onSyncCloud &&
    getSettingsRenderKey(previous.snapshot) === getSettingsRenderKey(next.snapshot)
  );
}

export function getSettingsRenderKey(snapshot: AppSnapshot): string {
  return JSON.stringify({
    cloudEnabled: snapshot.cloudEnabled,
    subscriptionUrl: snapshot.subscriptionUrl,
    remoteSubscriptionUrl: snapshot.remoteSubscriptionUrl ?? '',
    ruleProfile: snapshot.ruleProfile,
    cloudRuleProfile: snapshot.cloudRuleProfile,
    configSource: snapshot.configSource ?? 'local',
    configUpdatedAt: snapshot.configUpdatedAt ?? '',
    canEditManagedConfig: snapshot.canEditManagedConfig,
    remoteConfigReady: snapshot.remoteConfigReady,
    trafficIdentity: snapshot.trafficIdentity
      ? `${snapshot.trafficIdentity.userId}:${snapshot.trafficIdentity.deviceId}`
      : '',
    features: {
      systemProxyEnabled: snapshot.features.systemProxyEnabled,
      dnsEnhanced: snapshot.features.dnsEnhanced,
      snifferEnabled: snapshot.features.snifferEnabled,
      tunEnabled: snapshot.features.tunEnabled,
      subscriptionRefreshIntervalHours: snapshot.features.subscriptionRefreshIntervalHours
    },
    diagnostics: {
      issueKind: snapshot.diagnostics.issueKind ?? '',
      errorCount: snapshot.diagnostics.errorCount ?? 0
    },
    update: snapshot.update
  });
}

function formatEnabled(enabled: boolean): string {
  return enabled ? '开启' : '关闭';
}

function formatConfigSource(source: AppSnapshot['configSource']): string {
  if (source === 'user') return '单独配置';
  if (source === 'global') return '跟随全局';
  return '仅本机';
}

function formatManagedConfigState(snapshot: AppSnapshot): string {
  if (!snapshot.remoteSubscriptionUrl) return '仅本机';
  const source = formatConfigSource(snapshot.configSource);
  return source + (snapshot.canEditManagedConfig && snapshot.remoteConfigReady ? '，请在云服务中编辑' : '，只读');
}

function getDiagnosticIssueCopy(issueKind: AppSnapshot['diagnostics']['issueKind']): string {
  switch (issueKind) {
    case 'system-proxy':
      return '系统代理异常，点击修复';
    case 'dns':
      return 'DNS 异常，点击修复';
    case 'kernel':
      return '内核异常，点击修复';
    case 'network':
      return '网络连接异常，点击修复';
    case 'subscription':
      return '订阅异常，检查后保存';
    case 'permission':
      return '权限不足，请重试';
    case 'backend':
      return '后台异常，稍后同步';
    case 'registration':
      return '登记异常，重新登记';
    case 'unknown':
      return '运行异常，导出日志';
    default:
      return '';
  }
}

function NetworkStatus({ label, value, className = '' }: { label: string; value: string; className?: string }) {
  return (
    <div className={`network-status-item${className ? ` ${className}` : ''}`}>
      <span>{label}</span>
      <strong>{value}</strong>
    </div>
  );
}

function getSnapshotSettingsKey(snapshot: AppSnapshot): string {
  return getInputSettingsKey({
    subscriptionUrl: snapshot.subscriptionUrl,
    ruleProfile: snapshot.ruleProfile,
    systemProxyEnabled: true,
    dnsEnhanced: true,
    snifferEnabled: true,
    tunEnabled: snapshot.features.tunEnabled,
    strictRouteEnabled: true,
    subscriptionRefreshIntervalHours: snapshot.features.subscriptionRefreshIntervalHours
  });
}

function getInputSettingsKey(settings: AppSettingsInput): string {
  return JSON.stringify({
    subscriptionUrl: settings.subscriptionUrl ?? '',
    ruleProfile: settings.ruleProfile ?? 'ruleset',
    systemProxyEnabled: settings.systemProxyEnabled ?? true,
    dnsEnhanced: settings.dnsEnhanced ?? true,
    snifferEnabled: true,
    tunEnabled: settings.tunEnabled ?? false,
    strictRouteEnabled: settings.strictRouteEnabled ?? true,
    subscriptionRefreshIntervalHours: settings.subscriptionRefreshIntervalHours ?? 12
  });
}
