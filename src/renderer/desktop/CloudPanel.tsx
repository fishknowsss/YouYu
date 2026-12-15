import { useEffect, useRef, useState } from 'react';
import type { AppSnapshot, TrafficRegistrationInput } from '../../shared/ipc';
import { DesktopMaterial } from './Material';
import './cloud.css';

type Props = {
  snapshot: AppSnapshot;
  busy: boolean;
  message: string;
  onEnable: (enabled: boolean) => Promise<boolean>;
  onRegister: (input: TrafficRegistrationInput) => Promise<boolean>;
  onSync: () => void;
  onClose: () => void;
};

export function CloudPanel({snapshot, busy, message, onEnable, onRegister, onSync, onClose}: Props) {
  const dialog = useRef<HTMLDialogElement>(null);
  const nameField = useRef<HTMLInputElement>(null);
  const [switching, setSwitching] = useState(false);
  const [name, setName] = useState('');
  const [passphrase, setPassphrase] = useState('');
  const enabled = snapshot.cloudEnabled;
  const identity = enabled ? snapshot.trafficIdentity : undefined;
  const editing = enabled && (!identity || switching);
  const pending = snapshot.traffic.pendingUpload + snapshot.traffic.pendingDownload;
  const status = !snapshot.remoteConfigReady ? '配置待同步' : pending ? '用量待同步' : '已同步';

  useEffect(() => {
    const element = dialog.current!;
    element.showModal();
    return () => element.close();
  }, []);
  useEffect(() => {
    if (editing) nameField.current?.focus();
  }, [editing]);

  function clearForm() {
    setSwitching(false);
    setName('');
    setPassphrase('');
  }

  async function register() {
    if (busy || !name.trim() || !passphrase.trim()) return;
    if (await onRegister({name:name.trim(), passphrase:passphrase.trim()})) clearForm();
  }

  return (
    <dialog ref={dialog} className="cloud-panel registration-dialog"
      aria-labelledby="cloud-title" aria-busy={busy} data-youyu-floating=""
      onCancel={(event) => {
        event.preventDefault();
        if (busy) return;
        if (switching) clearForm();
        else onClose();
      }}>
      <DesktopMaterial kind="floating" />
      <div className="cloud-heading">
        <h1 id="cloud-title">{switching ? '切换用户' : '云服务'}</h1>
        <button type="button" className="cloud-close" aria-label="关闭" disabled={busy} onClick={onClose}>
          <svg viewBox="0 0 16 16" width="16" height="16" aria-hidden="true"><path d="m4 4 8 8M12 4l-8 8" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round"/></svg>
        </button>
      </div>
      {!enabled ? (
        <>
          <p>启用后可恢复已登记的账号，同步订阅和配置、上报用量并接收通知。停用期间的用量只保存在本机。</p>
          <div className="registration-actions has-cancel">
            <button type="button" className="secondary-button" disabled={busy} onClick={onClose}>取消</button>
            <button type="button" className="wide-button" disabled={busy} onClick={()=> void onEnable(true)}>启用</button>
          </div>
        </>
      ) : editing ? (
        <form className="registration-form" onSubmit={event=>{event.preventDefault();void register()}}>
          <label className="field">
            <span>姓名</span>
            <input ref={nameField} name="name" autoComplete="name" value={name} maxLength={80}
              onChange={e=>setName(e.target.value)} readOnly={busy} required />
          </label>
          <label className="field">
            <span>口令</span>
            <input name="registration-passphrase" type="password" autoComplete="off" value={passphrase}
              onChange={e=>setPassphrase(e.target.value)} readOnly={busy} required />
          </label>
          <div className="registration-actions has-cancel">
            {switching ? <button className="secondary-button" type="button" disabled={busy} onClick={clearForm}>取消</button>
              : <button className="secondary-button" type="button" disabled={busy} onClick={()=>{clearForm(); void onEnable(false)}}>停用</button>}
            <button className="wide-button" type="submit" disabled={busy||!name.trim()||!passphrase.trim()}>{switching?'切换':'登记'}</button>
          </div>
        </form>
      ) : identity && (
        <>
          <dl className="cloud-account">
            <dt>用户</dt><dd>{identity.name}</dd>
            <dt>设备</dt><dd>{identity.deviceName || '本机'}</dd>
            <dt>同步状态</dt><dd>{status}</dd>
          </dl>
          <div className="cloud-actions">
            <button type="button" className="secondary-button" disabled={busy} onClick={()=>void onEnable(false)}>停用</button>
            <button type="button" className="secondary-button" disabled={busy} onClick={()=>setSwitching(true)}>切换用户</button>
            <button type="button" className="wide-button" disabled={busy} onClick={onSync}>同步</button>
          </div>
        </>
      )}
      <div role="status" className="cloud-status" aria-live="polite">{message}</div>
    </dialog>
  );
}
