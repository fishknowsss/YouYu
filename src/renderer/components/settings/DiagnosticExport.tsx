import { scrollViewport } from '../../desktop/scrollbar';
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
  onExport: (includeConnections?: boolean) => void;
}) {
  const [open, setOpen] = useState(false);
  const [changing, setChanging] = useState(false);
  const [error, setError] = useState('');
  const [details, setDetails] = useState(true);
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
            <div ref={scrollViewport} className="backup-form">
              {recording ? (
                <p>复现问题后，点击「完成并导出」。详细记录最迟在 {new Date(until ?? 0).toLocaleTimeString()} 停止。</p>
              ) : (
                <>
                  <p>报告包含系统环境、网络设置和近期错误。</p>
                  <p>想排查刚才的问题，可以直接导出。要记录下一次故障，先点「开始记录」，五分钟内重现后再导出。</p>
                </>
              )}
              <label className="diagnostic-details">
                <input type="checkbox" checked={details} onChange={(e) => setDetails(e.target.checked)} />
                包含连接详情
              </label>
              <p role="status">
                {error ||
                  (details
                    ? '包括活动连接和近期日志中的域名、IP、进程和节点名。分享前请检查。'
                    : '隐藏连接地址和节点名。')}
              </p>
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
                  onExport(details);
                }}
              >
                {recording ? '完成并导出' : '导出'}
              </button>
            </div>
          </>
        )}
      </dialog>
    </>
  );
}
