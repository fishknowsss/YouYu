import assert from 'node:assert/strict';
import test from 'node:test';
import worker, { parseReleaseAssetPath, parseRulesetPath, RULESET_UPSTREAMS } from '../src/index.ts';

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

test('parseRulesetPath strictly whitelists every YouYu ruleset file', () => {
  assert.equal(Object.keys(RULESET_UPSTREAMS).length, 17);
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

  for (const bad of [
    '/rulesets/Unknown.yaml',
    '/rulesets/openai.yaml',
    '/rulesets/OpenAI/OpenAI.yaml',
    '/rulesets/../v2.0.4/SHA256SUMS.txt',
    '/rulesets/..%2fOpenAI.yaml',
    '/rulesets/OpenAI.yaml?token=1',
    '/rulesets/__proto__.yaml',
    '/rulesets/constructor.yaml',
    '/rulesets/'
  ]) {
    assert.equal(parseRulesetPath(bad), null, `expected null for ${bad}`);
  }
});

test('worker proxies whitelisted rulesets with edge headers and cache policy', async () => {
  const originalFetch = globalThis.fetch;
  const calls = [];
  globalThis.fetch = async (input, init) => {
    calls.push({ input, init });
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
    assert.equal(res.headers.get('cache-control'), 'public, max-age=3600');
    assert.equal(res.headers.get('x-content-type-options'), 'nosniff');
    assert.equal(res.headers.get('x-youyu-origin'), 'edge');
    assert.equal(res.headers.get('etag'), '"abc123"');
    assert.equal(res.headers.get('content-disposition'), null);
    assert.match(await res.text(), /DOMAIN-SUFFIX,openai\.com/);

    assert.equal(calls.length, 1);
    assert.equal(
      calls[0].input,
      'https://raw.githubusercontent.com/blackmatrix7/ios_rule_script/master/rule/Clash/OpenAI/OpenAI.yaml'
    );
    assert.deepEqual(calls[0].init.cf, {
      cacheEverything: true,
      cacheTtlByStatus: {
        '200-299': 3600,
        404: 60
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
