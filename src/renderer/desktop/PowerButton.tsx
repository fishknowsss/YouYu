import type { AppStatus } from '../../shared/ipc';
import { DesktopMaterial } from './Material';

export function powerAction(status: AppStatus, busy: boolean, busyLabel: string) {
  if (!busy) return status === 'running' ? 'stop' : 'start';
  if (busyLabel === '启动中') return status === 'running' ? 'stop' : 'cancel';
  if (
    status === 'running' &&
    (busyLabel === '更新中' || busyLabel === '保存订阅中' || busyLabel === '选择中' || busyLabel === '测速中')
  )
    return 'stop';
}

export function PowerButton({
  status,
  busy,
  busyLabel,
  onStart,
  onStop
}: {
  status: AppStatus;
  busy: boolean;
  busyLabel: string;
  onStart: () => void;
  onStop: () => void;
}) {
  const running = status === 'running';
  const pending = busy && (busyLabel === '启动中' || busyLabel === '停止中');
  const action = powerAction(status, busy, busyLabel);
  const starting = busy && busyLabel === '启动中';
  const stopping = busy && busyLabel === '停止中';
  const label =
    action === 'cancel' ? '取消连接' : busy && busyLabel === '停止中' ? '停止中' : running ? '停止代理' : '启动代理';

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
