import { useEffect, useState } from 'react';
import type { RuntimeStats } from '../../shared/ipc';
import type { RateSample } from '../components/HomeNetworkOverview';

export type ThroughputBuffer = { samples: RateSample[] };

export function nextRateSample(prev: RuntimeStats, next: RuntimeStats): RateSample | undefined {
  const at = next.sampledAt;
  if (!at || !prev.sampledAt) return;
  const elapsed = at - prev.sampledAt;
  const down = next.downloadTotal - prev.downloadTotal;
  const up = next.uploadTotal - prev.uploadTotal;
  if (elapsed < 200 || elapsed > 3500 || down < 0 || up < 0) return;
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
    let active = true;
    let epoch = 0;
    let timer: number | undefined;
    let prev: RuntimeStats | undefined;
    let history = buffer?.samples ?? [];
    const publish = (now: number, point?: RateSample) => {
      history = history.filter((sample) => sample.at > now - 60000 && sample.at <= now);
      if (point) history.push(point);
      if (buffer) buffer.samples = history;
      setChart({ samples: history, now });
    };
    const poll = async (token: number) => {
      if (!active || document.hidden || token !== epoch) return;
      try {
        const next = await read();
        if (!active || document.hidden || token !== epoch) return;
        const point = prev && nextRateSample(prev, next);
        if (prev && (next.downloadTotal < prev.downloadTotal || next.uploadTotal < prev.uploadTotal)) history = [];
        prev = next;
        publish(next.sampledAt ?? Date.now(), point);
      } catch {
        if (!active || token !== epoch) return;
        prev = undefined;
        publish(Date.now());
      }
      if (active && !document.hidden && token === epoch) timer = window.setTimeout(() => void poll(token), 1000);
    };
    const resume = () => {
      window.clearTimeout(timer);
      prev = undefined;
      epoch++;
      if (!document.hidden) {
        publish(Date.now());
        void poll(epoch);
      }
    };
    document.addEventListener('visibilitychange', resume);
    resume();
    return () => {
      active = false;
      window.clearTimeout(timer);
      document.removeEventListener('visibilitychange', resume);
    };
  }, [running, buffer]);
  return chart;
}
