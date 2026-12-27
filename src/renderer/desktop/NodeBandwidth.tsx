import {
  createContext,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  useSyncExternalStore,
  type ReactNode
} from 'react';
import type { AppSnapshot, NodeBandwidthResult, TestSession } from '../../shared/ipc';
import { nodeScope, routeScope } from '../nodeMeasurements';
import { followTestSession, type TestEpochs } from '../testSession';
import { createOperationRequest } from '../operationRequest';
import '../styles/bandwidth.css';

type Target = string | null;
type Reading = Pick<NodeBandwidthResult, 'nodeName' | 'shortSample' | 'error'> & { mbps?: number };
type Probe = { id: string; target: Target; started: number; stopping: boolean; restored?: boolean };

function createResults() {
  const entries = new Map<Target, Reading>();
  const listeners = new Set<() => void>();
  let active: Probe | undefined;
  let revision = 0;

  function notify() {
    revision++;
    listeners.forEach((listener) => listener());
  }

  function cancel() {
    if (!active || active.stopping) return;
    active = { ...active, stopping: true };
    void window.youyu?.cancelOperation?.(active.id).catch(() => false);
    notify();
  }

  async function start(target: Target, currentNode: Target) {
    const api = window.youyu;
    if (active || !api?.testNodeBandwidth) return;
    const request = createOperationRequest();
    const probe = { id: request.requestId, target, started: performance.now(), stopping: false };
    active = probe;
    notify();
    let reading: Reading;
    try {
      const result = await api.testNodeBandwidth(target, 4, request);
      const nodeName = result?.nodeName || target || '';
      reading = result?.error
        ? { nodeName, error: result.error }
        : nodeName && Number.isFinite(result?.mbps) && result.mbps > 0
          ? { nodeName, mbps: result.mbps, shortSample: result.shortSample }
          : { nodeName, error: '无有效速率' };
    } catch (err) {
      reading = { nodeName: target ?? '', error: err instanceof Error ? err.message : '测速失败' };
    }
    if (active?.id !== probe.id) return;
    if (!active.stopping && !reading.error?.includes('取消')) {
      // Only the controller can tell which outbound handled a balanced request.
      if (target === null) {
        entries.set(null, reading);
      }
      if (reading.nodeName && reading.nodeName !== 'DIRECT' && (target !== null || !reading.error)) {
        entries.set(reading.nodeName, reading);
        if (target !== null && (entries.get(null)?.nodeName === reading.nodeName || reading.nodeName === currentNode))
          entries.delete(null);
      }
    }
    active = undefined;
    notify();
  }

  return {
    subscribe(listener: () => void) {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    version: () => revision,
    read: (name: Target) => entries.get(name),
    task: () => active,
    start,
    cancel,
    clearRoute() {
      if (active?.target === null) {
        cancel();
        active = undefined;
      }
      entries.delete(null);
      notify();
    },
    restore(state: TestSession) {
      if (active && !active.restored) return false;
      const task = state.running?.[0];
      if (!active && !task && !state.bandwidth && !entries.size) return false;
      const stopping = active?.id === task?.requestId && Boolean(active?.stopping);
      active = task
        ? {
            id: task.requestId,
            target: task.target || null,
            started: performance.now() - Math.max(0, Date.now() - task.startedAt),
            stopping,
            restored: true
          }
        : undefined;
      entries.clear();
      for (const [key, reading] of Object.entries(state.bandwidth ?? {})) entries.set(key || null, reading);
      notify();
      return !!task;
    },
    reset(detach = false) {
      if (!detach) cancel();
      active = undefined;
      entries.clear();
      notify();
    }
  };
}

type BandwidthStore = ReturnType<typeof createResults>;
const BandwidthContext = createContext<{ store: BandwidthStore; currentNode: Target } | null>(null);

function useBandwidthLifecycle(store: BandwidthStore, scope: string, epochs?: TestEpochs) {
  const shared = epochs !== undefined;
  const { testEpoch, routeEpoch } = epochs ?? {};
  useLayoutEffect(() => {
    const reset = () => store.reset();
    const detach = shared && !!window.youyu?.getTestSession;
    if (!detach) window.addEventListener('pagehide', reset);
    return () => {
      window.removeEventListener('pagehide', reset);
      store.reset(detach);
    };
  }, [scope, store, shared]);
  useLayoutEffect(() => {
    if (shared) return followTestSession('bandwidth', store.restore, { testEpoch, routeEpoch }, store.version);
  }, [scope, store, shared, testEpoch, routeEpoch]);
}

export function BandwidthResults({ snapshot, children }: { snapshot: AppSnapshot; children: ReactNode }) {
  const [store] = useState(createResults);
  useBandwidthLifecycle(store, nodeScope(snapshot), snapshot.status === 'running' ? snapshot : undefined);
  const route = routeScope(snapshot);
  const lastRoute = useRef(route);
  useLayoutEffect(() => {
    if (route !== lastRoute.current) store.clearRoute();
    lastRoute.current = route;
  }, [route, store]);
  const currentNode = snapshot.strategy === 'manual' && snapshot.mode !== 'direct' ? snapshot.currentNode : null;
  const context = useMemo(() => ({ store, currentNode }), [store, currentNode]);
  return <BandwidthContext.Provider value={context}>{children}</BandwidthContext.Provider>;
}

function formatMbps(mbps: number) {
  if (mbps < 0.1) return '<0.1 Mbps';
  const gigabit = Math.round(mbps) >= 1000;
  const value = gigabit ? mbps / 1000 : mbps;
  return value.toFixed(Math.round(value) >= 100 ? 0 : 1) + (gigabit ? ' Gbps' : ' Mbps');
}

function Elapsed({ started }: { started: number }) {
  const [elapsed, setElapsed] = useState(() => performance.now() - started);
  useEffect(() => {
    const timer = window.setInterval(() => setElapsed(performance.now() - started), 200);
    return () => window.clearInterval(timer);
  }, [started]);
  return <span aria-hidden="true">{(elapsed / 1000).toFixed(1)}s</span>;
}

function BandwidthIcon({ testing }: { testing: boolean }) {
  return (
    <svg
      className="node-metric-icon"
      viewBox="0 0 18 18"
      width="16"
      height="16"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.5"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      {testing ? (
        <>
          <circle cx="9" cy="9" r="7" opacity=".25" />
          <path className="bw-sweep" d="M9 2a7 7 0 0 1 7 7" />
          <rect x="6.5" y="6.5" width="5" height="5" rx="1" fill="currentColor" stroke="none" />
        </>
      ) : (
        <>
          <path d="M3.3 14a7 7 0 1 1 11.4 0M4.1 5.1l1 1M9 3v1.4M3 10h1.5M13.5 10H15" />
          <path d="M9 10.7l3.5-4.4" />
          <circle cx="9" cy="10.7" r="1.45" fill="currentColor" stroke="none" />
        </>
      )}
    </svg>
  );
}

export function CurrentBandwidth({ snapshot, iconOnly }: { snapshot: AppSnapshot; iconOnly?: boolean }) {
  const results = useContext(BandwidthContext);
  const button = <NodeBandwidth nodeName={null} disabled={snapshot.status !== 'running'} iconOnly={iconOnly} />;
  return results ? button : <BandwidthResults snapshot={snapshot}>{button}</BandwidthResults>;
}

type ButtonProps = {
  nodeName: Target;
  disabled: boolean;
  iconOnly?: boolean;
  historical?: { mbps: number; time: string };
};

export function NodeBandwidth(props: ButtonProps) {
  const context = useContext(BandwidthContext);
  return context ? <BandwidthButton {...context} {...props} /> : <StandaloneButton {...props} />;
}

function StandaloneButton(props: ButtonProps) {
  const [store] = useState(createResults);
  useBandwidthLifecycle(store, props.nodeName ?? '');
  return <BandwidthButton {...props} store={store} currentNode={null} />;
}

const budget = '最多下载 10 MB 正文，建连和 TLS 另有开销';

function BandwidthButton({
  nodeName,
  disabled,
  iconOnly,
  historical,
  store,
  currentNode
}: ButtonProps & { store: BandwidthStore; currentNode: Target }) {
  useSyncExternalStore(store.subscribe, store.version, store.version);
  const task = store.task();
  const currentError = nodeName && nodeName === currentNode ? store.read(null) : undefined;
  const entry: Reading | undefined = historical
    ? { nodeName: nodeName ?? '', mbps: historical.mbps }
    : currentError?.error && !currentError.nodeName
      ? currentError
      : (store.read(nodeName) ?? (nodeName === null ? store.read(currentNode) : undefined));
  const current = nodeName === null;
  const testing = !!task && (current || nodeName === task.target || (task.target === null && nodeName === currentNode));
  let title = current ? '测试当前线路下载带宽' : '测试带宽';
  let label = `测试 ${nodeName ?? '当前线路'} 带宽`;
  let reading = '';
  let tone = '';
  if (testing) {
    tone = 'is-testing';
    title = `取消 ${task.target ?? '当前线路'} 带宽测速`;
    label = title;
  } else if (entry?.error) {
    tone = 'is-failed';
    reading = entry.error.includes('启动') ? '未启动' : '失败';
    title = `测试带宽（${entry.error}）`;
    label += '，' + reading;
  } else if (entry?.mbps) {
    const route = entry.nodeName === 'DIRECT' ? '直连' : entry.nodeName;
    tone = entry.mbps >= 20 ? 'is-fast' : 'is-measured';
    reading = formatMbps(entry.mbps);
    title = [route, reading, entry.shortSample && '采样较短，仅供参考', '点击重测'].filter(Boolean).join('，');
    label += `，当前 ${reading}` + (current ? '，' + route : '');
  }
  if (historical) title = `历史带宽 ${reading}，${historical.time}`;
  const unavailable = disabled || !!task || typeof window === 'undefined' || !window.youyu?.testNodeBandwidth;
  const value = testing ? (
    task.stopping ? (
      '取消中'
    ) : (
      <>
        {!iconOnly && '取消 '}
        <Elapsed started={task.started} />
      </>
    )
  ) : (
    reading
  );
  const showText = current ? !iconOnly : Boolean(testing || reading);
  const button = (
    <button
      type="button"
      className={[
        current ? 'secondary-button current-bandwidth' : 'mac-node-bw node-metric-btn node-bw-btn',
        tone,
        (testing || reading) && 'has-reading',
        !current && !showText && 'is-icon-compact'
      ]
        .filter(Boolean)
        .join(' ')}
      disabled={testing ? task.stopping : unavailable}
      aria-label={historical ? `${nodeName} ${title}` : label}
      aria-busy={testing || undefined}
      title={testing || historical ? title : title + '，' + budget}
      onClick={() => (testing ? store.cancel() : void store.start(nodeName, currentNode))}
    >
      <BandwidthIcon testing={testing} />
      {showText && (
        <span className="node-metric-value">
          {!current && !testing && entry?.mbps ? (
            <>
              {reading.slice(0, -4)}
              <span className="node-metric-unit">{reading.slice(-4)}</span>
            </>
          ) : (
            value || '测带宽'
          )}
        </span>
      )}
      {historical && <span className="node-metric-time">{historical.time}</span>}
    </button>
  );
  if (!iconOnly) return button;
  return (
    <span className="bandwidth-indicator">
      <span role="status">{value}</span>
      {button}
    </span>
  );
}
