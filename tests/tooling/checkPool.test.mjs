import { it, expect } from 'vitest';
import { runPool } from '../../scripts/check-pool.mjs';

it.each([
  [1, 1],
  [2, 2],
  [64, 3]
])('bounds CI tasks on %i CPUs without dropping failures', async (cpus, expected) => {
  let active = 0,
    peak = 0;
  const tasks = Array.from({ length: 20 }, (_, id) => async () => {
    peak = Math.max(peak, ++active);
    await Promise.resolve();
    active--;
    return { id, ok: id !== 4 };
  });
  const results = await runPool(tasks, true, cpus);
  expect(peak).toBe(expected);
  expect(new Set(results.map((r) => r.id)).size).toBe(tasks.length);
  expect(results.filter((r) => !r.ok)).toEqual([{ id: 4, ok: false }]);
});
