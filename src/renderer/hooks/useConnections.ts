import { useLayoutEffect, useRef, useState } from 'react';
import type { ActiveConnection, AppSnapshot, ConnectionsSnapshot, YouYuApi } from '../../shared/ipc';
import { getEffectiveSubscriptionSourceKey } from '../../shared/subscription';
import { getActionErrorMessage } from '../appActions';

const intervalMs = 1200;
const maxGapMs = intervalMs * 3;
export const CONNECTIONS_POLL_TIMEOUT_MS = maxGapMs;

type Rates = { upload: number; download: number };
const requests = new WeakMap<YouYuApi, Promise<void>>();
export type ConnectionsFrame = {
  at: number;
  rows: ActiveConnection[];
  previous?: Map<string, ActiveConnection>;
  cursor?: ConnectionsSnapshot['cursor'];
  seconds: number;
  totals: Rates;
};

const empty: ConnectionsFrame = { at: 0, rows: [], seconds: 0, totals: { upload: 0, download: 0 } };

function compareTraffic(a: ActiveConnection, b: ActiveConnection) {
  return b.upload + b.download - (a.upload + a.download) || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0);
}

function ratesSince(next: Rates, previous: Rates, seconds: number): Rates | undefined {
  const down = next.download - previous.download;
  const up = next.upload - previous.upload;
  if (!(up >= 0 && down >= 0)) return;
  return { download: down / seconds, upload: up / seconds };
}

function measure(result: ConnectionsSnapshot, at: number, previous?: ConnectionsFrame): ConnectionsFrame {
  const totals = { upload: result.uploadTotal, download: result.downloadTotal };
  const elapsed = previous ? at - previous.at : 0;
  const continuous =
    previous &&
    elapsed >= 200 &&
    elapsed <= maxGapMs &&
    totals.download >= previous.totals.download &&
    totals.upload >= previous.totals.upload;
  const rows = result.connections.slice();
  let lookup: Map<string, ActiveConnection> | undefined;
  if (previous && (continuous || result.basedOn)) {
    lookup = new Map();
    for (const row of previous.rows) lookup.set(row.id, row);
  }
  if (result.basedOn) {
    if (!lookup || result.basedOn !== previous?.cursor) throw new Error('连接批次已变化');
    for (const { id, up, down } of result.counters ?? []) {
      const row = lookup.get(id);
      if (!row) throw new Error('连接信息已失效');
      rows.push(row.upload === up && row.download === down ? row : { ...row, upload: up, download: down });
    }
    if (rows.length !== result.totalCount) throw new Error('连接列表不完整');
  }
  rows.sort(compareTraffic);
  const frame: ConnectionsFrame = { at, rows, totals, cursor: result.cursor, seconds: elapsed / 1000 };
  // Only materialize rates for rows mounted by the virtual list.
  if (continuous) frame.previous = lookup;
  return frame;
}

export function connectionRates(frame: ConnectionsFrame, connection: ActiveConnection) {
  const prior = frame.previous?.get(connection.id);
  return prior && prior.start === connection.start ? ratesSince(connection, prior, frame.seconds) : undefined;
}

type Session = {
  epoch: number;
  closing: Set<string>;
  closingAll: boolean;
  previous?: ConnectionsFrame;
  hasSnapshot: boolean;
};

export function useConnections(snapshot: AppSnapshot, active: boolean) {
  const running = snapshot.status === 'running';
  const source = getEffectiveSubscriptionSourceKey(snapshot);
  const [frame, setFrame] = useState(empty);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [closingAll, setClosingAll] = useState(false);
  const current = useRef<Session | undefined>(undefined);

  useLayoutEffect(() => {
    setFrame(empty);
    setClosingAll(false);
    setError('');
    setNotice('');
    if (!running || !active) return;
    const session: Session = { epoch: 0, closing: new Set(), closingAll: false, hasSnapshot: false };
    current.current = session;
    let hidden = document.hidden;
    let waiting = false;
    let timer: number | undefined;
    let timeoutTimer: number | undefined;

    function handleTransientFailure(message: string, isTimeout: boolean) {
      session.previous = undefined;
      if (session.hasSnapshot) {
        setFrame((prev) => (prev.previous ? { ...prev, previous: undefined } : prev));
        setError('');
        setNotice(isTimeout ? '刷新超时，已保留上次结果' : `${message}，已保留上次结果`);
      } else {
        setFrame(empty);
        setNotice('');
        setError(message);
      }
    }

    async function read(api: YouYuApi) {
      const epoch = session.epoch;
      const valid = () => current.current === session && session.epoch === epoch && !hidden;
      const start = Date.now();
      let timedOut = false;
      try {
        const result = await Promise.race([
          session.previous?.cursor ? api.getConnections(session.previous.cursor) : api.getConnections(),
          new Promise<never>((_resolve, reject) => {
            timeoutTimer = window.setTimeout(() => {
              timedOut = true;
              reject(new Error('connections poll timed out'));
            }, CONNECTIONS_POLL_TIMEOUT_MS);
          })
        ]);
        window.clearTimeout(timeoutTimer);
        timeoutTimer = undefined;
        if (!valid()) return;
        const end = Date.now();
        if (end < start || end - start > maxGapMs) {
          handleTransientFailure('连接列表刷新超时', true);
          return;
        }
        // Estimate the counter sample time separately from the response delivery.
        const sample = measure(result, (start + end) / 2, session.previous);
        session.previous = sample;
        session.hasSnapshot = sample.rows.length > 0;
        setFrame(sample);
        setError('');
        setNotice('');
      } catch (cause) {
        window.clearTimeout(timeoutTimer);
        timeoutTimer = undefined;
        if (!valid()) return;
        const message = timedOut ? '连接列表刷新超时' : getActionErrorMessage(cause);
        handleTransientFailure(message, timedOut);
      }
    }

    function schedule() {
      if (current.current === session && !hidden) timer = window.setTimeout(poll, intervalMs);
    }

    function poll() {
      window.clearTimeout(timer);
      const api = window.youyu;
      if (current.current !== session || hidden || !api?.getConnections) return;
      const pending = requests.get(api);
      if (pending) {
        if (!waiting) {
          waiting = true;
          void pending.then(() => {
            waiting = false;
            poll();
          });
        }
        return;
      }
      if (session.closing.size || session.closingAll) return schedule();
      const inflight = read(api).finally(() => {
        if (requests.get(api) === inflight) requests.delete(api);
        schedule();
      });
      requests.set(api, inflight);
    }

    function suspend(event?: Event) {
      hidden = true;
      session.epoch++;
      session.previous = undefined;
      if (event?.type === 'pagehide') {
        session.hasSnapshot = false;
        setFrame(empty);
        setNotice('');
      } else {
        setFrame((prev) => (prev.previous ? { ...prev, previous: undefined } : prev));
      }
      window.clearTimeout(timer);
      // Keep the current read's deadline so it cannot stall polling on resume.
    }
    function visibility() {
      if (document.hidden) suspend();
      else if (hidden) {
        hidden = false;
        poll();
      }
    }
    document.addEventListener('visibilitychange', visibility);
    window.addEventListener('pagehide', suspend);
    window.addEventListener('pageshow', visibility);
    void Promise.resolve().then(poll);
    return () => {
      current.current = undefined;
      window.clearTimeout(timer);
      // Other sessions share the in-flight read. Its deadline must outlive this view.
      document.removeEventListener('visibilitychange', visibility);
      window.removeEventListener('pagehide', suspend);
      window.removeEventListener('pageshow', visibility);
    };
  }, [
    active,
    running,
    source,
    snapshot.subscriptionRevision,
    snapshot.activeSubscriptionId,
    snapshot.network?.mixedPort
  ]);

  async function close(id?: string) {
    const session = current.current;
    const api = window.youyu;
    if (!session || !api || session.closingAll || (id && session.closing.has(id))) return;
    if (id && (!frame.rows.some((row) => row.id === id) || notice)) return;
    session.epoch++;
    if (id) {
      session.closing.add(id);
      const remaining = frame.rows.filter((row) => row.id !== id);
      session.hasSnapshot = remaining.length > 0;
      setFrame((prev) => ({ ...prev, rows: prev.rows.filter((row) => row.id !== id) }));
    } else {
      session.closingAll = true;
      setClosingAll(true);
    }
    try {
      if (id) {
        if (!(await api.closeConnection(id))) session.previous = undefined;
      } else {
        await api.closeConnections();
        if (current.current !== session) return;
        session.previous = undefined;
        session.hasSnapshot = false;
        session.closing.clear();
        setFrame({ ...empty, at: Date.now() });
        setNotice('');
      }
    } catch (cause) {
      if (current.current !== session || (id && !session.closing.has(id))) return;
      if (id) {
        const removed = frame.rows.find((row) => row.id === id);
        if (removed) {
          session.hasSnapshot = true;
          setFrame((prev) => (prev === empty ? prev : { ...prev, rows: [...prev.rows, removed].sort(compareTraffic) }));
        }
      }
      throw cause;
    } finally {
      if (id) session.closing.delete(id);
      else if (current.current === session) {
        session.closingAll = false;
        setClosingAll(false);
      }
    }
  }

  return { frame, error, notice, closingAll, close };
}
