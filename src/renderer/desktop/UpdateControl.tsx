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
  const { active, ready, failed, downloading, verifying, text, progress, transfer, label } = updatePresentation(
    snapshot.update,
    busy,
    operationKind
  );
  return (
    <div
      className={`update-row${active ? ' is-busy has-update-activity' : ''}${downloading ? ' is-downloading' : ''}${failed ? ' is-failed' : ''}`}
      aria-busy={active}
    >
      <div className="update-copy" role="status" aria-live="polite" aria-atomic="true">
        <span>软件更新</span>
        <strong title={text}>{text}</strong>
        {downloading && <em>{transfer}</em>}
      </div>
      {downloading && (
        <div className={verifying ? 'update-progress is-verifying' : 'update-progress'} aria-hidden="true">
          <span style={{ width: progress + '%' }} />
        </div>
      )}
      <div className="update-action-group">
        <button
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
