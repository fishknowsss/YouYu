import assert from 'node:assert/strict';
import { createHash, createHmac } from 'node:crypto';
import { readFileSync } from 'node:fs';
import { DatabaseSync } from 'node:sqlite';
import test from 'node:test';
import { JSDOM } from 'jsdom';

import worker, { cleanupExpiredData } from '../src/index.ts';

const schema = readFileSync(new URL('../schema.sql', import.meta.url), 'utf8');
const trafficDedupMigration = readFileSync(
  new URL('../migrations/2026-08-01-persist-traffic-report-dedup.sql', import.meta.url),
  'utf8'
);
const registrationPassphrase = 'shared-registration-secret';
const adminToken = 'admin-secret';
const maxRequestBodyBytes = 16 * 1024;
const maxAdminConfigBodyBytes = 64 * 1024;

async function waitFor(predicate, timeoutMs = 1000) {
  const deadline = Date.now() + timeoutMs;
  while (!predicate()) {
    if (Date.now() >= deadline) throw new Error('timed out waiting for condition');
    await new Promise((resolve) => setTimeout(resolve, 10));
  }
}

async function assertWorkerError(response, status, message, code) {
  assert.equal(response.status, status);
  assert.equal(response.headers.get('cache-control'), 'no-store');
  assert.equal(response.headers.get('x-content-type-options'), 'nosniff');
  const requestId = response.headers.get('x-request-id');
  assert.match(requestId ?? '', /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i);
  assert.deepEqual(await response.json(), {
    error: message,
    code: code ?? message.toUpperCase().replace(/[^A-Z0-9]+/g, '_'),
    requestId
  });
}

test('an existing name attaches another device to the same user data', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const firstSeed = '11111111-1111-4111-8111-111111111111';
  const secondSeed = '22222222-2222-4222-8222-222222222222';
  const today = toTrafficDateKey(new Date());

  const first = await activate(database, {
    name: 'Alice',
    deviceSeed: firstSeed
  });
  assert.equal(first.status, 200);
  const firstIdentity = await first.json();
  await database
    .prepare(
      `INSERT INTO traffic_daily
         (user_id, device_id, date, upload_bytes, download_bytes, updated_at)
       VALUES (?, ?, ?, ?, ?, ?)`
    )
    .bind(firstIdentity.userId, firstIdentity.deviceId, today, 4096, 8192, new Date().toISOString())
    .run();
  const configWrite = await updateAdminUserConfig(database, firstIdentity.userId, {
    subscriptionUrl: 'https://example.com/alice-sub'
  });
  assert.equal(configWrite.status, 200);

  const attached = await activate(database, {
    name: ' Alice ',
    deviceSeed: secondSeed
  });
  assert.equal(attached.status, 200);
  const attachedIdentity = await attached.json();
  assert.equal(attachedIdentity.userId, firstIdentity.userId);
  assert.notEqual(attachedIdentity.deviceId, firstIdentity.deviceId);
  assert.deepEqual(trafficWithoutTimestamp(attachedIdentity.traffic), {
    date: today,
    totalUpload: 4096,
    totalDownload: 8192,
    deviceTotalUpload: 0,
    deviceTotalDownload: 0,
    todayUpload: 4096,
    todayDownload: 8192
  });
  assert.equal(database.queryAll('SELECT id FROM devices WHERE user_id = ?', firstIdentity.userId).length, 2);

  const config = await getClientConfig(database, attachedIdentity, secondSeed);
  assert.equal(config.status, 200);
  const configBody = await config.json();
  assert.equal(configBody.config.subscriptionUrl, 'https://example.com/alice-sub');
  assert.equal(configBody.config.enabled, true);

  const retry = await activate(database, {
    name: 'ALICE',
    deviceSeed: firstSeed
  });
  assert.equal(retry.status, 200);
  const retriedIdentity = await retry.json();
  assert.equal(retriedIdentity.userId, firstIdentity.userId);
  assert.equal(retriedIdentity.deviceId, firstIdentity.deviceId);
  assert.equal(retriedIdentity.name, firstIdentity.name);
  assert.deepEqual(trafficWithoutTimestamp(retriedIdentity.traffic), {
    date: today,
    totalUpload: 4096,
    totalDownload: 8192,
    deviceTotalUpload: 4096,
    deviceTotalDownload: 8192,
    todayUpload: 4096,
    todayDownload: 8192
  });
  assert.equal(database.queryAll('SELECT id FROM devices WHERE user_id = ?', firstIdentity.userId).length, 2);
});

test('admin rename keeps the canonical identity and synchronizes the corrected name to every device', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const firstSeed = '11111111-1111-4111-8111-111111111111';
  const secondSeed = '22222222-2222-4222-8222-222222222222';
  const thirdSeed = '33333333-3333-4333-8333-333333333333';
  const requestId = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
  const original = await (await activate(database, { name: 'Ailce', deviceSeed: firstSeed })).json();

  const renamed = await requestAdminConfig(
    database,
    `/api/admin/users/${encodeURIComponent(original.userId)}/profile`,
    JSON.stringify({ name: 'Alice', requestId })
  );
  assert.equal(renamed.status, 200);
  const renamedBody = await renamed.json();
  assert.match(renamedBody.user.updatedAt, /^\d{4}-\d{2}-\d{2}T/);
  assert.deepEqual(
    { ...renamedBody, user: { ...renamedBody.user, updatedAt: undefined } },
    {
      ok: true,
      alreadyApplied: false,
      requestId,
      user: {
        id: original.userId,
        name: 'Alice',
        updatedAt: undefined
      }
    }
  );

  const correctedConfig = await (await getClientConfig(database, original, firstSeed)).json();
  assert.equal(correctedConfig.profile.name, 'Alice');
  assert.equal(correctedConfig.profile.userId, original.userId);

  const oldAlias = await (await activate(database, { name: 'Ailce', deviceSeed: secondSeed })).json();
  const correctedName = await (await activate(database, { name: 'Alice', deviceSeed: thirdSeed })).json();
  assert.equal(oldAlias.userId, original.userId);
  assert.equal(correctedName.userId, original.userId);
  assert.equal(oldAlias.name, 'Alice');
  assert.equal(correctedName.name, 'Alice');

  const replay = await requestAdminConfig(
    database,
    `/api/admin/users/${encodeURIComponent(original.userId)}/profile`,
    JSON.stringify({ name: 'Alice', requestId })
  );
  assert.equal(replay.status, 200);
  assert.equal((await replay.json()).alreadyApplied, true);

  const conflictingReplay = await requestAdminConfig(
    database,
    `/api/admin/users/${encodeURIComponent(original.userId)}/profile`,
    JSON.stringify({ name: 'AL ICE', requestId })
  );
  await assertWorkerError(conflictingReplay, 409, 'profile request conflict');

  const sameName = await requestAdminConfig(
    database,
    `/api/admin/users/${encodeURIComponent(original.userId)}/profile`,
    JSON.stringify({ name: 'Alice', requestId: 'cccccccc-cccc-4ccc-8ccc-cccccccccccc' })
  );
  assert.equal(sameName.status, 200);
  assert.equal((await sameName.json()).alreadyApplied, true);
  assert.equal(
    database.queryAll('SELECT COUNT(*) AS count FROM user_profile_audit WHERE user_id = ?', original.userId)[0].count,
    1
  );

  const other = await (
    await activate(database, {
      name: 'Bob',
      deviceSeed: '44444444-4444-4444-8444-444444444444'
    })
  ).json();
  const conflict = await requestAdminConfig(
    database,
    `/api/admin/users/${encodeURIComponent(other.userId)}/profile`,
    JSON.stringify({ name: 'Ailce', requestId: 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb' })
  );
  await assertWorkerError(conflict, 409, 'name conflict');
});

test('targeted notices use server-calculated durations, are idempotent, and reappear only after a new revision', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const deviceSeed = '11111111-1111-4111-8111-111111111111';
  const identity = await (await activate(database, { name: 'Alice', deviceSeed })).json();
  const requestId = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
  const createdAt = Date.now();

  const created = await requestAdminConfig(
    database,
    `/api/admin/users/${encodeURIComponent(identity.userId)}/notice`,
    JSON.stringify({
      message: '<b>今晚维护</b>',
      tone: 'warning',
      durationMinutes: 60,
      enabled: true,
      requestId
    })
  );
  assert.equal(created.status, 200);
  const createdBody = await created.json();
  assert.equal(createdBody.ok, true);
  assert.equal(createdBody.alreadyApplied, false);
  assert.equal(createdBody.requestId, requestId);
  const createdNotice = createdBody.notice;
  assert.match(createdNotice.updatedAt, /^\d{4}-\d{2}-\d{2}T/);
  assert.ok(Date.parse(createdNotice.expiresAt) >= createdAt + 60 * 60 * 1000 - 1000);
  assert.ok(Date.parse(createdNotice.expiresAt) <= Date.now() + 60 * 60 * 1000 + 1000);
  assert.deepEqual(
    { ...createdNotice, expiresAt: undefined, updatedAt: undefined },
    {
      revision: 1,
      enabled: true,
      message: '<b>今晚维护</b>',
      tone: 'warning',
      durationMinutes: 60,
      expiresAt: undefined,
      updatedAt: undefined
    }
  );

  const firstConfig = await (await getClientConfig(database, identity, deviceSeed)).json();
  assert.match(firstConfig.notice.updatedAt, /^\d{4}-\d{2}-\d{2}T/);
  assert.deepEqual(
    { ...firstConfig.notice, updatedAt: undefined },
    {
      revision: 1,
      message: '<b>今晚维护</b>',
      tone: 'warning',
      expiresAt: createdNotice.expiresAt,
      updatedAt: undefined
    }
  );

  const acknowledged = await acknowledgeNotice(database, identity, deviceSeed, 1);
  assert.equal(acknowledged.status, 200);
  assert.deepEqual(await acknowledged.json(), { ok: true, revision: 1 });
  assert.equal((await (await getClientConfig(database, identity, deviceSeed)).json()).notice, undefined);
  assert.equal((await acknowledgeNotice(database, identity, deviceSeed, 1)).status, 200);

  const retried = await requestAdminConfig(
    database,
    `/api/admin/users/${encodeURIComponent(identity.userId)}/notice`,
    JSON.stringify({
      message: '<b>今晚维护</b>',
      tone: 'warning',
      durationMinutes: 60,
      enabled: true,
      requestId
    })
  );
  assert.deepEqual(await retried.json(), {
    ok: true,
    alreadyApplied: true,
    requestId,
    notice: createdNotice
  });
  assert.equal((await (await getClientConfig(database, identity, deviceSeed)).json()).notice, undefined);
  assert.equal(
    database.queryAll(
      'SELECT COUNT(*) AS count FROM user_notice_acknowledgements WHERE user_id = ? AND revision = 1',
      identity.userId
    )[0].count,
    1
  );

  const updated = await requestAdminConfig(
    database,
    `/api/admin/users/${encodeURIComponent(identity.userId)}/notice`,
    JSON.stringify({
      message: '维护已改期',
      tone: 'info',
      durationMinutes: 10,
      enabled: true,
      requestId: 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb'
    })
  );
  assert.equal((await updated.json()).notice.revision, 2);
  assert.equal((await (await getClientConfig(database, identity, deviceSeed)).json()).notice.message, '维护已改期');

  const conflictingReplay = await requestAdminConfig(
    database,
    `/api/admin/users/${encodeURIComponent(identity.userId)}/notice`,
    JSON.stringify({
      message: '<b>今晚维护</b>',
      tone: 'warning',
      durationMinutes: 65,
      enabled: true,
      requestId
    })
  );
  await assertWorkerError(conflictingReplay, 409, 'notice request conflict');

  const oldExpiryInput = await requestAdminConfig(
    database,
    `/api/admin/users/${encodeURIComponent(identity.userId)}/notice`,
    JSON.stringify({
      message: '旧协议',
      tone: 'info',
      expiresAt: new Date(Date.now() + 60 * 60 * 1000).toISOString(),
      enabled: true,
      requestId: 'cccccccc-cccc-4ccc-8ccc-cccccccccccc'
    })
  );
  await assertWorkerError(oldExpiryInput, 400, 'unsupported notice field');

  const defaultDuration = await requestAdminConfig(
    database,
    `/api/admin/users/${encodeURIComponent(identity.userId)}/notice`,
    JSON.stringify({
      message: '默认持续时间',
      tone: 'info',
      enabled: true,
      requestId: 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee'
    })
  );
  assert.equal(defaultDuration.status, 200);
  assert.equal((await defaultDuration.json()).notice.durationMinutes, 10);

  const minimumDuration = await requestAdminConfig(
    database,
    `/api/admin/users/${encodeURIComponent(identity.userId)}/notice`,
    JSON.stringify({
      message: '最短持续时间',
      tone: 'info',
      durationMinutes: 5,
      enabled: true,
      requestId: 'ffffffff-ffff-4fff-8fff-ffffffffffff'
    })
  );
  assert.equal(minimumDuration.status, 200);
  assert.equal((await minimumDuration.json()).notice.durationMinutes, 5);

  const invalidDuration = await requestAdminConfig(
    database,
    `/api/admin/users/${encodeURIComponent(identity.userId)}/notice`,
    JSON.stringify({
      message: '非法时长',
      tone: 'info',
      durationMinutes: 6,
      enabled: true,
      requestId: 'dddddddd-dddd-4ddd-8ddd-dddddddddddd'
    })
  );
  await assertWorkerError(invalidDuration, 400, 'invalid notice duration');

  await database
    .prepare('UPDATE user_notices SET expires_at = ? WHERE user_id = ?')
    .bind(new Date(Date.now() - 1000).toISOString(), identity.userId)
    .run();
  assert.equal((await (await getClientConfig(database, identity, deviceSeed)).json()).notice, undefined);
});

test('admin notice receipts show which devices have acknowledged the current revision', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const firstSeed = '11111111-1111-4111-8111-111111111111';
  const secondSeed = '22222222-2222-4222-8222-222222222222';
  const first = await (
    await activate(database, { name: 'Alice', deviceSeed: firstSeed, deviceName: 'ALICE-PC' })
  ).json();
  const second = await (
    await activate(database, { name: 'Alice', deviceSeed: secondSeed, deviceName: 'ALICE-LAPTOP' })
  ).json();

  await requestAdminConfig(
    database,
    `/api/admin/users/${encodeURIComponent(first.userId)}/notice`,
    JSON.stringify({
      message: '今晚维护',
      tone: 'warning',
      durationMinutes: 30,
      enabled: true,
      requestId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa'
    })
  );
  assert.equal((await acknowledgeNotice(database, first, firstSeed, 1)).status, 200);

  const response = await requestAdmin(database, `/api/admin/users/${encodeURIComponent(first.userId)}/notice`);
  assert.equal(response.status, 200);
  const body = await response.json();
  assert.equal(body.notice.revision, 1);
  assert.equal(body.notice.enabled, true);
  assert.equal(body.acknowledgedCount, 1);
  assert.equal(body.deviceCount, 2);
  assert.deepEqual(
    body.acknowledgements
      .map((entry) => ({
        deviceId: entry.deviceId,
        deviceName: entry.deviceName,
        acknowledged: Boolean(entry.acknowledgedAt)
      }))
      .sort((left, right) => left.deviceName.localeCompare(right.deviceName)),
    [
      { deviceId: second.deviceId, deviceName: 'ALICE-LAPTOP', acknowledged: false },
      { deviceId: first.deviceId, deviceName: 'ALICE-PC', acknowledged: true }
    ]
  );
  assert.match(
    body.acknowledgements.find((entry) => entry.deviceId === first.deviceId).acknowledgedAt,
    /^\d{4}-\d{2}-\d{2}T/
  );

  const listed = (await (await requestAdmin(database, '/api/admin/users')).json()).users;
  assert.equal(listed.length, 1);
  assert.deepEqual(
    {
      revision: listed[0].notice.revision,
      enabled: listed[0].notice.enabled,
      tone: listed[0].notice.tone,
      acknowledgedCount: listed[0].notice.acknowledgedCount,
      deviceCount: listed[0].notice.deviceCount
    },
    {
      revision: 1,
      enabled: true,
      tone: 'warning',
      acknowledgedCount: 1,
      deviceCount: 2
    }
  );
});

test('admin notice broadcast fans out the same notice to selected users and is idempotent', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const aliceSeed = '11111111-1111-4111-8111-111111111111';
  const bobSeed = '22222222-2222-4222-8222-222222222222';
  const carolSeed = '33333333-3333-4333-8333-333333333333';
  const alice = await (await activate(database, { name: 'Alice', deviceSeed: aliceSeed })).json();
  const bob = await (await activate(database, { name: 'Bob', deviceSeed: bobSeed })).json();
  const carol = await (await activate(database, { name: 'Carol', deviceSeed: carolSeed })).json();
  const requestId = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb';
  const createdAt = Date.now();

  const created = await requestAdminConfig(
    database,
    '/api/admin/notices/broadcast',
    JSON.stringify({
      userIds: [alice.userId, bob.userId, alice.userId],
      message: '今晚维护',
      tone: 'warning',
      durationMinutes: 20,
      requestId
    })
  );
  assert.equal(created.status, 200);
  const createdBody = await created.json();
  assert.equal(createdBody.ok, true);
  assert.equal(createdBody.alreadyApplied, 0);
  assert.equal(createdBody.requestId, requestId);
  assert.equal(createdBody.sent, 2);
  assert.equal(createdBody.failed.length, 0);
  assert.equal(createdBody.notices.length, 2);
  assert.equal(new Set(createdBody.notices.map((entry) => entry.userId)).size, 2);
  for (const entry of createdBody.notices) {
    assert.equal(entry.notice.revision, 1);
    assert.equal(entry.notice.enabled, true);
    assert.equal(entry.notice.message, '今晚维护');
    assert.equal(entry.notice.tone, 'warning');
    assert.equal(entry.notice.durationMinutes, 20);
    assert.ok(Date.parse(entry.notice.expiresAt) >= createdAt + 20 * 60 * 1000 - 1000);
  }

  assert.equal((await (await getClientConfig(database, alice, aliceSeed)).json()).notice.message, '今晚维护');
  assert.equal((await (await getClientConfig(database, bob, bobSeed)).json()).notice.message, '今晚维护');
  assert.equal((await (await getClientConfig(database, carol, carolSeed)).json()).notice, undefined);

  const replay = await requestAdminConfig(
    database,
    '/api/admin/notices/broadcast',
    JSON.stringify({
      userIds: [bob.userId, alice.userId],
      message: '今晚维护',
      tone: 'warning',
      durationMinutes: 20,
      requestId
    })
  );
  assert.equal(replay.status, 200);
  const replayBody = await replay.json();
  assert.equal(replayBody.alreadyApplied, 2);
  assert.equal(replayBody.sent, 0);
  assert.equal((await (await getClientConfig(database, alice, aliceSeed)).json()).notice.revision, 1);

  const conflicting = await requestAdminConfig(
    database,
    '/api/admin/notices/broadcast',
    JSON.stringify({
      userIds: [alice.userId, bob.userId],
      message: '改期了',
      tone: 'info',
      durationMinutes: 20,
      requestId
    })
  );
  await assertWorkerError(conflicting, 409, 'notice request conflict');

  const partialRequestId = 'cccccccc-cccc-4ccc-8ccc-cccccccccccc';
  const unknownUserId = 'ffffffff-ffff-4fff-8fff-ffffffffffff';
  const partial = await requestAdminConfig(
    database,
    '/api/admin/notices/broadcast',
    JSON.stringify({
      userIds: [alice.userId, unknownUserId],
      message: '今晚维护',
      tone: 'warning',
      durationMinutes: 20,
      requestId: partialRequestId
    })
  );
  assert.equal(partial.status, 200);
  const partialBody = await partial.json();
  assert.equal(partialBody.ok, false);
  assert.equal(partialBody.requestId, partialRequestId);
  assert.equal(partialBody.sent, 1);
  assert.deepEqual(partialBody.failed, [{ userId: unknownUserId, error: 'unknown user' }]);
  assert.equal(partialBody.alreadyApplied, 0);
  assert.equal(partialBody.notices.length, 1);
  assert.equal(partialBody.notices[0].userId, alice.userId);
  assert.equal(partialBody.notices[0].notice.revision, 2);
  assert.equal(partialBody.notices[0].notice.enabled, true);
  assert.deepEqual(
    database
      .queryAll(
        `SELECT user_id AS userId, status, error
         FROM admin_notice_batch_targets
         WHERE request_id = ?
         ORDER BY user_id`,
        partialRequestId
      )
      .map((row) => ({ ...row })),
    [
      { userId: alice.userId, status: 'sent', error: null },
      { userId: unknownUserId, status: 'failed', error: 'unknown user' }
    ]
  );

  await database
    .prepare(
      `INSERT INTO users (id, name, normalized_name, status, created_at)
       VALUES (?, 'Recovered', 'recovered', 'active', ?)`
    )
    .bind(unknownUserId, new Date().toISOString())
    .run();
  const partialReplay = await requestAdminConfig(
    database,
    '/api/admin/notices/broadcast',
    JSON.stringify({
      userIds: [unknownUserId, alice.userId],
      message: '今晚维护',
      tone: 'warning',
      durationMinutes: 20,
      requestId: partialRequestId
    })
  );
  assert.equal(partialReplay.status, 200);
  const partialReplayBody = await partialReplay.json();
  assert.equal(partialReplayBody.ok, true);
  assert.equal(partialReplayBody.sent, 1);
  assert.equal(partialReplayBody.failed.length, 0);
  assert.equal(partialReplayBody.alreadyApplied, 1);
  assert.equal((await (await getClientConfig(database, alice, aliceSeed)).json()).notice.revision, 2);

  const empty = await requestAdminConfig(
    database,
    '/api/admin/notices/broadcast',
    JSON.stringify({
      userIds: [],
      message: '今晚维护',
      tone: 'warning',
      durationMinutes: 20,
      requestId: 'dddddddd-dddd-4ddd-8ddd-dddddddddddd'
    })
  );
  await assertWorkerError(empty, 400, 'invalid notice users');
});

test('admin notice broadcast can stop selected users notices', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const aliceSeed = '11111111-1111-4111-8111-111111111111';
  const bobSeed = '22222222-2222-4222-8222-222222222222';
  const alice = await (await activate(database, { name: 'Alice', deviceSeed: aliceSeed })).json();
  const bob = await (await activate(database, { name: 'Bob', deviceSeed: bobSeed })).json();
  await requestAdminConfig(
    database,
    '/api/admin/notices/broadcast',
    JSON.stringify({
      userIds: [alice.userId, bob.userId],
      message: '今晚维护',
      tone: 'info',
      durationMinutes: 10,
      requestId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa'
    })
  );

  const resetRequestId = 'dddddddd-dddd-4ddd-8ddd-dddddddddddd';
  const reset = await requestAdminConfig(
    database,
    '/api/admin/notices/reset',
    JSON.stringify({ userIds: [alice.userId], requestId: resetRequestId })
  );
  assert.equal(reset.status, 200);
  const resetBody = await reset.json();
  assert.equal(resetBody.ok, true);
  assert.equal(resetBody.requestId, resetRequestId);
  assert.equal(resetBody.sent, 1);
  assert.equal(resetBody.alreadyApplied, 0);
  assert.deepEqual(resetBody.failed, []);
  assert.equal(resetBody.cleared, 1);
  assert.equal((await (await getClientConfig(database, alice, aliceSeed)).json()).notice, undefined);
  assert.equal((await (await getClientConfig(database, bob, bobSeed)).json()).notice.message, '今晚维护');

  const revisionAfterReset = database.queryAll('SELECT revision FROM user_notices WHERE user_id = ?', alice.userId)[0]
    .revision;
  const replay = await requestAdminConfig(
    database,
    '/api/admin/notices/reset',
    JSON.stringify({ userIds: [alice.userId], requestId: resetRequestId })
  );
  assert.equal(replay.status, 200);
  const replayBody = await replay.json();
  assert.equal(replayBody.sent, 0);
  assert.equal(replayBody.alreadyApplied, 1);
  assert.deepEqual(replayBody.failed, []);
  assert.equal(replayBody.cleared, 0);
  assert.equal(
    database.queryAll('SELECT revision FROM user_notices WHERE user_id = ?', alice.userId)[0].revision,
    revisionAfterReset
  );
});

test('a stable device key reuses one physical device when the signing seed is recreated', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const deviceKey = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
  const firstSeed = '11111111-1111-4111-8111-111111111111';
  const replacementSeed = '22222222-2222-4222-8222-222222222222';

  const first = await activate(database, { name: 'Alice', deviceSeed: firstSeed, deviceKey });
  assert.equal(first.status, 200);
  const firstIdentity = await first.json();

  const replacement = await activate(database, {
    name: 'Alice',
    deviceSeed: replacementSeed,
    deviceKey: deviceKey.toUpperCase()
  });
  assert.equal(replacement.status, 200);
  const replacementIdentity = await replacement.json();

  assert.equal(replacementIdentity.userId, firstIdentity.userId);
  assert.equal(replacementIdentity.deviceId, firstIdentity.deviceId);
  const [storedDevice] = database.queryAll(
    'SELECT device_seed, device_key FROM devices WHERE user_id = ?',
    firstIdentity.userId
  );
  assert.equal(storedDevice.device_seed, replacementSeed);
  assert.equal(storedDevice.device_key, deviceKey);
  assert.equal((await getClientConfig(database, replacementIdentity, replacementSeed)).status, 200);
});

test('admin device totals count logical machines while retaining legacy installation records', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());

  const first = await activate(database, {
    name: 'Alice',
    deviceSeed: '11111111-1111-4111-8111-111111111111',
    deviceName: 'ALICE-PC'
  });
  assert.equal(first.status, 200);
  const second = await activate(database, {
    name: 'Alice',
    deviceSeed: '22222222-2222-4222-8222-222222222222',
    deviceName: ' alice-pc '
  });
  assert.equal(second.status, 200);

  const response = await requestAdmin(database, '/api/admin/users');
  assert.equal(response.status, 200);
  const users = (await response.json()).users;
  assert.equal(users.length, 1);
  assert.equal(users[0].devices, 1);
  assert.equal(users[0].deviceRecords, 2);
});

test('signed config polling records the reported build and exposes each user latest version to admins', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const aliceSeed = '11111111-1111-4111-8111-111111111111';
  const bobSeed = '22222222-2222-4222-8222-222222222222';
  const alice = await (await activate(database, { name: 'Alice', deviceSeed: aliceSeed })).json();
  const bob = await (await activate(database, { name: 'Bob', deviceSeed: bobSeed })).json();

  await database
    .prepare('UPDATE devices SET last_seen_at = ? WHERE id = ?')
    .bind('2026-07-01T00:00:00.000Z', alice.deviceId)
    .run();
  const beforePoll = Date.now();
  assert.equal((await getClientConfig(database, alice, aliceSeed, { appVersion: '1.7.1-IN' })).status, 200);
  assert.equal((await getClientConfig(database, bob, bobSeed, { appVersion: '1.7.1-NO' })).status, 200);

  const deviceRows = database.queryAll('SELECT user_id, app_version, last_seen_at FROM devices ORDER BY user_id ASC');
  const aliceDevice = deviceRows.find((row) => row.user_id === alice.userId);
  const bobDevice = deviceRows.find((row) => row.user_id === bob.userId);
  assert.equal(aliceDevice.app_version, '1.7.1-IN');
  assert.equal(bobDevice.app_version, '1.7.1-NO');
  assert.ok(Date.parse(aliceDevice.last_seen_at) >= beforePoll - 1000);

  const response = await requestAdmin(database, '/api/admin/users');
  assert.equal(response.status, 200);
  const usersById = new Map((await response.json()).users.map((user) => [user.id, user]));
  assert.deepEqual(
    {
      latestAppVersion: usersById.get(alice.userId).latestAppVersion,
      appVersionReportedAt: usersById.get(alice.userId).appVersionReportedAt
    },
    {
      latestAppVersion: '1.7.1-IN',
      appVersionReportedAt: aliceDevice.last_seen_at
    }
  );
  assert.deepEqual(
    {
      latestAppVersion: usersById.get(bob.userId).latestAppVersion,
      appVersionReportedAt: usersById.get(bob.userId).appVersionReportedAt
    },
    {
      latestAppVersion: '1.7.1-NO',
      appVersionReportedAt: bobDevice.last_seen_at
    }
  );

  const invalidVersion = await getClientConfig(database, alice, aliceSeed, { appVersion: '1.7.1/IN' });
  await assertWorkerError(invalidVersion, 400, 'invalid app version');
  assert.equal(
    database.queryAll('SELECT app_version FROM devices WHERE id = ?', alice.deviceId)[0].app_version,
    '1.7.1-IN'
  );
});

test('admin collection routes use bounded pages and disclose whether more rows exist', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  for (let index = 0; index < 5; index += 1) {
    await addKnownUser(database, `user-${index}`);
  }
  await database
    .prepare(
      `INSERT INTO devices
         (id, user_id, device_seed, device_name, platform, first_seen_at, last_seen_at)
       VALUES (?, ?, ?, ?, ?, ?, ?)`
    )
    .bind('device-0', 'user-0', 'seed-0', 'Primary PC', 'win32', '2026-07-10T00:00:00.000Z', '2026-07-13T00:00:00.000Z')
    .run();
  for (let index = 1; index <= 3; index += 1) {
    const day = `2026-07-${String(index).padStart(2, '0')}`;
    await database
      .prepare(
        `INSERT INTO traffic_daily
           (user_id, device_id, date, upload_bytes, download_bytes, updated_at)
         VALUES (?, ?, ?, ?, ?, ?)`
      )
      .bind('user-0', 'device-0', day, index, index * 2, `${day}T00:00:00.000Z`)
      .run();
    await database
      .prepare(
        `INSERT INTO traffic_anomalies
           (id, user_id, device_id, date, upload_delta, download_delta, reason, created_at)
         VALUES (?, ?, ?, ?, ?, ?, ?, ?)`
      )
      .bind(`anomaly-${index}`, 'user-0', 'device-0', day, index, index * 2, 'traffic_spike', `${day}T00:00:00.000Z`)
      .run();
  }

  const users = await (await requestAdmin(database, '/api/admin/users?limit=2&offset=1')).json();
  assert.equal(users.users.length, 2);
  assert.deepEqual(users.page, { limit: 2, offset: 1, returned: 2, hasMore: true, nextOffset: 3 });

  const traffic = await (await requestAdmin(database, '/api/admin/users/user-0/traffic?limit=1&offset=1')).json();
  assert.equal(traffic.rows.length, 1);
  assert.deepEqual(traffic.page, { limit: 1, offset: 1, returned: 1, hasMore: true, nextOffset: 2 });

  const anomalies = await (await requestAdmin(database, '/api/admin/anomalies?limit=2&offset=1')).json();
  assert.equal(anomalies.anomalies.length, 2);
  assert.deepEqual(anomalies.page, { limit: 2, offset: 1, returned: 2, hasMore: false, nextOffset: null });
});

test('admin collection routes reject ambiguous, unsupported, or excessive pagination', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());

  for (const query of [
    'limit=0',
    'limit=201',
    'limit=1.5',
    'offset=-1',
    'offset=1000001',
    'limit=1&limit=2',
    'unknown=1'
  ]) {
    const response = await requestAdmin(database, `/api/admin/users?${query}`);
    await assertWorkerError(response, 400, 'invalid pagination', 'INVALID_PAGINATION');
  }
});

test('admin can merge user aliases without breaking an already registered source device', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const sourceSeed = '11111111-1111-4111-8111-111111111111';
  const targetSeed = '22222222-2222-4222-8222-222222222222';
  const mergeRequestId = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';

  const sourceResponse = await activate(database, { name: 'Alice-old', deviceSeed: sourceSeed });
  const targetResponse = await activate(database, { name: 'Alice', deviceSeed: targetSeed });
  assert.equal(sourceResponse.status, 200);
  assert.equal(targetResponse.status, 200);
  const source = await sourceResponse.json();
  const target = await targetResponse.json();
  assert.equal(
    (await updateAdminUserConfig(database, source.userId, { subscriptionUrl: 'https://example.com/source' })).status,
    200
  );
  assert.equal(
    (await updateAdminUserConfig(database, target.userId, { subscriptionUrl: 'https://example.com/target' })).status,
    200
  );

  const preview = await requestAdmin(
    database,
    `/api/admin/users/${encodeURIComponent(source.userId)}/merge-preview?targetUserId=${encodeURIComponent(target.userId)}`
  );
  assert.equal(preview.status, 200);
  assert.deepEqual((await preview.json()).config, {
    conflict: true,
    sourceHasOverride: true,
    targetHasOverride: true,
    recommendedResolution: 'keep_target'
  });
  const unresolved = await requestAdmin(database, `/api/admin/users/${encodeURIComponent(source.userId)}/merge`, {
    method: 'POST',
    body: JSON.stringify({ targetUserId: target.userId })
  });
  assert.equal(unresolved.status, 409);
  await assertWorkerError(unresolved, 409, 'config conflict');

  const merge = await requestAdmin(database, `/api/admin/users/${encodeURIComponent(source.userId)}/merge`, {
    method: 'POST',
    body: JSON.stringify({
      targetUserId: target.userId,
      configResolution: 'keep_target',
      requestId: mergeRequestId
    })
  });
  assert.equal(merge.status, 200);

  const listed = (await (await requestAdmin(database, '/api/admin/users')).json()).users;
  assert.deepEqual(
    listed.map((user) => user.id),
    [target.userId]
  );
  assert.equal(listed[0].deviceRecords, 2);
  assert.equal((await getClientConfig(database, source, sourceSeed)).status, 200);
  const sourceConfig = await getClientConfig(database, source, sourceSeed);
  assert.equal((await sourceConfig.json()).config.subscriptionUrl, 'https://example.com/target');

  const aliasActivation = await activate(database, {
    name: 'Alice-old',
    deviceSeed: '33333333-3333-4333-8333-333333333333'
  });
  assert.equal(aliasActivation.status, 200);
  const aliasIdentity = await aliasActivation.json();
  assert.equal(aliasIdentity.userId, target.userId);
  assert.equal(aliasIdentity.name, 'Alice');

  const repeated = await requestAdmin(database, `/api/admin/users/${encodeURIComponent(source.userId)}/merge`, {
    method: 'POST',
    body: JSON.stringify({
      targetUserId: target.userId,
      configResolution: 'keep_target',
      requestId: mergeRequestId.toUpperCase()
    })
  });
  assert.equal(repeated.status, 200);
  const repeatedBody = await repeated.json();
  assert.equal(repeatedBody.alreadyMerged, true);
  assert.equal(repeatedBody.requestId, mergeRequestId);
});

test('user merge transfers source notice only when the target has none and preserves device acknowledgements', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const sourceSeed = '11111111-1111-4111-8111-111111111111';
  const targetSeed = '22222222-2222-4222-8222-222222222222';
  const source = await (await activate(database, { name: 'Source', deviceSeed: sourceSeed })).json();
  const target = await (await activate(database, { name: 'Target', deviceSeed: targetSeed })).json();
  await requestAdminConfig(
    database,
    `/api/admin/users/${encodeURIComponent(source.userId)}/notice`,
    JSON.stringify({
      message: '源用户通知',
      tone: 'info',
      durationMinutes: 60,
      enabled: true,
      requestId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa'
    })
  );
  assert.equal((await acknowledgeNotice(database, source, sourceSeed, 1)).status, 200);

  const merged = await requestAdmin(database, `/api/admin/users/${encodeURIComponent(source.userId)}/merge`, {
    method: 'POST',
    body: JSON.stringify({
      targetUserId: target.userId,
      requestId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa'
    })
  });
  assert.equal(merged.status, 200);
  const sourceDeviceConfig = await (await getClientConfig(database, source, sourceSeed)).json();
  const targetDeviceConfig = await (await getClientConfig(database, target, targetSeed)).json();
  assert.equal(sourceDeviceConfig.profile.name, 'Target');
  assert.equal(sourceDeviceConfig.notice, undefined);
  assert.equal(targetDeviceConfig.notice.message, '源用户通知');
  const targetNotice = await (
    await requestAdmin(database, `/api/admin/users/${encodeURIComponent(target.userId)}/notice`)
  ).json();
  assert.equal(targetNotice.notice.durationMinutes, 60);

  const sourceNoticeRows = database.queryAll('SELECT user_id FROM user_notices WHERE user_id = ?', source.userId);
  const targetNoticeRows = database.queryAll('SELECT user_id FROM user_notices WHERE user_id = ?', target.userId);
  const movedAcknowledgements = database.queryAll(
    'SELECT user_id, device_id FROM user_notice_acknowledgements WHERE user_id = ?',
    target.userId
  );
  assert.equal(sourceNoticeRows.length, 0);
  assert.equal(targetNoticeRows.length, 1);
  assert.deepEqual(
    movedAcknowledgements.map((row) => ({ ...row })),
    [{ user_id: target.userId, device_id: source.deviceId }]
  );
});

test('user merge keeps the target notice and never carries acknowledgements from a different source notice', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const sourceSeed = '11111111-1111-4111-8111-111111111111';
  const targetSeed = '22222222-2222-4222-8222-222222222222';
  const source = await (await activate(database, { name: 'Source', deviceSeed: sourceSeed })).json();
  const target = await (await activate(database, { name: 'Target', deviceSeed: targetSeed })).json();
  await requestAdminConfig(
    database,
    `/api/admin/users/${encodeURIComponent(source.userId)}/notice`,
    JSON.stringify({
      message: '源通知',
      tone: 'warning',
      durationMinutes: 60,
      enabled: true,
      requestId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa'
    })
  );
  await requestAdminConfig(
    database,
    `/api/admin/users/${encodeURIComponent(target.userId)}/notice`,
    JSON.stringify({
      message: '目标通知',
      tone: 'info',
      durationMinutes: 60,
      enabled: true,
      requestId: 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb'
    })
  );
  assert.equal((await acknowledgeNotice(database, source, sourceSeed, 1)).status, 200);

  const merged = await requestAdmin(database, `/api/admin/users/${encodeURIComponent(source.userId)}/merge`, {
    method: 'POST',
    body: JSON.stringify({
      targetUserId: target.userId,
      requestId: 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb'
    })
  });
  assert.equal(merged.status, 200);
  const sourceDeviceConfig = await (await getClientConfig(database, source, sourceSeed)).json();
  assert.equal(sourceDeviceConfig.notice.message, '目标通知');
  assert.equal(
    database.queryAll(
      'SELECT device_id FROM user_notice_acknowledgements WHERE user_id = ? AND device_id = ?',
      target.userId,
      source.deviceId
    ).length,
    0
  );
});

test('multi-hop user merges flatten old aliases so registration and signatures stay canonical', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const firstSeed = '11111111-1111-4111-8111-111111111111';
  const secondSeed = '22222222-2222-4222-8222-222222222222';
  const thirdSeed = '33333333-3333-4333-8333-333333333333';
  const first = await (await activate(database, { name: 'Alice-old', deviceSeed: firstSeed })).json();
  const second = await (await activate(database, { name: 'Alice-mid', deviceSeed: secondSeed })).json();
  const third = await (await activate(database, { name: 'Alice', deviceSeed: thirdSeed })).json();
  const firstRequestId = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';

  assert.equal(
    (
      await requestAdmin(database, `/api/admin/users/${encodeURIComponent(first.userId)}/merge`, {
        method: 'POST',
        body: JSON.stringify({ targetUserId: second.userId, requestId: firstRequestId })
      })
    ).status,
    200
  );
  assert.equal(
    (
      await requestAdmin(database, `/api/admin/users/${encodeURIComponent(second.userId)}/merge`, {
        method: 'POST',
        body: JSON.stringify({ targetUserId: third.userId })
      })
    ).status,
    200
  );

  const aliasSeed = '44444444-4444-4444-8444-444444444444';
  const aliasActivationResponse = await activate(database, { name: 'Alice-old', deviceSeed: aliasSeed });
  assert.equal(aliasActivationResponse.status, 200);
  const aliasIdentity = await aliasActivationResponse.json();
  assert.equal(aliasIdentity.userId, third.userId);
  assert.equal((await getClientConfig(database, aliasIdentity, aliasSeed)).status, 200);
  const oldAlias = database.queryAll('SELECT merged_into_user_id FROM users WHERE id = ?', first.userId)[0];
  assert.equal(oldAlias.merged_into_user_id, third.userId);

  const replay = await requestAdmin(database, `/api/admin/users/${encodeURIComponent(first.userId)}/merge`, {
    method: 'POST',
    body: JSON.stringify({ targetUserId: second.userId, requestId: firstRequestId })
  });
  assert.equal(replay.status, 200);
  const replayBody = await replay.json();
  assert.equal(replayBody.alreadyMerged, true);
  assert.equal(replayBody.targetUserId, second.userId);
});

test('use_source removes a target override when the source follows global config', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const source = await (
    await activate(database, { name: 'Source', deviceSeed: '11111111-1111-4111-8111-111111111111' })
  ).json();
  const target = await (
    await activate(database, { name: 'Target', deviceSeed: '22222222-2222-4222-8222-222222222222' })
  ).json();
  assert.equal(
    (await updateAdminUserConfig(database, target.userId, { subscriptionUrl: 'https://example.com/target' })).status,
    200
  );

  const merge = await requestAdmin(database, `/api/admin/users/${encodeURIComponent(source.userId)}/merge`, {
    method: 'POST',
    body: JSON.stringify({ targetUserId: target.userId, configResolution: 'use_source' })
  });
  assert.equal(merge.status, 200);
  assert.equal(database.queryAll('SELECT user_id FROM user_remote_config WHERE user_id = ?', target.userId).length, 0);
});

test('merge request ids cannot report success for a different active source user', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const first = await (
    await activate(database, { name: 'Alice-old', deviceSeed: '11111111-1111-4111-8111-111111111111' })
  ).json();
  const second = await (
    await activate(database, { name: 'Alice-other', deviceSeed: '22222222-2222-4222-8222-222222222222' })
  ).json();
  const target = await (
    await activate(database, { name: 'Alice', deviceSeed: '33333333-3333-4333-8333-333333333333' })
  ).json();
  const requestId = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';

  const firstMerge = await requestAdmin(database, `/api/admin/users/${encodeURIComponent(first.userId)}/merge`, {
    method: 'POST',
    body: JSON.stringify({ targetUserId: target.userId, requestId })
  });
  assert.equal(firstMerge.status, 200);
  const collision = await requestAdmin(database, `/api/admin/users/${encodeURIComponent(second.userId)}/merge`, {
    method: 'POST',
    body: JSON.stringify({ targetUserId: target.userId, requestId })
  });
  assert.equal(collision.status, 409);
  await assertWorkerError(collision, 409, 'merge request conflict');
  const secondUser = database.queryAll('SELECT status, merged_into_user_id FROM users WHERE id = ?', second.userId)[0];
  assert.equal(secondUser.status, 'active');
  assert.equal(secondUser.merged_into_user_id, null);
});

test('merge batch rejects a target that became an alias after the preview read', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const source = await (
    await activate(database, { name: 'Source', deviceSeed: '11111111-1111-4111-8111-111111111111' })
  ).json();
  const target = await (
    await activate(database, { name: 'Target', deviceSeed: '22222222-2222-4222-8222-222222222222' })
  ).json();
  const ultimate = await (
    await activate(database, { name: 'Ultimate', deviceSeed: '33333333-3333-4333-8333-333333333333' })
  ).json();
  let interceptBatch = true;
  const racedDatabase = {
    ...database,
    async batch(statements) {
      if (interceptBatch) {
        interceptBatch = false;
        const targetMerge = await requestAdmin(
          database,
          `/api/admin/users/${encodeURIComponent(target.userId)}/merge`,
          { method: 'POST', body: JSON.stringify({ targetUserId: ultimate.userId }) }
        );
        assert.equal(targetMerge.status, 200);
      }
      return database.batch(statements);
    }
  };

  const racedMerge = await requestAdmin(racedDatabase, `/api/admin/users/${encodeURIComponent(source.userId)}/merge`, {
    method: 'POST',
    body: JSON.stringify({ targetUserId: target.userId })
  });
  assert.equal(racedMerge.status, 409);
  await assertWorkerError(racedMerge, 409, 'merge state changed');
  const sourceUser = database.queryAll('SELECT status, merged_into_user_id FROM users WHERE id = ?', source.userId)[0];
  assert.equal(sourceUser.status, 'active');
  assert.equal(sourceUser.merged_into_user_id, null);
});

test('merge batch rejects a target config created after conflict evaluation', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const source = await (
    await activate(database, { name: 'Source', deviceSeed: '11111111-1111-4111-8111-111111111111' })
  ).json();
  const target = await (
    await activate(database, { name: 'Target', deviceSeed: '22222222-2222-4222-8222-222222222222' })
  ).json();
  assert.equal(
    (await updateAdminUserConfig(database, source.userId, { subscriptionUrl: 'https://example.com/source' })).status,
    200
  );
  let interceptBatch = true;
  const racedDatabase = {
    ...database,
    async batch(statements) {
      if (interceptBatch) {
        interceptBatch = false;
        await database
          .prepare(
            `INSERT INTO user_remote_config (user_id, enabled, subscription_url, rule_profile, updated_at)
             VALUES (?, 1, ?, 'ruleset', ?)`
          )
          .bind(target.userId, 'https://example.com/concurrent', '2026-07-19T01:02:03.000Z')
          .run();
      }
      return database.batch(statements);
    }
  };

  const racedMerge = await requestAdmin(racedDatabase, `/api/admin/users/${encodeURIComponent(source.userId)}/merge`, {
    method: 'POST',
    body: JSON.stringify({ targetUserId: target.userId })
  });
  assert.equal(racedMerge.status, 409);
  await assertWorkerError(racedMerge, 409, 'merge state changed');
  const targetConfig = database.queryAll(
    'SELECT subscription_url FROM user_remote_config WHERE user_id = ?',
    target.userId
  )[0];
  assert.equal(targetConfig.subscription_url, 'https://example.com/concurrent');
});

test('merge batch rejects a notice revision changed after conflict evaluation', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const source = await (
    await activate(database, { name: 'Source', deviceSeed: '11111111-1111-4111-8111-111111111111' })
  ).json();
  const target = await (
    await activate(database, { name: 'Target', deviceSeed: '22222222-2222-4222-8222-222222222222' })
  ).json();
  assert.equal(
    (
      await requestAdminConfig(
        database,
        `/api/admin/users/${encodeURIComponent(source.userId)}/notice`,
        JSON.stringify({
          enabled: true,
          message: '原通知',
          tone: 'info',
          durationMinutes: 60,
          requestId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa'
        })
      )
    ).status,
    200
  );
  let interceptBatch = true;
  const racedDatabase = {
    ...database,
    async batch(statements) {
      if (interceptBatch) {
        interceptBatch = false;
        await database
          .prepare('UPDATE user_notices SET revision = revision + 1, message = ? WHERE user_id = ?')
          .bind('并发通知', source.userId)
          .run();
      }
      return database.batch(statements);
    }
  };

  const racedMerge = await requestAdmin(racedDatabase, `/api/admin/users/${encodeURIComponent(source.userId)}/merge`, {
    method: 'POST',
    body: JSON.stringify({ targetUserId: target.userId })
  });
  await assertWorkerError(racedMerge, 409, 'merge state changed');
  const sourceUser = database.queryAll('SELECT status, merged_into_user_id FROM users WHERE id = ?', source.userId)[0];
  assert.equal(sourceUser.status, 'active');
  assert.equal(sourceUser.merged_into_user_id, null);
  assert.equal(
    database.queryAll('SELECT message FROM user_notices WHERE user_id = ?', source.userId)[0].message,
    '并发通知'
  );
  assert.equal(database.queryAll('SELECT message FROM user_notices WHERE user_id = ?', target.userId).length, 0);
});

test('traffic reports use the device owner committed by a concurrent user merge', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const sourceSeed = '11111111-1111-4111-8111-111111111111';
  const source = await (await activate(database, { name: 'Source', deviceSeed: sourceSeed })).json();
  const target = await (
    await activate(database, { name: 'Target', deviceSeed: '22222222-2222-4222-8222-222222222222' })
  ).json();
  let interceptBatch = true;
  const racedDatabase = {
    ...database,
    async batch(statements) {
      if (interceptBatch) {
        interceptBatch = false;
        const merge = await requestAdmin(database, `/api/admin/users/${encodeURIComponent(source.userId)}/merge`, {
          method: 'POST',
          body: JSON.stringify({ targetUserId: target.userId })
        });
        assert.equal(merge.status, 200);
      }
      return database.batch(statements);
    }
  };

  const response = await reportTraffic(racedDatabase, source, sourceSeed, {
    reportId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
    uploadDelta: 1234,
    downloadDelta: 5678
  });
  assert.equal(response.status, 200);
  const [report] = database.queryAll(
    'SELECT user_id FROM traffic_reports WHERE id = ?',
    'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa'
  );
  assert.equal(report.user_id, target.userId);
  const [daily] = database.queryAll(
    'SELECT user_id, upload_bytes, download_bytes FROM traffic_daily WHERE device_id = ?',
    source.deviceId
  );
  assert.equal(daily.user_id, target.userId);
  assert.equal(daily.upload_bytes, 1234);
  assert.equal(daily.download_bytes, 5678);
  const body = await response.json();
  assert.equal(body.traffic.totalUpload, 1234);
  assert.equal(body.traffic.totalDownload, 5678);
});

test('traffic report deduplication survives audit cleanup and rejects a reused id with a changed payload', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const deviceSeed = '11111111-1111-4111-8111-111111111111';
  const identity = await (await activate(database, { name: 'Alice', deviceSeed })).json();
  const input = {
    reportId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
    uploadDelta: 1234,
    downloadDelta: 5678,
    reportedAt: '2026-08-01T01:02:03.000Z',
    appVersion: '1.6.6'
  };

  const accepted = await reportTraffic(database, identity, deviceSeed, input);
  assert.equal(accepted.status, 200);
  assert.equal((await accepted.json()).duplicate, undefined);
  assert.equal(database.queryAll('SELECT COUNT(*) AS count FROM traffic_reports')[0].count, 1);
  const [proof] = database.queryAll(
    `SELECT
       payload_hash,
       legacy_device_id,
       legacy_upload_delta,
       legacy_download_delta,
       legacy_reported_at
     FROM traffic_report_dedup
     WHERE id = ?`,
    input.reportId
  );
  assert.match(proof.payload_hash, /^[0-9a-f]{64}$/);
  assert.equal(proof.legacy_device_id, null);
  assert.equal(proof.legacy_upload_delta, null);
  assert.equal(proof.legacy_download_delta, null);
  assert.equal(proof.legacy_reported_at, null);

  const cleanup = await cleanupExpiredData({ DB: database }, Date.now() + 91 * 24 * 60 * 60 * 1000);
  assert.equal(cleanup.deletedReportRows, 1);
  assert.deepEqual(database.queryAll('SELECT id FROM traffic_reports'), []);
  assert.deepEqual(
    database.queryAll('SELECT id FROM traffic_report_dedup').map((row) => ({ ...row })),
    [{ id: input.reportId }]
  );

  const retry = await reportTraffic(database, identity, deviceSeed, input);
  assert.equal(retry.status, 200);
  const retried = await retry.json();
  assert.equal(retried.duplicate, true);
  assert.equal(retried.anomaly, false);

  for (const changedInput of [
    { ...input, downloadDelta: input.downloadDelta + 1 },
    { ...input, reportedAt: '2026-08-01T01:02:04.000Z' }
  ]) {
    const conflict = await reportTraffic(database, identity, deviceSeed, changedInput);
    await assertWorkerError(conflict, 409, 'report id conflict', 'REPORT_ID_CONFLICT');
  }

  const [daily] = database.queryAll(
    'SELECT upload_bytes, download_bytes FROM traffic_daily WHERE device_id = ?',
    identity.deviceId
  );
  assert.deepEqual({ ...daily }, { upload_bytes: input.uploadDelta, download_bytes: input.downloadDelta });

  const upgradedAppRetry = await reportTraffic(database, identity, deviceSeed, { ...input, appVersion: '1.6.7' });
  assert.equal(upgradedAppRetry.status, 200);
  assert.equal((await upgradedAppRetry.json()).duplicate, true);
});

test('zero-traffic heartbeats stay idempotent without permanent proofs and do not reserve report ids', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const deviceSeed = '11111111-1111-4111-8111-111111111111';
  const identity = await (await activate(database, { name: 'Alice', deviceSeed })).json();
  const input = {
    reportId: 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb',
    uploadDelta: 0,
    downloadDelta: 0,
    reportedAt: '2026-08-01T01:02:03.000Z',
    appVersion: '1.6.6'
  };

  assert.equal((await reportTraffic(database, identity, deviceSeed, input)).status, 200);
  const retry = await reportTraffic(database, identity, deviceSeed, input);
  assert.equal(retry.status, 200);
  assert.equal((await retry.json()).duplicate, undefined);
  assert.equal(database.queryAll('SELECT COUNT(*) AS count FROM traffic_report_dedup')[0].count, 0);
  assert.equal(database.queryAll('SELECT COUNT(*) AS count FROM traffic_reports')[0].count, 0);
  assert.equal(database.queryAll('SELECT COUNT(*) AS count FROM traffic_daily')[0].count, 0);

  const counted = await reportTraffic(database, identity, deviceSeed, { ...input, uploadDelta: 1 });
  assert.equal(counted.status, 200);
  assert.equal((await counted.json()).duplicate, undefined);
  const duplicate = await reportTraffic(database, identity, deviceSeed, { ...input, uploadDelta: 1 });
  assert.equal(duplicate.status, 200);
  assert.equal((await duplicate.json()).duplicate, true);
  assert.equal(database.queryAll('SELECT COUNT(*) AS count FROM traffic_report_dedup')[0].count, 1);
  assert.equal(database.queryAll('SELECT COUNT(*) AS count FROM traffic_reports')[0].count, 1);
  assert.equal(database.queryAll('SELECT upload_bytes FROM traffic_daily')[0].upload_bytes, 1);
});

test('the first retry of a migrated audit row seals its exact payload without recounting traffic', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const deviceSeed = '11111111-1111-4111-8111-111111111111';
  const identity = await (await activate(database, { name: 'Alice', deviceSeed })).json();
  const receivedAt = new Date();
  const trafficDate = toTrafficDateKey(receivedAt);
  const input = {
    reportId: 'cccccccc-cccc-4ccc-8ccc-cccccccccccc',
    uploadDelta: 321,
    downloadDelta: 654,
    reportedAt: '2026-08-01T02:03:04.000Z',
    appVersion: '1.6.6'
  };

  database.exec('DROP TABLE traffic_report_dedup');
  await database
    .prepare(
      `INSERT INTO traffic_reports
         (id, user_id, device_id, upload_delta, download_delta, reported_at, created_at)
       VALUES (?, ?, ?, ?, ?, ?, ?)`
    )
    .bind(
      input.reportId,
      identity.userId,
      identity.deviceId,
      input.uploadDelta,
      input.downloadDelta,
      input.reportedAt,
      receivedAt.toISOString()
    )
    .run();
  await database
    .prepare(
      `INSERT INTO traffic_daily
         (user_id, device_id, date, upload_bytes, download_bytes, updated_at)
       VALUES (?, ?, ?, ?, ?, ?)`
    )
    .bind(
      identity.userId,
      identity.deviceId,
      trafficDate,
      input.uploadDelta,
      input.downloadDelta,
      receivedAt.toISOString()
    )
    .run();
  database.exec(trafficDedupMigration);

  const retry = await reportTraffic(database, identity, deviceSeed, input);
  assert.equal(retry.status, 200);
  assert.equal((await retry.json()).duplicate, true);
  const [proof] = database.queryAll(
    `SELECT payload_hash, legacy_device_id, legacy_upload_delta, legacy_download_delta, legacy_reported_at
     FROM traffic_report_dedup WHERE id = ?`,
    input.reportId
  );
  assert.match(proof.payload_hash, /^[0-9a-f]{64}$/);
  assert.equal(proof.legacy_device_id, null);
  assert.equal(proof.legacy_upload_delta, null);
  assert.equal(proof.legacy_download_delta, null);
  assert.equal(proof.legacy_reported_at, null);
  const [daily] = database.queryAll(
    'SELECT upload_bytes, download_bytes FROM traffic_daily WHERE device_id = ?',
    identity.deviceId
  );
  assert.deepEqual({ ...daily }, { upload_bytes: input.uploadDelta, download_bytes: input.downloadDelta });

  const conflict = await reportTraffic(database, identity, deviceSeed, {
    ...input,
    reportedAt: '2026-08-01T02:03:05.000Z'
  });
  await assertWorkerError(conflict, 409, 'report id conflict', 'REPORT_ID_CONFLICT');
});

test('a report accepted between schema migration and Worker rollout self-heals its missing proof', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const deviceSeed = '11111111-1111-4111-8111-111111111111';
  const identity = await (await activate(database, { name: 'Alice', deviceSeed })).json();
  const receivedAt = new Date();
  const input = {
    reportId: 'dddddddd-dddd-4ddd-8ddd-dddddddddddd',
    uploadDelta: 111,
    downloadDelta: 222,
    reportedAt: '2026-08-01T03:04:05.000Z',
    appVersion: '1.6.6'
  };
  await database
    .prepare(
      `INSERT INTO traffic_reports
         (id, user_id, device_id, upload_delta, download_delta, reported_at, created_at)
       VALUES (?, ?, ?, ?, ?, ?, ?)`
    )
    .bind(
      input.reportId,
      identity.userId,
      identity.deviceId,
      input.uploadDelta,
      input.downloadDelta,
      input.reportedAt,
      receivedAt.toISOString()
    )
    .run();
  await database
    .prepare(
      `INSERT INTO traffic_daily
         (user_id, device_id, date, upload_bytes, download_bytes, updated_at)
       VALUES (?, ?, ?, ?, ?, ?)`
    )
    .bind(
      identity.userId,
      identity.deviceId,
      toTrafficDateKey(receivedAt),
      input.uploadDelta,
      input.downloadDelta,
      receivedAt.toISOString()
    )
    .run();

  const retry = await reportTraffic(database, identity, deviceSeed, input);
  assert.equal(retry.status, 200);
  assert.equal((await retry.json()).duplicate, true);
  assert.match(
    database.queryAll('SELECT payload_hash FROM traffic_report_dedup WHERE id = ?', input.reportId)[0].payload_hash,
    /^[0-9a-f]{64}$/
  );
  const [daily] = database.queryAll(
    'SELECT upload_bytes, download_bytes FROM traffic_daily WHERE device_id = ?',
    identity.deviceId
  );
  assert.deepEqual({ ...daily }, { upload_bytes: input.uploadDelta, download_bytes: input.downloadDelta });
});

test('a concurrent merge cannot recreate a source user config override', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const source = await (
    await activate(database, { name: 'Source', deviceSeed: '11111111-1111-4111-8111-111111111111' })
  ).json();
  const target = await (
    await activate(database, { name: 'Target', deviceSeed: '22222222-2222-4222-8222-222222222222' })
  ).json();
  assert.equal(
    (await updateAdminUserConfig(database, target.userId, { subscriptionUrl: 'https://example.com/target' })).status,
    200
  );
  let interceptWrite = true;
  const racedDatabase = {
    ...database,
    prepare(sql) {
      const statement = database.prepare(sql);
      if (!interceptWrite || !sql.includes('INSERT INTO user_remote_config (user_id,')) return statement;
      return {
        bind(...bindings) {
          const bound = statement.bind(...bindings);
          return {
            async run() {
              interceptWrite = false;
              const merge = await requestAdmin(
                database,
                `/api/admin/users/${encodeURIComponent(source.userId)}/merge`,
                { method: 'POST', body: JSON.stringify({ targetUserId: target.userId }) }
              );
              assert.equal(merge.status, 200);
              return bound.run();
            }
          };
        }
      };
    }
  };

  const response = await updateAdminUserConfig(racedDatabase, source.userId, {
    subscriptionUrl: 'https://example.com/stale-source'
  });
  assert.equal(response.status, 404);
  await assertWorkerError(response, 404, 'unknown user');
  assert.equal(database.queryAll('SELECT user_id FROM user_remote_config WHERE user_id = ?', source.userId).length, 0);
  const [targetConfig] = database.queryAll(
    'SELECT subscription_url FROM user_remote_config WHERE user_id = ?',
    target.userId
  );
  assert.equal(targetConfig.subscription_url, 'https://example.com/target');
});

test('client config reads the device current owner after a concurrent merge', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const sourceSeed = '11111111-1111-4111-8111-111111111111';
  const source = await (await activate(database, { name: 'Source', deviceSeed: sourceSeed })).json();
  const target = await (
    await activate(database, { name: 'Target', deviceSeed: '22222222-2222-4222-8222-222222222222' })
  ).json();
  assert.equal(
    (await updateAdminUserConfig(database, source.userId, { subscriptionUrl: 'https://example.com/source' })).status,
    200
  );
  assert.equal(
    (await updateAdminUserConfig(database, target.userId, { subscriptionUrl: 'https://example.com/target' })).status,
    200
  );
  const requestId = crypto.randomUUID();
  const write = () =>
    updateClientConfigWithRequestId(database, source, sourceSeed, requestId, { ruleProfile: 'subscription' });
  assert.equal((await (await write()).json()).config.subscriptionUrl, 'https://example.com/source');
  let interceptRead = true;
  const racedDatabase = {
    ...database,
    prepare(sql) {
      const statement = database.prepare(sql);
      if (!interceptRead || !sql.includes('INNER JOIN remote_config ON remote_config.id = 1')) return statement;
      return {
        bind(...bindings) {
          const bound = statement.bind(...bindings);
          return {
            async first() {
              interceptRead = false;
              const merge = await requestAdmin(
                database,
                `/api/admin/users/${encodeURIComponent(source.userId)}/merge`,
                {
                  method: 'POST',
                  body: JSON.stringify({ targetUserId: target.userId, configResolution: 'keep_target' })
                }
              );
              assert.equal(merge.status, 200);
              return bound.first();
            }
          };
        }
      };
    }
  };

  const response = await getClientConfig(racedDatabase, source, sourceSeed);
  assert.equal(response.status, 200);
  const body = await response.json();
  assert.equal(body.config.subscriptionUrl, 'https://example.com/target');
  assert.equal(body.profile.userId, source.userId);
  assert.equal(body.profile.name, 'Target');
  const replay = await (await write()).json();
  assert.equal(replay.alreadyApplied, true);
  assert.equal(replay.config.subscriptionUrl, 'https://example.com/target');
});

test('a device switch between authentication and config access cannot read the new user or write to the previous one', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const seed = crypto.randomUUID();
  const source = await (await activate(database, { name: 'First', deviceSeed: seed })).json();
  const target = await (await activate(database, { name: 'Second', deviceSeed: crypto.randomUUID() })).json();
  await updateAdminUserConfig(database, target.userId, { subscriptionUrl: 'https://example.org/private' });

  database.exec(`CREATE TRIGGER switch_on_heartbeat AFTER UPDATE OF last_seen_at ON devices
    BEGIN UPDATE devices SET user_id = '${target.userId}' WHERE id = NEW.id; END;`);
  await assertWorkerError(await getClientConfig(database, source, seed), 409, 'device state changed');
  database.exec('DROP TRIGGER switch_on_heartbeat');
  await activate(database, { name: 'First', deviceSeed: seed });
  database.exec(`CREATE TRIGGER switch_on_claim AFTER INSERT ON device_request_nonces
    BEGIN UPDATE devices SET user_id = '${target.userId}' WHERE id = NEW.device_id; END;`);
  const write = await updateClientConfigWithRequestId(database, source, seed, crypto.randomUUID(), {
    ruleProfile: 'subscription'
  });
  await assertWorkerError(write, 409, 'device state changed');
  assert.equal(database.queryAll('SELECT user_id FROM user_remote_config WHERE user_id = ?', source.userId).length, 0);
  assert.equal(database.queryAll('SELECT request_id FROM device_request_nonces').length, 0);
});

test('an orphaned existing user atomically accepts concurrent fresh devices', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  await database
    .prepare('INSERT INTO users (id, name, normalized_name, status, created_at) VALUES (?, ?, ?, ?, ?)')
    .bind('orphan-user', 'Alice', 'alice', 'active', '2026-07-13T00:00:00.000Z')
    .run();

  const responses = await Promise.all([
    activate(database, {
      name: 'Alice',
      deviceSeed: '11111111-1111-4111-8111-111111111111'
    }),
    activate(database, {
      name: ' Alice ',
      deviceSeed: '22222222-2222-4222-8222-222222222222'
    })
  ]);

  assert.deepEqual(responses.map((response) => response.status).sort(), [200, 200]);
  assert.deepEqual(await Promise.all(responses.map(async (response) => (await response.json()).userId)), [
    'orphan-user',
    'orphan-user'
  ]);
  assert.equal(database.queryAll('SELECT id FROM devices WHERE user_id = ?', 'orphan-user').length, 2);
});

test('an existing device can switch to another existing user name', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const firstSeed = '11111111-1111-4111-8111-111111111111';
  const bobSeed = '22222222-2222-4222-8222-222222222222';
  const today = toTrafficDateKey(new Date());

  const first = await activate(database, { name: 'Alice', deviceSeed: firstSeed });
  assert.equal(first.status, 200);
  const firstIdentity = await first.json();
  await database
    .prepare(
      `INSERT INTO traffic_daily
         (user_id, device_id, date, upload_bytes, download_bytes, updated_at)
       VALUES (?, ?, ?, ?, ?, ?)`
    )
    .bind(firstIdentity.userId, firstIdentity.deviceId, today, 100, 200, new Date().toISOString())
    .run();

  const bob = await activate(database, {
    name: 'Bob',
    deviceSeed: bobSeed
  });
  assert.equal(bob.status, 200);
  const bobIdentity = await bob.json();
  await database
    .prepare(
      `INSERT INTO traffic_daily
         (user_id, device_id, date, upload_bytes, download_bytes, updated_at)
       VALUES (?, ?, ?, ?, ?, ?)`
    )
    .bind(bobIdentity.userId, bobIdentity.deviceId, today, 700, 900, new Date().toISOString())
    .run();
  const configWrite = await updateAdminUserConfig(database, bobIdentity.userId, {
    subscriptionUrl: 'https://example.com/bob-sub'
  });
  assert.equal(configWrite.status, 200);

  const switched = await activate(database, { name: 'Bob', deviceSeed: firstSeed });
  assert.equal(switched.status, 200);
  const switchedIdentity = await switched.json();
  assert.equal(switchedIdentity.userId, bobIdentity.userId);
  assert.equal(switchedIdentity.name, bobIdentity.name);
  assert.equal(switchedIdentity.deviceId, firstIdentity.deviceId);
  assert.deepEqual(trafficWithoutTimestamp(switchedIdentity.traffic), {
    date: today,
    totalUpload: 700,
    totalDownload: 900,
    deviceTotalUpload: 0,
    deviceTotalDownload: 0,
    todayUpload: 700,
    todayDownload: 900
  });
  assert.equal(
    database.queryAll('SELECT user_id FROM devices WHERE device_seed = ?', firstSeed)[0]?.user_id,
    bobIdentity.userId
  );
  const aliceHistory = database.queryAll(
    `SELECT user_id, device_id, upload_bytes, download_bytes
     FROM traffic_daily
     WHERE user_id = ? AND device_id = ?`,
    firstIdentity.userId,
    firstIdentity.deviceId
  );
  assert.equal(aliceHistory.length, 1);
  assert.deepEqual(
    { ...aliceHistory[0] },
    {
      user_id: firstIdentity.userId,
      device_id: firstIdentity.deviceId,
      upload_bytes: 100,
      download_bytes: 200
    }
  );

  const config = await getClientConfig(database, switchedIdentity, firstSeed);
  assert.equal(config.status, 200);
  const configBody = await config.json();
  assert.equal(configBody.config.subscriptionUrl, 'https://example.com/bob-sub');
  assert.equal(
    database.queryAll('SELECT user_id FROM user_remote_config WHERE user_id = ?', bobIdentity.userId).length,
    1
  );
});

test('activation rejects malformed JSON as a bad request', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());

  const response = await worker.fetch(
    new Request('https://worker.example/api/activate', {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: '{'
    }),
    {
      DB: database,
      REGISTRATION_PASSPHRASE: registrationPassphrase
    }
  );

  assert.equal(response.status, 400);
  const requestId = response.headers.get('x-request-id');
  assert.match(requestId ?? '', /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i);
  assert.deepEqual(await response.json(), {
    error: 'invalid json',
    code: 'INVALID_JSON',
    requestId
  });
});

test('JSON write routes reject unsupported media types and invalid declared lengths before reading', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const env = {
    DB: database,
    REGISTRATION_PASSPHRASE: registrationPassphrase
  };

  const wrongType = await worker.fetch(
    new Request('https://worker.example/api/activate', {
      method: 'POST',
      headers: { 'content-type': 'text/plain' },
      body: '{}'
    }),
    env
  );
  await assertWorkerError(wrongType, 415, 'unsupported media type', 'UNSUPPORTED_MEDIA_TYPE');

  for (const declaredLength of ['-1', '1.5', 'not-a-number']) {
    const request = createStreamRequest('/api/activate', [new TextEncoder().encode('{}')], {
      'content-length': declaredLength
    });
    const response = await worker.fetch(request, env);
    await assertWorkerError(response, 400, 'invalid content length', 'INVALID_CONTENT_LENGTH');
  }
});

test('a whitespace-only admin token keeps the admin API disabled', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());

  const response = await worker.fetch(new Request('https://worker.example/api/admin/users'), {
    DB: database,
    REGISTRATION_PASSPHRASE: registrationPassphrase,
    ADMIN_TOKEN: '   '
  });

  assert.equal(response.status, 403);
  await assertWorkerError(response, 403, 'admin disabled');
});

test('a valid admin token performs only a read-only rate-limit precheck with zero writes', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const rateLimitWrites = [];
  const rateLimitReads = [];
  const observedDatabase = {
    ...database,
    prepare(sql) {
      if (/\brate_limits\b/i.test(sql)) {
        if (/^\s*SELECT\b/i.test(sql)) rateLimitReads.push(sql);
        else rateLimitWrites.push(sql);
      }
      return database.prepare(sql);
    }
  };

  const response = await worker.fetch(
    new Request('https://worker.example/api/admin/users', {
      headers: { authorization: `Bearer ${adminToken}`, 'cf-connecting-ip': '203.0.113.10' }
    }),
    {
      DB: observedDatabase,
      REGISTRATION_PASSPHRASE: registrationPassphrase,
      ADMIN_TOKEN: adminToken
    }
  );

  assert.equal(response.status, 200);
  assert.equal(rateLimitReads.length, 1);
  assert.deepEqual(rateLimitWrites, []);
});

test('invalid admin tokens consume the failure window and return 429 without extra writes after the threshold', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const requestInvalidAdmin = () =>
    worker.fetch(
      new Request('https://worker.example/api/admin/users', {
        headers: { authorization: 'Bearer invalid-admin-token', 'cf-connecting-ip': '203.0.113.11' }
      }),
      {
        DB: database,
        REGISTRATION_PASSPHRASE: registrationPassphrase,
        ADMIN_TOKEN: adminToken
      }
    );

  for (let attempt = 1; attempt <= 10; attempt += 1) {
    await assertWorkerError(await requestInvalidAdmin(), 403, 'forbidden', 'FORBIDDEN');
  }
  await assertWorkerError(await requestInvalidAdmin(), 429, 'too many attempts', 'TOO_MANY_ATTEMPTS');

  assert.deepEqual(
    database
      .queryAll('SELECT attempts FROM rate_limits WHERE key = ?', 'admin:203.0.113.11')
      .map((row) => row.attempts),
    [10]
  );
});

test('admin rate limit blocks even a valid token once locked out and recovers after expiry or sub-threshold login', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const clientIp = '203.0.113.12';
  const requestAdminToken = (token) =>
    worker.fetch(
      new Request('https://worker.example/api/admin/users', {
        headers: { authorization: `Bearer ${token}`, 'cf-connecting-ip': clientIp }
      }),
      {
        DB: database,
        REGISTRATION_PASSPHRASE: registrationPassphrase,
        ADMIN_TOKEN: adminToken
      }
    );

  for (let attempt = 1; attempt <= 3; attempt += 1) {
    await assertWorkerError(await requestAdminToken('invalid-admin-token'), 403, 'forbidden', 'FORBIDDEN');
  }
  assert.equal((await requestAdminToken(adminToken)).status, 200);
  assert.deepEqual(database.queryAll('SELECT attempts FROM rate_limits WHERE key = ?', `admin:${clientIp}`), []);

  for (let attempt = 1; attempt <= 10; attempt += 1) {
    await assertWorkerError(await requestAdminToken('invalid-admin-token'), 403, 'forbidden', 'FORBIDDEN');
  }

  await assertWorkerError(await requestAdminToken(adminToken), 429, 'too many attempts', 'TOO_MANY_ATTEMPTS');
  assert.deepEqual(
    database.queryAll('SELECT attempts FROM rate_limits WHERE key = ?', `admin:${clientIp}`).map((row) => row.attempts),
    [10]
  );

  database
    .prepare('UPDATE rate_limits SET reset_at = ? WHERE key = ?')
    .bind(Date.now() - 1, `admin:${clientIp}`)
    .run();
  assert.equal((await requestAdminToken(adminToken)).status, 200);
  await assertWorkerError(await requestAdminToken('invalid-admin-token'), 403, 'forbidden', 'FORBIDDEN');
  assert.deepEqual(
    database.queryAll('SELECT attempts FROM rate_limits WHERE key = ?', `admin:${clientIp}`).map((row) => row.attempts),
    [1]
  );
});

test('admin workspace serves a private console with restricted assets and compatible controls', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const response = await worker.fetch(new Request('https://worker.example/admin'), {
    DB: database,
    REGISTRATION_PASSPHRASE: registrationPassphrase,
    ADMIN_TOKEN: adminToken
  });

  assert.equal(response.status, 200);
  assert.equal(response.headers.get('cache-control'), 'no-store, no-transform');
  const contentSecurityPolicy = response.headers.get('content-security-policy') ?? '';
  assert.match(contentSecurityPolicy, /frame-ancestors 'none'/);
  assert.match(contentSecurityPolicy, /script-src 'self'/);
  assert.doesNotMatch(contentSecurityPolicy, /script-src[^;]*'unsafe-inline'/);
  assert.match(contentSecurityPolicy, /(?:^|; )style-src 'self'(?:;|$)/);
  assert.match(contentSecurityPolicy, /style-src-attr 'unsafe-inline'/);
  assert.doesNotMatch(contentSecurityPolicy, /static\.cloudflareinsights\.com/);
  assert.match(contentSecurityPolicy, /connect-src 'self'/);
  assert.equal(response.headers.get('x-content-type-options'), 'nosniff');
  const page = await response.text();
  assert.match(page, /<link rel="stylesheet" href="\/admin\/assets\/app\.css" \/>/);
  assert.match(page, /<script src="\/admin\/assets\/app\.js" defer><\/script>/);
  assert.doesNotMatch(page, /<script>([\s\S]*?)<\/script>/);
  assert.doesNotMatch(page, /<style>([\s\S]*?)<\/style>/);

  const scriptResponse = await worker.fetch(new Request('https://worker.example/admin/assets/app.js'), {
    DB: database,
    REGISTRATION_PASSPHRASE: registrationPassphrase,
    ADMIN_TOKEN: adminToken
  });
  assert.equal(scriptResponse.status, 200);
  assert.equal(scriptResponse.headers.get('content-type'), 'text/javascript; charset=utf-8');
  assert.equal(scriptResponse.headers.get('x-content-type-options'), 'nosniff');
  const script = await scriptResponse.text();
  assert.doesNotThrow(() => new Function(script));
  assert.doesNotMatch(script, /localStorage|sessionStorage|\.innerHTML|\.outerHTML|insertAdjacentHTML/);

  const styleResponse = await worker.fetch(new Request('https://worker.example/admin/assets/app.css'), {
    DB: database,
    REGISTRATION_PASSPHRASE: registrationPassphrase,
    ADMIN_TOKEN: adminToken
  });
  assert.equal(styleResponse.status, 200);
  assert.equal(styleResponse.headers.get('content-type'), 'text/css; charset=utf-8');
  const dom = new JSDOM(page, { runScripts: 'outside-only', url: 'https://worker.example/admin' });
  context.after(() => dom.window.close());
  const { document } = dom.window;
  const style = document.createElement('style');
  style.textContent = await styleResponse.text();
  document.head.append(style);
  dom.window.eval(script);
  assert.equal(dom.window.getComputedStyle(document.querySelector('.users-table')).tableLayout, 'fixed');
  assert.equal(document.getElementById('adminWorkspace').hidden, true);
  assert.equal(document.getElementById('changeToken').getAttribute('aria-expanded'), 'true');
  assert.deepEqual(
    [...document.querySelectorAll('[data-trend-range]')].map((b) => b.dataset.trendRange),
    ['hour', 'day', 'month']
  );
  assert.deepEqual(
    [...document.querySelectorAll('[data-drawer-tab]')].map((b) => b.dataset.drawerTab),
    ['config', 'profile', 'traffic', 'merge']
  );
  assert.deepEqual(
    [...document.getElementById('userCanEditManagedConfig').options].map((o) => o.value),
    ['inherit', 'true', 'false']
  );
  for (const id of ['globalRuleProfile', 'userRuleProfile']) {
    assert.deepEqual([...document.getElementById(id).options].map((o) => o.value).sort(), ['ruleset', 'subscription']);
  }
  for (const id of ['globalSubscription', 'userSubscription', 'token'])
    assert.equal(document.getElementById(id).type, 'password');
  for (const id of ['userProfileName', 'userNoticeMessage', 'broadcastNoticeMessage'])
    assert.equal(document.getElementById(id).maxLength, id === 'userProfileName' ? 80 : 500);
  for (const id of ['userNoticeDuration', 'broadcastNoticeDuration']) {
    const input = document.getElementById(id);
    assert.deepEqual([input.min, input.max, input.step], ['5', '10080', '5']);
  }
  for (const id of ['selectFilteredUsers', 'broadcastNotice', 'resetSelectedNotices', 'clearSelection']) {
    assert.ok(document.getElementById(id).closest('.users-toolbar'));
  }
  assert.equal(document.querySelector('#userNoticeExpiresAt,#userNoticeEnabled,#userNoticeState,#activeUserId'), null);
  for (const removed of [
    '兼容机场',
    '本地规则',
    '全局代理',
    '直联规则',
    '代理规则',
    '异常阈值',
    '启动选择',
    'preferredNode',
    'preferredStrategy',
    'directRules',
    'proxyRules',
    'anomalyThresholdBytes'
  ]) {
    assert.equal(page.includes(removed), false, removed);
  }
});

test('admin page never uses an unsubmitted token draft for API requests', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const response = await worker.fetch(new Request('https://worker.example/admin'), {
    DB: database,
    REGISTRATION_PASSPHRASE: registrationPassphrase,
    ADMIN_TOKEN: adminToken
  });
  const page = await response.text();
  const script = await (
    await worker.fetch(new Request('https://worker.example/admin/assets/app.js'), {
      DB: database,
      REGISTRATION_PASSPHRASE: registrationPassphrase,
      ADMIN_TOKEN: adminToken
    })
  ).text();
  const requests = [];
  const dom = new JSDOM(page, {
    runScripts: 'outside-only',
    url: 'https://worker.example/admin'
  });
  context.after(() => dom.window.close());

  const document = dom.window.document;
  dom.window.fetch = async (input, init = {}) => {
    const path = String(input);
    const url = new URL(path, 'https://worker.example');
    const headers = new Headers(init.headers);
    requests.push({ path, authorization: headers.get('authorization') });
    const body = url.pathname.endsWith('/config')
      ? { config: {} }
      : url.pathname === '/api/admin/users'
        ? url.searchParams.get('offset') === '1'
          ? { users: [], page: { limit: 200, offset: 1, returned: 0, hasMore: false, nextOffset: null } }
          : {
              users: [{ id: 'user-1', name: 'Paged User' }],
              page: { limit: 200, offset: 0, returned: 1, hasMore: true, nextOffset: 1 }
            }
        : url.pathname.includes('/traffic-limit')
          ? {
              trafficLimitBytes: 695784701952,
              trafficPeriodStartedAt: '2026-08-12T00:25:00.000Z',
              trafficExpiresAt: '2026-09-11T00:25:00.000Z'
            }
          : url.pathname.includes('/traffic-trend')
            ? { points: [] }
            : { anomalies: [], page: { limit: 100, offset: 0, returned: 0, hasMore: false, nextOffset: null } };
    return new Response(JSON.stringify(body), {
      headers: { 'content-type': 'application/json' },
      status: 200
    });
  };
  dom.window.eval(script);
  const tokenInput = document.getElementById('token');
  tokenInput.value = 'committed-token';
  document
    .getElementById('authPanel')
    .dispatchEvent(new dom.window.Event('submit', { bubbles: true, cancelable: true }));
  assert.equal(tokenInput.value, '', 'the submitted token must leave the DOM before network requests settle');
  await waitFor(() => document.getElementById('adminWorkspace').hidden === false);
  assert.equal(document.getElementById('changeToken').getAttribute('aria-expanded'), 'false');
  assert.equal(tokenInput.value, '');
  assert.equal(dom.window.localStorage.length, 0);
  assert.equal(dom.window.sessionStorage.length, 0);
  assert.ok(requests.length >= 5);
  assert.ok(requests.every((request) => request.authorization === 'Bearer committed-token'));
  assert.ok(requests.some((request) => request.path.includes('/api/admin/users?limit=200&offset=1')));

  document.getElementById('changeToken').click();
  tokenInput.value = 'unsaved-token';
  const refreshButton = document.getElementById('refresh');
  const requestCount = requests.length;
  refreshButton.dispatchEvent(new dom.window.Event('pointerdown', { bubbles: true }));
  refreshButton.click();

  await waitFor(() => requests.length >= requestCount + 5);
  assert.equal(tokenInput.value, '');
  assert.equal(document.getElementById('changeToken').getAttribute('aria-expanded'), 'false');
  assert.ok(requests.slice(requestCount).every((request) => request.authorization === 'Bearer committed-token'));
});

test('admin page edits a user profile and plain-text targeted notice end to end', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const identity = await (
    await activate(database, {
      name: 'Alice',
      deviceSeed: '11111111-1111-4111-8111-111111111111'
    })
  ).json();
  const env = { DB: database, REGISTRATION_PASSPHRASE: registrationPassphrase, ADMIN_TOKEN: adminToken };
  const page = await (await worker.fetch(new Request('https://worker.example/admin'), env)).text();
  const script = await (await worker.fetch(new Request('https://worker.example/admin/assets/app.js'), env)).text();
  const dom = new JSDOM(page, { runScripts: 'outside-only', url: 'https://worker.example/admin' });
  context.after(() => dom.window.close());
  const document = dom.window.document;
  dom.window.fetch = async (input, init = {}) => {
    const url = new URL(String(input), 'https://worker.example');
    return worker.fetch(
      new Request(url, {
        method: init.method,
        headers: init.headers,
        body: typeof init.body === 'string' ? init.body : undefined
      }),
      env
    );
  };
  dom.window.eval(script);
  document.getElementById('token').value = adminToken;
  document
    .getElementById('authPanel')
    .dispatchEvent(new dom.window.Event('submit', { bubbles: true, cancelable: true }));
  await waitFor(() => document.getElementById('adminWorkspace').hidden === false);

  const globalPermissionSelect = document.getElementById('globalCanEditManagedConfig');
  assert.equal(globalPermissionSelect.value, 'true');
  globalPermissionSelect.value = 'false';
  document
    .getElementById('globalConfigForm')
    .dispatchEvent(new dom.window.Event('submit', { bubbles: true, cancelable: true }));
  await waitFor(
    () =>
      database.queryAll('SELECT can_edit_managed_config FROM remote_config WHERE id = 1')[0]
        ?.can_edit_managed_config === 0 && document.getElementById('saveGlobal').disabled === false
  );
  globalPermissionSelect.value = 'true';
  document
    .getElementById('globalConfigForm')
    .dispatchEvent(new dom.window.Event('submit', { bubbles: true, cancelable: true }));
  await waitFor(
    () =>
      database.queryAll('SELECT can_edit_managed_config FROM remote_config WHERE id = 1')[0]
        ?.can_edit_managed_config === 1 && document.getElementById('saveGlobal').disabled === false
  );

  const detailButton = [...document.querySelectorAll('button')].find((button) => button.textContent === '详情');
  assert.ok(detailButton);
  detailButton.click();
  await waitFor(() => document.getElementById('drawerContent').hidden === false);
  assert.equal(document.getElementById('userProfileName').value, 'Alice');
  assert.equal(document.getElementById('userNoticeDuration').value, '10');
  const permissionSelect = document.getElementById('userCanEditManagedConfig');
  assert.equal(permissionSelect.value, 'inherit');
  permissionSelect.value = 'false';
  permissionSelect.dispatchEvent(new dom.window.Event('change', { bubbles: true }));
  await waitFor(
    () =>
      database.queryAll('SELECT can_edit_managed_config_override FROM users WHERE id = ?', identity.userId)[0]
        ?.can_edit_managed_config_override === 0
  );
  assert.equal(permissionSelect.value, 'false');

  const profileInput = document.getElementById('userProfileName');
  profileInput.value = 'Alice 修正';
  profileInput.dispatchEvent(new dom.window.Event('input', { bubbles: true }));
  document
    .getElementById('userProfileForm')
    .dispatchEvent(new dom.window.Event('submit', { bubbles: true, cancelable: true }));
  await waitFor(
    () =>
      database.queryAll('SELECT name FROM users WHERE id = ?', identity.userId)[0]?.name === 'Alice 修正' &&
      document.getElementById('activeUserName').textContent === 'Alice 修正'
  );
  assert.equal(document.getElementById('activeUserName').textContent, 'Alice 修正');

  const message = '<img src=x onerror=alert(1)>今晚维护';
  document.getElementById('userNoticeMessage').value = message;
  document.getElementById('userNoticeTone').value = 'warning';
  document.getElementById('increaseUserNoticeDuration').click();
  assert.equal(document.getElementById('userNoticeDuration').value, '15');
  document.getElementById('decreaseUserNoticeDuration').click();
  assert.equal(document.getElementById('userNoticeDuration').value, '10');
  document.getElementById('increaseUserNoticeDuration').click();
  document
    .getElementById('userNoticeForm')
    .dispatchEvent(new dom.window.Event('submit', { bubbles: true, cancelable: true }));
  await waitFor(
    () =>
      database.queryAll('SELECT message FROM user_notices WHERE user_id = ?', identity.userId)[0]?.message === message
  );
  assert.equal(document.getElementById('userNoticeMessage').value, message);
  assert.equal(document.querySelector('img[src="x"]'), null);
  assert.equal(document.getElementById('userNoticeEnabled'), null);
  assert.equal(document.getElementById('userNoticeState'), null);
  assert.equal(
    database.queryAll('SELECT duration_minutes FROM user_notice_audit WHERE user_id = ?', identity.userId)[0]
      ?.duration_minutes,
    15
  );
  assert.equal(database.queryAll('SELECT enabled FROM user_notices WHERE user_id = ?', identity.userId)[0]?.enabled, 1);

  document.getElementById('clearUserNotice').click();
  await waitFor(
    () => database.queryAll('SELECT enabled FROM user_notices WHERE user_id = ?', identity.userId)[0]?.enabled === 0
  );
});

test('admin page broadcasts a notice to selected users and shows read receipts', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const aliceSeed = '11111111-1111-4111-8111-111111111111';
  const bobSeed = '22222222-2222-4222-8222-222222222222';
  const alice = await (
    await activate(database, { name: 'Alice', deviceSeed: aliceSeed, deviceName: 'ALICE-PC' })
  ).json();
  const bob = await (await activate(database, { name: 'Bob', deviceSeed: bobSeed, deviceName: 'BOB-PC' })).json();
  const env = { DB: database, REGISTRATION_PASSPHRASE: registrationPassphrase, ADMIN_TOKEN: adminToken };
  const page = await (await worker.fetch(new Request('https://worker.example/admin'), env)).text();
  const script = await (await worker.fetch(new Request('https://worker.example/admin/assets/app.js'), env)).text();
  const dom = new JSDOM(page, { runScripts: 'outside-only', url: 'https://worker.example/admin' });
  context.after(() => dom.window.close());
  const document = dom.window.document;
  dom.window.fetch = async (input, init = {}) => {
    const url = new URL(String(input), 'https://worker.example');
    return worker.fetch(
      new Request(url, {
        method: init.method,
        headers: init.headers,
        body: typeof init.body === 'string' ? init.body : undefined
      }),
      env
    );
  };
  dom.window.eval(script);
  document.getElementById('token').value = adminToken;
  document
    .getElementById('authPanel')
    .dispatchEvent(new dom.window.Event('submit', { bubbles: true, cancelable: true }));
  await waitFor(() => document.getElementById('adminWorkspace').hidden === false);

  document.querySelector('[data-view="users"]').click();
  await waitFor(() => document.querySelectorAll('#users tr[data-user-id]').length === 2);
  assert.equal(document.getElementById('broadcastNotice').disabled, true);

  document.getElementById('selectFilteredUsers').click();
  await waitFor(() => document.getElementById('userSelectionCount').textContent === '已选 2 人');
  assert.equal(document.getElementById('broadcastNotice').disabled, false);

  document.getElementById('broadcastNotice').click();
  await waitFor(
    () =>
      document.getElementById('broadcastDialog').open || document.getElementById('broadcastDialog').hasAttribute('open')
  );
  assert.equal(document.getElementById('broadcastTargetSummary').textContent, '发给 2 人');
  document.getElementById('broadcastNoticeMessage').value = '今晚维护';
  document.getElementById('broadcastNoticeTone').value = 'warning';
  document.getElementById('broadcastNoticeDuration').value = '10';
  document.getElementById('confirmBroadcastNotice').click();
  await waitFor(
    () =>
      database.queryAll('SELECT COUNT(*) AS count FROM user_notices WHERE enabled = 1 AND message = ?', '今晚维护')[0]
        .count === 2
  );
  await waitFor(() =>
    [...document.querySelectorAll('#users .notice-status')].every((cell) => cell.textContent === '0/1')
  );

  const aliceRow = [...document.querySelectorAll('#users tr[data-user-id]')].find(
    (row) => row.querySelector('.name-cell')?.textContent === 'Alice'
  );
  aliceRow.querySelector('button').click();
  await waitFor(() => document.getElementById('drawerContent').hidden === false);
  document.querySelector('[data-drawer-tab="profile"]').click();
  await waitFor(() => document.getElementById('noticeReceiptSummary').textContent === '0/1');
  assert.match(document.getElementById('noticeReceiptList').textContent, /ALICE-PC/);
  assert.match(document.getElementById('noticeReceiptList').textContent, /未读/);

  assert.equal((await acknowledgeNotice(database, alice, aliceSeed, 1)).status, 200);
  aliceRow.querySelector('button').click();
  await waitFor(() => document.getElementById('noticeReceiptSummary').textContent === '1/1');
  assert.doesNotMatch(document.getElementById('noticeReceiptList').textContent, /未读/);
  assert.equal(
    database.queryAll('SELECT message FROM user_notices WHERE user_id = ?', bob.userId)[0].message,
    '今晚维护'
  );
});

test('admin writes reject non-object JSON and bodies larger than 64 KiB', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  await addKnownUser(database);

  for (const path of [
    '/api/admin/config',
    '/api/admin/traffic-limit',
    '/api/admin/users/user-1/config',
    '/api/admin/users/user-1/config-permission',
    '/api/admin/notices/broadcast',
    '/api/admin/notices/reset'
  ]) {
    const nonObject = await requestAdminConfig(database, path, '[]');
    assert.equal(nonObject.status, 400, path);
    await assertWorkerError(nonObject, 400, 'invalid json');

    const oversized = await requestAdminConfig(
      database,
      path,
      JSON.stringify({ padding: 'x'.repeat(maxAdminConfigBodyBytes) })
    );
    assert.equal(oversized.status, 413, path);
    await assertWorkerError(oversized, 413, 'request too large');
  }
});

test('admin traffic limit reports only the configured subscription period for active canonical users', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  await database.batch([
    database.prepare(`
      INSERT INTO users (id, name, normalized_name, status, created_at, merged_into_user_id) VALUES
        ('user-1', 'Alice', 'alice', 'active', '2026-07-19T00:00:00.000Z', NULL),
        ('user-2', 'Bob', 'bob', 'active', '2026-07-19T00:00:00.000Z', NULL),
        ('user-merged', 'Merged', 'merged', 'merged', '2026-07-19T00:00:00.000Z', 'user-1'),
        ('user-disabled', 'Disabled', 'disabled', 'disabled', '2026-07-19T00:00:00.000Z', NULL)`),
    database.prepare(`
      INSERT INTO devices (id, user_id, device_seed, first_seen_at, last_seen_at) VALUES
        ('device-1', 'user-1', 'seed-1', '2026-07-19T00:00:00.000Z', '2026-07-19T00:00:00.000Z'),
        ('device-2', 'user-2', 'seed-2', '2026-07-19T00:00:00.000Z', '2026-07-19T00:00:00.000Z'),
        ('device-merged', 'user-merged', 'seed-merged', '2026-07-19T00:00:00.000Z', '2026-07-19T00:00:00.000Z'),
        ('device-disabled', 'user-disabled', 'seed-disabled', '2026-07-19T00:00:00.000Z', '2026-07-19T00:00:00.000Z')`),
    database.prepare(`
      INSERT INTO traffic_reports
        (id, user_id, device_id, upload_delta, download_delta, reported_at, created_at) VALUES
        ('before-period', 'user-1', 'device-1', 1000, 2000, '2026-08-12T00:24:59.999Z', '2026-08-12T00:24:59.999Z'),
        ('period-start', 'user-1', 'device-1', 100, 200, '2026-08-12T00:25:00.000Z', '2026-08-12T00:25:00.000Z'),
        ('period-user-2', 'user-2', 'device-2', 25, 50, '2026-08-13T00:00:00.000Z', '2026-08-13T00:00:00.000Z'),
        ('period-merged', 'user-merged', 'device-merged', 1000, 2000, '2026-08-13T00:00:00.000Z', '2026-08-13T00:00:00.000Z'),
        ('period-disabled', 'user-disabled', 'device-disabled', 1000, 2000, '2026-08-13T00:00:00.000Z', '2026-08-13T00:00:00.000Z'),
        ('at-expiry', 'user-1', 'device-1', 1000, 2000, '2026-09-11T00:25:00.000Z', '2026-09-11T00:25:00.000Z')`),
    database.prepare(`
      INSERT INTO traffic_daily
        (user_id, device_id, date, upload_bytes, download_bytes, updated_at) VALUES
        ('user-1', 'device-1', '2026-08-12', 1100, 2200, '2026-08-12T00:25:00.000Z'),
        ('user-2', 'device-2', '2026-08-13', 25, 50, '2026-08-13T00:00:00.000Z'),
        ('user-merged', 'device-merged', '2026-08-13', 1000, 2000, '2026-08-13T00:00:00.000Z'),
        ('user-disabled', 'device-disabled', '2026-08-13', 1000, 2000, '2026-08-13T00:00:00.000Z'),
        ('user-1', 'device-1', '2026-09-11', 1000, 2000, '2026-09-11T00:25:00.000Z')`)
  ]);

  const defaultResponse = await getAdminTrafficLimit(database);
  assert.equal(defaultResponse.status, 200);
  assert.deepEqual(await defaultResponse.json(), {
    trafficLimitBytes: 695784701952,
    trafficPeriodStartedAt: '2026-08-12T00:25:00.000Z',
    trafficExpiresAt: '2026-09-11T00:25:00.000Z',
    uploadBytes: 125,
    downloadBytes: 250,
    usedBytes: 375,
    remainingBytes: 695784701577,
    usagePercent: (375 / 695784701952) * 100
  });

  const updatedResponse = await updateAdminTrafficLimit(database, { trafficLimitBytes: 300 });
  assert.equal(updatedResponse.status, 200);
  assert.deepEqual(await updatedResponse.json(), {
    trafficLimitBytes: 300,
    trafficPeriodStartedAt: '2026-08-12T00:25:00.000Z',
    trafficExpiresAt: '2026-09-11T00:25:00.000Z',
    uploadBytes: 125,
    downloadBytes: 250,
    usedBytes: 375,
    remainingBytes: 0,
    usagePercent: 100
  });
});

test('admin traffic limit strictly validates input and leaves the stored value unchanged', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());

  const baseline = await updateAdminTrafficLimit(database, { trafficLimitBytes: 1000 });
  assert.equal(baseline.status, 200);

  for (const input of [
    {},
    { trafficLimitBytes: null },
    { trafficLimitBytes: '1000' },
    { trafficLimitBytes: 0 },
    { trafficLimitBytes: -1 },
    { trafficLimitBytes: 1.5 },
    { trafficLimitBytes: Number.MAX_SAFE_INTEGER + 1 }
  ]) {
    const response = await updateAdminTrafficLimit(database, input);
    assert.equal(response.status, 400, JSON.stringify(input));
    await assertWorkerError(response, 400, 'invalid traffic limit');
  }

  const unsupported = await updateAdminTrafficLimit(database, { trafficLimitBytes: 1000, enabled: true });
  assert.equal(unsupported.status, 400);
  await assertWorkerError(unsupported, 400, 'unsupported traffic limit field');

  const current = await getAdminTrafficLimit(database);
  assert.equal(current.status, 200);
  assert.equal((await current.json()).trafficLimitBytes, 1000);

  const expiryOnly = await updateAdminTrafficLimit(database, {
    trafficExpiresAt: '2026-09-11T08:25:00+08:00'
  });
  assert.equal(expiryOnly.status, 200);
  const expiryPayload = await expiryOnly.json();
  assert.equal(expiryPayload.trafficLimitBytes, 1000);
  assert.equal(expiryPayload.trafficExpiresAt, '2026-09-11T00:25:00.000Z');

  const startOnly = await updateAdminTrafficLimit(database, {
    trafficPeriodStartedAt: '2026-08-12T08:25:00+08:00'
  });
  assert.equal(startOnly.status, 200);
  assert.equal((await startOnly.json()).trafficPeriodStartedAt, '2026-08-12T00:25:00.000Z');

  for (const trafficPeriodStartedAt of [
    null,
    '2026-08-12',
    '2026-08-12T08:25:00',
    '2026-02-30T08:25:00+08:00',
    'not-a-date'
  ]) {
    const invalidStart = await updateAdminTrafficLimit(database, { trafficPeriodStartedAt });
    assert.equal(invalidStart.status, 400, String(trafficPeriodStartedAt));
    await assertWorkerError(invalidStart, 400, 'invalid traffic period start');
  }

  for (const trafficExpiresAt of [
    null,
    '2026-08-12',
    '2026-08-12T04:00:00',
    '2026-02-30T04:00:00+08:00',
    'not-a-date'
  ]) {
    const invalidExpiry = await updateAdminTrafficLimit(database, { trafficExpiresAt });
    assert.equal(invalidExpiry.status, 400, String(trafficExpiresAt));
    await assertWorkerError(invalidExpiry, 400, 'invalid traffic expiry');
  }

  for (const input of [
    {
      trafficPeriodStartedAt: '2026-09-11T00:25:00.000Z',
      trafficExpiresAt: '2026-09-11T00:25:00.000Z'
    },
    {
      trafficPeriodStartedAt: '2026-09-11T00:25:00.001Z',
      trafficExpiresAt: '2026-09-11T00:25:00.000Z'
    }
  ]) {
    const invalidPeriod = await updateAdminTrafficLimit(database, input);
    assert.equal(invalidPeriod.status, 400);
    await assertWorkerError(invalidPeriod, 400, 'invalid traffic period');
  }

  const existingConfig = await updateAdminConfig(database, { trafficLimitBytes: 1000 });
  assert.equal(existingConfig.status, 400);
  await assertWorkerError(existingConfig, 400, 'unsupported config field');
});

test('admin traffic trend aggregates trusted active canonical data and fills each range', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const now = new Date();
  const shiftedNow = new Date(now.getTime() + 8 * 60 * 60 * 1000);
  const today = shiftedNow.toISOString().slice(0, 10);
  const yesterday = new Date(shiftedNow.getTime() - 24 * 60 * 60 * 1000).toISOString().slice(0, 10);
  const olderDate = new Date(Date.UTC(shiftedNow.getUTCFullYear(), shiftedNow.getUTCMonth() - 3, 15))
    .toISOString()
    .slice(0, 10);
  await database.batch([
    database
      .prepare(
        `
      INSERT INTO users (id, name, normalized_name, status, created_at, merged_into_user_id) VALUES
        ('user-1', 'Alice', 'alice', 'active', ?, NULL),
        ('user-2', 'Bob', 'bob', 'active', ?, NULL),
        ('user-merged', 'Merged', 'merged', 'merged', ?, 'user-1'),
        ('user-disabled', 'Disabled', 'disabled', 'disabled', ?, NULL)`
      )
      .bind(now.toISOString(), now.toISOString(), now.toISOString(), now.toISOString()),
    database
      .prepare(
        `
      INSERT INTO devices (id, user_id, device_seed, first_seen_at, last_seen_at) VALUES
        ('device-1', 'user-1', 'seed-1', ?, ?),
        ('device-2', 'user-2', 'seed-2', ?, ?),
        ('device-merged', 'user-merged', 'seed-merged', ?, ?),
        ('device-disabled', 'user-disabled', 'seed-disabled', ?, ?)`
      )
      .bind(
        now.toISOString(),
        now.toISOString(),
        now.toISOString(),
        now.toISOString(),
        now.toISOString(),
        now.toISOString(),
        now.toISOString(),
        now.toISOString()
      ),
    database
      .prepare(
        `
      INSERT INTO traffic_reports (id, user_id, device_id, upload_delta, download_delta, reported_at, created_at) VALUES
        ('report-1', 'user-1', 'device-1', 100, 200, '2001-01-01T00:00:00.000Z', ?),
        ('report-2', 'user-2', 'device-2', 25, 50, '2099-01-01T00:00:00.000Z', ?),
        ('report-merged', 'user-merged', 'device-merged', 1000, 2000, ?, ?),
        ('report-disabled', 'user-disabled', 'device-disabled', 1000, 2000, ?, ?)`
      )
      .bind(
        now.toISOString(),
        now.toISOString(),
        now.toISOString(),
        now.toISOString(),
        now.toISOString(),
        now.toISOString()
      ),
    database
      .prepare(
        `
      INSERT INTO traffic_daily (user_id, device_id, date, upload_bytes, download_bytes, updated_at) VALUES
        ('user-1', 'device-1', ?, 100, 200, ?),
        ('user-2', 'device-2', ?, 25, 50, ?),
        ('user-1', 'device-1', ?, 10, 20, ?),
        ('user-1', 'device-1', ?, 400, 600, ?),
        ('user-merged', 'device-merged', ?, 1000, 2000, ?),
        ('user-disabled', 'device-disabled', ?, 1000, 2000, ?)`
      )
      .bind(
        today,
        now.toISOString(),
        today,
        now.toISOString(),
        yesterday,
        now.toISOString(),
        olderDate,
        now.toISOString(),
        today,
        now.toISOString(),
        today,
        now.toISOString()
      )
  ]);

  const unauthorized = await worker.fetch(new Request('https://worker.example/api/admin/traffic-trend?range=day'), {
    DB: database,
    REGISTRATION_PASSPHRASE: registrationPassphrase,
    ADMIN_TOKEN: adminToken
  });
  assert.equal(unauthorized.status, 403);

  const invalid = await getAdminTrafficTrend(database, 'week');
  assert.equal(invalid.status, 400);
  await assertWorkerError(invalid, 400, 'invalid traffic trend range');

  const hour = await (await getAdminTrafficTrend(database, 'hour')).json();
  assert.equal(hour.range, 'hour');
  assert.equal(hour.timeZone, 'Asia/Shanghai');
  assert.ok(hour.points.length >= 1 && hour.points.length <= 24);
  assert.equal(
    hour.points.reduce((sum, point) => sum + point.uploadBytes, 0),
    125
  );
  assert.equal(
    hour.points.reduce((sum, point) => sum + point.downloadBytes, 0),
    250
  );

  const day = await (await getAdminTrafficTrend(database, 'day')).json();
  assert.equal(day.points.length, 30);
  assert.equal(
    day.points.reduce((sum, point) => sum + point.uploadBytes, 0),
    135
  );
  assert.equal(
    day.points.reduce((sum, point) => sum + point.downloadBytes, 0),
    270
  );

  const month = await (await getAdminTrafficTrend(database, 'month')).json();
  assert.equal(month.points.length, 12);
  assert.equal(
    month.points.reduce((sum, point) => sum + point.uploadBytes, 0),
    535
  );
  assert.equal(
    month.points.reduce((sum, point) => sum + point.downloadBytes, 0),
    870
  );
});

test('admin traffic limit stays out of client and per-user remote config responses', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const deviceSeed = '11111111-1111-4111-8111-111111111111';
  const activation = await activate(database, { name: 'Alice', deviceSeed });
  assert.equal(activation.status, 200);
  const identity = await activation.json();

  const updated = await updateAdminTrafficLimit(database, { trafficLimitBytes: 1000 });
  assert.equal(updated.status, 200);

  const clientConfig = (await (await getClientConfig(database, identity, deviceSeed)).json()).config;
  assert.equal(Object.hasOwn(clientConfig, 'trafficLimitBytes'), false);
  assert.equal(Object.hasOwn(clientConfig, 'trafficPeriodStartedAt'), false);
  assert.equal(Object.hasOwn(clientConfig, 'trafficExpiresAt'), false);

  const userConfig = await getAdminUserConfig(database, identity.userId);
  assert.equal(userConfig.status, 200);
  const userConfigBody = await userConfig.json();
  assert.equal(Object.hasOwn(userConfigBody.effective, 'trafficLimitBytes'), false);
  assert.equal(Object.hasOwn(userConfigBody.effective, 'trafficPeriodStartedAt'), false);
  assert.equal(Object.hasOwn(userConfigBody.effective, 'trafficExpiresAt'), false);
  assert.equal(Object.hasOwn(userConfigBody.override ?? {}, 'trafficLimitBytes'), false);
  assert.equal(Object.hasOwn(userConfigBody.override ?? {}, 'trafficPeriodStartedAt'), false);
  assert.equal(Object.hasOwn(userConfigBody.override ?? {}, 'trafficExpiresAt'), false);
});

test('admin config exposes supported rule and node-region policies', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  await addKnownUser(database);

  for (const ruleProfile of ['ruleset', 'subscription']) {
    const response = await updateAdminConfig(database, { enabled: true, ruleProfile });
    assert.equal(response.status, 200, ruleProfile);
    assert.equal((await response.json()).config.ruleProfile, ruleProfile);
  }

  for (const ruleProfile of ['smart', 'global']) {
    const response = await updateAdminConfig(database, { ruleProfile });
    assert.equal(response.status, 400, ruleProfile);
    await assertWorkerError(response, 400, 'invalid rule profile');
  }

  for (const preferredRegion of ['auto', 'jp', 'hk', 'tw', 'sg', 'us', 'kr']) {
    const response = await updateAdminConfig(database, { preferredRegion });
    assert.equal(response.status, 200, preferredRegion);
    assert.equal((await response.json()).config.preferredRegion, preferredRegion);
  }
  for (const regionFallback of ['strict', 'global']) {
    const response = await updateAdminConfig(database, { regionFallback });
    assert.equal(response.status, 200, regionFallback);
    assert.equal((await response.json()).config.regionFallback, regionFallback);
  }

  for (const field of [
    { preferredNode: 'Node A' },
    { preferredStrategy: 'auto' },
    { directRules: ['DOMAIN,direct.test'] },
    { proxyRules: ['DOMAIN,proxy.test'] },
    { anomalyThresholdBytes: 1024 }
  ]) {
    const response = await updateAdminConfig(database, field);
    assert.equal(response.status, 400, JSON.stringify(field));
    await assertWorkerError(response, 400, 'unsupported config field');
  }

  const config = (await (await getAdminConfig(database)).json()).config;
  assert.deepEqual(config.directRules, []);
  assert.deepEqual(config.proxyRules, []);
  assert.equal(config.anomalyThresholdBytes, 1024 * 1024 * 1024);
  for (const removedField of ['preferredNode', 'preferredStrategy']) {
    assert.equal(removedField in config, false, removedField);
  }
});

test('global config rejects invalid recognized fields without changing stored config', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());

  const baselineResponse = await updateAdminConfig(database, {
    enabled: true,
    canEditManagedConfig: true,
    subscriptionUrl: 'https://example.com/sub',
    ruleProfile: 'ruleset',
    preferredRegion: 'jp',
    regionFallback: 'global'
  });
  assert.equal(baselineResponse.status, 200);
  const baseline = (await baselineResponse.json()).config;

  const cases = [
    { input: { enabled: 'true' }, error: 'invalid enabled' },
    { input: { canEditManagedConfig: null }, error: 'invalid managed config permission' },
    { input: { canEditManagedConfig: 'true' }, error: 'invalid managed config permission' },
    { input: { subscriptionUrl: 42 }, error: 'invalid subscription url' },
    { input: { enabled: false, ruleProfile: 'unsupported' }, error: 'invalid rule profile' },
    { input: { preferredRegion: 'uk' }, error: 'invalid preferred region' },
    { input: { regionFallback: 'silent' }, error: 'invalid region fallback' },
    { input: { preferredNode: 42 }, error: 'unsupported config field' },
    { input: { preferredStrategy: 'unsupported' }, error: 'unsupported config field' },
    { input: { anomalyThresholdBytes: null }, error: 'unsupported config field' }
  ];

  for (const item of cases) {
    const response = await updateAdminConfig(database, item.input);
    assert.equal(response.status, 400, item.error);
    await assertWorkerError(response, 400, item.error);
    const current = await getAdminConfig(database);
    assert.equal(current.status, 200);
    assert.deepEqual((await current.json()).config, baseline, item.error);
  }
});

test('per-user config patches preserve omitted fields and only explicit null clears an override', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  await addKnownUser(database);

  const baselineResponse = await updateAdminUserConfig(database, 'user-1', {
    enabled: false,
    subscriptionUrl: 'https://example.com/user-sub',
    ruleProfile: 'subscription',
    preferredRegion: 'hk',
    regionFallback: 'strict'
  });
  assert.equal(baselineResponse.status, 200);

  const patchedResponse = await updateAdminUserConfig(database, 'user-1', { ruleProfile: 'ruleset' });
  assert.equal(patchedResponse.status, 200);
  const patched = (await patchedResponse.json()).override;
  assert.equal(patched.enabled, false);
  assert.equal(patched.subscriptionUrl, 'https://example.com/user-sub');
  assert.equal(patched.ruleProfile, 'ruleset');
  assert.equal(patched.preferredRegion, 'hk');
  assert.equal(patched.regionFallback, 'strict');

  const clearedResponse = await updateAdminUserConfig(database, 'user-1', { subscriptionUrl: null });
  assert.equal(clearedResponse.status, 200);
  const cleared = (await clearedResponse.json()).override;
  assert.equal('subscriptionUrl' in cleared, false);
  assert.equal(cleared.ruleProfile, 'ruleset');

  const invalidResponse = await updateAdminUserConfig(database, 'user-1', {
    enabled: true,
    ruleProfile: 'unsupported'
  });
  assert.equal(invalidResponse.status, 400);
  await assertWorkerError(invalidResponse, 400, 'invalid rule profile');

  const unsupportedThreshold = await updateAdminUserConfig(database, 'user-1', { anomalyThresholdBytes: 1024 });
  assert.equal(unsupportedThreshold.status, 400);
  await assertWorkerError(unsupportedThreshold, 400, 'unsupported config field');

  const currentResponse = await getAdminUserConfig(database, 'user-1');
  assert.equal(currentResponse.status, 200);
  const current = (await currentResponse.json()).override;
  assert.equal(current.enabled, false);
  assert.equal('subscriptionUrl' in current, false);
  assert.equal(current.ruleProfile, 'ruleset');
  assert.equal(current.preferredRegion, 'hk');
  assert.equal(current.regionFallback, 'strict');
});

test('activation rejects request bodies larger than 16 KiB', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());

  const response = await activate(database, {
    name: 'A'.repeat(17 * 1024),
    deviceSeed: '11111111-1111-4111-8111-111111111111'
  });

  assert.equal(response.status, 413);
  await assertWorkerError(response, 413, 'request too large');
});

test('activation accepts a bounded UTF-8 stream split inside a multibyte character', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const body = JSON.stringify({
    name: '张三',
    passphrase: registrationPassphrase,
    deviceSeed: '11111111-1111-4111-8111-111111111111',
    deviceName: '测试电脑',
    platform: 'win32',
    appVersion: '1.6.8'
  });
  const encoded = new TextEncoder().encode(body);
  assert.ok(encoded.byteLength < maxRequestBodyBytes);
  const firstMultibyteByte = encoded.findIndex((byte) => byte >= 0x80);
  assert.ok(firstMultibyteByte >= 0);

  const response = await worker.fetch(
    createStreamRequest('/api/activate', [
      encoded.slice(0, firstMultibyteByte + 1),
      encoded.slice(firstMultibyteByte + 1, firstMultibyteByte + 2),
      encoded.slice(firstMultibyteByte + 2)
    ]),
    {
      DB: database,
      REGISTRATION_PASSPHRASE: registrationPassphrase
    }
  );

  assert.equal(response.status, 200);
  assert.equal((await response.json()).name, '张三');
});

test('bounded JSON routes cancel oversized chunked bodies without trusting Content-Length', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());

  for (const { path, declaredLength } of [
    { path: '/api/activate', declaredLength: undefined },
    { path: '/api/traffic/report', declaredLength: '1' }
  ]) {
    const streamed = createOverflowRequest(path, declaredLength);
    const response = await worker.fetch(streamed.request, {
      DB: database,
      REGISTRATION_PASSPHRASE: registrationPassphrase
    });

    assert.equal(response.status, 413, path);
    await assertWorkerError(response, 413, 'request too large');
    assert.equal(streamed.state.cancelled, true, `${path} should cancel its reader`);
    assert.equal(streamed.state.pulls, 2, `${path} should stop before requesting another chunk`);
  }
});

test('activation and traffic reports enforce exact schemas instead of ignoring or coercing fields', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());

  const unsupportedActivation = await activate(database, {
    name: 'Alice',
    deviceSeed: '11111111-1111-4111-8111-111111111111',
    ignored: true
  });
  await assertWorkerError(unsupportedActivation, 400, 'unsupported activation field', 'UNSUPPORTED_ACTIVATION_FIELD');
  assert.deepEqual(database.queryAll('SELECT id FROM users'), []);

  const identityResponse = await activate(database, {
    name: 'Alice',
    deviceSeed: '11111111-1111-4111-8111-111111111111'
  });
  assert.equal(identityResponse.status, 200);
  const identity = await identityResponse.json();

  for (const input of [
    {
      reportId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
      uploadDelta: -1,
      downloadDelta: 0
    },
    {
      reportId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
      uploadDelta: 1.5,
      downloadDelta: 0
    },
    {
      reportId: 'a'.repeat(121),
      uploadDelta: 1,
      downloadDelta: 0
    },
    {
      reportId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
      uploadDelta: 1,
      downloadDelta: 0,
      ignored: true
    },
    {
      reportId: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
      uploadDelta: 1,
      downloadDelta: 0,
      reportedAt: '2026-02-30T00:00:00Z'
    }
  ]) {
    const response = await reportTraffic(database, identity, '11111111-1111-4111-8111-111111111111', input);
    assert.equal(response.status, 400, JSON.stringify(input));
    const error = await response.json();
    assert.match(
      error.code,
      /^(?:INVALID_UPLOAD_DELTA|INVALID_REPORT_ID|INVALID_REPORTED_AT|UNSUPPORTED_TRAFFIC_REPORT_FIELD)$/
    );
    assert.equal(error.requestId, response.headers.get('x-request-id'));
  }
  assert.deepEqual(database.queryAll('SELECT id FROM traffic_reports'), []);
});

test('every bodyless admin write rejects a supplied request body', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  await addKnownUser(database);

  for (const path of [
    '/api/admin/config/sync-users',
    '/api/admin/maintenance',
    '/api/admin/users/user-1/config/reset'
  ]) {
    const response = await requestAdmin(database, path, {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: '{}'
    });
    await assertWorkerError(response, 400, 'unexpected request body', 'UNEXPECTED_REQUEST_BODY');
  }
});

test('traffic reports require a JSON media type before signature or database work', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const response = await worker.fetch(
    new Request('https://worker.example/api/traffic/report', {
      method: 'POST',
      headers: { 'content-type': 'text/plain' },
      body: '{}'
    }),
    {
      DB: database,
      REGISTRATION_PASSPHRASE: registrationPassphrase
    }
  );
  await assertWorkerError(response, 415, 'unsupported media type', 'UNSUPPORTED_MEDIA_TYPE');
});

test('activation rejects malformed or oversized identity metadata', async () => {
  const cases = [
    {
      input: { name: 'A'.repeat(81), deviceSeed: '11111111-1111-4111-8111-111111111111' },
      error: 'invalid name'
    },
    {
      input: { name: 'A\u0000B', deviceSeed: '11111111-1111-4111-8111-111111111111' },
      error: 'invalid name'
    },
    { input: { name: 'Alice', deviceSeed: 'not-a-uuid' }, error: 'invalid device' },
    {
      input: {
        name: 'Alice',
        deviceSeed: '11111111-1111-4111-8111-111111111111',
        deviceName: 'D'.repeat(121)
      },
      error: 'invalid device name'
    },
    {
      input: {
        name: 'Alice',
        deviceSeed: '11111111-1111-4111-8111-111111111111',
        platform: 'P'.repeat(33)
      },
      error: 'invalid platform'
    },
    {
      input: {
        name: 'Alice',
        deviceSeed: '11111111-1111-4111-8111-111111111111',
        appVersion: 'V'.repeat(65)
      },
      error: 'invalid app version'
    }
  ];

  for (const item of cases) {
    const database = createD1Database();
    try {
      const response = await activate(database, item.input);
      assert.equal(response.status, 400, item.error);
      await assertWorkerError(response, 400, item.error);
      if (item.error === 'invalid name') {
        assert.deepEqual(database.queryAll('SELECT key FROM rate_limits'), []);
      }
    } finally {
      database.close();
    }
  }
});

test('concurrent activation failures cannot bypass the per-name limit', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());

  const responses = await Promise.all(
    Array.from({ length: 12 }, () =>
      activate(database, {
        name: 'Alice',
        deviceSeed: '11111111-1111-4111-8111-111111111111',
        passphrase: 'wrong-passphrase'
      })
    )
  );
  const statuses = responses.map((response) => response.status);

  assert.equal(statuses.filter((status) => status === 403).length, 8);
  assert.equal(statuses.filter((status) => status === 429).length, 4);
});

test('successful activation clears prior failed-attempt reservations', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const input = {
    name: 'Alice',
    deviceSeed: '11111111-1111-4111-8111-111111111111'
  };

  for (let attempt = 0; attempt < 7; attempt += 1) {
    const failed = await activate(database, { ...input, passphrase: 'wrong-passphrase' });
    assert.equal(failed.status, 403);
  }
  assert.equal((await activate(database, input)).status, 200);
  for (let attempt = 0; attempt < 8; attempt += 1) {
    const failed = await activate(database, { ...input, passphrase: 'wrong-passphrase' });
    assert.equal(failed.status, 403);
  }
  assert.equal((await activate(database, { ...input, passphrase: 'wrong-passphrase' })).status, 429);
});

test('concurrent global config patches preserve both fields and advance distinct versions', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());

  const baselineResponse = await updateAdminConfig(database, {
    ruleProfile: 'ruleset',
    subscriptionUrl: 'https://example.com/initial'
  });
  assert.equal(baselineResponse.status, 200);
  const baseline = (await baselineResponse.json()).config;

  const responses = await Promise.all([
    updateAdminConfig(database, { ruleProfile: 'subscription' }),
    updateAdminConfig(database, { subscriptionUrl: 'https://example.com/final' })
  ]);
  assert.deepEqual(
    responses.map((response) => response.status),
    [200, 200]
  );

  const finalResponse = await getAdminConfig(database);
  assert.equal(finalResponse.status, 200);
  const final = (await finalResponse.json()).config;
  assert.equal(final.ruleProfile, 'subscription');
  assert.equal(final.subscriptionUrl, 'https://example.com/final');
  assert.equal(final.version, baseline.version + 2);
});

test('explicit null clears nullable global choices and restores the default rule profile', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());

  const baseline = await updateAdminConfig(database, {
    ruleProfile: 'subscription',
    subscriptionUrl: 'https://example.com/sub'
  });
  assert.equal(baseline.status, 200);

  const cleared = await updateAdminConfig(database, {
    ruleProfile: null,
    subscriptionUrl: null
  });
  assert.equal(cleared.status, 200);
  const config = (await cleared.json()).config;
  assert.equal(config.ruleProfile, 'ruleset');
  assert.equal('subscriptionUrl' in config, false);
});

test('managed config edits follow the global default and explicit per-user overrides', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const deviceSeed = '11111111-1111-4111-8111-111111111111';
  const activation = await activate(database, { name: 'Alice', deviceSeed });
  assert.equal(activation.status, 200);
  const identity = await activation.json();

  const global = await updateAdminConfig(database, {
    subscriptionUrl: 'https://example.com/global',
    ruleProfile: 'ruleset'
  });
  assert.equal(global.status, 200);

  const initial = await getClientConfig(database, identity, deviceSeed);
  assert.equal((await initial.json()).config.canEditManagedConfig, true);
  const initialAdminView = await getAdminUserConfig(database, identity.userId);
  assert.equal((await initialAdminView.json()).canEditManagedConfigOverride, null);

  const saved = await updateClientConfig(database, identity, deviceSeed, {
    subscriptionUrl: 'https://example.com/alice',
    ruleProfile: 'subscription'
  });
  assert.equal(saved.status, 200);
  const savedBody = await saved.json();
  assert.equal(savedBody.config.configSource, 'user');
  assert.equal(savedBody.config.subscriptionUrl, 'https://example.com/alice');
  assert.equal(savedBody.config.ruleProfile, 'subscription');
  assert.equal(savedBody.config.canEditManagedConfig, true);

  const adminView = await getAdminUserConfig(database, identity.userId);
  assert.equal(adminView.status, 200);
  const adminBody = await adminView.json();
  assert.equal(adminBody.override.subscriptionUrl, 'https://example.com/alice');
  assert.equal(adminBody.override.ruleProfile, 'subscription');
  assert.equal(adminBody.effective.configSource, 'user');

  const reset = await requestAdmin(database, `/api/admin/users/${encodeURIComponent(identity.userId)}/config/reset`, {
    method: 'POST'
  });
  assert.equal(reset.status, 200, await reset.clone().text());

  const synchronized = await getClientConfig(database, identity, deviceSeed);
  assert.equal(synchronized.status, 200);
  const synchronizedBody = await synchronized.json();
  assert.equal(synchronizedBody.config.configSource, 'global');
  assert.equal(synchronizedBody.config.subscriptionUrl, 'https://example.com/global');
  assert.equal(synchronizedBody.config.ruleProfile, 'ruleset');
  assert.equal(synchronizedBody.config.canEditManagedConfig, true);

  const laterClientSave = await updateClientConfig(database, identity, deviceSeed, {
    ruleProfile: 'subscription'
  });
  assert.equal(laterClientSave.status, 200);
  const laterClientBody = await laterClientSave.json();
  assert.equal(laterClientBody.config.configSource, 'user');
  assert.equal(laterClientBody.config.subscriptionUrl, 'https://example.com/global');
  assert.equal(laterClientBody.config.ruleProfile, 'subscription');

  const finalReset = await requestAdmin(
    database,
    `/api/admin/users/${encodeURIComponent(identity.userId)}/config/reset`,
    { method: 'POST' }
  );
  assert.equal(finalReset.status, 200);
  const finalState = await getClientConfig(database, identity, deviceSeed);
  assert.equal((await finalState.json()).config.configSource, 'global');

  const denied = await updateAdminManagedConfigPermission(database, identity.userId, false);
  assert.equal(denied.status, 200);
  assert.deepEqual(await denied.json(), {
    ok: true,
    canEditManagedConfig: false,
    canEditManagedConfigOverride: false
  });
  const revoked = await updateClientConfig(database, identity, deviceSeed, {
    ruleProfile: 'subscription'
  });
  await assertWorkerError(revoked, 403, 'managed config editing forbidden', 'MANAGED_CONFIG_EDITING_FORBIDDEN');

  const inherited = await updateAdminManagedConfigPermission(database, identity.userId, null);
  assert.equal(inherited.status, 200);
  assert.deepEqual(await inherited.json(), {
    ok: true,
    canEditManagedConfig: true,
    canEditManagedConfigOverride: null
  });
  assert.equal((await updateClientConfig(database, identity, deviceSeed, { ruleProfile: 'subscription' })).status, 200);

  const globallyDenied = await updateAdminConfig(database, { canEditManagedConfig: false });
  assert.equal(globallyDenied.status, 200);
  assert.equal((await globallyDenied.json()).config.canEditManagedConfig, false);
  assert.equal(
    (await (await getClientConfig(database, identity, deviceSeed)).json()).config.canEditManagedConfig,
    false
  );
  const globallyRevoked = await updateClientConfig(database, identity, deviceSeed, { ruleProfile: 'ruleset' });
  await assertWorkerError(globallyRevoked, 403, 'managed config editing forbidden', 'MANAGED_CONFIG_EDITING_FORBIDDEN');

  const allowedException = await updateAdminManagedConfigPermission(database, identity.userId, true);
  assert.equal(allowedException.status, 200);
  assert.deepEqual(await allowedException.json(), {
    ok: true,
    canEditManagedConfig: true,
    canEditManagedConfigOverride: true
  });
  assert.equal((await updateClientConfig(database, identity, deviceSeed, { ruleProfile: 'ruleset' })).status, 200);
});

test('client config compares against the global value inside its committed SQL write', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const deviceSeed = '11111111-1111-4111-8111-111111111111';
  const identity = await (await activate(database, { name: 'Alice', deviceSeed })).json();
  assert.equal((await updateAdminManagedConfigPermission(database, identity.userId, true)).status, 200);

  let intercepted = false;
  const racedDatabase = {
    ...database,
    prepare(sql) {
      const statement = database.prepare(sql);
      if (intercepted || !sql.includes('INSERT INTO user_remote_config') || !sql.includes('INNER JOIN remote_config')) {
        return statement;
      }
      return {
        bind(...bindings) {
          const bound = statement.bind(...bindings);
          return {
            async run() {
              intercepted = true;
              await database
                .prepare("UPDATE remote_config SET rule_profile = 'subscription', updated_at = ? WHERE id = 1")
                .bind(new Date().toISOString())
                .run();
              return bound.run();
            }
          };
        }
      };
    }
  };

  const response = await updateClientConfig(racedDatabase, identity, deviceSeed, {
    ruleProfile: 'subscription'
  });
  assert.equal(response.status, 200, await response.clone().text());
  assert.equal(intercepted, true);
  assert.equal((await response.json()).config.configSource, 'global');
  assert.equal(
    database.queryAll('SELECT user_id FROM user_remote_config WHERE user_id = ?', identity.userId).length,
    0
  );
});

test('clearing every admin override deletes the empty ownership row', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const identity = await (
    await activate(database, {
      name: 'Alice',
      deviceSeed: '11111111-1111-4111-8111-111111111111'
    })
  ).json();
  assert.equal((await updateAdminUserConfig(database, identity.userId, { ruleProfile: 'subscription' })).status, 200);

  const cleared = await updateAdminUserConfig(database, identity.userId, {
    enabled: null,
    subscriptionUrl: null,
    ruleProfile: null,
    preferredRegion: null,
    regionFallback: null
  });
  assert.equal(cleared.status, 200);
  const body = await cleared.json();
  assert.equal(body.override, null);
  assert.equal(body.effective.configSource, 'global');
  assert.equal(
    database.queryAll('SELECT user_id FROM user_remote_config WHERE user_id = ?', identity.userId).length,
    0
  );
});

test('client config request ids are signed, replay-safe, and expire after a bounded nonce window', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const deviceSeed = '11111111-1111-4111-8111-111111111111';
  const identity = await (await activate(database, { name: 'Alice', deviceSeed })).json();
  assert.equal((await updateAdminManagedConfigPermission(database, identity.userId, true)).status, 200);
  const requestId = 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee';

  const first = await updateClientConfigWithRequestId(database, identity, deviceSeed, requestId, {
    ruleProfile: 'subscription'
  });
  assert.equal(first.status, 200, await first.clone().text());
  const firstBody = await first.json();
  assert.equal(firstBody.alreadyApplied, false);
  assert.equal(firstBody.requestId, requestId);
  assert.equal(firstBody.config.ruleProfile, 'subscription');
  const firstUpdatedAt = database.queryAll(
    'SELECT updated_at AS updatedAt FROM user_remote_config WHERE user_id = ?',
    identity.userId
  )[0].updatedAt;

  const replay = await updateClientConfigWithRequestId(database, identity, deviceSeed, requestId, {
    ruleProfile: 'subscription'
  });
  assert.equal(replay.status, 200, await replay.clone().text());
  const replayBody = await replay.json();
  assert.equal(replayBody.alreadyApplied, true);
  assert.equal(replayBody.requestId, requestId);
  assert.equal(
    database.queryAll('SELECT updated_at AS updatedAt FROM user_remote_config WHERE user_id = ?', identity.userId)[0]
      .updatedAt,
    firstUpdatedAt
  );

  const conflict = await updateClientConfigWithRequestId(database, identity, deviceSeed, requestId, {
    ruleProfile: 'ruleset'
  });
  await assertWorkerError(conflict, 409, 'config request conflict', 'CONFIG_REQUEST_CONFLICT');
  assert.equal(
    (await (await getClientConfig(database, identity, deviceSeed)).json()).config.ruleProfile,
    'subscription'
  );

  const nonce = database.queryAll(
    `SELECT request_hash AS requestHash, created_at AS createdAt, expires_at AS expiresAt, completed_at AS completedAt
     FROM device_request_nonces
     WHERE device_id = ? AND request_id = ?`,
    identity.deviceId,
    requestId
  )[0];
  assert.match(nonce.requestHash, /^[0-9a-f]{64}$/);
  assert.ok(Date.parse(nonce.expiresAt) > Date.parse(nonce.createdAt));
  assert.ok(Date.parse(nonce.expiresAt) - Date.parse(nonce.createdAt) <= 10 * 60 * 1000);
  assert.match(nonce.completedAt, /^\d{4}-\d{2}-\d{2}T/);

  const legacy = await updateClientConfig(database, identity, deviceSeed, { ruleProfile: 'ruleset' });
  assert.equal(legacy.status, 200, await legacy.clone().text());
  assert.equal((await legacy.json()).alreadyApplied, undefined);
});

test('client config writes require the current device signature and reject admin-owned fields', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const deviceSeed = '11111111-1111-4111-8111-111111111111';
  const identity = await (await activate(database, { name: 'Alice', deviceSeed })).json();

  const invalidSignature = await updateClientConfig(database, identity, 'wrong-device-secret', {
    ruleProfile: 'subscription'
  });
  await assertWorkerError(invalidSignature, 401, 'invalid signature', 'INVALID_SIGNATURE');

  const adminOwnedField = await updateClientConfig(database, identity, deviceSeed, {
    enabled: false,
    ruleProfile: 'subscription'
  });
  await assertWorkerError(adminOwnedField, 400, 'unsupported client config field', 'REQUEST_REJECTED');

  const adminView = await getAdminUserConfig(database, identity.userId);
  assert.equal((await adminView.json()).override, null);
});

test('device authentication rejects malformed identity and signature input before D1 access', async () => {
  let databaseCalls = 0;
  const database = {
    prepare() {
      databaseCalls += 1;
      throw new Error('D1 must not be reached');
    }
  };
  const validUserId = '11111111-1111-4111-8111-111111111111';
  const validDeviceId = '22222222-2222-4222-8222-222222222222';
  const timestamp = String(Date.now());
  const requests = [
    {
      url: `https://worker.example/api/config?userId=not-a-uuid&deviceId=${validDeviceId}`,
      headers: { 'x-youyu-timestamp': timestamp, 'x-youyu-signature': 'a'.repeat(64) },
      status: 400,
      message: 'invalid identity'
    },
    {
      url: `https://worker.example/api/config?userId=${validUserId}&deviceId=${validDeviceId}`,
      headers: {},
      status: 401,
      message: 'signature required'
    },
    {
      url: `https://worker.example/api/config?userId=${validUserId}&deviceId=${validDeviceId}`,
      headers: { 'x-youyu-timestamp': timestamp, 'x-youyu-signature': 'not-a-signature' },
      status: 401,
      message: 'invalid signature'
    }
  ];

  for (const entry of requests) {
    const response = await worker.fetch(new Request(entry.url, { headers: entry.headers }), {
      DB: database,
      REGISTRATION_PASSPHRASE: registrationPassphrase
    });
    await assertWorkerError(response, entry.status, entry.message);
  }
  assert.equal(databaseCalls, 0);
});

test('device API rate limits invalid authentication without penalizing valid sync bursts', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const deviceSeed = '11111111-1111-4111-8111-111111111111';
  const identity = await (await activate(database, { name: 'Alice', deviceSeed })).json();

  for (let attempt = 0; attempt < 20; attempt += 1) {
    assert.equal((await getClientConfig(database, identity, deviceSeed)).status, 200);
  }

  const url = new URL('https://worker.example/api/config');
  url.searchParams.set('userId', identity.userId);
  url.searchParams.set('deviceId', identity.deviceId);
  for (let attempt = 0; attempt < 12; attempt += 1) {
    const response = await worker.fetch(
      new Request(url, {
        headers: {
          'x-youyu-timestamp': String(Date.now()),
          'x-youyu-signature': '0'.repeat(64)
        }
      }),
      { DB: database, REGISTRATION_PASSPHRASE: registrationPassphrase }
    );
    await assertWorkerError(response, 401, 'invalid signature');
  }
  const blocked = await worker.fetch(
    new Request(url, {
      headers: {
        'x-youyu-timestamp': String(Date.now()),
        'x-youyu-signature': '0'.repeat(64)
      }
    }),
    { DB: database, REGISTRATION_PASSPHRASE: registrationPassphrase }
  );
  await assertWorkerError(blocked, 429, 'too many attempts');
});

test('valid device requests perform zero rate_limits writes and IP aggregate gate bounds random UUID spray', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const deviceSeed = '11111111-1111-4111-8111-111111111111';
  const identity = await (await activate(database, { name: 'Alice', deviceSeed })).json();

  const rateLimitWrites = [];
  const observedDatabase = {
    ...database,
    prepare(sql) {
      if (/\brate_limits\b/i.test(sql) && !/^\s*SELECT\b/i.test(sql)) {
        rateLimitWrites.push(sql);
      }
      return database.prepare(sql);
    }
  };

  assert.equal((await getClientConfig(observedDatabase, identity, deviceSeed)).status, 200);
  assert.deepEqual(rateLimitWrites, []);

  const attackerIp = '198.51.100.77';
  const validUserId = '11111111-1111-4111-8111-111111111111';
  for (let index = 0; index < 60; index += 1) {
    const randomDeviceId = crypto.randomUUID();
    const url = new URL('https://worker.example/api/config');
    url.searchParams.set('userId', validUserId);
    url.searchParams.set('deviceId', randomDeviceId);
    const response = await worker.fetch(
      new Request(url, {
        headers: {
          'cf-connecting-ip': attackerIp,
          'x-youyu-timestamp': String(Date.now()),
          'x-youyu-signature': '0'.repeat(64)
        }
      }),
      { DB: database, REGISTRATION_PASSPHRASE: registrationPassphrase }
    );
    await assertWorkerError(response, 403, 'unknown device');
  }
  const rowsAtLimit = database.queryAll('SELECT key FROM rate_limits').length;
  const blockedUrl = new URL('https://worker.example/api/config');
  blockedUrl.searchParams.set('userId', validUserId);
  blockedUrl.searchParams.set('deviceId', crypto.randomUUID());
  const blocked = await worker.fetch(
    new Request(blockedUrl, {
      headers: {
        'cf-connecting-ip': attackerIp,
        'x-youyu-timestamp': String(Date.now()),
        'x-youyu-signature': '0'.repeat(64)
      }
    }),
    { DB: database, REGISTRATION_PASSPHRASE: registrationPassphrase }
  );
  await assertWorkerError(blocked, 429, 'too many attempts');
  assert.equal(database.queryAll('SELECT key FROM rate_limits').length, rowsAtLimit);
});

test('activation converts a disabled target user to 409 conflict instead of a NOT NULL 500', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const deviceSeed = '11111111-1111-4111-8111-111111111111';
  const identity = await (await activate(database, { name: 'Alice', deviceSeed })).json();
  await database.prepare("UPDATE users SET status = 'disabled' WHERE id = ?").bind(identity.userId).run();

  const retry = await activate(database, { name: 'Alice', deviceSeed });
  await assertWorkerError(retry, 409, 'registration conflict');
});

test('subscription URL validation strips fragments, rejects userinfo and malformed hosts, and enforces 8192 bytes', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const deviceSeed = '11111111-1111-4111-8111-111111111111';
  const identity = await (await activate(database, { name: 'Alice', deviceSeed })).json();

  const withFragment = await updateAdminConfig(database, {
    subscriptionUrl: 'https://example.com/sub?token=abc#MyNodeLabel'
  });
  assert.equal(withFragment.status, 200);
  assert.equal((await withFragment.json()).config.subscriptionUrl, 'https://example.com/sub?token=abc');

  const maxLengthUrl = `https://example.com/${'a'.repeat(8192 - 'https://example.com/'.length)}`;
  assert.equal(maxLengthUrl.length, 8192);
  const maxAccepted = await updateAdminConfig(database, {
    subscriptionUrl: `${maxLengthUrl}#ignored-fragment`
  });
  assert.equal(maxAccepted.status, 200);
  assert.equal((await maxAccepted.json()).config.subscriptionUrl, maxLengthUrl);

  const invalidUrls = [
    'http://example.com/sub',
    'https://user:pass@example.com/sub',
    'https://user@example.com/sub',
    'https://:pass@example.com/sub',
    'https://@example.com/sub',
    'https:///missing-host',
    'https:example.com/missing-slashes',
    '#only-fragment',
    'https://example.com/sub\nnewline',
    `https://example.com/${'a'.repeat(8193 - 'https://example.com/'.length)}`,
    `https://example.com/${'a'.repeat(8193 - 'https://example.com/'.length)}#frag`
  ];
  for (const subscriptionUrl of invalidUrls) {
    const response = await updateAdminConfig(database, { subscriptionUrl });
    await assertWorkerError(response, 400, 'invalid subscription url');
  }

  await database
    .prepare('UPDATE remote_config SET subscription_url = ? WHERE id = 1')
    .bind('https://example.com/legacy#old-frag')
    .run();
  assert.equal(
    (await (await getClientConfig(database, identity, deviceSeed)).json()).config.subscriptionUrl,
    'https://example.com/legacy'
  );

  await database
    .prepare('UPDATE remote_config SET subscription_url = ? WHERE id = 1')
    .bind('https://user:pass@example.com/bad')
    .run();
  await assertWorkerError(await getClientConfig(database, identity, deviceSeed), 409, 'subscription requires review');
});

test('signed client writes accept exactly the shared desktop URL fixtures without normalizing them to other targets', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const deviceSeed = crypto.randomUUID();
  const identity = await (await activate(database, { name: 'Desktop', deviceSeed })).json();
  const addresses = JSON.parse(
    readFileSync(
      new URL('../../../native/mygo/internal/biz/testdata/subscription-addresses.json', import.meta.url),
      'utf8'
    )
  );
  for (const subscriptionUrl of addresses.valid) {
    const response = await updateClientConfig(database, identity, deviceSeed, { subscriptionUrl });
    assert.equal(response.status, 200, subscriptionUrl);
    assert.equal((await response.json()).config.subscriptionUrl, subscriptionUrl);
  }
  for (const subscriptionUrl of addresses.invalid) {
    const response = await updateClientConfig(database, identity, deviceSeed, { subscriptionUrl });
    await assertWorkerError(response, 400, 'invalid subscription url');
  }
  const current = await (await getClientConfig(database, identity, deviceSeed)).json();
  assert.equal(current.config.subscriptionUrl, addresses.valid.at(-1));
});

test('unsafe personal subscriptions block delivery without inheriting a different source or erasing data', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const seed = crypto.randomUUID();
  const id = await (await activate(database, { name: 'Alice', deviceSeed: seed })).json();
  const legacy = 'https://host.internal/sub?key=legacy';
  const personal = 'https://example.com/alice';
  await updateAdminConfig(database, { subscriptionUrl: 'https://example.com/global' });
  await database
    .prepare('INSERT INTO user_remote_config (user_id, subscription_url, updated_at) VALUES (?, ?, ?)')
    .bind(id.userId, legacy, new Date().toISOString())
    .run();

  const read = () => getClientConfig(database, id, seed);
  await assertWorkerError(await read(), 409, 'subscription requires review');
  const patched = await (await updateAdminUserConfig(database, id.userId, { preferredRegion: 'tw' })).json();
  const list = await (await requestAdmin(database, '/api/admin/users')).json();
  for (const item of [patched.override, patched.effective, list.users[0]]) {
    assert.equal(item.subscriptionNeedsReview, true);
    assert.equal(item.subscriptionReviewSource, 'user');
    assert.equal('subscriptionUrl' in item, false);
    assert.ok(!JSON.stringify(item).includes(legacy));
  }
  const requestId = crypto.randomUUID();
  const attempt = (payload) => updateClientConfigWithRequestId(database, id, seed, requestId, payload);
  await assertWorkerError(await attempt({ ruleProfile: 'subscription' }), 409, 'subscription requires review');
  await updateAdminManagedConfigPermission(database, id.userId, false);
  await assertWorkerError(await attempt({ subscriptionUrl: personal }), 403, 'managed config editing forbidden');
  assert.equal(database.queryAll('SELECT * FROM device_request_nonces').length, 0);
  const [preserved] = database.queryAll('SELECT * FROM user_remote_config');
  assert.equal(preserved.subscription_url, legacy);
  assert.equal(preserved.rule_profile, null);
  assert.equal(preserved.preferred_region, 'tw');

  await updateAdminUserConfig(database, id.userId, { enabled: false });
  const disabled = await (await read()).json();
  assert.equal(disabled.config.enabled, false);
  assert.equal('subscriptionUrl' in disabled.config, false);
  assert.equal('subscriptionNeedsReview' in disabled.config, false);
  await updateAdminUserConfig(database, id.userId, { enabled: true });
  await updateAdminManagedConfigPermission(database, id.userId, true);
  const repaired = await (await attempt({ subscriptionUrl: personal })).json();
  assert.equal(repaired.config.subscriptionUrl, personal);
  assert.equal(repaired.config.preferredRegion, 'tw');
  assert.equal((await (await read()).json()).config.subscriptionUrl, personal);
  assert.equal(
    'subscriptionNeedsReview' in (await (await getAdminUserConfig(database, id.userId)).json()).override,
    false
  );
});

test('unsafe global subscriptions never replace valid overrides and cannot be published by reset or replay', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const seed = crypto.randomUUID();
  const id = await (await activate(database, { name: 'Alice', deviceSeed: seed })).json();
  const legacy = 'https://127.0.0.1/sub?key=old';
  const personal = 'https://example.com/person';
  const requestId = crypto.randomUUID();
  const write = () => updateClientConfigWithRequestId(database, id, seed, requestId, { ruleProfile: 'subscription' });
  const initial = await (await write()).json();
  initial.config.subscriptionUrl = legacy;
  await database
    .prepare('UPDATE device_request_nonces SET response_json = ? WHERE request_id = ?')
    .bind(JSON.stringify(initial), requestId)
    .run();
  await database.prepare('UPDATE remote_config SET subscription_url = ? WHERE id = 1').bind(legacy).run();

  const global = await (await updateAdminConfig(database, { preferredRegion: 'us' })).json();
  const inherited = await (await getAdminUserConfig(database, id.userId)).json();
  const list = await (await requestAdmin(database, '/api/admin/users')).json();
  for (const item of [global.config, inherited.effective, list.users[0]]) {
    assert.equal(item.subscriptionReviewSource, 'global');
    assert.equal('subscriptionUrl' in item, false);
  }
  assert.equal(database.queryAll('SELECT subscription_url FROM remote_config')[0].subscription_url, legacy);
  await assertWorkerError(await write(), 409, 'subscription requires review');
  await assertWorkerError(await getClientConfig(database, id, seed), 409, 'subscription requires review');
  const replaced = await (await updateAdminUserConfig(database, id.userId, { subscriptionUrl: personal })).json();
  assert.equal(replaced.effective.subscriptionUrl, personal);
  assert.equal('subscriptionNeedsReview' in replaced.effective, false);
  const listed = await (await requestAdmin(database, '/api/admin/users')).json();
  assert.equal('subscriptionNeedsReview' in listed.users[0], false);
  assert.ok(!JSON.stringify(listed).includes(personal));
  for (const path of ['/api/admin/config/sync-users', '/api/admin/users/' + id.userId + '/config/reset']) {
    await assertWorkerError(
      await requestAdmin(database, path, { method: 'POST' }),
      409,
      'subscription requires review'
    );
  }
  await assertWorkerError(
    await updateAdminUserConfig(database, id.userId, { subscriptionUrl: null }),
    409,
    'subscription requires review'
  );
  await assertWorkerError(
    await updateClientConfig(database, id, seed, { subscriptionUrl: null }),
    409,
    'subscription requires review'
  );
  const replay = await (await write()).json();
  assert.equal(replay.alreadyApplied, true);
  assert.equal(replay.config.subscriptionUrl, personal);
  assert.equal((await (await getClientConfig(database, id, seed)).json()).config.subscriptionUrl, personal);

  const next = 'https://example.com/fixed';
  await updateAdminConfig(database, { subscriptionUrl: next });
  const published = await requestAdmin(database, '/api/admin/config/sync-users', { method: 'POST' });
  assert.equal((await published.json()).clearedUsers, 1);
  assert.equal((await (await getClientConfig(database, id, seed)).json()).config.subscriptionUrl, next);
});

test('POST /api/config never commits completed_at on failed writes and reclaims expired nonces', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const deviceSeed = '11111111-1111-4111-8111-111111111111';
  const identity = await (await activate(database, { name: 'Alice', deviceSeed })).json();
  assert.equal((await updateAdminManagedConfigPermission(database, identity.userId, false)).status, 200);
  const requestId = 'dddddddd-dddd-4ddd-8ddd-dddddddddddd';

  const denied = await updateClientConfigWithRequestId(database, identity, deviceSeed, requestId, {
    ruleProfile: 'subscription'
  });
  await assertWorkerError(denied, 403, 'managed config editing forbidden', 'MANAGED_CONFIG_EDITING_FORBIDDEN');
  assert.equal(
    database.queryAll(
      'SELECT * FROM device_request_nonces WHERE device_id = ? AND request_id = ?',
      identity.deviceId,
      requestId
    ).length,
    0
  );

  assert.equal((await updateAdminManagedConfigPermission(database, identity.userId, true)).status, 200);
  const first = await updateClientConfigWithRequestId(database, identity, deviceSeed, requestId, {
    ruleProfile: 'subscription'
  });
  assert.equal(first.status, 200);
  assert.equal((await first.json()).alreadyApplied, false);

  await database
    .prepare('UPDATE device_request_nonces SET expires_at = ? WHERE device_id = ? AND request_id = ?')
    .bind('2020-01-01T00:00:00.000Z', identity.deviceId, requestId)
    .run();
  const reclaimed = await updateClientConfigWithRequestId(database, identity, deviceSeed, requestId, {
    ruleProfile: 'ruleset'
  });
  assert.equal(reclaimed.status, 200);
  const reclaimedBody = await reclaimed.json();
  assert.equal(reclaimedBody.alreadyApplied, false);
  assert.equal(reclaimedBody.config.ruleProfile, 'ruleset');
});

test('admin traffic limit aggregates hybrid Shanghai full days from traffic_daily and boundary slices from traffic_reports', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  await database.batch([
    database.prepare(`
      INSERT INTO users (id, name, normalized_name, status, created_at, merged_into_user_id) VALUES
        ('user-1', 'Alice', 'alice', 'active', '2026-01-01T00:00:00.000Z', NULL),
        ('user-merged', 'Merged', 'merged', 'merged', '2026-01-01T00:00:00.000Z', 'user-1')`),
    database.prepare(`
      INSERT INTO devices (id, user_id, device_seed, first_seen_at, last_seen_at) VALUES
        ('device-1', 'user-1', 'seed-1', '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z'),
        ('device-merged', 'user-merged', 'seed-merged', '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z')`),
    database.prepare(`
      INSERT INTO traffic_reports (id, user_id, device_id, upload_delta, download_delta, reported_at, created_at) VALUES
        ('r-head-out', 'user-1', 'device-1', 900, 900, '2026-01-02T01:59:59.999Z', '2026-01-02T01:59:59.999Z'),
        ('r-head-in', 'user-1', 'device-1', 10, 20, '2026-01-02T02:00:00.000Z', '2026-01-02T02:00:00.000Z'),
        ('r-same-day-2', 'user-1', 'device-1', 30, 40, '2026-01-02T10:00:00.000Z', '2026-01-02T10:00:00.000Z'),
        ('r-tail-in', 'user-1', 'device-1', 5, 15, '2026-05-09T20:00:00.000Z', '2026-05-09T20:00:00.000Z'),
        ('r-tail-out', 'user-1', 'device-1', 800, 800, '2026-05-10T02:00:00.000Z', '2026-05-10T02:00:00.000Z')`),
    database.prepare(`
      INSERT INTO traffic_daily (user_id, device_id, date, upload_bytes, download_bytes, updated_at) VALUES
        ('user-1', 'device-1', '2026-01-02', 940, 960, '2026-01-02T10:00:00.000Z'),
        ('user-1', 'device-1', '2026-01-03', 100, 200, '2026-01-03T12:00:00.000Z'),
        ('user-merged', 'device-merged', '2026-01-03', 9999, 9999, '2026-01-03T12:00:00.000Z'),
        ('user-1', 'device-1', '2026-03-15', 300, 400, '2026-03-15T12:00:00.000Z'),
        ('user-1', 'device-1', '2026-05-09', 50, 60, '2026-05-09T12:00:00.000Z'),
        ('user-1', 'device-1', '2026-05-10', 805, 815, '2026-05-10T02:00:00.000Z')`)
  ]);

  // Same-day Shanghai period: 2026-01-02 10:00+08 to 2026-01-02 20:00+08 (only traffic_reports)
  await updateAdminTrafficLimit(database, {
    trafficPeriodStartedAt: '2026-01-02T10:00:00.000+08:00',
    trafficExpiresAt: '2026-01-02T20:00:00.000+08:00'
  });
  const sameDay = await (await getAdminTrafficLimit(database)).json();
  assert.equal(sameDay.uploadBytes, 40);
  assert.equal(sameDay.downloadBytes, 60);

  // Exact Shanghai midnight aligned start & end: 2026-01-03 00:00+08 to 2026-05-10 00:00+08 (pure traffic_daily)
  await updateAdminTrafficLimit(database, {
    trafficPeriodStartedAt: '2026-01-03T00:00:00.000+08:00',
    trafficExpiresAt: '2026-05-10T00:00:00.000+08:00'
  });
  const aligned = await (await getAdminTrafficLimit(database)).json();
  assert.equal(aligned.uploadBytes, 450);
  assert.equal(aligned.downloadBytes, 660);

  // Cross-day > 90-day unaligned period even when old traffic_reports (>90d) are absent/cleaned up
  await updateAdminTrafficLimit(database, {
    trafficPeriodStartedAt: '2026-01-02T10:00:00.000+08:00',
    trafficExpiresAt: '2026-05-10T10:00:00.000+08:00'
  });
  const hybrid = await (await getAdminTrafficLimit(database)).json();
  assert.equal(hybrid.uploadBytes, 40 + 450 + 5);
  assert.equal(hybrid.downloadBytes, 60 + 660 + 15);
});

test('admin user traffic returns 404 for unknown or merged users', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const missing = await requestAdmin(database, '/api/admin/users/ffffffff-ffff-4fff-8fff-ffffffffffff/traffic');
  await assertWorkerError(missing, 404, 'unknown user');
});

test('bulk notice broadcast and reset for 200 users stay within 25 D1 roundtrips with per-user isolation', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());
  const userIds = Array.from({ length: 199 }, () => crypto.randomUUID());
  const unknownUserId = crypto.randomUUID();
  const now = new Date().toISOString();
  await database.batch(
    userIds.map((id, index) =>
      database
        .prepare('INSERT INTO users (id, name, normalized_name, status, created_at) VALUES (?, ?, ?, ?, ?)')
        .bind(id, `User-${index}`, `user-${index}`, 'active', now)
    )
  );

  const allTargets = [...userIds, unknownUserId];
  let roundtrips = 0;
  const countedDatabase = {
    ...database,
    prepare(sql) {
      const stmt = database.prepare(sql);
      return {
        bind(...bindings) {
          const bound = stmt.bind(...bindings);
          return {
            async first() {
              roundtrips += 1;
              return bound.first();
            },
            async run() {
              roundtrips += 1;
              return bound.run();
            },
            async all() {
              roundtrips += 1;
              return bound.all();
            },
            runSync() {
              return bound.runSync();
            }
          };
        },
        async first() {
          roundtrips += 1;
          return stmt.first();
        },
        async run() {
          roundtrips += 1;
          return stmt.run();
        },
        async all() {
          roundtrips += 1;
          return stmt.all();
        },
        runSync() {
          return stmt.runSync();
        }
      };
    },
    async batch(statements) {
      roundtrips += 1;
      return database.batch(statements);
    }
  };

  const broadcastRequestId = crypto.randomUUID();
  const broadcast = await requestAdminConfig(
    countedDatabase,
    '/api/admin/notices/broadcast',
    JSON.stringify({
      userIds: allTargets,
      message: '全量维护通知',
      tone: 'warning',
      durationMinutes: 30,
      requestId: broadcastRequestId
    })
  );
  assert.equal(broadcast.status, 200);
  const broadcastBody = await broadcast.json();
  assert.equal(broadcastBody.ok, false);
  assert.equal(broadcastBody.sent, 199);
  assert.equal(broadcastBody.notices.length, 199);
  assert.deepEqual(broadcastBody.failed, [{ userId: unknownUserId, error: 'unknown user' }]);
  assert.ok(roundtrips <= 25, `expected <= 25 D1 roundtrips for 200-user broadcast, got ${roundtrips}`);

  roundtrips = 0;
  const resetRequestId = crypto.randomUUID();
  const reset = await requestAdminConfig(
    countedDatabase,
    '/api/admin/notices/reset',
    JSON.stringify({
      userIds: allTargets,
      requestId: resetRequestId
    })
  );
  assert.equal(reset.status, 200);
  const resetBody = await reset.json();
  assert.equal(resetBody.ok, false);
  assert.equal(resetBody.sent, 199);
  assert.equal(resetBody.cleared, 199);
  assert.deepEqual(resetBody.failed, [{ userId: unknownUserId, error: 'unknown user' }]);
  assert.ok(roundtrips <= 25, `expected <= 25 D1 roundtrips for 200-user reset, got ${roundtrips}`);
});

test('user merge preserves source can_edit_managed_config_override across inherit, use_source, conflict, and reset_to_global', async (context) => {
  const database = createD1Database();
  context.after(() => database.close());

  // 1. Target inherits (NULL), source has explicit override (false): both keep_target and default merge preserve source override.
  const s1 = await (await activate(database, { name: 'S1', deviceSeed: crypto.randomUUID() })).json();
  const t1 = await (await activate(database, { name: 'T1', deviceSeed: crypto.randomUUID() })).json();
  assert.equal((await updateAdminManagedConfigPermission(database, s1.userId, false)).status, 200);
  const preview1 = await (
    await requestAdmin(
      database,
      `/api/admin/users/${encodeURIComponent(s1.userId)}/merge-preview?targetUserId=${encodeURIComponent(t1.userId)}`
    )
  ).json();
  assert.deepEqual(preview1.config, {
    conflict: false,
    sourceHasOverride: true,
    targetHasOverride: false,
    recommendedResolution: 'use_source'
  });
  const merge1 = await requestAdmin(database, `/api/admin/users/${encodeURIComponent(s1.userId)}/merge`, {
    method: 'POST',
    body: JSON.stringify({ targetUserId: t1.userId, configResolution: 'keep_target' })
  });
  assert.equal(merge1.status, 200);
  assert.equal((await (await getAdminUserConfig(database, t1.userId)).json()).canEditManagedConfigOverride, false);

  // 2. Conflicting permission overrides (source = false, target = true) trigger 409 conflict and honor use_source / reset_to_global.
  const s2 = await (await activate(database, { name: 'S2', deviceSeed: crypto.randomUUID() })).json();
  const t2 = await (await activate(database, { name: 'T2', deviceSeed: crypto.randomUUID() })).json();
  assert.equal((await updateAdminManagedConfigPermission(database, s2.userId, false)).status, 200);
  assert.equal((await updateAdminManagedConfigPermission(database, t2.userId, true)).status, 200);
  const conflictMerge = await requestAdmin(database, `/api/admin/users/${encodeURIComponent(s2.userId)}/merge`, {
    method: 'POST',
    body: JSON.stringify({ targetUserId: t2.userId })
  });
  await assertWorkerError(conflictMerge, 409, 'config conflict');

  const useSourceMerge = await requestAdmin(database, `/api/admin/users/${encodeURIComponent(s2.userId)}/merge`, {
    method: 'POST',
    body: JSON.stringify({ targetUserId: t2.userId, configResolution: 'use_source' })
  });
  assert.equal(useSourceMerge.status, 200);
  assert.equal((await (await getAdminUserConfig(database, t2.userId)).json()).canEditManagedConfigOverride, false);

  // 3. reset_to_global resets target permission override back to NULL.
  const s3 = await (await activate(database, { name: 'S3', deviceSeed: crypto.randomUUID() })).json();
  const resetMerge = await requestAdmin(database, `/api/admin/users/${encodeURIComponent(s3.userId)}/merge`, {
    method: 'POST',
    body: JSON.stringify({ targetUserId: t2.userId, configResolution: 'reset_to_global' })
  });
  assert.equal(resetMerge.status, 200);
  assert.equal((await (await getAdminUserConfig(database, t2.userId)).json()).canEditManagedConfigOverride, null);
});

async function activate(database, input) {
  return worker.fetch(
    new Request('https://worker.example/api/activate', {
      method: 'POST',
      headers: { 'content-type': 'application/json' },
      body: JSON.stringify({
        passphrase: registrationPassphrase,
        deviceName: 'TEST-PC',
        platform: 'win32',
        appVersion: '1.5.8',
        ...input
      })
    }),
    {
      DB: database,
      REGISTRATION_PASSPHRASE: registrationPassphrase
    }
  );
}

async function getClientConfig(database, identity, deviceSeed, options = {}) {
  const url = new URL('https://worker.example/api/config');
  url.searchParams.set('userId', identity.userId);
  url.searchParams.set('deviceId', identity.deviceId);
  if (options.appVersion !== undefined) url.searchParams.set('appVersion', options.appVersion);
  const timestamp = String(Date.now());
  const bodyHash = createHash('sha256').update('').digest('hex');
  const canonical = ['GET', `${url.pathname}${url.search}`, timestamp, bodyHash].join('\n');
  const signature = createHmac('sha256', deviceSeed).update(canonical).digest('hex');

  return worker.fetch(
    new Request(url, {
      headers: {
        'x-youyu-timestamp': timestamp,
        'x-youyu-signature': signature
      }
    }),
    {
      DB: database,
      REGISTRATION_PASSPHRASE: registrationPassphrase
    }
  );
}

async function acknowledgeNotice(database, identity, deviceSeed, revision) {
  const url = new URL('https://worker.example/api/notices/acknowledge');
  const body = JSON.stringify({
    userId: identity.userId,
    deviceId: identity.deviceId,
    revision
  });
  const timestamp = String(Date.now());
  const bodyHash = createHash('sha256').update(body).digest('hex');
  const canonical = ['POST', url.pathname, timestamp, bodyHash].join('\n');
  const signature = createHmac('sha256', deviceSeed).update(canonical).digest('hex');
  return worker.fetch(
    new Request(url, {
      method: 'POST',
      headers: {
        'content-type': 'application/json',
        'x-youyu-timestamp': timestamp,
        'x-youyu-signature': signature
      },
      body
    }),
    {
      DB: database,
      REGISTRATION_PASSPHRASE: registrationPassphrase
    }
  );
}

async function updateClientConfig(database, identity, deviceSeed, config) {
  const url = new URL('https://worker.example/api/config');
  const body = JSON.stringify({
    userId: identity.userId,
    deviceId: identity.deviceId,
    ...config
  });
  const timestamp = String(Date.now());
  const bodyHash = createHash('sha256').update(body).digest('hex');
  const canonical = ['POST', url.pathname, timestamp, bodyHash].join('\n');
  const signature = createHmac('sha256', deviceSeed).update(canonical).digest('hex');
  return worker.fetch(
    new Request(url, {
      method: 'POST',
      headers: {
        'content-type': 'application/json',
        'x-youyu-timestamp': timestamp,
        'x-youyu-signature': signature
      },
      body
    }),
    {
      DB: database,
      REGISTRATION_PASSPHRASE: registrationPassphrase
    }
  );
}

async function updateClientConfigWithRequestId(database, identity, deviceSeed, requestId, config) {
  const url = new URL('https://worker.example/api/config');
  const body = JSON.stringify({
    userId: identity.userId,
    deviceId: identity.deviceId,
    requestId,
    ...config
  });
  const timestamp = String(Date.now());
  const bodyHash = createHash('sha256').update(body).digest('hex');
  const canonical = ['POST', url.pathname, timestamp, requestId, bodyHash].join('\n');
  const signature = createHmac('sha256', deviceSeed).update(canonical).digest('hex');
  return worker.fetch(
    new Request(url, {
      method: 'POST',
      headers: {
        'content-type': 'application/json',
        'x-youyu-timestamp': timestamp,
        'x-youyu-request-id': requestId,
        'x-youyu-signature': signature
      },
      body
    }),
    {
      DB: database,
      REGISTRATION_PASSPHRASE: registrationPassphrase
    }
  );
}

async function reportTraffic(database, identity, deviceSeed, input) {
  const url = new URL('https://worker.example/api/traffic/report');
  const body = JSON.stringify({
    ...input,
    userId: identity.userId,
    deviceId: identity.deviceId,
    reportedAt: input.reportedAt ?? new Date().toISOString(),
    appVersion: input.appVersion ?? '1.6.6'
  });
  const timestamp = String(Date.now());
  const bodyHash = createHash('sha256').update(body).digest('hex');
  const canonical = ['POST', url.pathname, timestamp, bodyHash].join('\n');
  const signature = createHmac('sha256', deviceSeed).update(canonical).digest('hex');

  return worker.fetch(
    new Request(url, {
      method: 'POST',
      headers: {
        'content-type': 'application/json',
        'x-youyu-timestamp': timestamp,
        'x-youyu-signature': signature
      },
      body
    }),
    {
      DB: database,
      REGISTRATION_PASSPHRASE: registrationPassphrase
    }
  );
}

function trafficWithoutTimestamp(traffic) {
  const { updatedAt: _updatedAt, ...summary } = traffic;
  return summary;
}

function toTrafficDateKey(date) {
  return new Date(date.getTime() + 8 * 60 * 60 * 1000).toISOString().slice(0, 10);
}

async function updateAdminConfig(database, input) {
  return requestAdminConfig(database, '/api/admin/config', JSON.stringify(input));
}

async function getAdminTrafficLimit(database) {
  return requestAdmin(database, '/api/admin/traffic-limit');
}

async function updateAdminTrafficLimit(database, input) {
  return requestAdminConfig(database, '/api/admin/traffic-limit', JSON.stringify(input));
}

async function getAdminTrafficTrend(database, range) {
  return requestAdmin(database, `/api/admin/traffic-trend?range=${encodeURIComponent(range)}`);
}

async function updateAdminUserConfig(database, userId, input) {
  return requestAdminConfig(database, `/api/admin/users/${encodeURIComponent(userId)}/config`, JSON.stringify(input));
}

async function updateAdminManagedConfigPermission(database, userId, canEditManagedConfig) {
  return requestAdminConfig(
    database,
    `/api/admin/users/${encodeURIComponent(userId)}/config-permission`,
    JSON.stringify({ canEditManagedConfig })
  );
}

async function requestAdminConfig(database, path, body) {
  return requestAdmin(database, path, { method: 'POST', body });
}

async function requestAdmin(database, path, options = {}) {
  return worker.fetch(
    new Request(`https://worker.example${path}`, {
      ...options,
      headers: {
        authorization: `Bearer ${adminToken}`,
        ...(options.body ? { 'content-type': 'application/json' } : {}),
        ...options.headers
      }
    }),
    {
      DB: database,
      REGISTRATION_PASSPHRASE: registrationPassphrase,
      ADMIN_TOKEN: adminToken
    }
  );
}

async function addKnownUser(database, id = 'user-1') {
  await database
    .prepare('INSERT INTO users (id, name, normalized_name, status, created_at) VALUES (?, ?, ?, ?, ?)')
    .bind(id, 'Known User', `known-${id}`, 'active', '2026-07-13T00:00:00.000Z')
    .run();
}

async function getAdminConfig(database) {
  return worker.fetch(
    new Request('https://worker.example/api/admin/config', {
      headers: { authorization: `Bearer ${adminToken}` }
    }),
    {
      DB: database,
      REGISTRATION_PASSPHRASE: registrationPassphrase,
      ADMIN_TOKEN: adminToken
    }
  );
}

async function getAdminUserConfig(database, userId) {
  return worker.fetch(
    new Request(`https://worker.example/api/admin/users/${encodeURIComponent(userId)}/config`, {
      headers: { authorization: `Bearer ${adminToken}` }
    }),
    {
      DB: database,
      REGISTRATION_PASSPHRASE: registrationPassphrase,
      ADMIN_TOKEN: adminToken
    }
  );
}

function createStreamRequest(path, chunks, headers = {}) {
  let index = 0;
  const body = new ReadableStream(
    {
      pull(controller) {
        if (index >= chunks.length) {
          controller.close();
          return;
        }
        controller.enqueue(chunks[index]);
        index += 1;
      }
    },
    { highWaterMark: 0 }
  );
  return new Request(`https://worker.example${path}`, {
    method: 'POST',
    headers: { 'content-type': 'application/json', ...headers },
    body,
    duplex: 'half'
  });
}

function createOverflowRequest(path, declaredLength) {
  const state = { cancelled: false, pulls: 0 };
  const body = new ReadableStream(
    {
      pull(controller) {
        state.pulls += 1;
        if (state.pulls === 1) {
          controller.enqueue(new Uint8Array(maxRequestBodyBytes).fill(0x20));
        } else if (state.pulls === 2) {
          controller.enqueue(new Uint8Array([0x20]));
        } else {
          controller.close();
        }
      },
      cancel() {
        state.cancelled = true;
      }
    },
    { highWaterMark: 0 }
  );
  const headers = { 'content-type': 'application/json' };
  if (declaredLength !== undefined) headers['content-length'] = declaredLength;
  return {
    state,
    request: new Request(`https://worker.example${path}`, {
      method: 'POST',
      headers,
      body,
      duplex: 'half'
    })
  };
}

function createD1Database() {
  const sqlite = new DatabaseSync(':memory:');
  sqlite.exec('PRAGMA foreign_keys = ON');
  sqlite.exec(schema);

  return {
    exec(sql) {
      sqlite.exec(sql);
    },
    prepare(sql) {
      return new D1Statement(sqlite, sql);
    },
    async batch(statements) {
      sqlite.exec('BEGIN IMMEDIATE');
      try {
        const results = statements.map((statement) => statement.runSync());
        sqlite.exec('COMMIT');
        return results;
      } catch (error) {
        sqlite.exec('ROLLBACK');
        throw error;
      }
    },
    queryAll(sql, ...bindings) {
      return sqlite.prepare(sql).all(...bindings);
    },
    close() {
      sqlite.close();
    }
  };
}

class D1Statement {
  constructor(database, sql, bindings = []) {
    this.database = database;
    this.sql = sql;
    this.bindings = bindings;
  }

  bind(...bindings) {
    return new D1Statement(this.database, this.sql, bindings);
  }

  async first() {
    return this.database.prepare(this.sql).get(...this.bindings) ?? null;
  }

  async run() {
    return this.runSync();
  }

  runSync() {
    const result = this.database.prepare(this.sql).run(...this.bindings);
    return { success: true, meta: { changes: Number(result.changes) } };
  }

  async all() {
    return { success: true, results: this.database.prepare(this.sql).all(...this.bindings) };
  }
}
