import { useEffect, useRef, useState } from 'react';
import type { AppSnapshot, CloudConfigInput, RuleProfile, TrafficRegistrationInput } from '../../shared/ipc';
import { isActionErrorMessage } from '../actionMessages';
import { DesktopMaterial } from './Material';
import { SettingsSegmented } from './SettingsControls';
import { ruleProfileOptions } from '../pages/Settings';
import './cloud.css';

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
  const nameField = useRef<HTMLInputElement>(null);
  const passwordField = useRef<HTMLInputElement>(null);
  const [syncing, setSyncing] = useState(false);
  const [switching, setSwitching] = useState(false);
  const [name, setName] = useState('');
  const [deviceName, setDeviceName] = useState('');
  const [configOpen, setConfigOpen] = useState(false);
  const [deviceOpen, setDeviceOpen] = useState(false);
  const [passphrase, setPassphrase] = useState('');
  const enabled = snapshot.cloudEnabled;
  const identity = enabled ? snapshot.trafficIdentity : undefined;
  const editing = enabled && (!identity || switching || deviceOpen);
  const draft = enabled && !identity ? snapshot.registrationDraft : undefined;
  const pending = snapshot.traffic.pendingUpload + snapshot.traffic.pendingDownload;
  const status = !snapshot.remoteConfigReady ? '配置待同步' : pending ? '用量待同步' : '已同步';

  useEffect(() => {
    const element = dialog.current!;
    element.showModal();
    // Announce the dialog itself. Tab reaches Close, and editable forms
    // move focus to their first field below.
    element.focus({ preventScroll: true });
    return () => element.close();
  }, []);
  useEffect(() => {
    if (!editing) return;
    if (draft?.name) {
      setName(draft.name);
      setDeviceName(draft.deviceName || '');
      passwordField.current?.focus();
    } else if (deviceOpen) {
      dialog.current?.querySelector<HTMLInputElement>('input[name="device-name"]')?.focus();
    } else nameField.current?.focus();
  }, [editing, deviceOpen, draft?.name, draft?.deviceName]);

  function clearForm() {
    setSwitching(false);
    setDeviceOpen(false);
    setDeviceName('');
    setName('');
    setPassphrase('');
  }

  async function sync() {
    setSyncing(true);
    try {
      await onSync();
    } finally {
      setSyncing(false);
    }
  }

  async function register() {
    if (busy || !name.trim() || !passphrase.trim()) return;
    if (
      await onRegister({ name: name.trim(), passphrase: passphrase.trim(), deviceName: deviceName.trim() || undefined })
    )
      clearForm();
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
        if (configOpen) setConfigOpen(false);
        else if (switching || deviceOpen) clearForm();
        else onClose();
      }}
    >
      <DesktopMaterial kind="floating" />
      <div className="cloud-heading">
        <h1 id="cloud-title">
          {configOpen ? '云端配置' : deviceOpen ? '本机设备' : switching ? '切换用户' : '云服务'}
        </h1>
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
      ) : configOpen && identity ? (
        <CloudConfig snapshot={snapshot} busy={busy} onSave={onSave} onBack={() => setConfigOpen(false)} />
      ) : editing ? (
        <form
          className="registration-form"
          onSubmit={(event) => {
            event.preventDefault();
            void register();
          }}
        >
          <label className="field">
            <span>姓名</span>
            <input
              ref={nameField}
              name="name"
              autoComplete="name"
              value={name}
              maxLength={80}
              readOnly={deviceOpen || busy}
              onChange={(e) => setName(e.target.value)}
              required
            />
          </label>
          <label className="field">
            <span>设备名称</span>
            <input
              name="device-name"
              autoComplete="off"
              value={deviceName}
              maxLength={120}
              placeholder="默认使用本机名称"
              onChange={(e) => setDeviceName(e.target.value)}
              readOnly={busy}
              required={deviceOpen}
            />
          </label>
          <label className="field">
            <span>口令</span>
            <input
              ref={passwordField}
              name="registration-passphrase"
              type="password"
              autoComplete="off"
              value={passphrase}
              onChange={(e) => setPassphrase(e.target.value)}
              readOnly={busy}
              required
            />
          </label>
          <div className="registration-actions has-cancel">
            {switching || deviceOpen ? (
              <button className="secondary-button" type="button" disabled={busy} onClick={clearForm}>
                取消
              </button>
            ) : (
              <button
                className="secondary-button"
                type="button"
                disabled={busy}
                onClick={() => {
                  clearForm();
                  void onEnable(false);
                }}
              >
                停用
              </button>
            )}
            <button className="wide-button" type="submit" disabled={busy || !name.trim() || !passphrase.trim()}>
              {deviceOpen ? '保存' : switching ? '切换' : '登记'}
            </button>
          </div>
        </form>
      ) : (
        identity && (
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
                  onClick={() => {
                    setName(identity.name);
                    setDeviceName(identity.deviceName || '');
                    setDeviceOpen(true);
                  }}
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
                  onClick={() => setConfigOpen(true)}
                >
                  {snapshot.remoteConfigReady ? (snapshot.canEditManagedConfig ? '编辑' : '查看') : '待同步'}
                </button>
              </dd>
              <dt>同步状态</dt>
              <dd>{status}</dd>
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
              <button type="button" className="secondary-button" disabled={busy} onClick={() => setSwitching(true)}>
                切换用户
              </button>
              <button type="button" className="wide-button" disabled={busy} onClick={() => void sync()}>
                同步
              </button>
            </div>
          </>
        )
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

function CloudConfig({
  snapshot,
  busy,
  onSave,
  onBack
}: Pick<Props, 'snapshot' | 'busy' | 'onSave'> & { onBack: () => void }) {
  const [sub, setSub] = useState(snapshot.remoteSubscriptionUrl || '');
  const [rule, setRule] = useState<RuleProfile>(snapshot.cloudRuleProfile ?? snapshot.ruleProfile);
  const [initial] = useState({
    sub: snapshot.remoteSubscriptionUrl || '',
    rule: snapshot.cloudRuleProfile ?? snapshot.ruleProfile
  });
  const editable = snapshot.canEditManagedConfig && snapshot.remoteConfigReady;
  const changed = sub.trim() !== initial.sub || rule !== initial.rule;
  async function save() {
    if (busy || !changed || !editable) return;
    if (
      await onSave({
        ...(sub.trim() !== initial.sub ? { subscriptionUrl: sub.trim() } : {}),
        ...(rule !== initial.rule ? { ruleProfile: rule } : {})
      })
    )
      onBack();
  }
  return (
    <form
      className="registration-form cloud-config"
      onSubmit={(e) => {
        e.preventDefault();
        void save();
      }}
    >
      <label className="field">
        <span>订阅地址</span>
        <input
          name="cloud-subscription"
          type={editable ? 'url' : 'password'}
          autoComplete="off"
          value={sub}
          spellCheck={false}
          placeholder={editable ? 'https://...' : '未设置'}
          readOnly={busy || !editable}
          maxLength={8192}
          onChange={(e) => setSub(e.currentTarget.value)}
        />
      </label>
      <SettingsSegmented<RuleProfile>
        label="规则来源"
        value={rule}
        options={ruleProfileOptions}
        disabled={busy || !editable}
        onChange={setRule}
      />
      <div className={'registration-actions' + (editable ? ' has-cancel' : '')}>
        <button type="button" className="secondary-button" disabled={busy} onClick={onBack}>
          返回
        </button>
        {editable && (
          <button className="wide-button" type="submit" disabled={busy || !changed}>
            保存
          </button>
        )}
      </div>
    </form>
  );
}
