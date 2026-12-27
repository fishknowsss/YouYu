import { useId, useRef, useState } from 'react';
import { useModalDialog } from '../../utils/dialogLightDismiss';
import { getActionErrorMessage } from '../../appActions';

export function DiagnosticExport({
  busy,
  exporting,
  until,
  onExport
}: {
  busy: boolean;
  exporting: boolean;
  until?: number;
  onExport: () => void;
}) {
  const [open, setOpen] = useState(false);
  const [changing, setChanging] = useState(false);
  const [error, setError] = useState('');
  const title = useId();
  const dialog = useRef<HTMLDialogElement>(null);
  const close = () => setOpen(false);
  useModalDialog(dialog, open, close);
  const recording = Boolean(until);
  async function toggle() {
    setChanging(true);
    try {
      await window.youyu!.recordDiagnostics(!recording);
      close();
    } catch (e) {
      setError(getActionErrorMessage(e));
    } finally {
      setChanging(false);
    }
  }
  return (
    <>
      <button
        type="button"
        className="secondary-button settings-footer-action settings-diagnostics-export settings-action-export"
        disabled={busy}
        onClick={() => {
          setError('');
          if (!window.youyu?.recordDiagnostics) onExport();
          else setOpen(true);
        }}
      >
        {exporting ? '导出中' : recording ? '记录中' : '导出诊断'}
      </button>
      <dialog ref={dialog} className="settings-modal-dialog" aria-labelledby={title}>
        {open && (
          <>
            <h1 id={title} className="settings-confirm-title">
              {recording ? '正在记录深度诊断' : '导出诊断'}
            </h1>
            <div className="backup-form">
              {recording ? (
                <p>复现问题后，点击「完成并导出」。详细记录最迟在 {new Date(until ?? 0).toLocaleTimeString()} 停止。</p>
              ) : (
                <>
                  <p>标准诊断包括系统环境、网络设置和近期错误。</p>
                  <p>
                    深度诊断会开启最多五分钟的详细日志。开始记录后复现问题，再回来完成导出。运行中会通过当前代理检查网络和分流。
                  </p>
                </>
              )}
              <p role="status">{error || '报告已脱敏，分享前请核对内容。'}</p>
            </div>
            <div className="settings-confirm-actions">
              <button className="secondary-button" disabled={changing} onClick={close}>
                关闭
              </button>
              <button className="secondary-button" disabled={changing || busy} onClick={() => void toggle()}>
                {recording ? '停止记录' : '开始记录'}
              </button>
              <button
                className="secondary-button"
                disabled={changing || busy}
                onClick={() => {
                  close();
                  onExport();
                }}
              >
                {recording ? '完成并导出' : '标准导出'}
              </button>
            </div>
          </>
        )}
      </dialog>
    </>
  );
}
