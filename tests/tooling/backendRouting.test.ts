import { existsSync } from 'node:fs';
import { readFile } from 'node:fs/promises';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

describe('cloud traffic service retirement', () => {
  it('retires live cloud routing, freezes the archived worker, and keeps no active cron or deploy workflow', async () => {
    const [endpoint, archivedWrangler] = await Promise.all([
      readFile(resolve('resources/traffic-api-url.txt'), 'utf8'),
      readFile(resolve('docs/archive/cloudflare-youyu-traffic/wrangler.toml.archived'), 'utf8')
    ]);

    expect(endpoint).not.toMatch(/https?:\/\//i);
    expect(existsSync(resolve('cloudflare/youyu-traffic'))).toBe(false);
    expect(existsSync(resolve('.github/workflows/deploy-worker.yml'))).toBe(false);
    expect(archivedWrangler).not.toMatch(/^\s*crons\s*=/m);
    expect(archivedWrangler).not.toMatch(/^\s*\[\[routes\]\]/m);
  });
});
