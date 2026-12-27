import { availableParallelism } from 'node:os';

export async function runPool(factories, ci, cpus = availableParallelism()) {
  const limit = Math.max(1, ci ? Math.min(3, cpus) : cpus);
  const queue = [...factories];
  const out = [];
  const workers = Array.from({ length: Math.min(limit, queue.length) }, async () => {
    while (queue.length > 0) {
      const next = queue.shift();
      if (next) out.push(await next());
    }
  });
  await Promise.all(workers);
  return out;
}
