import { useState, useSyncExternalStore, type ReactNode } from 'react';

let unavailable = false;
let reopenService: (() => Promise<unknown>) | undefined;
const listeners = new Set<() => void>();

export function setServiceUnavailable() {
  if (unavailable) return;
  unavailable = true;
  listeners.forEach((listener) => listener());
}

export function installServiceRecovery(reopen: () => Promise<unknown>) {
  reopenService = reopen;
}

function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function ServiceState({ children }: { children: ReactNode }) {
  const stopped = useSyncExternalStore(subscribe, () => unavailable);
  const [pending, setPending] = useState(false);
  const [error, setError] = useState('');
  if (!stopped) return children;
  async function reopen() {
    if (!reopenService || pending) return;
    setPending(true);
    setError('');
    try {
      await reopenService();
    } catch {
      setError('网络设置未能恢复，请重试');
      setPending(false);
    }
  }
  return (
    <main className="renderer-snapshot-state" aria-live="polite">
      <h1>本机服务已退出</h1>
      <div className="renderer-snapshot-actions">
        <button className="wide-button" type="button" disabled={pending} onClick={reopen}>
          {pending ? '正在重开' : '重新打开'}
        </button>
      </div>
      {error && <p role="alert">{error}</p>}
    </main>
  );
}
