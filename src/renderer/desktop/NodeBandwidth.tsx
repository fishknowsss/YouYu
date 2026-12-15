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
  if (mbps >= 100) return `${Math.round(mbps)}M`;
  if (mbps >= 0.1) return `${mbps.toFixed(1)}M`;
  return '<0.1M';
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

  let label = '带宽';
  let tone = '';
  let title = `测试 ${nodeName} 真实下载带宽（约 4 秒）`;
  if (entry.testing) {
    label = '测速中';
    tone = 'is-testing';
    title = `正在测试 ${nodeName} 下载带宽`;
  } else if (typeof entry.mbps === 'number') {
    label = formatMbps(entry.mbps);
    tone = entry.mbps >= 20 ? 'is-fast' : 'is-measured';
    title = `${nodeName} 实测 ${entry.mbps.toFixed(2)} Mbps，点击重测`;
  } else if (entry.error) {
    label = entry.error.includes('启动') ? '未启动' : '失败';
    tone = 'is-failed';
    title = `${nodeName} 带宽测试失败：${entry.error}`;
  }

  return (
    <button
      type="button"
      className={`mac-node-bw ${tone}`.trim()}
      disabled={disabled || entry.testing}
      aria-label={`${nodeName} 带宽测试`}
      title={title}
      onClick={() => void runProbe()}
    >
      {label}
    </button>
  );
}
