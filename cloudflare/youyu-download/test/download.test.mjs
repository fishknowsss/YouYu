import assert from 'node:assert/strict';
import test from 'node:test';
import worker, { parseReleaseAssetPath } from '../src/index.ts';

test('parseReleaseAssetPath allows only official YouYu release assets', () => {
  assert.deepEqual(parseReleaseAssetPath('/v2.0.4/YouYu-2.0.4-arm64.dmg'), {
    upstreamUrl: 'https://github.com/fishknowsss/YouYu/releases/download/v2.0.4/YouYu-2.0.4-arm64.dmg',
    filename: 'YouYu-2.0.4-arm64.dmg',
    mutable: false
  });
  assert.deepEqual(parseReleaseAssetPath('/v2.0.4/YouYu-2.0.4-x64.exe'), {
    upstreamUrl: 'https://github.com/fishknowsss/YouYu/releases/download/v2.0.4/YouYu-2.0.4-x64.exe',
    filename: 'YouYu-2.0.4-x64.exe',
    mutable: false
  });
  assert.deepEqual(parseReleaseAssetPath('/latest/latest-windows-x64.json'), {
    upstreamUrl: 'https://github.com/fishknowsss/YouYu/releases/latest/download/latest-windows-x64.json',
    filename: 'latest-windows-x64.json',
    mutable: true
  });
  assert.equal(parseReleaseAssetPath('/latest/other.json'), null);
  assert.equal(parseReleaseAssetPath('/v2.0.4/../../etc/passwd'), null);
  assert.equal(parseReleaseAssetPath('/v2.0.4/other-file.zip'), null);
  assert.equal(parseReleaseAssetPath('/main/README.md'), null);
});

test('worker rejects unsupported methods and arbitrary paths', async () => {
  const postRes = await worker.fetch(
    new Request('https://dl.fishknowsss.com/v2.0.4/YouYu-2.0.4-arm64.dmg', { method: 'POST' })
  );
  assert.equal(postRes.status, 405);

  const missingRes = await worker.fetch(new Request('https://dl.fishknowsss.com/arbitrary.zip'));
  assert.equal(missingRes.status, 404);

  const healthRes = await worker.fetch(new Request('https://dl.fishknowsss.com/health'));
  assert.equal(healthRes.status, 200);
});
