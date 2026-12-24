import { validSubscriptionURL } from '../../shared/subscription';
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
          maxLength={80}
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
          maxLength={512}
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
  const remoteSub = snapshot.remoteSubscriptionUrl || '';
  const remoteRule: RuleProfile = snapshot.cloudRuleProfile ?? snapshot.ruleProfile;
  const remoteUpdatedAt = snapshot.configUpdatedAt ?? '';
  const [baseline, setBaseline] = useState({ sub: remoteSub, rule: remoteRule, updatedAt: remoteUpdatedAt });
  const [sub, setSub] = useState(remoteSub);
  const [rule, setRule] = useState<RuleProfile>(remoteRule);
  const editable = Boolean(snapshot.canEditManagedConfig && snapshot.remoteConfigReady);
  const dirty = sub !== baseline.sub || rule !== baseline.rule;
  const invalid = sub.trim() !== baseline.sub.trim() && !!sub.trim() && !validSubscriptionURL(sub.trim());
  const changed = sub.trim() !== baseline.sub.trim() || rule !== baseline.rule;

  useEffect(() => {
    if (remoteSub === baseline.sub && remoteRule === baseline.rule && remoteUpdatedAt === baseline.updatedAt) {
      return;
    }
    if (!dirty) {
      setSub(remoteSub);
      setRule(remoteRule);
      setBaseline({ sub: remoteSub, rule: remoteRule, updatedAt: remoteUpdatedAt });
    }
  }, [remoteSub, remoteRule, remoteUpdatedAt, baseline.sub, baseline.rule, baseline.updatedAt, dirty]);

  async function save() {
    if (busy || !changed || !editable || invalid) return;
    const nextSub = sub.trim();
    const ok = await onSave({
      ...(nextSub !== baseline.sub.trim() ? { subscriptionUrl: nextSub } : {}),
      ...(rule !== baseline.rule ? { ruleProfile: rule } : {})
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
        <span>{invalid ? '请填写有效的 HTTPS 订阅地址' : '订阅地址'}</span>
        <input
          name="cloud-subscription"
          aria-invalid={invalid}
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
          <button className="wide-button" type="submit" disabled={busy || !changed || invalid}>
            保存
          </button>
        )}
      </div>
    </form>
  );
}
