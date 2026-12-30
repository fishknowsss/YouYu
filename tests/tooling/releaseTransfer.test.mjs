import { it, expect } from 'vitest';
import { mkdtemp, rm, readFile, readdir } from 'node:fs/promises';
import { join } from 'node:path';
import { tmpdir } from 'node:os';
import { transfer } from '../../scripts/release-transfer.mjs';
import { hash } from '../../scripts/patch-set.mjs';
import { ready } from '../../scripts/ready-delivery.mjs';

it('resumes the exact missing archive ranges and rejects length-preserving corruption', async () => {
  const cache = await mkdtemp(join(tmpdir(), 'release-transfer-'));
  try {
    const bytes = Buffer.alloc(2500000, 42);
    const record = { id: 1, digest: 'sha256:' + hash(bytes), size_in_bytes: bytes.length, expired: false };
    const range = async (_, start, end) => bytes.subarray(start, end + 1);
    await expect(
      transfer(record, cache, async (id, start, end) => (start === 0 ? Buffer.alloc(0) : range(id, start, end)))
    ).rejects.toThrow('区间');
    const starts = [];
    const result = await transfer(record, cache, async (id, start, end) => {
      starts.push(start);
      return range(id, start, end);
    });
    expect(starts).toEqual([0]);
    expect((await readFile(result.zip)).equals(bytes)).toBe(true);
    await expect(
      transfer({ ...record, id: 2 }, cache, async (_, start, end) => Buffer.alloc(end - start + 1))
    ).rejects.toThrow('摘要');
    expect(await readdir(cache)).toHaveLength(1);
    await expect(transfer({ ...record, expired: true }, cache, range)).rejects.toThrow('元数据');
  } finally {
    await rm(cache, { recursive: true, force: true });
  }
});
it('never treats a stale deployment as a ready channel', async () => {
  let count = 0;
  await expect(
    ready(
      async () => {
        count++;
        throw new Error('stale');
      },
      async () => {}
    )
  ).rejects.toThrow('stale');
  expect(count).toBe(5);
});
