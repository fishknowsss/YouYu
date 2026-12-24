import type { AppSnapshot } from '../../shared/ipc';
import type { OperationKind } from '../actionMessages';
import { updatePresentation } from './updatePresentation';

export function UpdateControl({
  snapshot,
  busy,
  operationKind,
  onCheckUpdate,
  onInstallUpdate
}: {
  snapshot: AppSnapshot;
  busy: boolean;
  operationKind?: OperationKind;
  onCheckUpdate: () => void;
  onInstallUpdate: () => void;
}) {
  const {
    active,
    ready,
    failed,
    downloading,
    verifying,
    showProgress,
    indeterminate,
    text,
    progress,
    progressValueText,
    transfer,
    label
  } = updatePresentation(snapshot.update, busy, operationKind);
  return (
    <div
      className={`update-row${active ? ' is-busy has-update-activity' : ''}${downloading ? ' is-downloading' : ''}${showProgress ? ' has-progress' : ''}${failed ? ' is-failed' : ''}`}
      aria-busy={active}
    >
      <div className="update-copy" role="status" aria-live="polite" aria-atomic="true">
        <span className="update-copy-label">软件更新</span>
        <strong title={text}>{text}</strong>
        {transfer && <em className="update-copy-meta">{transfer}</em>}
        {showProgress && (
          <div
            className={`update-progress-track${indeterminate ? ' is-indeterminate' : ''}${verifying ? ' is-verifying' : ''}`}
            role="progressbar"
            aria-label="软件更新进度"
            aria-valuemin={0}
            aria-valuemax={100}
            aria-valuenow={indeterminate ? undefined : progress}
            aria-valuetext={progressValueText || undefined}
          >
            <span className="update-progress-fill" style={indeterminate ? undefined : { width: `${progress}%` }} />
          </div>
        )}
      </div>
      <div className="update-action-group">
        <button
          type="button"
          className={(ready ? 'wide-button' : 'secondary-button') + ' settings-footer-action settings-action-update'}
          disabled={busy || active}
          onClick={ready ? onInstallUpdate : onCheckUpdate}
        >
          {active && <span className="update-activity-spinner" aria-hidden="true" />}
          {label}
        </button>
      </div>
    </div>
  );
}
