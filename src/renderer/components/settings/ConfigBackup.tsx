import { scrollViewport } from '../../desktop/scrollbar';
import { useId, useRef, useState } from 'react';
import type { BackupPreview } from '../../../shared/ipc';
import { getActionErrorMessage } from '../../appActions';
import { SettingsSegmented } from '../../desktop/SettingsControls';
import { useModalDialog } from '../../utils/dialogLightDismiss';

type Mode = 'export' | 'restore' | 'undo';
export function ConfigBackup({ busy, stopped, updating }: { busy: boolean; stopped: boolean; updating: boolean }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const title = useId();
  const [open, setOpen] = useState(false);
  const [mode, setMode] = useState<Mode>('export');
  const [saving, setSaving] = useState(false);
  const [preview, setPreview] = useState<BackupPreview>();
  const [message, setMessage] = useState('');
  const [password, setPassword] = useState('');
  const [confirm, setConfirm] = useState('');
  const request = useRef(0);
  const reset = () => {
    request.current++;
    setSaving(false);
    setMessage('');
    setPassword('');
    setConfirm('');
    setPreview(undefined);
  };
  const close = () => {
    reset();
    setOpen(false);
  };
  useModalDialog(dialog, open, close);
  const restore = mode !== 'export';
  const restriction = updating ? '请等待软件更新结束，再确认恢复' : !stopped ? '请先断开代理，再确认恢复' : '';
  const blocked = preview && restriction;
  async function submit() {
    const api = window.youyu;
    if (saving || busy || blocked || !api) return;
    if (!preview && ([...password].length < 10 || !password.trim())) return setMessage('请使用至少 10 个字符的密码');
    if (!restore && password !== confirm) return setMessage('两次输入的密码不一致');
    const id = ++request.current;
    setMessage('');
    setSaving(true);
    try {
      if (preview?.token) {
        await api.restoreBackup(preview.token);
        if (id === request.current) {
          reset();
          setMessage('配置已恢复，原配置已保存到回退点');
        }
      } else if (restore) {
        const result = await api.previewBackup(password, mode === 'undo');
        if (id === request.current && !result.canceled) {
          setPassword('');
          if (result.unchanged) setMessage('与当前配置相同，回退点未变');
          else setPreview(result);
        }
      } else {
        const ok = await api.exportBackup(password);
        if (id === request.current && ok) {
          reset();
          setMessage('备份已加密保存');
        }
      }
    } catch (error) {
      if (id === request.current) {
        setPreview(undefined);
        setPassword('');
        setConfirm('');
        setMessage(getActionErrorMessage(error));
      }
    } finally {
      if (id === request.current) setSaving(false);
    }
  }
  return (
    <>
      <button
        type="button"
        className="secondary-button settings-footer-action"
        disabled={busy}
        onClick={() => setOpen(true)}
      >
        配置备份
      </button>
      <dialog
        ref={dialog}
        className="settings-modal-dialog backup-dialog"
        aria-labelledby={title}
        onCancel={(e) => {
          if (saving) e.preventDefault();
        }}
      >
        {open && (
          <>
            <div className="settings-modal-head">
              <h1 id={title} className="settings-confirm-title">
                配置备份与恢复
              </h1>
              <SettingsSegmented<Mode>
                label="备份操作"
                inline
                toneOverride="neutral"
                disabled={saving}
                value={mode}
                options={[
                  { value: 'export', label: '备份' },
                  { value: 'restore', label: '恢复' },
                  { value: 'undo', label: '回退' }
                ]}
                onChange={(value) => {
                  reset();
                  setMode(value);
                }}
              />
            </div>
            <form
              ref={scrollViewport}
              className="backup-form"
              onSubmit={(e) => {
                e.preventDefault();
                void submit();
              }}
            >
              {preview ? (
                <>
                  <p>备份时间 {new Date(preview.createdAt ?? '').toLocaleString()}</p>
                  <p>
                    {preview.profiles} 个订阅，{preview.favorites} 个收藏，{preview.rules} 条自定义规则
                  </p>
                  <p>确认后会替换订阅、规则和偏好（含更新线路），并用本次密码保存恢复前的配置。流量历史保留在本机。</p>
                </>
              ) : (
                <>
                  <p>
                    {mode === 'undo'
                      ? '输入上次恢复时使用的密码，预览原配置。'
                      : restore
                        ? '输入密码后选择备份文件。预览无误后再确认恢复。'
                        : '包含订阅原文、收藏、规则、节点偏好和应用及桌宠设置。请妥善保管密码，遗失后无法恢复。'}
                  </p>
                  <input
                    type="password"
                    aria-label="备份密码"
                    autoComplete="new-password"
                    placeholder="备份密码，至少 10 个字符"
                    maxLength={256}
                    value={password}
                    disabled={saving}
                    onChange={(e) => setPassword(e.target.value)}
                  />
                  {!restore && (
                    <input
                      type="password"
                      autoComplete="new-password"
                      aria-label="确认密码"
                      placeholder="再次输入密码"
                      value={confirm}
                      disabled={saving}
                      maxLength={256}
                      onChange={(e) => setConfirm(e.target.value)}
                    />
                  )}
                </>
              )}
              <p role="status">{blocked || message || (restore && restriction && `可先预览。${restriction}`)}</p>
              <div className="settings-confirm-actions">
                <button type="button" className="secondary-button" disabled={saving} onClick={close}>
                  关闭
                </button>
                <button className="secondary-button" type="submit" disabled={busy || saving || Boolean(blocked)}>
                  {saving
                    ? '处理中'
                    : preview
                      ? '确认恢复'
                      : mode === 'undo'
                        ? '预览回退'
                        : restore
                          ? '选择文件'
                          : '加密保存'}
                </button>
              </div>
            </form>
          </>
        )}
      </dialog>
    </>
  );
}
