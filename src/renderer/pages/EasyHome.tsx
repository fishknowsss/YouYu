import { useRef, useState } from 'react';
import { DesktopMaterial } from '../desktop/Material';
import type { AppSnapshot } from '../../shared/ipc';
import { hasActiveSubscriptionSource, validSubscriptionURL } from '../../shared/subscription';
import { updatePresentation } from '../desktop/updatePresentation';
import { BrandMark } from '../components/BrandMark';
import { powerAction } from '../desktop/PowerButton';
import type { OperationKind } from '../actionMessages';
import type { ConnectionPhase, HomeProps } from './Home';

const easyConnectionLabels: Record<ConnectionPhase, string> = {
  starting: '正在连接',
  running: '已连接',
  stopping: '正在关闭',
  stopped: '未连接',
  failed: '待恢复网络'
};

export function EasyHome(props: HomeProps) {
  const [urlDraft, setUrlDraft] = useState('');
  const [onboardingError, setOnboardingError] = useState('');
  const urlInputRef = useRef<HTMLInputElement>(null);

  const running = props.snapshot.status === 'running';
  const failed = props.snapshot.status === 'failed';
  const starting = props.busy && props.operationKind === 'start' && !running;
  const stopping = props.busy && props.operationKind === 'stop';
  const hasSource = hasActiveSubscriptionSource(props.snapshot);
  const showOnboarding = !hasSource && !failed && !running && !props.snapshot.cloudEnabled;
  const action = powerAction(props.snapshot.status, props.busy, props.operationKind);
  const primaryLabel = failed
    ? stopping
      ? '恢复中'
      : '重试恢复'
    : action === 'cancel'
      ? '取消连接'
      : action === 'stop'
        ? '停止使用'
        : action === 'start'
          ? '一键连接'
          : props.busyLabel || '处理中';
  const connectionPhase: ConnectionPhase = starting
    ? 'starting'
    : stopping && (running || failed)
      ? 'stopping'
      : failed
        ? 'failed'
        : running
          ? 'running'
          : 'stopped';
  const boardClassName = [
    'home-board',
    'easy-board',
    showOnboarding ? 'is-onboarding' : '',
    running ? 'is-running' : '',
    failed && !starting ? 'is-failed' : '',
    starting ? 'is-starting' : '',
    stopping ? 'is-stopping' : ''
  ]
    .filter(Boolean)
    .join(' ');
  const powerButtonClassName = [
    'easy-power-button',
    running ? 'running' : failed && !starting ? 'failed' : 'idle',
    starting ? 'starting' : '',
    stopping ? 'stopping' : ''
  ]
    .filter(Boolean)
    .join(' ');

  function submitOnboardingUrl() {
    const trimmed = urlDraft.trim();
    if (!trimmed) {
      setOnboardingError('请粘贴订阅地址');
      urlInputRef.current?.focus();
      return;
    }
    if (!validSubscriptionURL(trimmed)) {
      setOnboardingError('请填写有效的 HTTPS 订阅地址');
      urlInputRef.current?.focus();
      return;
    }
    setOnboardingError('');
    props.onQuickStart(trimmed);
  }

  function handlePrimaryAction() {
    if (action === 'stop' || action === 'recover' || action === 'cancel') {
      props.onStop();
      return;
    }
    if (showOnboarding) {
      submitOnboardingUrl();
      return;
    }
    props.onStart();
  }

  function handleOnboardingSubmit(event: React.FormEvent) {
    event.preventDefault();
    if (props.busy) return;
    submitOnboardingUrl();
  }

  return (
    <div className="workspace easy-workspace">
      <section className={boardClassName}>
        <div className="launch-panel">
          <button
            className={powerButtonClassName}
            data-connection-phase={connectionPhase}
            disabled={!action}
            onClick={handlePrimaryAction}
            aria-label={primaryLabel}
          >
            <span className="startup-mark">
              <BrandMark size="lg" />
            </span>
          </button>
          {showOnboarding ? (
            <form className="easy-onboarding-card" onSubmit={handleOnboardingSubmit} noValidate>
              <p className="easy-onboarding-title">添加订阅后即可连接</p>
              <input
                ref={urlInputRef}
                name="easy-subscription-url"
                type="url"
                inputMode="url"
                autoComplete="off"
                spellCheck={false}
                aria-label="订阅地址"
                placeholder="粘贴订阅地址 https://..."
                value={urlDraft}
                disabled={props.busy}
                onChange={(event) => {
                  setOnboardingError('');
                  setUrlDraft(event.target.value);
                }}
              />
              {onboardingError && (
                <p className="easy-onboarding-error" role="alert">
                  {onboardingError}
                </p>
              )}
              <div className="easy-onboarding-actions">
                <button type="submit" className="wide-button" disabled={props.busy}>
                  {starting ? '连接中' : '保存并连接'}
                </button>
                {props.onOpenSubscription && (
                  <button
                    type="button"
                    className="secondary-button"
                    disabled={props.busy}
                    onClick={() => props.onOpenSubscription?.('manual')}
                  >
                    粘贴节点
                  </button>
                )}
              </div>
            </form>
          ) : (
            <EasyConnectionFeedback phase={connectionPhase} />
          )}
        </div>
        <div className="easy-notice-stack">
          {props.message.notice && props.message.text && (
            <aside
              className="easy-info-notice"
              data-youyu-floating=""
              role="status"
              aria-live="polite"
              aria-atomic="true"
            >
              <DesktopMaterial kind="floating" />
              <strong>{props.message.text}</strong>
            </aside>
          )}
          {props.message.tone === 'error' && props.message.text && (
            <aside
              className="easy-error-notice"
              data-cloud-choice={props.message.repairable === false || undefined}
              data-youyu-floating=""
              role="alert"
              aria-atomic="true"
            >
              <DesktopMaterial kind="floating" />
              <strong>{props.message.text}</strong>
              {props.message.repairable !== false && (
                <button disabled={props.busy} onClick={props.onRepair}>
                  修复
                </button>
              )}
            </aside>
          )}
          <EasyUpdateNotice
            snapshot={props.snapshot}
            busy={props.busy}
            operationKind={props.operationKind}
            onCheckUpdate={props.onCheckUpdate}
            onInstallUpdate={props.onInstallUpdate}
          />
        </div>
      </section>
    </div>
  );
}

function EasyConnectionFeedback({ phase }: { phase: ConnectionPhase }) {
  return (
    <span className={`easy-connection-feedback is-${phase}`} role="status" aria-live="polite" aria-atomic="true">
      <span className="easy-connection-visual" aria-hidden="true">
        <svg viewBox="0 0 24 24" focusable="false">
          <circle className="easy-status-loader" cx="12" cy="12" r="8.5" pathLength="100" />
          <path className="easy-status-check" d="m5.5 12.5 4.25 4.25L18.5 7.5" pathLength="1" />
          <g className="easy-status-power">
            <path d="M12 2.75v8.5" />
            <path d="M6.4 6.7a8 8 0 1 0 11.2 0" pathLength="1" />
          </g>
          <g className="easy-status-off">
            <path d="M12 2.75v8.5" />
            <path d="M6.4 6.7a8 8 0 1 0 11.2 0" pathLength="1" />
          </g>
          <path className="easy-status-failure" d="m7 7 10 10M17 7 7 17" pathLength="1" />
        </svg>
      </span>
      <span className="easy-connection-announcement">{easyConnectionLabels[phase]}</span>
    </span>
  );
}

function EasyUpdateNotice({
  snapshot,
  busy,
  operationKind,
  onCheckUpdate,
  onInstallUpdate
}: {
  snapshot: AppSnapshot;
  busy: boolean;
  operationKind?: OperationKind;
  onCheckUpdate?: () => void;
  onInstallUpdate: () => void;
}) {
  const { visible, active, ready, failed, installing, downloading, verifying, progress, label, text, transfer } =
    updatePresentation(snapshot.update, busy, operationKind);
  if (!visible) return null;
  const noticeClass = installing
    ? 'is-installing'
    : downloading
      ? 'is-downloading'
      : active
        ? 'is-checking'
        : ready
          ? 'is-ready'
          : 'is-failed';

  return (
    <aside
      className={`easy-update-notice ${noticeClass}`}
      role="status"
      aria-live="polite"
      aria-atomic="true"
      aria-busy={active}
      data-youyu-floating=""
    >
      <DesktopMaterial kind="floating" />
      <div className="easy-update-copy">
        <span>软件更新</span>
        <strong>{text}</strong>
      </div>
      {downloading && (
        <>
          <div className={`easy-update-progress ${verifying ? 'is-verifying' : ''}`} aria-hidden="true">
            <span style={{ width: `${progress}%` }} />
          </div>
          <span className="easy-update-transfer">{transfer}</span>
        </>
      )}
      <div className="easy-update-action">
        {active && <span className="update-activity-spinner" aria-hidden="true" />}
        {failed && !active ? (
          <button className="wide-button" disabled={busy || !onCheckUpdate} onClick={onCheckUpdate}>
            重新检查
          </button>
        ) : ready ? (
          <button className="wide-button" disabled={busy} onClick={onInstallUpdate}>
            安装
          </button>
        ) : (
          <span className="easy-update-state">{installing ? '即将重启' : label}</span>
        )}
      </div>
    </aside>
  );
}
