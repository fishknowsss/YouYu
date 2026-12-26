import { useEffect, useState } from 'react';
import type { RateSample } from '../../shared/ipc';

export const RATE_WINDOW_MS = 60_000;
export const RATE_GAP_MS = 3500;
export const RATE_CLOCK_SKEW_MS = 500;

type ThroughputState = {
  samples: RateSample[];
  now: number;
};

const empty: ThroughputState = { samples: [], now: 0 };

function sameSamples(a: RateSample[], b: RateSample[]): boolean {
  if (a === b) return true;
  if (a.length !== b.length) return false;
  for (let i = 0; i < a.length; i += 1) {
    if (a[i].at !== b[i].at || a[i].down !== b[i].down || a[i].up !== b[i].up) return false;
  }
  return true;
}

export function useThroughput(running: boolean) {
  const [chart, setChart] = useState<ThroughputState>(empty);
  useEffect(() => {
    const read = window.youyu?.getThroughput;
    if (!running || !read) {
      setChart((current) => (current === empty ? current : empty));
      return;
    }
    let epoch = 0;
    let timer: number | undefined;
    const publish = (rates?: RateSample[]) => {
      const now = Date.now();
      setChart((current) => {
        const source = rates ?? current.samples;
        const samples = source.filter((s) => s.at > now - RATE_WINDOW_MS && s.at <= now + RATE_CLOCK_SKEW_MS);
        if (!samples.length) return current === empty ? current : empty;
        const effectiveNow = samples.reduce((max, s) => (s.at > max ? s.at : max), now);
        if (current.now === effectiveNow && sameSamples(current.samples, samples)) return current;
        return { samples, now: effectiveNow };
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
