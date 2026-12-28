import { scrollViewport } from '../../desktop/scrollbar';
import { useId, useRef, useState } from 'react';
import type { SubscriptionDiff } from '../../../shared/ipc';
import { useModalDialog } from '../../utils/dialogLightDismiss';

export function SubscriptionChanges({
  diff,
  busy,
  onRestore
}: {
  diff: SubscriptionDiff;
  busy: boolean;
  onRestore?: () => void;
}) {
  const [open, setOpen] = useState(false);
  const [confirm, setConfirm] = useState(false);
  const ref = useRef<HTMLDialogElement>(null);
  const title = useId();
  const close = () => {
    setOpen(false);
    setConfirm(false);
  };
  useModalDialog(ref, open, close);
  const changed = diff.previousNode !== diff.currentNode;
  return (
    <>
      <button type="button" className="secondary-button is-tiny" onClick={() => setOpen(true)}>
        {diff.pending ? '待验证' : '变更'}
      </button>
      <dialog ref={ref} closedby="any" aria-labelledby={title} className="settings-modal-dialog">
        {open && (
          <>
            <div>
              <h2 className="settings-confirm-title" id={title}>
                订阅变更
              </h2>
              {diff.updatedAt && <p className="settings-modal-subtitle">{new Date(diff.updatedAt).toLocaleString()}</p>}
            </div>
            <div ref={scrollViewport} className="settings-modal-list">
              {diff.pending ? (
                <div className="settings-modal-row settings-confirm-body">
                  本地修改尚未通过验证，离线列表仍显示上次验证成功的节点。
                </div>
              ) : (
                <>
                  <div className="settings-modal-row settings-confirm-body">
                    {changed
                      ? '当前节点从「' +
                        (diff.previousNode || '未选择') +
                        '」更改为「' +
                        (diff.currentNode || '自动节点') +
                        '」'
                      : '当前节点未变'}
                  </div>
                  {(
                    [
                      ['新增', diff.added],
                      ['移除', diff.removed]
                    ] as const
                  ).map(([label, names]) => (
                    <div className="settings-modal-row settings-confirm-body" key={label}>
                      <span>
                        {label} {names.length} 个
                        {names.length > 0 && (
                          <>
                            <br />
                            {names.join('、')}
                          </>
                        )}
                      </span>
                    </div>
                  ))}
                </>
              )}
            </div>
            <div>
              {confirm && (
                <p className="settings-confirm-body" role="status">
                  {diff.pending
                    ? '将放弃本次修改，恢复上次验证成功的版本。收藏和手选偏好会保留。'
                    : '将恢复上一个验证成功的版本，保留收藏和手选偏好。'}
                </p>
              )}
              <div className="settings-confirm-actions">
                <button type="button" className="secondary-button" onClick={close}>
                  {confirm ? '取消' : '关闭'}
                </button>
                {onRestore && diff.canRestore && (
                  <button
                    type="button"
                    className="wide-button"
                    disabled={busy}
                    onClick={() => {
                      if (!confirm) return setConfirm(true);
                      close();
                      onRestore();
                    }}
                  >
                    {confirm ? '确认恢复' : '恢复上版'}
                  </button>
                )}
              </div>
            </div>
          </>
        )}
      </dialog>
    </>
  );
}
