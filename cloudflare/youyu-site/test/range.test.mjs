import assert from 'node:assert/strict';
import test from 'node:test';
import { deltaFile } from '../../../scripts/update-deltas.mjs';
import site from '../index.mjs';

const assetUrl = (size) => 'https://example.test/updates/' + deltaFile({ sha256: 'a'.repeat(64), size });
const url = assetUrl(10);
function request(range, asset, path = url) {
  const headers = range ? { Range: 'bytes=' + range } : {};
  return site.fetch(new Request(path, { headers }), { ASSETS: { fetch: () => asset } });
}

test('resume published binary patches at every offset across chunk boundaries', async () => {
  const bytes = Uint8Array.from({ length: 37 }, (_, i) => (i * 137) & 255);
  for (const width of [1, 7, bytes.length]) {
    for (let offset = 0; offset < bytes.length; offset++) {
      let sent = 0;
      const asset = new Response(
        new ReadableStream({
          pull(controller) {
            controller.enqueue(bytes.subarray(sent, sent + width));
            sent += width;
            if (sent >= bytes.length) controller.close();
          }
        }),
        { headers: { 'content-length': String(bytes.length) } }
      );
      const res = await request(offset + '-', asset, assetUrl(bytes.length));
      assert.equal(res.status, 206);
      assert.equal(res.headers.get('content-range'), `bytes ${offset}-${bytes.length - 1}/${bytes.length}`);
      assert.deepEqual(new Uint8Array(await res.arrayBuffer()), bytes.subarray(offset));
    }
  }
});

test('reject encoded or differently sized representations before serving a partial patch', async () => {
  for (const headers of [{ 'content-length': '11' }, { 'content-encoding': 'gzip' }]) {
    const res = await request('3-', new Response('0123456789', { headers }));
    assert.equal(res.status, 502);
    assert.equal(res.headers.has('content-range'), false);
  }
});

test('serve only requested bytes when the static binding ignores Range and omits length', async () => {
  for (const [range, expected] of [
    ['3-', '3456789'],
    ['2-4', '234'],
    ['7-20', '789'],
    ['0-0', '0']
  ]) {
    let canceled = false;
    const body = new ReadableStream({
      start(c) {
        for (const part of ['01', '234', '5', '6789']) c.enqueue(new TextEncoder().encode(part));
      },
      cancel() {
        canceled = true;
      }
    });
    const response = await request(range, new Response(body));
    assert.equal(response.status, 206);
    assert.equal(response.headers.get('content-range'), 'bytes ' + expected.at(0) + '-' + expected.at(-1) + '/10');
    assert.equal(response.headers.get('cache-control'), 'no-store');
    assert.equal(await response.text(), expected);
    assert.equal(canceled, true);
  }
});

test('preserve ordinary assets, reject unavailable ranges and never serve truncated content as complete', async () => {
  const original = new Response('0123456789');
  assert.equal(await request('', original), original);
  assert.equal(await request('5-', original, 'https://example.test/index.html'), original);
  const missing = new Response(null, { status: 404 });
  assert.equal(await request('5-', missing), missing);
  for (const range of ['10-', '6-3']) {
    const response = await request(range, new Response('0123456789'));
    assert.equal(response.status, 416);
    assert.equal(response.headers.get('content-range'), 'bytes */10');
  }
  const response = await request('3-', new Response('012345'));
  await assert.rejects(response.text(), /Incomplete/);
});

test('identify the serving deployment on complete, resumed and missing updates without caching errors', async () => {
  for (const code of [200, 206, 404]) {
    const result = await site.fetch(new Request(url, { headers: code === 206 ? { Range: 'bytes=5-' } : {} }), {
      VERSION: { id: 'deployment-id' },
      ASSETS: {
        fetch: () =>
          new Response('0123456789', { status: code === 404 ? 404 : 200, headers: { 'Cache-Control': 'public' } })
      }
    });
    assert.equal(result.status, code);
    assert.equal(result.headers.get('X-YouYu-Version'), 'deployment-id');
    assert.equal(result.headers.get('Cache-Control'), code === 200 ? 'public' : 'no-store');
    assert.equal(await result.text(), code === 206 ? '56789' : '0123456789');
  }
});
