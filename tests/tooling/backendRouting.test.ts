import { readFile } from 'node:fs/promises';
import { resolve } from 'node:path';
import { describe, expect, it } from 'vitest';

describe('traffic backend routing', () => {
  it('packages the production Custom Domain, disables workers.dev, and enables observability', async () => {
    const [endpoint, wranglerConfig] = await Promise.all([
      readFile(resolve('resources/traffic-api-url.txt'), 'utf8'),
      readFile(resolve('cloudflare/youyu-traffic/wrangler.toml'), 'utf8')
    ]);

    expect(endpoint.trim()).toBe('https://youyu-api.fishknowsss.com');
    expect(wranglerConfig).toMatch(/^workers_dev\s*=\s*false$/m);
    expect(wranglerConfig).toMatch(/^preview_urls\s*=\s*false$/m);
    expect(wranglerConfig).toMatch(/^\[observability\][\s\S]*?^enabled\s*=\s*true$/m);
    expect(wranglerConfig).toMatch(
      /\[\[routes\]\][\s\S]*?^pattern\s*=\s*"youyu-api\.fishknowsss\.com"$[\s\S]*?^custom_domain\s*=\s*true$/m
    );
  });
});
