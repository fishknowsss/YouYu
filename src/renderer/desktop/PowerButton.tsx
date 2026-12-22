import type { AppStatus } from '../../shared/ipc';
import type { OperationKind } from '../actionMessages';
import { DesktopMaterial } from './Material';

export function powerAction(status: AppStatus, busy: boolean, operationKind?: OperationKind) {
  if (!busy) return status === 'running' ? 'stop' : 'start';
  if (operationKind === 'start') return status === 'running' ? 'stop' : 'cancel';
  if (
    status === 'running' &&
    (operationKind === 'update-subscription' ||
      operationKind === 'save-subscription' ||
      operationKind === 'switch-strategy' ||
      operationKind === 'test-nodes')
  )
    return 'stop';
}

export function PowerButton({
  status,
  busy,
  operationKind,
  onStart,
  onStop
}: {
  status: AppStatus;
  busy: boolean;
  operationKind?: OperationKind;
  onStart: () => void;
  onStop: () => void;
}) {
  const running = status === 'running';
  const action = powerAction(status, busy, operationKind);
  const starting = busy && operationKind === 'start' && !running;
  const stopping = busy && operationKind === 'stop' && running;
  const pending = starting || stopping;
  const label = action === 'cancel' ? '取消连接' : stopping ? '停止中' : running ? '停止代理' : '启动代理';

  return (
    <button
      className={`power-button ${running ? 'running' : ''} ${starting ? 'starting' : ''} ${stopping ? 'stopping' : ''}`}
      data-connection-phase={starting ? 'starting' : stopping ? 'stopping' : running ? 'running' : 'stopped'}
      aria-disabled={!action || undefined}
      aria-busy={pending || undefined}
      onClick={() => {
        if (action) (action === 'start' ? onStart : onStop)();
      }}
    >
      <DesktopMaterial kind="action" />
      <span className="power-dot" aria-hidden="true" />
      <span>{label}</span>
    </button>
  );
}
