import { useSyncExternalStore } from 'react';

export type NodeBandwidthResult = {
  nodeName: string;
  bytes: number;
  durationMs: number;
  bytesPerSecond: number;
  mbps: number;
  error?: string;
};

type BandwidthEntry = {
  testing: boolean;
  mbps?: number;
  error?: string;
};

type BandwidthApi = {
  testNodeBandwidth?: (nodeName: string, durationSec?: number) => Promise<NodeBandwidthResult>;
};

const entries = new Map<string, BandwidthEntry>();
const listeners = new Set<() => void>();
const emptyEntry: BandwidthEntry = { testing: false };

function emit() {
  listeners.forEach((fn) => fn());
}

function subscribe(fn: () => void) {
  listeners.add(fn);
  return () => {
    listeners.delete(fn);
  };
}

function getEntry(nodeName: string): BandwidthEntry {
  return entries.get(nodeName) ?? emptyEntry;
}

function formatMbps(mbps: number): string {
  if (mbps >= 100) return `${Math.round(mbps)}M`;
  if (mbps >= 10) return `${mbps.toFixed(1)}M`;
  if (mbps >= 0.1) return `${mbps.toFixed(1)}M`;
  return '<0.1M';
}

export function NodeBandwidth({ nodeName, disabled }: { nodeName: string; disabled: boolean }) {
  const entry = useSyncExternalStore(
    subscribe,
    () => getEntry(nodeName),
    () => emptyEntry
  );

  async function runProbe() {
    const api = window.youyu as (typeof window.youyu & BandwidthApi) | undefined;
    if (!api?.testNodeBandwidth || disabled || entry.testing) return;
    entries.set(nodeName, { testing: true });
    emit();
    try {
      const res = await api.testNodeBandwidth(nodeName, 4);
      if (res?.error) {
        entries.set(nodeName, { testing: false, error: res.error });
      } else if (typeof res?.mbps === 'number' && Number.isFinite(res.mbps) && res.mbps > 0) {
        entries.set(nodeName, { testing: false, mbps: res.mbps });
      } else {
        entries.set(nodeName, { testing: false, error: '无有效速率' });
      }
    } catch (error) {
      entries.set(nodeName, {
        testing: false,
        error: error instanceof Error ? error.message : '测速失败'
      });
    }
    emit();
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
