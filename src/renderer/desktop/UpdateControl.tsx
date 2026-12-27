import type { updatePresentation } from './updatePresentation';

type UpdateState = ReturnType<typeof updatePresentation>;

export function UpdateDetail({ state }: { state: UpdateState }) {
  if (!state.downloading || state.verifying) return null;
  const text = state.hasByteRatio || state.indeterminate ? state.transfer : state.speed;
  return text ? (
    <em className="update-copy-meta" title={text}>
      {text}
    </em>
  ) : null;
}

export function UpdateProgress({ state }: { state: UpdateState }) {
  if (!state.showProgress) return null;
  const { indeterminate, verifying, progress, progressValueText } = state;
  return (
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
  );
}

export function UpdateControl({
  state,
  busy,
  onCheckUpdate,
  onInstallUpdate
}: {
  state: UpdateState;
  busy: boolean;
  onCheckUpdate: () => void;
  onInstallUpdate: () => void;
}) {
  const { active, ready, failed, text, label, compactText } = state;
  return (
    <div className={`update-row${active ? ' is-busy' : ''}${failed ? ' is-failed' : ''}`} aria-busy={active}>
      <div className="update-copy" role="status" aria-live="polite" aria-atomic="true">
        <span className="update-copy-label">软件更新</span>
        <strong title={text}>{compactText}</strong>
        <UpdateDetail state={state} />
        <UpdateProgress state={state} />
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
