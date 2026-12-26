import type { TestSession, YouYuApi } from '../shared/ipc';

// Foreground tests stream events. A replacement window has no original
// promise, so only follow unfinished tasks until their final result arrives.
export function followTestSession(
  kind: Parameters<YouYuApi['getTestSession']>[0],
  restore: (state: TestSession) => boolean
) {
  const readSession = window.youyu?.getTestSession;
  if (!readSession) return;
  let timer: number | undefined;
  let revision = 0;
  let failures = 0;
  const refresh = async () => {
    window.clearTimeout(timer);
    const read = ++revision;
    if (document.hidden) return;
    try {
      const state = await readSession(kind);
      if (read !== revision || !state) return;
      failures = 0;
      if (restore(state)) timer = window.setTimeout(refresh, 450);
    } catch {
      if (read === revision && ++failures <= 3) timer = window.setTimeout(refresh, 1000);
    }
  };
  document.addEventListener('visibilitychange', refresh);
  void refresh();
  return () => {
    revision++;
    window.clearTimeout(timer);
    document.removeEventListener('visibilitychange', refresh);
  };
}
