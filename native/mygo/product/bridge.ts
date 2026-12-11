import { ipcChannels, canWindowRoleInvokeIpc, type AppSnapshot, type YouYuApi } from '../../../src/shared/ipc';

export function liveBusiness(
  call: (name: string, args: unknown[]) => Promise<string>,
  notice: (snapshot: AppSnapshot) => Promise<unknown>,
  dispose: Array<() => void>
) {
  const listeners = new Set<(value: AppSnapshot) => void>();
  let latest = 0;
  let previousNotice: string | undefined;
  let active = true;
  async function invoke(name: string, args: unknown[]) {
    const token = ++latest;
    const value = JSON.parse(await call(name, args));
    if (value && typeof value === 'object' && 'traffic' in value && token === latest && active) {
      const signature = JSON.stringify(value.userNotice ?? null);
      if (signature !== previousNotice) {
        await notice(value);
        previousNotice = signature;
      }
      if (token === latest) {
        listeners.forEach((listener) => listener(value));
      }
    }
    return value;
  }
  const api = Object.fromEntries(
    Object.entries(ipcChannels)
      .filter(([, channel]) => canWindowRoleInvokeIpc('main', channel))
      .map(([name]) => [name, (...args: unknown[]) => invoke(name, args)])
  );
  let timer: number | undefined;
  function scheduleRefresh(delayMs: number) {
    if (!active) return;
    if (timer !== undefined) clearTimeout(timer);
    timer = window.setTimeout(refresh, delayMs);
  }
  async function refresh() {
    timer = undefined;
    if (!active || document.hidden) return;
    try {
      if (listeners.size) await invoke('getSnapshot', []);
    } catch {
      /* The next foreground action can surface a service failure. */
    } finally {
      if (active && !document.hidden) scheduleRefresh(4000);
    }
  }
  const onVisibilityChange = () => {
    if (!active) return;
    if (document.hidden) {
      if (timer !== undefined) {
        clearTimeout(timer);
        timer = undefined;
      }
    } else {
      scheduleRefresh(150);
    }
  };
  document.addEventListener('visibilitychange', onVisibilityChange);
  if (!document.hidden) scheduleRefresh(4000);
  dispose.push(() => {
    active = false;
    document.removeEventListener('visibilitychange', onVisibilityChange);
    if (timer !== undefined) clearTimeout(timer);
    listeners.clear();
  });
  return Object.assign(api, {
    testNodeBandwidth(nodeName: string, durationSec = 4) {
      return invoke('testNodeBandwidth', [nodeName, durationSec]);
    },
    onSnapshotUpdated(listener: (value: AppSnapshot) => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    }
  }) as unknown as Omit<YouYuApi, keyof import('../../../src/shared/ipc').DesktopPetApi>;
}
