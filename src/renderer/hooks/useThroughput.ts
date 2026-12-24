import { useEffect, useState } from 'react';
import type { RuntimeStats } from '../../shared/ipc';

export const RATE_WINDOW_MS = 60_000;
export const RATE_GAP_MS = 3500;
export type RateSample = { at: number; down: number; up: number; breakBefore?: boolean };
export type ThroughputBuffer = { samples: RateSample[]; counters?: RuntimeStats };

export function nextRateSample(prev: RuntimeStats, next: RuntimeStats): RateSample | undefined {
  const at = next.sampledAt;
  if (!at || !prev.sampledAt) return;
  const elapsed = at - prev.sampledAt;
  const down = next.downloadTotal - prev.downloadTotal;
  const up = next.uploadTotal - prev.uploadTotal;
  if (elapsed < 200 || elapsed > RATE_GAP_MS || down < 0 || up < 0 || !Number.isFinite(down + up)) return;
  return { at, down: (down * 1000) / elapsed, up: (up * 1000) / elapsed };
}

export function useThroughput(running: boolean, buffer?: ThroughputBuffer) {
  const [chart, setChart] = useState<{ samples: RateSample[]; now: number }>({ samples: [], now: 0 });
  useEffect(() => {
    const read = window.youyu?.getThroughput;
    if (!running || !read) {
      setChart({ samples: [], now: 0 });
      return;
    }
    let epoch = 0;
    let timer: number | undefined;
    let history = buffer?.samples ?? [];
    let counters = buffer?.counters;
    const publish = (point?: RateSample) => {
      const now = Date.now();
      history = history.filter((sample) => sample.at > now - RATE_WINDOW_MS && sample.at <= now);
      if (point) history.push(point);
      if (buffer) {
        buffer.samples = history;
        buffer.counters = counters;
      }
      const samples = history;
      setChart((current) => (samples.length || current.samples.length ? { samples, now } : current));
    };
    const resume = () => {
      window.clearInterval(timer);
      const token = ++epoch;
      if (document.hidden) return;
      let pending = false;
      let prev: RuntimeStats | undefined;
      let gap = true;
      const poll = async () => {
        if (pending) {
          publish();
          return;
        }
        pending = true;
        let next: RuntimeStats | undefined;
        try {
          next = await read();
        } catch {
          next = undefined;
        }
        pending = false;
        if (token !== epoch || document.hidden) return;
        const now = Date.now();
        if (!next?.sampledAt || next.sampledAt > now || now - next.sampledAt > RATE_GAP_MS) {
          prev = undefined;
          publish();
          return;
        }
        if (counters && (next.downloadTotal < counters.downloadTotal || next.uploadTotal < counters.uploadTotal)) {
          history = [];
        }
        const point = prev && nextRateSample(prev, next);
        if (point && gap && history.length) point.breakBefore = true;
        gap = !point;
        prev = counters = next;
        publish(point);
      };
      publish();
      void poll();
      timer = window.setInterval(poll, 1000);
    };
    document.addEventListener('visibilitychange', resume);
    resume();
    return () => {
      epoch++;
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', resume);
    };
  }, [running, buffer]);
  return chart;
}
