import { useEffect, useRef, useState } from 'react';
import type { AppSnapshot, CloudConfigInput, TrafficRegistrationInput } from '../../shared/ipc';
import { isActionErrorMessage } from '../actionMessages';
import { CloudConfigForm, CloudRegistrationForm } from './CloudForms';
import { DesktopMaterial } from './Material';
import './cloud.css';

type CloudView = 'summary' | 'switch' | 'device' | 'config';

type Props = {
  snapshot: AppSnapshot;
  busy: boolean;
  message: string;
  onEnable: (enabled: boolean) => Promise<boolean>;
  onUseLocal: () => Promise<void>;
  onRegister: (input: TrafficRegistrationInput) => Promise<boolean>;
  onSave: (input: CloudConfigInput) => Promise<boolean>;
  onSync: () => Promise<boolean>;
  onClose: () => void;
};

const viewTitles: Record<CloudView, string> = {
  summary: '云服务',
  switch: '切换用户',
  device: '本机设备',
  config: '云端配置'
};

export function CloudPanel({
  snapshot,
  busy,
  message,
  onEnable,
  onUseLocal,
  onRegister,
  onSave,
  onSync,
  onClose
}: Props) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [syncing, setSyncing] = useState(false);
  const [view, setView] = useState<CloudView>('summary');

  const enabled = Boolean(snapshot.cloudEnabled);
  const identity = enabled ? snapshot.trafficIdentity : undefined;
  const draft = enabled && !identity ? snapshot.registrationDraft : undefined;
  const activeView: CloudView = enabled && identity ? view : 'summary';
  const pending = snapshot.traffic.pendingUpload + snapshot.traffic.pendingDownload;
  const syncStatus = !snapshot.remoteConfigReady ? '配置待同步' : pending ? '用量待同步' : '已同步';

  useEffect(() => {
    const element = dialog.current!;
    element.showModal();
    element.focus({ preventScroll: true });
    return () => element.close();
  }, []);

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
    <dialog
      ref={dialog}
      className="cloud-panel registration-dialog"
      aria-labelledby="cloud-title"
      aria-busy={busy}
      data-youyu-floating=""
      onCancel={(event) => {
        event.preventDefault();
        if (busy) return;
        if (activeView !== 'summary') setView('summary');
        else onClose();
      }}
    >
      <DesktopMaterial kind="floating" />
      <div className="cloud-heading">
        <h1 id="cloud-title">{viewTitles[activeView]}</h1>
        <button type="button" className="cloud-close" aria-label="关闭" disabled={busy} onClick={onClose}>
          <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true">
            <path d="m4 4 8 8M12 4l-8 8" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" />
          </svg>
        </button>
      </div>

      {!enabled ? (
        <>
          <p>启用后可恢复账号、同步订阅和配置、上报用量并接收通知。停用期间的用量仅保存在本机。</p>
          <p>请先退出旧版。如有未同步用量，将备份旧账本并写入共用编号。</p>
          <div className="registration-actions has-cancel">
            <button type="button" className="secondary-button" disabled={busy} onClick={onClose}>
              取消
            </button>
            <button type="button" className="wide-button" disabled={busy} onClick={() => void onEnable(true)}>
              启用
            </button>
          </div>
        </>
      ) : !identity ? (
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
      ) : activeView === 'config' ? (
        <CloudConfigForm snapshot={snapshot} busy={busy} onSave={onSave} onBack={() => setView('summary')} />
      ) : activeView === 'switch' || activeView === 'device' ? (
        <CloudRegistrationForm
          mode={activeView}
          initialName={activeView === 'device' ? identity.name : ''}
          initialDeviceName={activeView === 'device' ? identity.deviceName || '' : ''}
          focusPasswordFirst={false}
          busy={busy}
          onSubmit={handleRegister}
          onCancel={() => setView('summary')}
        />
      ) : (
        <>
          <dl className="cloud-account">
            <dt>用户</dt>
            <dd>{identity.name}</dd>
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
            <dt>同步状态</dt>
            <dd>{syncStatus}</dd>
          </dl>

          {!snapshot.remoteConfigReady && snapshot.status !== 'running' && (
            <div className="cloud-local-choice">
              <span id="local-choice-description">
                {snapshot.subscriptionUrl.trim() ? '使用本机订阅将停用云服务。' : '停用后请在设置中填写本机订阅。'}
              </span>
              {snapshot.subscriptionUrl.trim() && (
                <button
                  type="button"
                  className="secondary-button"
                  disabled={busy}
                  aria-describedby="local-choice-description"
                  onClick={() => void onUseLocal()}
                >
                  本机连接
                </button>
              )}
            </div>
          )}

          <div className="cloud-actions">
            <button
              type="button"
              className="secondary-button"
              disabled={busy && !syncing}
              onClick={() => {
                setSyncing(false);
                void onEnable(false);
              }}
            >
              停用
            </button>
            <button type="button" className="secondary-button" disabled={busy} onClick={() => setView('switch')}>
              切换用户
            </button>
            <button type="button" className="wide-button" disabled={busy} onClick={() => void handleSync()}>
              同步
            </button>
          </div>
        </>
      )}

      <div
        role="status"
        className={isActionErrorMessage(message) ? 'cloud-status is-error' : 'cloud-status'}
        aria-live="polite"
        aria-atomic="true"
      >
        {message}
      </div>
    </dialog>
  );
}
