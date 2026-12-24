import { useLayoutEffect, useRef, useState } from 'react';
import type { ActiveConnection, AppSnapshot, ConnectionsSnapshot, YouYuApi } from '../../shared/ipc';
import { getEffectiveSubscriptionSourceKey } from '../../shared/subscription';
import { getActionErrorMessage } from '../appActions';

const intervalMs = 1200;
const maxGapMs = intervalMs * 3;
type Rates = { upload: number; download: number };
const requests = new WeakMap<YouYuApi, Promise<void>>();
type Frame = {
  at: number;
  rows: ActiveConnection[];
  previous?: Map<string, ActiveConnection>;
  seconds: number;
  totals: Rates;
  rates?: Rates;
};

const empty: Frame = { at: 0, rows: [], seconds: 0, totals: { upload: 0, download: 0 } };

function compareTraffic(a: ActiveConnection, b: ActiveConnection) {
  return b.upload + b.download - (a.upload + a.download) || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0);
}

function ratesSince(next: Rates, previous: Rates, seconds: number): Rates | undefined {
  const down = next.download - previous.download;
  const up = next.upload - previous.upload;
  if (!(up >= 0 && down >= 0)) return;
  return { download: down / seconds, upload: up / seconds };
}

function measure(result: ConnectionsSnapshot, at: number, previous?: Frame): Frame {
  const totals = { upload: result.uploadTotal, download: result.downloadTotal };
  const elapsed = previous ? at - previous.at : 0;
  const rates =
    previous && elapsed >= 200 && elapsed <= maxGapMs ? ratesSince(totals, previous.totals, elapsed / 1000) : undefined;
  const rows = result.connections.slice().sort(compareTraffic);
  const frame: Frame = { at, rows, totals, rates, seconds: elapsed / 1000 };
  // Only materialize rates for rows mounted by the virtual list.
  if (rates && previous) {
    const lookup = new Map<string, ActiveConnection>();
    for (const row of previous.rows) lookup.set(row.id, row);
    frame.previous = lookup;
  }
  return frame;
}

export function connectionRates(frame: Frame, connection: ActiveConnection) {
  const prior = frame.previous?.get(connection.id);
  return prior && prior.start === connection.start ? ratesSince(connection, prior, frame.seconds) : undefined;
}

type Session = {
  epoch: number;
  closing: Set<string>;
  closingAll: boolean;
  previous?: Frame;
};

export function useConnections(snapshot: AppSnapshot, active: boolean) {
  const running = snapshot.status === 'running';
  const source = getEffectiveSubscriptionSourceKey(snapshot);
  const [frame, setFrame] = useState(empty);
  const [error, setError] = useState('');
  const [closingAll, setClosingAll] = useState(false);
  const current = useRef<Session | undefined>(undefined);

  useLayoutEffect(() => {
    setFrame(empty);
    setClosingAll(false);
    setError('');
    if (!running || !active) return;
    const session: Session = { epoch: 0, closing: new Set(), closingAll: false };
    current.current = session;
    let hidden = document.hidden;
    let waiting = false;
    let timer: number | undefined;

    async function read(api: YouYuApi) {
      const epoch = session.epoch;
      const valid = () => current.current === session && session.epoch === epoch && !hidden;
      const start = Date.now();
      try {
        const result = await api.getConnections();
        if (!valid()) return;
        const end = Date.now();
        if (end < start || end - start > maxGapMs) {
          session.previous = undefined;
          setFrame(empty);
          return;
        }
        // Estimate the counter sample time separately from the response delivery.
        const sample = measure(result, (start + end) / 2, session.previous);
        session.previous = sample;
        setFrame(sample);
        setError('');
      } catch (cause) {
        if (!valid()) return;
        session.previous = undefined;
        setFrame(empty);
        setError(getActionErrorMessage(cause));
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
      requests.set(
        api,
        read(api).finally(() => {
          requests.delete(api);
          schedule();
        })
      );
    }

    function suspend() {
      hidden = true;
      session.epoch++;
      session.previous = undefined;
      setFrame(empty);
      window.clearTimeout(timer);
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
    session.epoch++;
    if (id) {
      session.closing.add(id);
      setFrame((prev) => ({ ...prev, rows: prev.rows.filter((row) => row.id !== id) }));
    } else {
      session.closingAll = true;
      setClosingAll(true);
    }
    try {
      if (id) {
        if (!(await api.closeConnection(id))) throw new Error('连接已失效');
      } else {
        await api.closeConnections();
        if (current.current !== session) return;
        session.previous = undefined;
        session.closing.clear();
        setFrame(empty);
      }
    } catch (cause) {
      if (current.current !== session || (id && !session.closing.has(id))) return;
      if (id) {
        const removed = frame.rows.find((row) => row.id === id);
        if (removed)
          setFrame((prev) => (prev === empty ? prev : { ...prev, rows: [...prev.rows, removed].sort(compareTraffic) }));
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

  return { frame, error, closingAll, close };
}
