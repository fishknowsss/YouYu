import type { AppStatus } from '../../shared/ipc';
import { DesktopMaterial } from './Material';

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
  const label = pending ? busyLabel : running ? '停止代理' : '启动代理';

  return (
    <button
      className={`power-button ${running ? 'running' : ''}`}
      aria-disabled={busy || undefined}
      aria-busy={pending || undefined}
      onClick={() => {
        if (!busy) (running ? onStop : onStart)();
      }}
    >
      <DesktopMaterial kind="action" />
      <span className="power-dot" aria-hidden="true" />
      <span>{label}</span>
    </button>
  );
}
