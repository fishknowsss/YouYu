import { useState } from 'react';
import type { AppSnapshot, CloudConfigInput, TrafficRegistrationInput } from '../../../shared/ipc';
import { hasActiveSubscriptionSource } from '../../../shared/subscription';
import type { ActionMessage } from '../../actionMessages';
import { CloudConfigForm, CloudRegistrationForm } from '../../desktop/CloudForms';

type CloudView = 'summary' | 'switch' | 'device' | 'config';

type CloudTabProps = {
  snapshot: AppSnapshot;
  busy: boolean;
  message: ActionMessage;
  onEnable: (enabled: boolean) => Promise<boolean>;
  onUseLocal: () => Promise<void>;
  onRegister: (input: TrafficRegistrationInput) => Promise<boolean>;
  onSaveConfig: (input: CloudConfigInput) => Promise<boolean>;
  onSync: () => Promise<boolean>;
  onCancel?: () => void;
};

const viewTitles: Record<CloudView, string> = {
  summary: '云服务',
  switch: '切换用户',
  device: '本机设备',
  config: '云端配置'
};

export function CloudTab({
  snapshot,
  busy,
  message,
  onEnable,
  onUseLocal,
  onRegister,
  onSaveConfig,
  onSync,
  onCancel
}: CloudTabProps) {
  const [syncing, setSyncing] = useState(false);
  const [view, setView] = useState<CloudView>('summary');

  const enabled = Boolean(snapshot.cloudEnabled);
  const identity = enabled ? snapshot.trafficIdentity : undefined;
  const draft = enabled && !identity ? snapshot.registrationDraft : undefined;
  const activeView: CloudView = enabled && identity ? view : 'summary';
  const pending = snapshot.traffic.pendingUpload + snapshot.traffic.pendingDownload;
  const syncStatus = !snapshot.remoteConfigReady ? '配置待同步' : pending ? '用量待同步' : '已同步';
  const hasLocalSource = hasActiveSubscriptionSource(snapshot);

  async function handleSync() {
    setSyncing(true);
    try {
      await onSync();
    } finally {
      setSyncing(false);
    }
  }

  async function handleRegister(input: TrafficRegistrationInput) {
    const ok = await onRegister(input);
    if (ok) setView('summary');
    return ok;
  }

  return (
    <div className="settings-tab-stack settings-cloud-tab" aria-busy={busy}>
      <div className="cloud-tab-main">
        {activeView !== 'summary' && (
          <div className="cloud-subview-head">
            <h2>{viewTitles[activeView]}</h2>
          </div>
        )}

        {!enabled ? (
          <div className="settings-group cloud-optin-card">
            <p>启用后可恢复账号、同步订阅和配置、上报用量并接收通知。停用期间的用量仅保存在本机。</p>
            <p>请先退出旧版。如有未同步用量，将备份旧账本并写入共用编号。</p>
          </div>
        ) : !identity ? (
          <div className="settings-group cloud-form-card">
            <CloudRegistrationForm
              mode="register"
              initialName={draft?.name || ''}
              initialDeviceName={draft?.deviceName || ''}
              focusPasswordFirst={Boolean(draft?.name)}
              busy={busy}
              onSubmit={handleRegister}
              onCancel={() => {
                setView('summary');
                void onEnable(false);
              }}
            />
          </div>
        ) : activeView === 'config' ? (
          <div className="settings-group cloud-form-card">
            <CloudConfigForm snapshot={snapshot} busy={busy} onSave={onSaveConfig} onBack={() => setView('summary')} />
          </div>
        ) : activeView === 'switch' || activeView === 'device' ? (
          <div className="settings-group cloud-form-card">
            <CloudRegistrationForm
              mode={activeView}
              initialName={activeView === 'device' ? identity.name : ''}
              initialDeviceName={activeView === 'device' ? identity.deviceName || '' : ''}
              focusPasswordFirst={false}
              busy={busy}
              onSubmit={handleRegister}
              onCancel={() => setView('summary')}
            />
          </div>
        ) : (
          <>
            <dl className="settings-group cloud-account">
              <div className="cloud-account-row">
                <dt>用户</dt>
                <dd>{identity.name}</dd>
              </div>
              <div className="cloud-account-row">
                <dt>设备</dt>
                <dd>
                  <button
                    type="button"
                    className="cloud-detail"
                    disabled={busy}
                    aria-label="管理本机设备"
                    onClick={() => setView('device')}
                  >
                    {identity.deviceName || '本机'}
                  </button>
                </dd>
              </div>
              <div className="cloud-account-row">
                <dt>云端配置</dt>
                <dd>
                  <button
                    type="button"
                    className="cloud-detail"
                    disabled={busy || !snapshot.remoteConfigReady}
                    onClick={() => setView('config')}
                  >
                    {snapshot.remoteConfigReady ? (snapshot.canEditManagedConfig ? '编辑' : '查看') : '待同步'}
                  </button>
                </dd>
              </div>
              <div className="cloud-account-row">
                <dt>同步状态</dt>
                <dd>{syncStatus}</dd>
              </div>
            </dl>

            {!snapshot.remoteConfigReady && snapshot.status !== 'running' && (
              <div className="cloud-local-choice">
                <span id="local-choice-description">
                  {hasLocalSource ? '使用本机订阅将停用云服务。' : '停用后请在设置中填写本机订阅。'}
                </span>
                {hasLocalSource && (
                  <button
                    type="button"
                    className="secondary-button is-compact"
                    disabled={busy}
                    aria-describedby="local-choice-description"
                    onClick={() => void onUseLocal()}
                  >
                    本机连接
                  </button>
                )}
              </div>
            )}
          </>
        )}
      </div>

      <div className="cloud-tab-footer">
        <div
          role="status"
          className={message.tone === 'error' && message.text ? 'cloud-status is-error' : 'cloud-status'}
          aria-live="polite"
          aria-atomic="true"
        >
          {message.text}
        </div>

        {!enabled && (
          <div className="cloud-optin-actions">
            {onCancel && (
              <button
                type="button"
                className="secondary-button settings-footer-action"
                disabled={busy}
                onClick={onCancel}
              >
                取消
              </button>
            )}
            <button
              type="button"
              className="wide-button settings-footer-action"
              disabled={busy}
              onClick={() => void onEnable(true)}
            >
              启用
            </button>
          </div>
        )}

        {enabled && identity && activeView === 'summary' && (
          <div className="cloud-actions">
            <button
              type="button"
              className="secondary-button settings-footer-action"
              disabled={busy && !syncing}
              onClick={() => {
                setSyncing(false);
                void onEnable(false);
              }}
            >
              停用
            </button>
            <button
              type="button"
              className="secondary-button settings-footer-action"
              disabled={busy}
              onClick={() => setView('switch')}
            >
              切换用户
            </button>
            <button
              type="button"
              className="wide-button settings-footer-action"
              disabled={busy}
              onClick={() => void handleSync()}
            >
              同步
            </button>
          </div>
        )}
      </div>
    </div>
  );
}
