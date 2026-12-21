import assert from 'node:assert/strict';
import test from 'node:test';
import worker, { parseReleaseAssetPath } from '../src/index.ts';

test('parseReleaseAssetPath allows only official YouYu release assets', () => {
  assert.deepEqual(parseReleaseAssetPath('/v2.0.4/YouYu-2.0.4-arm64.dmg'), {
    tag: 'v2.0.4',
    filename: 'YouYu-2.0.4-arm64.dmg',
    key: 'v2.0.4/YouYu-2.0.4-arm64.dmg'
  });
  assert.deepEqual(parseReleaseAssetPath('/v2.0.4/YouYu-2.0.4-x64.exe'), {
    tag: 'v2.0.4',
    filename: 'YouYu-2.0.4-x64.exe',
    key: 'v2.0.4/YouYu-2.0.4-x64.exe'
  });
  assert.equal(parseReleaseAssetPath('/v2.0.4/../../etc/passwd'), null);
  assert.equal(parseReleaseAssetPath('/v2.0.4/other-file.zip'), null);
  assert.equal(parseReleaseAssetPath('/main/README.md'), null);
});

test('worker rejects unsupported methods and arbitrary paths', async () => {
  const ctx = { waitUntil() {}, passThroughOnException() {} };
  const postRes = await worker.fetch(
    new Request('https://dl.fishknowsss.com/v2.0.4/YouYu-2.0.4-arm64.dmg', { method: 'POST' }),
    {},
    ctx
  );
  assert.equal(postRes.status, 405);

  const missingRes = await worker.fetch(new Request('https://dl.fishknowsss.com/arbitrary.zip'), {}, ctx);
  assert.equal(missingRes.status, 404);

  const healthRes = await worker.fetch(new Request('https://dl.fishknowsss.com/health'), {}, ctx);
  assert.equal(healthRes.status, 200);
});
