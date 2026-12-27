import assert from 'node:assert/strict';
import test from 'node:test';
import site from '../index.mjs';

const url = 'https://example.test/updates/' + 'a'.repeat(64) + '-10.yyd';
function request(range, asset, path = url) {
  const headers = range ? { Range: 'bytes=' + range } : {};
  return site.fetch(new Request(path, { headers }), { ASSETS: { fetch: () => asset } });
}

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
