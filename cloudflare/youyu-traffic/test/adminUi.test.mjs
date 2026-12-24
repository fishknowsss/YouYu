import assert from 'node:assert/strict';
import test from 'node:test';
import { JSDOM } from 'jsdom';
import postcss from 'postcss';
import { adminPage } from '../src/adminPage.ts';
import { ADMIN_SCRIPT } from '../src/adminScript.ts';
import { ADMIN_STYLES } from '../src/adminStyles.ts';

async function waitFor(predicate, timeoutMs = 2000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (predicate()) return;
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
  throw new Error('Timed out waiting for admin UI condition');
}

function createJsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'content-type': 'application/json; charset=utf-8' }
  });
}

function mountAdminDom(context, fetchImpl) {
  const dom = new JSDOM(adminPage(), {
    runScripts: 'outside-only',
    url: 'https://worker.example/admin'
  });
  context.after(() => dom.window.close());
  dom.window.fetch = fetchImpl;
  dom.window.confirm = () => true;
  dom.window.eval(ADMIN_SCRIPT);
  return dom;
}

function submitToken(dom, value) {
  const document = dom.window.document;
  document.getElementById('token').value = value;
  document
    .getElementById('authPanel')
    .dispatchEvent(new dom.window.Event('submit', { bubbles: true, cancelable: true }));
}

function getAllFormValues(document) {
  return [...document.querySelectorAll('input, textarea')].map((element) => element.value).join('\n');
}

test('admin assets obey security, dead-query removal, timezone label, and visual compliance rules', () => {
  const page = adminPage();
  assert.doesNotThrow(() => new Function(ADMIN_SCRIPT));
  assert.doesNotMatch(ADMIN_SCRIPT, /localStorage|sessionStorage|\.innerHTML|\.outerHTML|insertAdjacentHTML/);
  assert.doesNotMatch(ADMIN_SCRIPT, /userPageSize['"]|anomalyPageSize['"]/);
  assert.doesNotMatch(ADMIN_SCRIPT, /getElementById\(['"](?:user|anomaly)PageSize['"]\)/);

  assert.match(page, /id="lockSession"[^>]*>.*锁定/s);
  assert.match(page, /id="trafficPeriodTimezone"[^>]*>北京时间 \(UTC\+8\)</);
  assert.match(page, /id="trafficPeriodStartedAt"[^>]*aria-describedby="trafficPeriodTimezone"/);
  assert.match(page, /id="trafficExpiresAt"[^>]*aria-describedby="trafficPeriodTimezone"/);

  const root = postcss.parse(ADMIN_STYLES);
  const roundedSelectorPattern =
    /\.(?:panel|metric-card|nav-item|auth-panel|preview-card|conflict-box|other-users|toast)\b/;
  const sideBorderPattern = /^border-(?:top|bottom|left|right)(?:-width)?$/;
  let hasFocusVar = false;
  let hasTextareaFocusVisible = false;
  let hasForcedColorsFocusFallback = false;

  root.walkRules((rule) => {
    const selector = rule.selector;
    assert.doesNotMatch(selector, /\.nav-item\.is-active::after\b/);
    if (selector.includes('textarea:focus-visible')) {
      hasTextareaFocusVisible = true;
    }

    let hasBorderRadius = false;
    const sideBorders = [];
    rule.walkDecls((decl) => {
      if (decl.prop === '--focus') {
        hasFocusVar = true;
        assert.match(decl.value, /\binset\b/, '--focus must be an inset ring');
        assert.doesNotMatch(decl.value, /103,\s*81,\s*245|6254c7|5145ad|purple/i, '--focus must not use purple glow');
      }
      if (decl.prop === 'box-shadow') {
        assert.doesNotMatch(
          decl.value,
          /inset\s+[2-9]px\s+0|inset\s+0\s+[2-9]px/,
          `no inset accent bar on ${selector}`
        );
        assert.doesNotMatch(decl.value, /rgba\(\s*103,\s*81,\s*245/i, `no purple halo shadow on ${selector}`);
      }
      if (decl.prop === 'border-radius' && !/^0(?:px)?$/.test(decl.value.trim())) {
        hasBorderRadius = true;
      }
      if (sideBorderPattern.test(decl.prop)) {
        const pxMatch = /(\d+(?:\.\d+)?)px/.exec(decl.value);
        if (pxMatch && Number(pxMatch[1]) >= 2) {
          sideBorders.push(`${decl.prop}: ${decl.value}`);
        }
      }
    });

    if (hasBorderRadius || roundedSelectorPattern.test(selector)) {
      assert.deepEqual(sideBorders, [], `rounded container "${selector}" must not use >=2px single-side borders`);
    }
  });

  root.walkAtRules('media', (atRule) => {
    if (atRule.params.includes('forced-colors: active')) {
      atRule.walkDecls('outline', () => {
        hasForcedColorsFocusFallback = true;
      });
    }
  });

  assert.equal(hasFocusVar, true, 'must define --focus');
  assert.equal(hasTextareaFocusVisible, true, 'must cover textarea:focus-visible');
  assert.equal(hasForcedColorsFocusFallback, true, 'must provide forced-colors outline fallback');
});

test('initial login sends only 1 auth probe on failure and reuses config response without duplicating it on success', async (context) => {
  const requests = [];
  let releaseConfigProbe = null;
  const configProbeGate = new Promise((resolve) => {
    releaseConfigProbe = resolve;
  });

  const dom = mountAdminDom(context, async (input, init = {}) => {
    const url = new URL(String(input), 'https://worker.example');
    const authorization = new Headers(init.headers).get('authorization');
    requests.push({ pathname: url.pathname, search: url.search, authorization });

    if (authorization !== 'Bearer valid-admin-token') {
      return createJsonResponse({ error: 'forbidden', code: 'FORBIDDEN' }, 403);
    }
    if (url.pathname === '/api/admin/config') {
      await configProbeGate;
      return createJsonResponse({
        config: {
          enabled: true,
          canEditManagedConfig: true,
          subscriptionUrl: 'https://sub.example/global',
          ruleProfile: 'ruleset',
          preferredRegion: 'jp',
          regionFallback: 'global',
          version: 3
        }
      });
    }
    if (url.pathname === '/api/admin/users') {
      return createJsonResponse({
        users: [{ id: 'u1', name: 'Alice', devices: 1, uploadBytes: 100, downloadBytes: 200, anomalies: 0 }],
        page: { limit: 200, offset: 0, returned: 1, hasMore: false, nextOffset: null }
      });
    }
    if (url.pathname === '/api/admin/anomalies') {
      return createJsonResponse({
        anomalies: [],
        page: { limit: 200, offset: 0, returned: 0, hasMore: false, nextOffset: null }
      });
    }
    if (url.pathname === '/api/admin/traffic-limit') {
      return createJsonResponse({
        trafficLimitBytes: 695784701952,
        trafficPeriodStartedAt: '2026-08-12T00:25:00.000Z',
        trafficExpiresAt: '2026-09-11T00:25:00.000Z'
      });
    }
    if (url.pathname === '/api/admin/traffic-trend') {
      return createJsonResponse({ points: [] });
    }
    throw new Error('Unexpected fetch: ' + url.pathname);
  });

  const document = dom.window.document;
  submitToken(dom, 'wrong-token');
  await waitFor(() => document.getElementById('status').textContent === '管理令牌不正确');
  assert.equal(requests.length, 1, 'wrong token must only trigger 1 auth probe request');
  assert.equal(requests[0].pathname, '/api/admin/config');
  assert.equal(document.getElementById('adminWorkspace').hidden, true);
  assert.equal(document.getElementById('authPanel').hidden, false);
  assert.equal(document.getElementById('changeToken').getAttribute('aria-expanded'), 'true');
  assert.equal(document.getElementById('refresh').disabled, true);
  assert.equal(document.getElementById('lockSession').disabled, true);

  requests.length = 0;
  submitToken(dom, 'valid-admin-token');
  await waitFor(() => requests.length === 1);
  await new Promise((resolve) => setTimeout(resolve, 30));
  assert.equal(requests.length, 1, 'remaining 4 endpoints must wait until auth probe succeeds');
  assert.equal(requests[0].pathname, '/api/admin/config');

  releaseConfigProbe();
  await waitFor(() => document.getElementById('adminWorkspace').hidden === false);
  assert.equal(requests.length, 5);
  assert.equal(
    requests.filter((entry) => entry.pathname === '/api/admin/config').length,
    1,
    'probed /api/admin/config response must be reused without a duplicate fetch'
  );
  assert.deepEqual(
    requests
      .slice(1)
      .map((entry) => entry.pathname)
      .sort(),
    ['/api/admin/anomalies', '/api/admin/traffic-limit', '/api/admin/traffic-trend', '/api/admin/users']
  );
  assert.equal(document.getElementById('globalSubscription').value, 'https://sub.example/global');
  assert.equal(document.getElementById('globalVersion').textContent, 'v3');
  assert.equal(document.getElementById('lockSession').disabled, false);
  assert.equal(document.getElementById('lockSession').hidden, false);
});

test('explicit lock and 401/403 responses scrub in-memory token, dialogs, and all sensitive DOM content', async (context) => {
  let failNextWithStatus = 0;
  const seenAuthorizations = [];

  const dom = mountAdminDom(context, async (input, init = {}) => {
    const url = new URL(String(input), 'https://worker.example');
    const auth = new Headers(init.headers).get('authorization');
    seenAuthorizations.push({ pathname: url.pathname, auth });

    if (failNextWithStatus) {
      const status = failNextWithStatus;
      return createJsonResponse({ error: status === 401 ? 'unauthorized' : 'forbidden' }, status);
    }
    if (url.pathname === '/api/admin/config') {
      return createJsonResponse({
        config: {
          enabled: true,
          canEditManagedConfig: true,
          subscriptionUrl: 'https://secret-global.example/sub-key-123',
          ruleProfile: 'ruleset',
          preferredRegion: 'jp',
          regionFallback: 'global',
          version: 7
        }
      });
    }
    if (url.pathname === '/api/admin/users') {
      return createJsonResponse({
        users: [
          {
            id: 'user-secret',
            name: '机密用户Alice',
            subscriptionState: '单独订阅',
            latestAppVersion: '2.1.1',
            devices: 2,
            deviceRecords: 3,
            uploadBytes: 2048,
            downloadBytes: 4096,
            anomalies: 1,
            lastSeenAt: '2026-08-12T16:05:09.000Z'
          }
        ],
        page: { limit: 200, offset: 0, returned: 1, hasMore: false, nextOffset: null }
      });
    }
    if (url.pathname === '/api/admin/anomalies') {
      return createJsonResponse({
        anomalies: [
          {
            userId: 'user-secret',
            userName: '机密用户Alice',
            deviceId: 'dev-1',
            deviceName: 'SECRET-LAPTOP',
            date: '2026-08-13',
            uploadBytes: 1024,
            downloadBytes: 2048,
            reason: 'traffic_spike',
            createdAt: '2026-08-12T16:05:09.000Z'
          }
        ],
        page: { limit: 200, offset: 0, returned: 1, hasMore: false, nextOffset: null }
      });
    }
    if (url.pathname === '/api/admin/traffic-limit') {
      return createJsonResponse({
        trafficLimitBytes: 695784701952,
        usedBytes: 6144,
        remainingBytes: 695784695808,
        usagePercent: 12.5,
        trafficPeriodStartedAt: '2026-08-12T00:25:00.000Z',
        trafficExpiresAt: '2026-09-11T00:25:00.000Z'
      });
    }
    if (url.pathname === '/api/admin/traffic-trend') {
      return createJsonResponse({
        points: [{ key: '2026-08-13', label: '08-13', uploadBytes: 1024, downloadBytes: 2048 }]
      });
    }
    if (url.pathname === '/api/admin/users/user-secret/config') {
      return createJsonResponse({
        override: { enabled: true, subscriptionUrl: 'https://secret-user.example/private-sub' },
        effective: { enabled: true, subscriptionUrl: 'https://secret-user.example/private-sub' },
        canEditManagedConfigOverride: false
      });
    }
    if (url.pathname === '/api/admin/users/user-secret/traffic') {
      return createJsonResponse({
        rows: [
          { date: '2026-08-13', deviceId: 'dev-1', deviceName: 'SECRET-LAPTOP', uploadBytes: 100, downloadBytes: 200 }
        ],
        page: { limit: 200, offset: 0, returned: 1, hasMore: false, nextOffset: null }
      });
    }
    if (url.pathname === '/api/admin/users/user-secret/profile') {
      return createJsonResponse({ user: { id: 'user-secret', name: '机密用户Alice' } });
    }
    if (url.pathname === '/api/admin/users/user-secret/notice') {
      return createJsonResponse({
        notice: {
          revision: 1,
          enabled: true,
          tone: 'warning',
          message: '机密维护通知',
          expiresAt: new Date(Date.now() + 600000).toISOString()
        },
        acknowledgements: [{ deviceName: 'SECRET-LAPTOP', acknowledgedAt: null }],
        acknowledgedCount: 0,
        deviceCount: 1
      });
    }
    throw new Error('Unexpected fetch: ' + url.pathname);
  });

  const document = dom.window.document;

  async function loginAndPopulateSensitiveUi() {
    failNextWithStatus = 0;
    submitToken(dom, 'secret-session-token');
    await waitFor(() => document.getElementById('adminWorkspace').hidden === false);
    document.querySelector('[data-view="users"]').click();
    await waitFor(() => document.querySelectorAll('#users tr[data-user-id]').length === 1);
    document.querySelector('#users tr[data-user-id] button').click();
    await waitFor(() => document.getElementById('drawerContent').hidden === false);
    document.getElementById('selectFilteredUsers').click();
    document.getElementById('broadcastNotice').click();
    document.getElementById('broadcastNoticeMessage').value = '群发敏感草稿';
    assert.match(document.body.textContent, /机密用户Alice/);
    assert.match(getAllFormValues(document), /secret-global\.example/);
    assert.match(getAllFormValues(document), /secret-user\.example/);
  }

  function assertFullyScrubbed() {
    assert.equal(document.getElementById('adminWorkspace').hidden, true);
    assert.equal(document.getElementById('authPanel').hidden, false);
    assert.equal(document.getElementById('changeToken').getAttribute('aria-expanded'), 'true');
    assert.equal(document.getElementById('refresh').disabled, true);
    assert.equal(document.getElementById('lockSession').disabled, true);
    assert.equal(document.getElementById('lockSession').hidden, true);
    assert.equal(document.getElementById('drawerContent').hidden, true);
    assert.equal(document.getElementById('broadcastDialog').hasAttribute('open'), false);

    const visibleAndHiddenText = document.body.textContent + '\n' + getAllFormValues(document);
    for (const secret of [
      '机密用户Alice',
      'secret-global.example',
      'secret-user.example',
      'SECRET-LAPTOP',
      '机密维护通知',
      '群发敏感草稿'
    ]) {
      assert.equal(visibleAndHiddenText.includes(secret), false, `sensitive content leaked in DOM: ${secret}`);
    }
    for (const stat of document.querySelectorAll('[data-stat]')) {
      assert.equal(stat.textContent, '—');
    }
  }

  // Case 1: Explicit lock button
  await loginAndPopulateSensitiveUi();
  const requestsBeforeLock = seenAuthorizations.length;
  document.getElementById('lockSession').click();
  assertFullyScrubbed();
  assert.match(document.getElementById('status').textContent, /已锁定/);
  document.querySelector('[data-trend-range="hour"]').click();
  await new Promise((resolve) => setTimeout(resolve, 20));
  assert.equal(seenAuthorizations.length, requestsBeforeLock, 'locked session must not issue authenticated requests');

  // Case 2: 401 response mid-session
  await loginAndPopulateSensitiveUi();
  failNextWithStatus = 401;
  document.getElementById('refresh').click();
  await waitFor(() => document.getElementById('adminWorkspace').hidden === true);
  assertFullyScrubbed();

  // Case 3: 403 response mid-session
  await loginAndPopulateSensitiveUi();
  failNextWithStatus = 403;
  document.getElementById('refresh').click();
  await waitFor(() => document.getElementById('adminWorkspace').hidden === true);
  assertFullyScrubbed();
});

test('mergeUsers shows config conflict selector only on 409 CONFIG_CONFLICT and refreshes preview on other 409 codes', async (context) => {
  let previewCount = 0;
  let mergeCallCount = 0;
  const mergeRequestIds = [];

  const dom = mountAdminDom(context, async (input, init = {}) => {
    const url = new URL(String(input), 'https://worker.example');
    if (url.pathname === '/api/admin/config') return createJsonResponse({ config: {} });
    if (url.pathname === '/api/admin/users') {
      return createJsonResponse({
        users: [
          { id: 'u-source', name: 'SourceUser', devices: 1, deviceRecords: 1 },
          { id: 'u-target', name: 'TargetUser', devices: 2, deviceRecords: 2 }
        ],
        page: { limit: 200, offset: 0, returned: 2, hasMore: false, nextOffset: null }
      });
    }
    if (url.pathname === '/api/admin/anomalies') {
      return createJsonResponse({
        anomalies: [],
        page: { limit: 200, offset: 0, returned: 0, hasMore: false, nextOffset: null }
      });
    }
    if (url.pathname === '/api/admin/traffic-limit') {
      return createJsonResponse({
        trafficLimitBytes: 695784701952,
        trafficPeriodStartedAt: '2026-08-12T00:25:00.000Z',
        trafficExpiresAt: '2026-09-11T00:25:00.000Z'
      });
    }
    if (url.pathname === '/api/admin/traffic-trend') return createJsonResponse({ points: [] });
    if (url.pathname === '/api/admin/users/u-source/config' || url.pathname === '/api/admin/users/u-target/config') {
      return createJsonResponse({ override: null, effective: {} });
    }
    if (url.pathname === '/api/admin/users/u-source/traffic' || url.pathname === '/api/admin/users/u-target/traffic') {
      return createJsonResponse({
        rows: [],
        page: { limit: 200, offset: 0, returned: 0, hasMore: false, nextOffset: null }
      });
    }
    if (url.pathname === '/api/admin/users/u-source/profile') {
      return createJsonResponse({ user: { id: 'u-source', name: 'SourceUser' } });
    }
    if (url.pathname === '/api/admin/users/u-target/profile') {
      return createJsonResponse({ user: { id: 'u-target', name: 'TargetUser' } });
    }
    if (url.pathname === '/api/admin/users/u-source/notice' || url.pathname === '/api/admin/users/u-target/notice') {
      return createJsonResponse({ notice: null, acknowledgements: [], acknowledgedCount: 0, deviceCount: 0 });
    }
    if (url.pathname === '/api/admin/users/u-source/merge-preview') {
      previewCount += 1;
      return createJsonResponse({
        configConflict: false,
        source: { id: 'u-source', name: 'SourceUser', devices: previewCount, deviceRecords: previewCount },
        target: { id: 'u-target', name: 'TargetUser', devices: 2, deviceRecords: 2 }
      });
    }
    if (url.pathname === '/api/admin/users/u-source/merge') {
      mergeCallCount += 1;
      const body = JSON.parse(String(init.body || '{}'));
      mergeRequestIds.push(body.requestId);
      if (mergeCallCount === 1) {
        return createJsonResponse({ error: 'config conflict', code: 'CONFIG_CONFLICT' }, 409);
      }
      if (mergeCallCount === 2) {
        return createJsonResponse({ error: 'merge state changed', code: 'MERGE_STATE_CHANGED' }, 409);
      }
      return createJsonResponse({ ok: true, sourceUserId: 'u-source', targetUserId: 'u-target' }, 200);
    }
    throw new Error('Unexpected fetch: ' + url.pathname);
  });

  const document = dom.window.document;
  submitToken(dom, 'admin-token');
  await waitFor(() => document.getElementById('adminWorkspace').hidden === false);
  document.querySelector('[data-view="users"]').click();
  await waitFor(() => document.querySelectorAll('#users tr[data-user-id]').length === 2);

  const sourceRow = [...document.querySelectorAll('#users tr[data-user-id]')].find(
    (row) => row.dataset.userId === 'u-source'
  );
  sourceRow.querySelector('button').click();
  await waitFor(() => document.getElementById('drawerContent').hidden === false);
  document.querySelector('[data-drawer-tab="merge"]').click();

  const mergeTarget = document.getElementById('mergeTarget');
  mergeTarget.value = 'u-target';
  mergeTarget.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  document.getElementById('previewMerge').click();
  await waitFor(() => previewCount === 1 && !document.getElementById('mergePreview').classList.contains('hidden'));
  assert.equal(document.getElementById('mergeConflict').classList.contains('hidden'), true);

  // 1st merge -> 409 CONFIG_CONFLICT opens conflict resolution box without refreshing preview
  document.getElementById('confirmMerge').click();
  await waitFor(() => !document.getElementById('mergeConflict').classList.contains('hidden'));
  assert.equal(previewCount, 1);

  // 2nd merge -> 409 MERGE_STATE_CHANGED hides conflict box, resets requestId, and re-fetches preview
  const resolutionSelect = document.getElementById('mergeResolution');
  resolutionSelect.value = 'keep_target';
  resolutionSelect.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  document.getElementById('confirmMerge').click();
  await waitFor(() => previewCount === 2);
  assert.equal(document.getElementById('mergeConflict').classList.contains('hidden'), true);

  // 3rd merge -> uses a freshly generated requestId different from the stale one
  document.getElementById('confirmMerge').click();
  await waitFor(() => mergeCallCount === 3);
  assert.notEqual(mergeRequestIds[2], mergeRequestIds[1], 'MERGE_STATE_CHANGED must reset mergeRequestId');
});

test('all datetime-local conversions and rendered timestamps stay fixed in Asia/Shanghai (UTC+8)', async (context) => {
  let savedTrafficPayload = null;

  const dom = mountAdminDom(context, async (input, init = {}) => {
    const url = new URL(String(input), 'https://worker.example');
    if (url.pathname === '/api/admin/config') return createJsonResponse({ config: {} });
    if (url.pathname === '/api/admin/users') {
      return createJsonResponse({
        users: [
          {
            id: 'tz-user',
            name: 'TZUser',
            devices: 1,
            uploadBytes: 1024,
            downloadBytes: 2048,
            anomalies: 1,
            lastSeenAt: '2026-08-12T16:05:09.000Z'
          }
        ],
        page: { limit: 200, offset: 0, returned: 1, hasMore: false, nextOffset: null }
      });
    }
    if (url.pathname === '/api/admin/anomalies') {
      return createJsonResponse({
        anomalies: [
          {
            userId: 'tz-user',
            userName: 'TZUser',
            deviceId: 'd1',
            deviceName: 'MacBook',
            date: '2026-08-13',
            uploadBytes: 512,
            downloadBytes: 1024,
            reason: 'traffic_spike',
            createdAt: '2026-08-12T16:05:09.000Z'
          }
        ],
        page: { limit: 200, offset: 0, returned: 1, hasMore: false, nextOffset: null }
      });
    }
    if (url.pathname === '/api/admin/traffic-limit' && (!init.method || init.method === 'GET')) {
      return createJsonResponse({
        trafficLimitBytes: 695784701952,
        trafficPeriodStartedAt: '2026-08-12T16:25:00.000Z',
        trafficExpiresAt: '2026-09-11T00:25:00.000Z'
      });
    }
    if (url.pathname === '/api/admin/traffic-limit' && init.method === 'POST') {
      savedTrafficPayload = JSON.parse(String(init.body || '{}'));
      return createJsonResponse({
        ...savedTrafficPayload,
        uploadBytes: 0,
        downloadBytes: 0,
        usedBytes: 0,
        remainingBytes: savedTrafficPayload.trafficLimitBytes,
        usagePercent: 0
      });
    }
    if (url.pathname === '/api/admin/traffic-trend') return createJsonResponse({ points: [] });
    throw new Error('Unexpected fetch: ' + url.pathname);
  });

  const document = dom.window.document;
  submitToken(dom, 'admin-token');
  await waitFor(() => document.getElementById('adminWorkspace').hidden === false);

  assert.equal(document.getElementById('trafficPeriodStartedAt').value, '2026-08-13T00:25');
  assert.equal(document.getElementById('trafficExpiresAt').value, '2026-09-11T08:25');
  assert.equal(document.querySelector('[data-quota-start]').textContent, '2026/08/13 00:25');
  assert.equal(document.querySelector('[data-quota-expiry]').textContent, '2026/09/11 08:25');
  assert.match(document.getElementById('users').textContent, /2026\/08\/13 00:05:09/);
  assert.match(document.getElementById('recentAnomalies').textContent, /2026\/08\/13 00:05:09/);
  assert.match(document.getElementById('recentUsers').textContent, /08\/13 00:05/);

  document.getElementById('trafficPeriodStartedAt').value = '2026-08-14T00:15';
  document.getElementById('trafficExpiresAt').value = '2026-09-14T08:30';
  document
    .getElementById('trafficLimitForm')
    .dispatchEvent(new dom.window.Event('submit', { bubbles: true, cancelable: true }));
  await waitFor(() => savedTrafficPayload !== null);
  assert.equal(savedTrafficPayload.trafficPeriodStartedAt, '2026-08-13T16:15:00.000Z');
  assert.equal(savedTrafficPayload.trafficExpiresAt, '2026-09-14T00:30:00.000Z');
});

test('partial login failure after config probe leaves no committedToken and scrubs sensitive DOM', async (context) => {
  const requests = [];

  const dom = mountAdminDom(context, async (input, init = {}) => {
    const url = new URL(String(input), 'https://worker.example');
    const authorization = new Headers(init.headers).get('authorization');
    requests.push({ method: init.method || 'GET', pathname: url.pathname, authorization });

    if (url.pathname === '/api/admin/config') {
      return createJsonResponse({
        config: {
          enabled: true,
          canEditManagedConfig: true,
          subscriptionUrl: 'https://secret-partial.example/should-not-leak',
          ruleProfile: 'ruleset',
          preferredRegion: 'jp',
          regionFallback: 'global',
          version: 9
        }
      });
    }
    if (url.pathname === '/api/admin/users') {
      return createJsonResponse({ error: 'internal error' }, 500);
    }
    if (url.pathname === '/api/admin/anomalies') {
      return createJsonResponse({
        anomalies: [
          {
            userId: 'u-leak',
            userName: 'LeakyAnomalyUser',
            deviceName: 'LEAK-PC',
            uploadBytes: 100,
            downloadBytes: 200,
            createdAt: '2026-08-12T16:05:09.000Z'
          }
        ],
        page: { limit: 200, offset: 0, returned: 1, hasMore: false, nextOffset: null }
      });
    }
    if (url.pathname === '/api/admin/traffic-limit') {
      return createJsonResponse({
        trafficLimitBytes: 695784701952,
        usedBytes: 999999,
        remainingBytes: 695783701953,
        usagePercent: 10,
        trafficPeriodStartedAt: '2026-08-12T00:25:00.000Z',
        trafficExpiresAt: '2026-09-11T00:25:00.000Z'
      });
    }
    if (url.pathname === '/api/admin/traffic-trend') {
      return createJsonResponse({
        points: [{ key: '2026-08-13', label: '08-13', uploadBytes: 1024, downloadBytes: 2048 }]
      });
    }
    throw new Error('Unexpected fetch: ' + url.pathname);
  });

  const document = dom.window.document;
  submitToken(dom, 'partial-login-token');
  await waitFor(() => document.getElementById('status').textContent === '后台暂时不可用');

  assert.equal(document.getElementById('adminWorkspace').hidden, true);
  assert.equal(document.getElementById('authPanel').hidden, false);
  assert.equal(document.getElementById('changeToken').getAttribute('aria-expanded'), 'true');
  assert.equal(document.getElementById('refresh').disabled, true);
  assert.equal(document.getElementById('lockSession').disabled, true);
  assert.equal(document.getElementById('globalSubscription').value, '');
  assert.equal(document.getElementById('globalVersion').textContent, 'v1');
  assert.equal(document.getElementById('trafficPeriodStartedAt').value, '');
  assert.equal(document.getElementById('trafficExpiresAt').value, '');

  const allDomText = document.body.textContent + '\n' + getAllFormValues(document);
  assert.equal(allDomText.includes('secret-partial.example'), false);
  assert.equal(allDomText.includes('LeakyAnomalyUser'), false);

  // Subsequent actions must not hold the uncommitted token or emit empty-token requests
  const requestsAfterFailure = requests.length;
  document.querySelector('[data-trend-range="hour"]').click();
  document
    .getElementById('globalConfigForm')
    .dispatchEvent(new dom.window.Event('submit', { bubbles: true, cancelable: true }));
  await new Promise((resolve) => setTimeout(resolve, 30));
  assert.equal(requests.length, requestsAfterFailure);
});

test('locking session during an in-flight write blocks DOM writeback, follow-up fetches, and status overwrite', async (context) => {
  const requests = [];
  let releaseConfigSave = null;
  let releaseTrafficSave = null;

  const dom = mountAdminDom(context, async (input, init = {}) => {
    const url = new URL(String(input), 'https://worker.example');
    const method = init.method || 'GET';
    const authorization = new Headers(init.headers).get('authorization');
    requests.push({ method, pathname: url.pathname, authorization, signal: init.signal });

    if (url.pathname === '/api/admin/config' && method === 'GET') {
      return createJsonResponse({
        config: {
          enabled: true,
          canEditManagedConfig: true,
          subscriptionUrl: 'https://initial.example/sub',
          ruleProfile: 'ruleset',
          preferredRegion: 'jp',
          regionFallback: 'global',
          version: 2
        }
      });
    }
    if (url.pathname === '/api/admin/config' && method === 'POST') {
      await new Promise((resolve) => {
        releaseConfigSave = resolve;
      });
      return createJsonResponse({
        config: {
          enabled: true,
          canEditManagedConfig: true,
          subscriptionUrl: 'https://inflight-secret.example/after-lock',
          ruleProfile: 'ruleset',
          preferredRegion: 'jp',
          regionFallback: 'global',
          version: 12
        }
      });
    }
    if (url.pathname === '/api/admin/users') {
      return createJsonResponse({
        users: [{ id: 'u1', name: 'Alice', devices: 1, uploadBytes: 100, downloadBytes: 200, anomalies: 0 }],
        page: { limit: 200, offset: 0, returned: 1, hasMore: false, nextOffset: null }
      });
    }
    if (url.pathname === '/api/admin/anomalies') {
      return createJsonResponse({
        anomalies: [],
        page: { limit: 200, offset: 0, returned: 0, hasMore: false, nextOffset: null }
      });
    }
    if (url.pathname === '/api/admin/traffic-limit' && method === 'GET') {
      return createJsonResponse({
        trafficLimitBytes: 695784701952,
        usedBytes: 300,
        remainingBytes: 695784701652,
        usagePercent: 0.1,
        trafficPeriodStartedAt: '2026-08-12T00:25:00.000Z',
        trafficExpiresAt: '2026-09-11T00:25:00.000Z'
      });
    }
    if (url.pathname === '/api/admin/traffic-limit' && method === 'POST') {
      await new Promise((resolve) => {
        releaseTrafficSave = resolve;
      });
      return createJsonResponse({
        trafficLimitBytes: 1073741824000,
        usedBytes: 500000,
        remainingBytes: 1073741324000,
        usagePercent: 1.5,
        trafficPeriodStartedAt: '2026-08-14T00:00:00.000Z',
        trafficExpiresAt: '2026-09-14T00:00:00.000Z'
      });
    }
    if (url.pathname === '/api/admin/traffic-trend') return createJsonResponse({ points: [] });
    throw new Error('Unexpected fetch: ' + method + ' ' + url.pathname);
  });

  const document = dom.window.document;

  // Scenario A: lock during in-flight saveGlobalConfig
  submitToken(dom, 'active-session-token');
  await waitFor(() => document.getElementById('adminWorkspace').hidden === false);
  document.getElementById('globalSubscription').value = 'https://inflight-secret.example/after-lock';
  document
    .getElementById('globalConfigForm')
    .dispatchEvent(new dom.window.Event('submit', { bubbles: true, cancelable: true }));
  await waitFor(() => typeof releaseConfigSave === 'function');

  const requestsDuringSave = requests.length;
  document.getElementById('refresh').click();
  assert.equal(requests.length, requestsDuringSave);
  document.getElementById('lockSession').click();
  const requestsAtConfigLock = requests.length;
  assert.equal(requests.at(-1).signal.aborted, true);
  assert.equal(document.getElementById('adminShell').getAttribute('aria-busy'), 'false');
  assert.equal(document.getElementById('status').textContent, '已锁定，请重新输入管理令牌');

  releaseConfigSave();
  await new Promise((resolve) => setTimeout(resolve, 40));

  assert.equal(requests.length, requestsAtConfigLock, 'must not issue follow-up /api/admin/users after locking');
  assert.equal(
    requests.some((entry) => entry.authorization === 'Bearer '),
    false,
    'must never send empty Bearer token'
  );
  assert.equal(document.getElementById('globalSubscription').value, '');
  assert.equal(document.getElementById('globalVersion').textContent, 'v1');
  assert.equal(document.getElementById('adminWorkspace').hidden, true);
  assert.equal(document.getElementById('status').textContent, '已锁定，请重新输入管理令牌');

  // Scenario B: lock during in-flight saveTrafficLimit
  submitToken(dom, 'active-session-token');
  await waitFor(() => document.getElementById('adminWorkspace').hidden === false);
  document
    .getElementById('trafficLimitForm')
    .dispatchEvent(new dom.window.Event('submit', { bubbles: true, cancelable: true }));
  await waitFor(() => typeof releaseTrafficSave === 'function');

  document.getElementById('lockSession').click();
  const requestsAtTrafficLock = requests.length;
  assert.equal(requests.at(-1).signal.aborted, true);

  releaseTrafficSave();
  await new Promise((resolve) => setTimeout(resolve, 40));

  assert.equal(requests.length, requestsAtTrafficLock);
  assert.equal(document.getElementById('trafficPeriodStartedAt').value, '');
  assert.equal(document.getElementById('trafficExpiresAt').value, '');
  assert.equal(document.querySelector('[data-quota-used]').textContent, '—');
  assert.equal(document.getElementById('status').textContent, '已锁定，请重新输入管理令牌');
});

async function mountDeferredAdmin(context) {
  const pending = new Map();
  const users = ['alice', 'bob'].map((id) => ({ id, name: id }));
  const dom = mountAdminDom(context, async (input, init) => {
    const path = new URL(input, 'https://worker.example').pathname.slice('/api/admin/'.length);
    const waiting = pending.get(path);
    if (waiting) {
      pending.delete(path);
      waiting.signal = init.signal;
      return waiting.promise;
    }
    if (path === 'users') return createJsonResponse({ users });
    if (path === 'config') return createJsonResponse({ config: { subscriptionUrl: 'https://example.com/start' } });
    const [, id, field] = path.split('/');
    if (field === 'config') {
      const override = { subscriptionUrl: 'https://example.com/' + id };
      return createJsonResponse({ override, effective: override });
    }
    if (field === 'profile') return createJsonResponse({ user: users.find((user) => user.id === id) });
    return createJsonResponse({});
  });
  const { document } = dom.window;
  const get = (id) => document.getElementById(id);
  const idle = () => waitFor(() => get('adminShell').getAttribute('aria-busy') === 'false');
  submitToken(dom, 'test-token');
  await idle();
  document.querySelector('[data-view="users"]').click();
  return {
    dom,
    get,
    idle,
    open: (id) => document.querySelector('#users tr[data-user-id="' + id + '"] button').click(),
    defer(path) {
      const gate = Promise.withResolvers();
      pending.set(path, gate);
      return gate;
    }
  };
}

test('an abandoned user request cannot invalidate the next user or reopen a closed drawer', async (context) => {
  const { get, idle, open, defer } = await mountDeferredAdmin(context);
  const abandoned = defer('users/alice/config');
  open('alice');
  open('bob');
  assert.equal(abandoned.signal.aborted, true);
  await waitFor(() => get('activeUserName').textContent === 'bob');
  abandoned.resolve(createJsonResponse({ error: 'forbidden' }, 403));
  await idle();
  assert.equal(get('adminWorkspace').hidden, false);
  assert.equal(get('userSubscription').value, 'https://example.com/bob');

  const waiting = defer('users/alice/profile');
  open('alice');
  assert.equal(get('drawerContent').hidden, true);
  waiting.resolve(createJsonResponse({ user: { id: 'alice', name: 'alice' } }));
  await idle();
  assert.equal(get('activeUserName').textContent, 'alice');
  const refresh = defer('config');
  get('refresh').click();
  get('closeUserDrawer').click();
  refresh.resolve(createJsonResponse({ config: {} }));
  await idle();
  assert.equal(get('drawerContent').hidden, true);
});

test('editing during refresh preserves new values and a replaced or suspended session keeps no drafts', async (context) => {
  const { dom, get, idle, open, defer } = await mountDeferredAdmin(context);
  open('alice');
  await idle();
  const refresh = defer('users/alice/config');
  get('refresh').click();
  await waitFor(() => refresh.signal);
  get('userSubscription').value = 'https://new.example/draft';
  get('userSubscription').dispatchEvent(new dom.window.Event('input', { bubbles: true }));
  refresh.resolve(createJsonResponse({ effective: {} }));
  await idle();
  assert.equal(get('userSubscription').value, 'https://new.example/draft');
  open('alice');
  await idle();
  assert.equal(get('userSubscription').value, 'https://new.example/draft');

  const previous = defer('config');
  get('refresh').click();
  get('changeToken').click();
  submitToken(dom, 'replacement-token');
  assert.equal(previous.signal.aborted, true);
  await idle();
  previous.resolve(createJsonResponse({ error: 'forbidden' }, 403));
  await new Promise((resolve) => setImmediate(resolve));
  assert.equal(get('adminWorkspace').hidden, false);
  assert.equal(get('userSubscription').value, '');
  assert.equal(get('globalSubscription').value, 'https://example.com/start');
  dom.window.dispatchEvent(new dom.window.Event('pagehide'));
  assert.equal(get('adminWorkspace').hidden, true);
  assert.equal(get('globalSubscription').value, '');
  assert.equal(get('toast').textContent, '');
});

test('review filters, repairs and masks a rejected subscription without changing it on unrelated saves', async (context) => {
  const requests = [];
  const user = { id: 'alice', name: 'Alice', subscriptionNeedsReview: true };
  let override = { enabled: true, subscriptionNeedsReview: true, subscriptionReviewSource: 'user' };
  const dom = mountAdminDom(context, async (input, init) => {
    const path = new URL(input, 'https://worker.example').pathname.slice('/api/admin/'.length);
    if (path === 'users') return createJsonResponse({ users: [user, { id: 'bob', name: 'Bob' }] });
    if (path === 'config') return createJsonResponse({ config: { subscriptionUrl: 'https://example.org/global' } });
    if (path === 'traffic-limit')
      return createJsonResponse({ trafficLimitBytes: 1000, usedBytes: 1250, usagePercent: 100 });
    if (path === 'users/alice/profile') return createJsonResponse({ user });
    if (path === 'users/alice/config') {
      if (init.method === 'POST') {
        const body = JSON.parse(init.body);
        requests.push(body);
        if (body.subscriptionUrl) {
          override = body;
          user.subscriptionNeedsReview = false;
        }
      }
      return createJsonResponse({ override, effective: override });
    }
    return createJsonResponse({});
  });
  const { document } = dom.window;
  const find = (selector) => document.querySelector(selector);
  const idle = () => waitFor(() => find('#adminShell').getAttribute('aria-busy') === 'false');
  submitToken(dom, 'test-token');
  await idle();
  assert.equal(find('[data-quota-percent]').textContent, '125.0%');
  assert.equal(find('[data-quota-caption]').textContent, '已超出');
  assert.equal(find('#reviewSubscriptions').hidden, false);
  find('#reviewSubscriptions').click();
  assert.equal(document.querySelectorAll('#users tr').length, 1);
  const checkbox = find('#users input[type=checkbox]');
  checkbox.focus();
  checkbox.click();
  assert.equal(document.activeElement, checkbox);
  assert.equal(find('#clearSelection').disabled, false);
  find('#clearSelection').click();
  assert.equal(find('#users input[type=checkbox]').checked, false);
  find('#users tr button').click();
  await idle();
  const field = find('#userSubscription');
  assert.equal(find('#userReview').hidden, false);
  assert.equal(field.value, '');
  find('#saveUserConfig').click();
  await idle();
  assert.equal('subscriptionUrl' in requests[0], false);
  assert.equal(find('#userReview').hidden, false);
  field.value = 'https://example.org/new';
  field.dispatchEvent(new dom.window.Event('input', { bubbles: true }));
  find('#userReveal').click();
  assert.equal(field.type, 'text');
  find('#saveUserConfig').click();
  await idle();
  assert.equal(requests[1].subscriptionUrl, 'https://example.org/new');
  assert.equal(find('#reviewSubscriptions').hidden, true);
  assert.equal(find('#userReview').hidden, true);
  assert.equal(field.type, 'password');
  find('#userReveal').click();
  find('#closeUserDrawer').click();
  assert.equal(field.type, 'password');
  assert.equal(field.value, '');
  find('#lockSession').click();
  assert.doesNotMatch(getAllFormValues(document), /example\.org|test-token/);
});

test('a delayed receipt refresh cannot resurrect an old notice after sending another', async (context) => {
  const { get, open, idle, defer } = await mountDeferredAdmin(context);
  open('alice');
  await idle();
  const stale = defer('users/alice/notice');
  get('refreshReceipts').click();
  await waitFor(() => stale.signal);
  const write = defer('users/alice/notice');
  get('userNoticeMessage').value = '新通知';
  get('saveUserNotice').click();
  await waitFor(() => write.signal);
  const fresh = defer('users/alice/notice');
  const notice = {
    revision: 2,
    enabled: true,
    message: '新通知',
    expiresAt: new Date(Date.now() + 600000).toISOString()
  };
  write.resolve(createJsonResponse({ notice }));
  await waitFor(() => fresh.signal && !get('saveUserNotice').disabled);
  assert.equal(get('clearUserNotice').hidden, false);
  assert.equal(get('clearUserNotice').disabled, false);
  assert.equal(get('userNoticeForm').inert, false);
  fresh.resolve(createJsonResponse({ notice, acknowledgedCount: 1, deviceCount: 2 }));
  await waitFor(() => get('noticeReceiptSummary').textContent === '1/2');
  stale.resolve(createJsonResponse({ notice: null }));
  await idle();
  assert.equal(get('noticeReceiptSummary').textContent, '1/2');
  assert.equal(get('userNoticeMessage').value, '新通知');
  assert.equal(get('clearUserNotice').hidden, false);
});

test('isolating uploads rescales the plot but preserves totals and both readings under the keyboard cursor', async (context) => {
  const points = [0, 512, 0].map((uploadBytes, index) => ({
    key: String(index),
    label: '0' + index + ':00',
    uploadBytes,
    downloadBytes: 2 ** 30
  }));
  const dom = mountAdminDom(context, async (url) =>
    createJsonResponse(String(url).includes('/traffic-trend') ? { points } : {})
  );
  const { document, KeyboardEvent } = dom.window;
  const plot = document.getElementById('trafficTrendPlot');
  Object.defineProperties(plot, { clientWidth: { value: 320 }, clientHeight: { value: 180 } });
  submitToken(dom, 'test-token');
  await waitFor(() => document.getElementById('adminWorkspace').hidden === false);
  const download = document.getElementById('trendDown');
  const upload = document.getElementById('trendUp');
  const totals = [download.textContent, upload.textContent];
  const tooltip = document.getElementById('trafficTrendTooltip');
  const key = (key) => plot.dispatchEvent(new KeyboardEvent('keydown', { key }));
  const axis = () => Array.from(plot.querySelectorAll('svg text'), (label) => label.textContent);
  assert.ok(axis().some((label) => label.endsWith(' GB')));
  download.closest('button').click();
  assert.ok(axis().some((label) => label.endsWith(' B')));
  upload.closest('button').click();
  assert.equal(upload.closest('button').getAttribute('aria-pressed'), 'true');
  assert.deepEqual([download.textContent, upload.textContent], totals);
  key('Home');
  key('ArrowRight');
  assert.equal(tooltip.hidden, false);
  assert.match(tooltip.textContent, /01:00/);
  assert.match(tooltip.textContent, /512 B/);
  assert.match(tooltip.textContent, /1\.00 GB/);
  key('Escape');
  assert.equal(tooltip.hidden, true);
  download.closest('button').click();
  assert.ok(axis().some((label) => label.endsWith(' GB')));
});

test('late trend errors cannot replace the current range after a refresh or a tab switch', async (context) => {
  const { dom, get, idle, defer } = await mountDeferredAdmin(context);
  const { document } = dom.window;
  document.querySelector('[data-view="overview"]').click();
  const refresh = defer('traffic-trend');
  get('refresh').click();
  await waitFor(() => refresh.signal);
  const hour = defer('traffic-trend');
  document.querySelector('[data-trend-range="hour"]').click();
  await waitFor(() => hour.signal);
  document.querySelector('[data-trend-range="month"]').click();
  await new Promise((resolve) => setImmediate(resolve));
  hour.resolve(createJsonResponse({}, 503));
  refresh.resolve(createJsonResponse({}, 503));
  await idle();
  assert.equal(document.querySelector('[data-trend-range="month"]').getAttribute('aria-selected'), 'true');
  assert.doesNotMatch(document.body.textContent, /暂时无法加载/);
});

test('editing a personal subscription preserves inherited choices and resetting a single choice sends null', async (context) => {
  const writes = [];
  const user = { id: 'alice', name: 'Alice' };
  const config = {
    enabled: true,
    subscriptionUrl: 'https://example.com/base',
    preferredRegion: 'jp',
    ruleProfile: 'ruleset',
    regionFallback: 'global'
  };
  const override = { preferredRegion: 'tw' };
  const dom = mountAdminDom(context, async (input, init) => {
    const path = new URL(input, 'https://worker.example').pathname;
    if (path === '/api/admin/config') return createJsonResponse({ config });
    if (path === '/api/admin/users') return createJsonResponse({ users: [user] });
    if (path.endsWith('/alice/config')) {
      if (init.method === 'POST') {
        const patch = JSON.parse(init.body);
        writes.push(patch);
        for (const [key, val] of Object.entries(patch)) {
          if (val === null) delete override[key];
          else override[key] = val;
        }
      }
      return createJsonResponse({ override, effective: { ...config, ...override } });
    }
    return createJsonResponse({});
  });
  const { document, Event } = dom.window;
  const get = (id) => document.getElementById(id);
  const idle = () => waitFor(() => get('adminShell').getAttribute('aria-busy') === 'false');
  submitToken(dom, 'test-token');
  await idle();
  document.querySelector('#users button').click();
  await idle();
  get('userSubscription').value = 'https://example.com/personal';
  get('userSubscription').dispatchEvent(new Event('input', { bubbles: true }));
  get('saveUserConfig').click();
  await idle();
  assert.deepEqual(writes, [{ subscriptionUrl: 'https://example.com/personal' }]);
  assert.equal(get('userPreferredRegion').value, 'tw');
  get('userPreferredRegion').value = '';
  get('userPreferredRegion').dispatchEvent(new Event('change', { bubbles: true }));
  get('saveUserConfig').click();
  await idle();
  assert.deepEqual(writes[1], { preferredRegion: null });
  assert.equal(get('userSubscription').value, 'https://example.com/personal');
});

test('changing the billing period keeps the exact byte limit and untouched timestamp', async (context) => {
  const quota = {
    trafficLimitBytes: 1073756652,
    trafficPeriodStartedAt: '2026-12-01T00:00:36.125Z',
    trafficExpiresAt: '2027-01-01T00:00:00.000Z'
  };
  let payload;
  const dom = mountAdminDom(context, async (input, init) => {
    if (String(input).endsWith('/traffic-limit')) {
      if (init.method === 'POST') payload = JSON.parse(init.body);
      return createJsonResponse({ ...quota, ...payload });
    }
    return createJsonResponse({});
  });
  submitToken(dom, 'test-token');
  const { document } = dom.window;
  await waitFor(() => !document.getElementById('adminWorkspace').hidden);
  document.getElementById('trafficExpiresAt').value = '2027-02-01T08:00';
  document.getElementById('saveTrafficLimit').click();
  await waitFor(() => payload);
  assert.deepEqual(payload, { ...quota, trafficExpiresAt: '2027-02-01T00:00:00.000Z' });
});

test('anomaly details locate the exact device and day on another page without losing the filtered records', async (context) => {
  const user = { id: 'alice', name: 'Alice' };
  const rows = Array.from({ length: 20 }, (_, i) => ({
    date: '2026-12-20',
    deviceId: 'd' + i,
    deviceName: '设备' + i
  }));
  const anomalies = [{ userId: user.id, userName: user.name, ...rows[19] }];
  const dom = mountAdminDom(context, async (input) => {
    const path = new URL(input, 'https://worker.example').pathname;
    if (path.endsWith('/users')) return createJsonResponse({ users: [user] });
    if (path.endsWith('/anomalies')) return createJsonResponse({ anomalies });
    if (path.endsWith('/traffic')) return createJsonResponse({ rows });
    return createJsonResponse({});
  });
  const { document } = dom.window;
  const get = (id) => document.getElementById(id);
  submitToken(dom, 'test-token');
  await waitFor(() => !get('adminWorkspace').hidden);
  document.querySelector('[data-view="anomalies"]').click();
  get('anomalySearch').value = '设备19';
  get('anomalySearch').dispatchEvent(new dom.window.Event('input'));
  document.querySelector('#anomalies button').click();
  await waitFor(() => !get('drawerContent').hidden);
  assert.equal(get('drawerTrafficSection').hidden, false);
  assert.equal(document.querySelector('#details tr.is-active td:nth-child(2)').textContent, '设备19');
  get('closeUserDrawer').click();
  assert.equal(get('viewAnomalies').hidden, false);
  assert.equal(get('anomalySearch').value, '设备19');
});

test('batch notices respect the server limit and reuse the same request on partial failure', async (context) => {
  const users = Array.from({ length: 201 }, (_, i) => ({ id: String(i), name: 'User ' + i }));
  const calls = [];
  const dom = mountAdminDom(context, async (input, init) => {
    const url = new URL(input, 'https://worker.example');
    if (url.pathname.endsWith('/users')) {
      const offset = Number(url.searchParams.get('offset'));
      return createJsonResponse({
        users: users.slice(offset, offset + 200),
        page: { hasMore: !offset, nextOffset: 200 }
      });
    }
    if (url.pathname.endsWith('/broadcast')) {
      users.reverse();
      calls.push(JSON.parse(init.body));
      return createJsonResponse(
        calls.length === 1
          ? { sent: 1, failed: [{ userId: '1', error: 'failed' }] }
          : { sent: 1, alreadyApplied: 1, failed: [] }
      );
    }
    return createJsonResponse({});
  });
  const { document } = dom.window;
  const get = (id) => document.getElementById(id);
  const idle = () => waitFor(() => get('adminShell').getAttribute('aria-busy') === 'false');
  submitToken(dom, 'test-token');
  await idle();
  get('selectFilteredUsers').click();
  assert.equal(get('broadcastNotice').disabled, true);
  assert.equal(get('resetSelectedNotices').disabled, true);
  get('clearSelection').click();
  for (const id of [0, 1]) document.querySelector('#users [data-user-id="' + id + '"] input').click();
  get('userSearch').value = 'User 0';
  get('userSearch').dispatchEvent(new dom.window.Event('input'));
  get('broadcastNotice').click();
  assert.match(get('broadcastNames').textContent, /User 1/);
  get('broadcastNoticeMessage').value = '维护';
  get('confirmBroadcastNotice').click();
  await idle();
  assert.match(get('broadcastNoticeError').textContent, /User 1/);
  assert.equal(get('broadcastNoticeMessage').readOnly, true);
  assert.equal(get('broadcastNoticeTone').disabled, true);
  assert.equal(get('broadcastNoticeDuration').readOnly, true);
  get('confirmBroadcastNotice').click();
  await idle();
  assert.equal(calls.length, 2);
  assert.deepEqual(calls[1], calls[0]);
  assert.equal(get('broadcastDialog').open, false);
  get('broadcastNotice').click();
  assert.equal(get('broadcastNoticeMessage').readOnly, false);
  assert.equal(get('broadcastNoticeTone').disabled, false);
  get('lockSession').click();
  assert.equal(get('broadcastNames').textContent, '');
});
