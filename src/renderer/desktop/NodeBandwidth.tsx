import { createContext, useCallback, useContext, useMemo, useSyncExternalStore, type ReactNode } from 'react';

type BandwidthEntry = {
  testing: boolean;
  mbps?: number;
  error?: string;
};

const emptyEntry: BandwidthEntry = { testing: false };

function createResults(revision = 0, source = '') {
  const entries = new Map<string, BandwidthEntry>();
  // A node name identifies a single keyed row in the main window.
  const listeners = new Map<string, () => void>();
  return {
    revision,
    source,
    get: (name: string) => entries.get(name) ?? emptyEntry,
    set(name: string, value: BandwidthEntry) {
      entries.set(name, value);
      listeners.get(name)?.();
    },
    subscribe(name: string, notify: () => void) {
      listeners.set(name, notify);
      return () => {
        if (listeners.get(name) === notify) listeners.delete(name);
      };
    }
  };
}

const BandwidthContext = createContext(createResults());

export function BandwidthResults({
  revision,
  source,
  children
}: {
  revision?: number;
  source?: string;
  children: ReactNode;
}) {
  // Survive navigation and filtering. Late replies stay with the old subscription.
  const results = useMemo(() => createResults(revision, source), [revision, source]);
  return <BandwidthContext.Provider value={results}>{children}</BandwidthContext.Provider>;
}

function formatMbps(mbps: number): string {
  if (mbps >= 100) return `${Math.round(mbps)} Mbps`;
  if (mbps >= 0.1) return `${mbps.toFixed(1)} Mbps`;
  return '<0.1 Mbps';
}

export function NodeBandwidth({ nodeName, disabled }: { nodeName: string; disabled: boolean }) {
  const results = useContext(BandwidthContext);
  const subscribe = useCallback((notify: () => void) => results.subscribe(nodeName, notify), [results, nodeName]);
  const entry = useSyncExternalStore(
    subscribe,
    () => results.get(nodeName),
    () => emptyEntry
  );

  async function runProbe() {
    const api = window.youyu;
    if (!api?.testNodeBandwidth || disabled || results.get(nodeName).testing) return;
    results.set(nodeName, { testing: true });
    try {
      const res = await api.testNodeBandwidth(nodeName, 4);
      if (res?.error) {
        results.set(nodeName, { testing: false, error: res.error });
      } else if (typeof res?.mbps === 'number' && Number.isFinite(res.mbps) && res.mbps > 0) {
        results.set(nodeName, { testing: false, mbps: res.mbps });
      } else {
        results.set(nodeName, { testing: false, error: '无有效速率' });
      }
    } catch (error) {
      results.set(nodeName, {
        testing: false,
        error: error instanceof Error ? error.message : '测速失败'
      });
    }
  }

  let reading = '';
  let tone = '';
  let title = '测试带宽';
  let ariaLabel = `测试 ${nodeName} 带宽`;
  if (entry.testing) {
    tone = 'is-testing';
    ariaLabel = `正在测试 ${nodeName} 带宽`;
  } else if (typeof entry.mbps === 'number') {
    reading = formatMbps(entry.mbps);
    tone = entry.mbps >= 20 ? 'is-fast' : 'is-measured';
    ariaLabel = `测试 ${nodeName} 带宽，当前 ${reading}`;
  } else if (entry.error) {
    reading = entry.error.includes('启动') ? '未启动' : '失败';
    tone = 'is-failed';
    title = `测试带宽（${entry.error}）`;
    ariaLabel = `测试 ${nodeName} 带宽，${reading}`;
  }

  const className = ['mac-node-bw', 'node-metric-btn', 'node-bw-btn', tone, reading ? 'has-reading' : '']
    .filter(Boolean)
    .join(' ');

  return (
    <button
      type="button"
      className={className}
      disabled={disabled || entry.testing}
      aria-label={ariaLabel}
      aria-busy={entry.testing || undefined}
      title={title}
      onClick={() => void runProbe()}
    >
      {entry.testing ? (
        <svg
          className="node-metric-icon node-metric-spinner"
          viewBox="0 0 16 16"
          width="14"
          height="14"
          fill="none"
          aria-hidden="true"
        >
          <circle cx="8" cy="8" r="5.2" stroke="currentColor" strokeWidth="1.5" opacity="0.24" />
          <path d="M8 2.8a5.2 5.2 0 0 1 5.2 5.2" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
        </svg>
      ) : (
        <svg
          className="node-metric-icon"
          viewBox="0 0 16 16"
          width="14"
          height="14"
          fill="none"
          stroke="currentColor"
          strokeWidth="1.5"
          strokeLinecap="round"
          strokeLinejoin="round"
          aria-hidden="true"
        >
          <path d="M8 2.2v7.3M5 6.8l3 3 3-3M2.8 11.4v1.1a1 1 0 0 0 1 1h8.4a1 1 0 0 0 1-1v-1.1" />
        </svg>
      )}
      {reading && <span className="node-metric-value">{reading}</span>}
    </button>
  );
}
