import { appendFileSync, existsSync, readFileSync } from 'node:fs';
import { join } from 'node:path';

const budget = 20 * 60 * 1000;

// Elapsed is wall time across invocations and monotonic within each one.
// Queuing, retries and parallel tasks are never summed as serial work.
export function releaseClock(directory) {
  const file = join(directory, 'timing.jsonl');
  const history = existsSync(file)
    ? readFileSync(file, 'utf8')
        .trim()
        .split('\n')
        .filter(Boolean)
        .map((line) => JSON.parse(line))
    : [];
  const start = Date.now(),
    base = performance.now();
  let origin = history.reduce((v, r) => Math.min(v, r.origin), start);
  const elapsed = () => Math.round(start - origin + performance.now() - base);
  const active = new Set();
  function mark(name, status, details = {}) {
    const elapsedMs = elapsed();
    appendFileSync(
      file,
      JSON.stringify({ at: new Date().toISOString(), origin, elapsedMs, name, status, ...details }) + '\n'
    );
    console.log(
      '[release]',
      (elapsedMs / 1000).toFixed(1) + 's',
      name,
      status,
      details.ms === undefined ? '' : details.ms + 'ms'
    );
  }
  let warned = history.some((r) => r.status === 'over-budget');
  let timer;
  function warn() {
    if (warned) return;
    warned = true;
    mark('release', 'over-budget', { active: [...active] });
    console.warn('发布已超过 20 分钟，继续执行全部门禁', ...active);
  }
  function include(iso) {
    if (iso) {
      const timestamp = Date.parse(iso);
      if (!Number.isFinite(timestamp)) throw new Error('缺少主干验证起始时间');
      if (timestamp < origin) {
        origin = timestamp;
        mark('validate', 'queue-included');
      }
    }
    clearTimeout(timer);
    if (!warned) timer = setTimeout(warn, Math.max(0, budget - elapsed())).unref();
  }
  async function measure(name, work) {
    const begin = performance.now();
    active.add(name);
    mark(name, 'start');
    let passed = false;
    try {
      const value = await work();
      passed = true;
      return value;
    } finally {
      active.delete(name);
      mark(name, passed ? 'ok' : 'failed', { ms: Math.round(performance.now() - begin) });
    }
  }
  include();
  return {
    include,
    measure,
    close() {
      clearTimeout(timer);
      if (elapsed() >= budget) warn();
      console.log('发布计时记录', file);
    }
  };
}
