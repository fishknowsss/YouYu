import { useEffect, useRef, useState } from 'react';
import type { AppStatus, AppSnapshot } from '../../shared/ipc';
import type { OperationKind } from '../actionMessages';
import { DesktopMaterial } from './Material';

const CONNECTED_FEEDBACK_MS = 900;

export function powerAction(status: AppStatus, busy: boolean, operationKind?: OperationKind) {
  if (!busy) return status === 'failed' ? 'recover' : status === 'running' ? 'stop' : 'start';
  if (operationKind === 'start') return status === 'running' ? 'stop' : 'cancel';
  if (
    status === 'running' &&
    (operationKind === 'update-subscription' ||
      operationKind === 'save-subscription' ||
      operationKind === 'switch-strategy')
  )
    return 'stop';
}

export function connectionLabel(snapshot: AppSnapshot) {
  if (!snapshot.features.systemProxyEnabled && !snapshot.features.tunEnabled) return '仅本地端口';
  if (isDirectMode(snapshot)) return '直连模式';
  return '已连接';
}

export function isDirectMode(snapshot: AppSnapshot) {
  return snapshot.mode === 'direct' || snapshot.strategy === 'direct' || snapshot.currentNode === 'DIRECT';
}

export function PowerButton({
  runningLabel = '已连接',
  status,
  busy,
  operationKind,
  onStart,
  onStop
}: {
  runningLabel?: string;
  status: AppStatus;
  busy: boolean;
  operationKind?: OperationKind;
  onStart: () => void;
  onStop: () => void;
}) {
  const running = status === 'running';
  const action = powerAction(status, busy, operationKind);
  const starting = busy && operationKind === 'start' && !running;
  const stopping = busy && operationKind === 'stop' && status !== 'stopped';
  const pending = starting || stopping;
  const phase = starting ? 'starting' : stopping ? 'stopping' : running ? 'running' : 'stopped';

  const [justConnected, setJustConnected] = useState(false);
  const prevPhaseRef = useRef(phase);

  useEffect(() => {
    const prev = prevPhaseRef.current;
    prevPhaseRef.current = phase;
    if (phase === 'running' && prev !== 'running') {
      setJustConnected(true);
      const timer = window.setTimeout(() => setJustConnected(false), CONNECTED_FEEDBACK_MS);
      return () => window.clearTimeout(timer);
    }
    if (phase !== 'running') {
      setJustConnected(false);
    }
  }, [phase]);

  const showConnectedFeedback = running && !stopping && justConnected;
  const label =
    status === 'failed'
      ? stopping
        ? '恢复中'
        : '重试恢复'
      : action === 'cancel'
        ? '取消连接'
        : stopping
          ? '停止中'
          : showConnectedFeedback
            ? runningLabel
            : running
              ? '停止代理'
              : '启动代理';

  return (
    <button
      type="button"
      className={`power-button${running ? ' running' : ''}${starting ? ' starting' : ''}${stopping ? ' stopping' : ''}${showConnectedFeedback ? ' just-connected' : ''}`}
      data-connection-phase={phase}
      data-just-connected={showConnectedFeedback ? 'true' : undefined}
      aria-label={showConnectedFeedback ? `${runningLabel}，点击停止代理` : undefined}
      aria-disabled={!action || undefined}
      aria-busy={pending || undefined}
      onClick={() => {
        if (action) (action === 'start' ? onStart : onStop)();
      }}
    >
      <DesktopMaterial kind="action" />
      <span className="power-button-icon" aria-hidden="true">
        {pending ? (
          <svg className="power-spinner" viewBox="0 0 16 16" width="14" height="14">
            <circle className="power-spinner-track" cx="8" cy="8" r="5.5" />
            <circle className="power-spinner-arc" cx="8" cy="8" r="5.5" />
          </svg>
        ) : showConnectedFeedback ? (
          <svg className="power-check" viewBox="0 0 16 16" width="14" height="14">
            <path d="M3.4 8.4L6.6 11.4L12.8 4.8" pathLength={1} />
          </svg>
        ) : running ? (
          <svg className="power-stop-icon" viewBox="0 0 16 16" width="13" height="13">
            <rect x="3.5" y="3.5" width="9" height="9" rx="2.1" />
          </svg>
        ) : (
          <svg className="power-start-icon" viewBox="0 0 16 16" width="14" height="14">
            <path d="M8 2.4V7.6" />
            <path d="M4.8 4.2a5.2 5.2 0 1 0 6.4 0" />
          </svg>
        )}
      </span>
      <span className="power-button-label">{label}</span>
    </button>
  );
}
