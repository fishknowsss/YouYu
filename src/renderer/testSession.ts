import type { TestSession, YouYuApi } from '../shared/ipc';

export type TestEpochs = Pick<TestSession, 'testEpoch' | 'routeEpoch'>;

// Only a replacement window or a task started outside this window needs polling.
export function followTestSession(
  kind: Parameters<YouYuApi['getTestSession']>[0],
  restore: (state: TestSession) => boolean,
  scope: TestEpochs,
  version: () => number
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
    const before = version();
    try {
      const state = await readSession(kind);
      if (read !== revision || !state) return;
      if ((state.testEpoch ?? 0) !== (scope.testEpoch ?? 0)) return;
      if (kind !== 'delays' && (state.routeEpoch ?? 0) !== (scope.routeEpoch ?? 0)) return;
      failures = 0;
      if (before !== version() || restore(state)) timer = window.setTimeout(refresh, 450);
    } catch {
      if (read === revision) timer = window.setTimeout(refresh, Math.min(8000, 1000 * 2 ** failures++));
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
