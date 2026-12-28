import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import {
  downloadOrigin,
  routeDownload,
  parseReleaseAssetPath,
  parseRulesetPath,
  RULESET_MRS_UPSTREAMS,
  RULESET_UPSTREAMS
} from '../src/index.ts';

const worker = { fetch: (request, env) => routeDownload(request, env, downloadOrigin) };

test('only legacy downloads enter the front cache, including requests with Range', async () => {
  const calls = [];
  const cached = {
    fetch(request) {
      calls.push(new URL(request.url).pathname);
      return new Response();
    }
  };
  for (const path of [
    '/v2.4.13/YouYu-2.4.13-x64.exe',
    '/latest/latest-mac-arm64.json',
    '/rulesets/OpenAI.mrs',
    '/updates/bad.yyd',
    '/bad.yyd'
  ]) {
    await routeDownload(
      new Request('https://dl.fishknowsss.com' + path, { headers: { Range: 'bytes=2-' } }),
      {},
      cached
    );
  }
  assert.deepEqual(calls, ['/v2.4.13/YouYu-2.4.13-x64.exe', '/latest/latest-mac-arm64.json', '/rulesets/OpenAI.mrs']);
});

test('wrangler.toml enables Workers Caching so GitHub 302 release binaries cache on dl.fishknowsss.com', () => {
  const config = readFileSync(new URL('../wrangler.toml', import.meta.url), 'utf8');
  assert.match(config, /^\[cache\]\s*\r?\nenabled\s*=\s*true\b/m);
});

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

test('parseRulesetPath strictly whitelists every YouYu yaml and mrs ruleset file', () => {
  assert.equal(Object.keys(RULESET_UPSTREAMS).length, 17);
  assert.equal(Object.keys(RULESET_MRS_UPSTREAMS).length, 21);
  assert.equal(
    parseRulesetPath('/rulesets/AI-Global.mrs').upstreamUrl,
    'https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/category-ai-!cn.mrs'
  );
  assert.equal(
    parseRulesetPath('/rulesets/Media.mrs').upstreamUrl,
    'https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/category-porn.mrs'
  );
  assert.deepEqual(parseRulesetPath('/rulesets/OpenAI.yaml'), {
    upstreamUrl: 'https://raw.githubusercontent.com/blackmatrix7/ios_rule_script/master/rule/Clash/OpenAI/OpenAI.yaml',
    filename: 'OpenAI.yaml',
    subpath: 'OpenAI/OpenAI.yaml'
  });
  assert.deepEqual(parseRulesetPath('/rulesets/China.yaml'), {
    upstreamUrl:
      'https://raw.githubusercontent.com/blackmatrix7/ios_rule_script/master/rule/Clash/China/China_Classical_No_Resolve.yaml',
    filename: 'China.yaml',
    subpath: 'China/China_Classical_No_Resolve.yaml'
  });
  assert.deepEqual(parseRulesetPath('/rulesets/Advertising.yaml'), {
    upstreamUrl:
      'https://raw.githubusercontent.com/blackmatrix7/ios_rule_script/master/rule/Clash/Advertising/Advertising_Classical.yaml',
    filename: 'Advertising.yaml',
    subpath: 'Advertising/Advertising_Classical.yaml'
  });
  assert.deepEqual(parseRulesetPath('/rulesets/OpenAI.mrs'), {
    upstreamUrl: 'https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/openai.mrs',
    filename: 'OpenAI.mrs',
    subpath: 'geosite/openai.mrs'
  });
  assert.deepEqual(parseRulesetPath('/rulesets/China-IP.mrs'), {
    upstreamUrl: 'https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geoip/cn.mrs',
    filename: 'China-IP.mrs',
    subpath: 'geoip/cn.mrs'
  });
  assert.deepEqual(parseRulesetPath('/rulesets/Proxy.mrs'), {
    upstreamUrl: 'https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/geolocation-!cn.mrs',
    filename: 'Proxy.mrs',
    subpath: 'geosite/geolocation-!cn.mrs'
  });

  for (const bad of [
    '/rulesets/Unknown.yaml',
    '/rulesets/Unknown.mrs',
    '/rulesets/openai.yaml',
    '/rulesets/openai.mrs',
    '/rulesets/OpenAI/OpenAI.yaml',
    '/rulesets/geosite/openai.mrs',
    '/rulesets/../v2.0.4/SHA256SUMS.txt',
    '/rulesets/..%2fOpenAI.yaml',
    '/rulesets/OpenAI.yaml?token=1',
    '/rulesets/OpenAI.mrs?token=1',
    '/rulesets/__proto__.yaml',
    '/rulesets/__proto__.mrs',
    '/rulesets/constructor.yaml',
    '/rulesets/constructor.mrs',
    '/rulesets/'
  ]) {
    assert.equal(parseRulesetPath(bad), null, `expected null for ${bad}`);
  }
});

test('worker proxies whitelisted yaml and mrs rulesets with edge headers and SWR cache policy', async () => {
  const originalFetch = globalThis.fetch;
  const calls = [];
  globalThis.fetch = async (input, init) => {
    calls.push({ input, init });
    if (String(input).endsWith('.mrs')) {
      return new Response(new Uint8Array([0x4d, 0x52, 0x53, 0x01]), {
        status: 200,
        headers: {
          'content-type': 'application/octet-stream',
          etag: '"mrs123"'
        }
      });
    }
    return new Response('payload:\n  - DOMAIN-SUFFIX,openai.com\n', {
      status: 200,
      headers: {
        'content-type': 'text/plain; charset=utf-8',
        etag: '"abc123"'
      }
    });
  };
  try {
    const res = await worker.fetch(new Request('https://dl.fishknowsss.com/rulesets/OpenAI.yaml'));
    assert.equal(res.status, 200);
    assert.equal(res.headers.get('content-type'), 'text/yaml; charset=utf-8');
    assert.equal(
      res.headers.get('cache-control'),
      'public, max-age=3600, stale-while-revalidate=86400, stale-if-error=604800'
    );
    assert.equal(res.headers.get('x-content-type-options'), 'nosniff');
    assert.equal(res.headers.get('x-youyu-origin'), 'edge');
    assert.equal(res.headers.get('etag'), '"abc123"');
    assert.equal(res.headers.get('content-disposition'), null);
    assert.match(await res.text(), /DOMAIN-SUFFIX,openai\.com/);

    const mrsRes = await worker.fetch(new Request('https://dl.fishknowsss.com/rulesets/China-IP.mrs'));
    assert.equal(mrsRes.status, 200);
    assert.equal(mrsRes.headers.get('content-type'), 'application/octet-stream');
    assert.equal(
      mrsRes.headers.get('cache-control'),
      'public, max-age=3600, stale-while-revalidate=86400, stale-if-error=604800'
    );
    assert.equal(mrsRes.headers.get('x-content-type-options'), 'nosniff');
    assert.equal(mrsRes.headers.get('x-youyu-origin'), 'edge');
    assert.equal(mrsRes.headers.get('etag'), '"mrs123"');
    assert.deepEqual(new Uint8Array(await mrsRes.arrayBuffer()), new Uint8Array([0x4d, 0x52, 0x53, 0x01]));

    assert.equal(calls.length, 2);
    assert.equal(
      calls[0].input,
      'https://raw.githubusercontent.com/blackmatrix7/ios_rule_script/master/rule/Clash/OpenAI/OpenAI.yaml'
    );
    assert.equal(calls[1].input, 'https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geoip/cn.mrs');
    assert.deepEqual(calls[0].init.cf, {
      cacheEverything: true,
      cacheTtlByStatus: {
        '200-299': 3600,
        404: 60,
        '500-599': 0
      }
    });

    const headRes = await worker.fetch(
      new Request('https://dl.fishknowsss.com/rulesets/Proxy.yaml', { method: 'HEAD' })
    );
    assert.equal(headRes.status, 200);
    assert.equal(await headRes.text(), '');
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test('worker rejects ruleset path traversal, query bypass, and unlisted files without upstream fetch', async () => {
  const originalFetch = globalThis.fetch;
  let fetched = 0;
  globalThis.fetch = async () => {
    fetched++;
    return new Response('should not be fetched', { status: 200 });
  };
  try {
    for (const url of [
      'https://dl.fishknowsss.com/rulesets/NotAllowed.yaml',
      'https://dl.fishknowsss.com/rulesets/OpenAI.yaml?bypass=1',
      'https://dl.fishknowsss.com/rulesets/OpenAI.yaml?',
      'https://dl.fishknowsss.com/rulesets/../../etc/passwd',
      'https://dl.fishknowsss.com/rulesets/%2e%2e/OpenAI.yaml',
      'https://dl.fishknowsss.com/rulesets/OpenAI/OpenAI.yaml'
    ]) {
      const res = await worker.fetch(new Request(url));
      assert.equal(res.status, 404, `expected 404 for ${url}`);
      assert.equal(res.headers.get('cache-control'), 'public, max-age=60');
    }
    const rawTraversalRes = await worker.fetch(
      /** @type {Request} */ ({
        method: 'GET',
        url: 'https://dl.fishknowsss.com/rulesets/foo/../OpenAI.yaml',
        headers: new Headers()
      })
    );
    assert.equal(rawTraversalRes.status, 404);
    assert.equal(rawTraversalRes.headers.get('cache-control'), 'public, max-age=60');
    assert.equal(fetched, 0);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test('worker rejects unsupported methods and arbitrary paths', async () => {
  const postRes = await worker.fetch(
    new Request('https://dl.fishknowsss.com/v2.0.4/YouYu-2.0.4-arm64.dmg', { method: 'POST' })
  );
  assert.equal(postRes.status, 405);

  const postRuleset = await worker.fetch(
    new Request('https://dl.fishknowsss.com/rulesets/OpenAI.yaml', { method: 'POST' })
  );
  assert.equal(postRuleset.status, 405);

  const missingRes = await worker.fetch(new Request('https://dl.fishknowsss.com/arbitrary.zip'));
  assert.equal(missingRes.status, 404);

  const healthRes = await worker.fetch(new Request('https://dl.fishknowsss.com/health'));
  assert.equal(healthRes.status, 200);
});

test('worker rejects release asset query strings and raw path normalization bypass without upstream fetch', async () => {
  const originalFetch = globalThis.fetch;
  let fetched = 0;
  globalThis.fetch = async () => {
    fetched++;
    return new Response('should not be fetched', { status: 200 });
  };
  try {
    for (const url of [
      'https://dl.fishknowsss.com/v2.1.1/YouYu-2.1.1-arm64.dmg?bypass=1',
      'https://dl.fishknowsss.com/v2.1.1/YouYu-2.1.1-arm64.dmg?',
      'https://dl.fishknowsss.com/latest/latest-windows-x64.json?v=1',
      'https://dl.fishknowsss.com/v2.1.1/../../etc/passwd'
    ]) {
      const res = await worker.fetch(new Request(url));
      assert.equal(res.status, 404, `expected 404 for ${url}`);
      assert.equal(res.headers.get('cache-control'), 'public, max-age=60');
      assert.equal(res.headers.get('x-content-type-options'), 'nosniff');
    }
    for (const rawUrl of [
      'https://dl.fishknowsss.com/foo/../v2.1.1/SHA256SUMS.txt',
      'https://dl.fishknowsss.com/v2.1.1/%2e%2e/v2.1.1/SHA256SUMS.txt'
    ]) {
      const rawTraversalRes = await worker.fetch(
        /** @type {Request} */ ({
          method: 'GET',
          url: rawUrl,
          headers: new Headers()
        })
      );
      assert.equal(rawTraversalRes.status, 404, `expected 404 for raw ${rawUrl}`);
      assert.equal(rawTraversalRes.headers.get('x-content-type-options'), 'nosniff');
    }
    assert.equal(fetched, 0);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test('worker keeps cacheEverything enabled for immutable release assets with Range and forwards 206/416', async () => {
  const originalFetch = globalThis.fetch;
  const calls = [];
  let mode = '206';
  let bodyCanceled = false;
  globalThis.fetch = async (input, init) => {
    calls.push({ input, init });
    if (mode === '416') {
      const stream = new ReadableStream({
        cancel() {
          bodyCanceled = true;
        }
      });
      return new Response(stream, {
        status: 416,
        headers: { 'content-range': 'bytes */1024' }
      });
    }
    return new Response('part', {
      status: 206,
      headers: {
        'content-range': 'bytes 0-3/1024',
        'content-length': '4',
        etag: '"dmg-etag"'
      }
    });
  };
  try {
    const partialRes = await worker.fetch(
      new Request('https://dl.fishknowsss.com/v2.1.1/YouYu-2.1.1-arm64.dmg', {
        headers: { Range: 'bytes=0-3' }
      })
    );
    assert.equal(partialRes.status, 206);
    assert.equal(partialRes.headers.get('content-range'), 'bytes 0-3/1024');
    assert.equal(partialRes.headers.get('cache-control'), 'public, max-age=31536000, immutable');
    assert.equal(partialRes.headers.get('content-disposition'), 'attachment; filename="YouYu-2.1.1-arm64.dmg"');
    assert.equal(await partialRes.text(), 'part');
    assert.deepEqual(calls[0].init.cf, {
      cacheEverything: true,
      cacheTtlByStatus: {
        '200-299': 31536000,
        404: 60,
        '500-599': 0
      }
    });
    assert.equal(calls[0].init.headers.get('range'), 'bytes=0-3');

    const mutableFeedRes = await worker.fetch(new Request('https://dl.fishknowsss.com/latest/latest-windows-x64.json'));
    assert.equal(mutableFeedRes.status, 206);
    assert.equal(mutableFeedRes.headers.get('cache-control'), 'public, max-age=60, must-revalidate');
    assert.deepEqual(calls[1].init.cf, {
      cacheEverything: true,
      cacheTtlByStatus: {
        '200-299': 60,
        404: 60,
        '500-599': 0
      }
    });

    const mutableRangeRes = await worker.fetch(
      new Request('https://dl.fishknowsss.com/latest/latest-windows-x64.json', {
        headers: { Range: 'bytes=0-3' }
      })
    );
    assert.equal(mutableRangeRes.status, 206);
    assert.equal(mutableRangeRes.headers.get('cache-control'), 'public, max-age=60, must-revalidate');
    assert.equal(calls[2].init.cf, undefined);

    mode = '416';
    const unsatisfiableRes = await worker.fetch(
      new Request('https://dl.fishknowsss.com/v2.1.1/YouYu-2.1.1-arm64.dmg', {
        headers: { Range: 'bytes=2000-3000' }
      })
    );
    assert.equal(unsatisfiableRes.status, 416);
    assert.equal(unsatisfiableRes.headers.get('content-range'), 'bytes */1024');
    assert.equal(unsatisfiableRes.headers.get('cache-control'), 'no-store');
    assert.equal(unsatisfiableRes.headers.get('x-content-type-options'), 'nosniff');
    assert.equal(bodyCanceled, true);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test('worker returns non-cacheable 502 on upstream network errors and unexpected upstream statuses', async () => {
  const originalFetch = globalThis.fetch;
  try {
    globalThis.fetch = async () => {
      throw new Error('upstream reset');
    };
    for (const url of [
      'https://dl.fishknowsss.com/rulesets/OpenAI.yaml',
      'https://dl.fishknowsss.com/rulesets/OpenAI.mrs',
      'https://dl.fishknowsss.com/v2.1.1/SHA256SUMS.txt'
    ]) {
      const res = await worker.fetch(new Request(url));
      assert.equal(res.status, 502, `expected 502 for ${url}`);
      assert.equal(res.headers.get('cache-control'), 'no-store');
      assert.equal(res.headers.get('x-content-type-options'), 'nosniff');
    }

    let canceledCount = 0;
    globalThis.fetch = async () => {
      const stream = new ReadableStream({
        cancel() {
          canceledCount++;
        }
      });
      return new Response(stream, { status: 503 });
    };
    for (const url of [
      'https://dl.fishknowsss.com/rulesets/OpenAI.yaml',
      'https://dl.fishknowsss.com/v2.1.1/SHA256SUMS.txt'
    ]) {
      const res = await worker.fetch(new Request(url));
      assert.equal(res.status, 502, `expected 502 on 503 for ${url}`);
      assert.equal(res.headers.get('cache-control'), 'no-store');
      assert.equal(res.headers.get('x-content-type-options'), 'nosniff');
    }
    assert.equal(canceledCount, 2);

    globalThis.fetch = async () => new Response('missing', { status: 404 });
    for (const url of [
      'https://dl.fishknowsss.com/rulesets/OpenAI.mrs',
      'https://dl.fishknowsss.com/v2.1.1/SHA256SUMS.txt'
    ]) {
      const res = await worker.fetch(new Request(url));
      assert.equal(res.status, 404, `expected 404 for ${url}`);
      assert.equal(res.headers.get('cache-control'), 'public, max-age=60');
      assert.equal(res.headers.get('x-content-type-options'), 'nosniff');
    }
  } finally {
    globalThis.fetch = originalFetch;
  }
});

const patchDigest = '0123456789abcdef'.repeat(4);
const patchPath = '/updates/' + patchDigest + '-10.yyd';
const patchURL = 'https://dl.fishknowsss.com' + patchPath;
const patchEnv = (fetch) => ({ ASSETS: { fetch }, VERSION: { id: 'test-version' } });
const patchFetch = (init = {}, fetch = () => new Response('0123456789')) =>
  worker.fetch(new Request(patchURL, init), patchEnv(fetch));

test('serve immutable binary patches only from the local assets binding and strip client headers', async () => {
  let n = 0;
  for (const method of ['HEAD', 'GET']) {
    const response = await patchFetch(
      { method, headers: { Authorization: 'Bearer private', Cookie: 'session=private', 'Accept-Encoding': 'gzip' } },
      (input, init) => {
        n++;
        assert.equal(input, patchURL.replace('/updates/', '/'));
        assert.equal(init.method, method);
        assert.deepEqual(Object.fromEntries(new Headers(init.headers)), { 'accept-encoding': 'identity' });
        assert.equal(init.redirect, 'manual');
        return new Response(method === 'HEAD' ? null : '0123456789', {
          headers: { 'set-cookie': 'secret', 'content-length': '10' }
        });
      }
    );
    assert.equal(response.status, 200);
    assert.equal(response.headers.get('content-length'), '10');
    assert.equal(response.headers.get('etag'), '"' + patchDigest + '"');
    assert.equal(response.headers.get('cache-control'), 'public, max-age=31536000, immutable');
    assert.equal(response.headers.get('accept-ranges'), 'bytes');
    assert.equal(response.headers.get('content-type'), 'application/octet-stream');
    assert.equal(response.headers.get('x-youyu-version'), 'test-version');
    assert.equal(response.headers.get('x-youyu-origin'), 'edge');
    assert.equal(response.headers.get('set-cookie'), null);
    assert.equal(await response.text(), method === 'HEAD' ? '' : '0123456789');
  }
  assert.equal(n, 2);
});

test('reject aliases and foreign patch paths without issuing any asset or network request', async () => {
  const original = globalThis.fetch;
  let calls = 0;
  const forbidden = () => {
    calls++;
    throw new Error('unexpected fetch');
  };
  globalThis.fetch = forbidden;
  try {
    for (const url of [
      patchURL.replace('/updates/', '/'),
      patchURL.replace('https:', 'http:'),
      patchURL.replace('dl.', 'wrong.'),
      patchURL.replace('updates/', 'updates/sub/'),
      patchURL.replace('updates/', 'updates/a/../'),
      patchURL.replace('updates/', 'updates/%2e%2e/updates/'),
      patchURL.replace(patchDigest, patchDigest.toUpperCase()),
      patchURL.replace(patchDigest, 'f'.repeat(63)),
      patchURL.replace('-10.', '-010.'),
      patchURL.replace('-10.', '-0.'),
      patchURL.replace('-10.', '-16777217.'),
      patchURL.replace('.yyd', '.json'),
      patchURL + '/',
      patchURL + '?',
      patchURL + '?v=1',
      patchURL + '#extra'
    ]) {
      const res = await worker.fetch({ url, headers: new Headers(), method: 'GET' }, patchEnv(forbidden));
      assert.equal(res.status, 404, url);
      assert.equal(res.headers.get('cache-control'), 'no-store');
      assert.equal(res.headers.get('x-youyu-version'), 'test-version');
    }
    const post = await patchFetch({ method: 'POST' }, forbidden);
    assert.equal(post.status, 405);
    assert.equal(post.headers.get('allow'), 'GET, HEAD');
    assert.equal(post.headers.get('cache-control'), 'no-store');
    assert.equal(calls, 0);
  } finally {
    globalThis.fetch = original;
  }
});

test('resume a single inclusive patch interval with strong validators and reject impossible or ambiguous ranges', async () => {
  for (const [value, content, span] of [
    ['0-0', '0', '0-0'],
    ['3-', '3456789', '3-9'],
    ['3-4', '34', '3-4'],
    ['7-11', '789', '7-9'],
    ['-1', '9', '9-9'],
    ['-15', '0123456789', '0-9']
  ]) {
    const response = await patchFetch({ headers: { range: 'bytes=' + value, 'if-range': '"' + patchDigest + '"' } });
    assert.equal(response.status, 206);
    assert.equal(response.headers.get('content-range'), 'bytes ' + span + '/10');
    assert.equal(response.headers.get('cache-control'), 'no-store');
    assert.equal(response.headers.get('x-youyu-version'), 'test-version');
    assert.equal(await response.text(), content);
  }
  for (const value of [
    'bytes=-',
    'bytes=-0',
    'bytes=10-',
    'bytes=6-4',
    'bytes=0-1,4-6',
    'items=1-3',
    'bytes=1.5-',
    'bytes=3foo-'
  ]) {
    const res = await patchFetch({ headers: { range: value } });
    assert.equal(res.status, 416, value);
    assert.equal(res.headers.get('content-range'), 'bytes */10');
    assert.equal(res.headers.get('cache-control'), 'no-store');
    assert.equal(res.headers.get('x-youyu-version'), 'test-version');
  }
  for (const validator of ['"old"', 'W/"' + patchDigest + '"']) {
    const stale = await patchFetch({ headers: { range: 'bytes=9-', 'if-range': validator } });
    assert.equal(stale.status, 200);
    assert.equal(await stale.text(), '0123456789');
  }
});

test('never cache an unavailable, transformed, redirected, or malformed update asset', async () => {
  for (const [status, fetch] of [
    [404, () => new Response('not found', { status: 404 })],
    [
      502,
      () => {
        throw new Error('transport failure');
      }
    ],
    [502, () => Response.redirect('https://example.com/other')],
    [502, () => new Response('oops', { status: 206 })],
    [502, () => new Response('incomplete', { headers: { 'Content-Length': '3' } })],
    [502, () => new Response('compressed', { headers: { 'Content-Encoding': 'gzip' } })]
  ]) {
    const res = await patchFetch({}, fetch);
    assert.equal(res.status, status);
    assert.equal(res.headers.get('cache-control'), 'no-store');
    assert.equal(res.headers.get('location'), null);
    assert.equal(res.headers.get('x-youyu-version'), 'test-version');
    assert.equal(await res.text(), '');
  }
});
