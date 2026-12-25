import { useEffect, useState } from 'react';
import type { RateSample } from '../../shared/ipc';

export const RATE_WINDOW_MS = 60_000;
export const RATE_GAP_MS = 3500;

const empty = { samples: [] as RateSample[], now: 0 };

export function useThroughput(running: boolean) {
  const [chart, setChart] = useState(empty);
  useEffect(() => {
    const read = window.youyu?.getThroughput;
    if (!running || !read) {
      setChart(empty);
      return;
    }
    let epoch = 0;
    let timer: number | undefined;
    const publish = (rates?: RateSample[]) => {
      const now = Date.now();
      setChart((current) => {
        const samples = (rates ?? current.samples).filter((s) => s.at > now - RATE_WINDOW_MS && s.at <= now + 500);
        return samples.length ? { samples, now } : empty;
      });
    };
    const resume = () => {
      window.clearInterval(timer);
      const token = ++epoch;
      if (document.hidden) return;
      let pending = false;
      const poll = async () => {
        if (pending) {
          publish();
          return;
        }
        pending = true;
        let rates: RateSample[] | undefined;
        try {
          rates = await read();
        } catch {
          // Age the last good window. The core can fill it back in on the next read.
        }
        pending = false;
        if (token === epoch && !document.hidden) publish(rates);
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
  }, [running]);
  return chart;
}
