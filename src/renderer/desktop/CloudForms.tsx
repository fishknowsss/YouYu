import { useEffect, useRef, useState } from 'react';
import type { AppSnapshot, CloudConfigInput, RuleProfile, TrafficRegistrationInput } from '../../shared/ipc';
import { SettingsSegmented } from './SettingsControls';
import { ruleProfileOptions } from '../pages/Settings';

export type CloudFormMode = 'register' | 'switch' | 'device';

export function CloudRegistrationForm({
  mode,
  initialName,
  initialDeviceName,
  focusPasswordFirst,
  busy,
  onSubmit,
  onCancel
}: {
  mode: CloudFormMode;
  initialName: string;
  initialDeviceName: string;
  focusPasswordFirst: boolean;
  busy: boolean;
  onSubmit: (input: TrafficRegistrationInput) => Promise<boolean>;
  onCancel: () => void;
}) {
  const nameField = useRef<HTMLInputElement>(null);
  const deviceField = useRef<HTMLInputElement>(null);
  const passwordField = useRef<HTMLInputElement>(null);
  const [name, setName] = useState(initialName);
  const [deviceName, setDeviceName] = useState(initialDeviceName);
  const [passphrase, setPassphrase] = useState('');
  const isDevice = mode === 'device';
  const canSubmit = !busy && Boolean(name.trim()) && Boolean(passphrase.trim());

  useEffect(() => {
    setName(initialName);
    setDeviceName(initialDeviceName);
    setPassphrase('');
    if (focusPasswordFirst) passwordField.current?.focus();
    else if (isDevice) deviceField.current?.focus();
    else nameField.current?.focus();
  }, [mode, initialName, initialDeviceName, focusPasswordFirst, isDevice]);

  async function submit() {
    if (!canSubmit) return;
    if (
      await onSubmit({
        name: name.trim(),
        passphrase: passphrase.trim(),
        deviceName: deviceName.trim() || undefined
      })
    ) {
      setName('');
      setDeviceName('');
      setPassphrase('');
    }
  }

  return (
    <form
      className="registration-form"
      onSubmit={(event) => {
        event.preventDefault();
        void submit();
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
          readOnly={isDevice || busy}
          onChange={(e) => setName(e.target.value)}
          required
        />
      </label>
      <label className="field">
        <span>设备名称</span>
        <input
          ref={deviceField}
          name="device-name"
          autoComplete="off"
          value={deviceName}
          maxLength={120}
          placeholder="默认使用本机名称"
          onChange={(e) => setDeviceName(e.target.value)}
          readOnly={busy}
          required={isDevice}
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
        <button className="secondary-button" type="button" disabled={busy} onClick={onCancel}>
          {mode === 'register' ? '停用' : '取消'}
        </button>
        <button className="wide-button" type="submit" disabled={!canSubmit}>
          {isDevice ? '保存' : mode === 'switch' ? '切换' : '登记'}
        </button>
      </div>
    </form>
  );
}

export function CloudConfigForm({
  snapshot,
  busy,
  onSave,
  onBack
}: {
  snapshot: AppSnapshot;
  busy: boolean;
  onSave: (input: CloudConfigInput) => Promise<boolean>;
  onBack: () => void;
}) {
  const [sub, setSub] = useState(snapshot.remoteSubscriptionUrl || '');
  const [rule, setRule] = useState<RuleProfile>(snapshot.cloudRuleProfile ?? snapshot.ruleProfile);
  const [initial] = useState({
    sub: snapshot.remoteSubscriptionUrl || '',
    rule: snapshot.cloudRuleProfile ?? snapshot.ruleProfile
  });
  const editable = Boolean(snapshot.canEditManagedConfig && snapshot.remoteConfigReady);
  const changed = sub.trim() !== initial.sub || rule !== initial.rule;

  async function save() {
    if (busy || !changed || !editable) return;
    const ok = await onSave({
      ...(sub.trim() !== initial.sub ? { subscriptionUrl: sub.trim() } : {}),
      ...(rule !== initial.rule ? { ruleProfile: rule } : {})
    });
    if (ok) onBack();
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
