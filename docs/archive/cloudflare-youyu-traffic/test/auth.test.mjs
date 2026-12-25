import assert from 'node:assert/strict';
import test from 'node:test';

import { createWorkerAuth, signDeviceRequest, timingSafeEqualStrings } from '../src/auth.ts';

class TestHttpError extends Error {
  constructor(status, message) {
    super(message);
    this.status = status;
  }
}

function createAuth(overrides = {}) {
  const events = [];
  const auth = createWorkerAuth({
    getAdminToken: (env) => env.adminToken,
    getClientIp: () => '203.0.113.8',
    assertNotRateLimited: async (_env, key, limit, windowMs) => {
      events.push(`check:${key}:${limit}:${windowMs}`);
      return false;
    },
    recordRateLimitFailure: async (_env, key, limit, windowMs) => {
      events.push(`record:${key}:${limit}:${windowMs}`);
    },
    clearRateLimit: async (_env, key) => {
      events.push(`clear:${key}`);
    },
    resolveCanonicalUserId: async () => 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',
    findDeviceSeed: async () => 'device-secret',
    createHttpError: (status, message) => new TestHttpError(status, message),
    getHttpErrorStatus: (error) => (error instanceof TestHttpError ? error.status : undefined),
    now: () => 1_700_000_000_000,
    deviceFailureLimit: 12,
    deviceFailureWindowMs: 300_000,
    deviceIpFailureLimit: 60,
    ...overrides
  });
  return { auth, events };
}

test('worker admin auth checks rate limits before comparing tokens and writes only on failure or prior failures', async () => {
  const { auth, events } = createAuth();
  await assert.rejects(auth.requireAdmin(new Request('https://worker.example/admin'), {}), {
    status: 403,
    message: 'admin disabled'
  });
  assert.deepEqual(events, []);

  await auth.requireAdmin(
    new Request('https://worker.example/admin', { headers: { authorization: 'Bearer secret' } }),
    { adminToken: ' secret ' }
  );
  assert.deepEqual(events, ['check:admin:203.0.113.8:10:900000']);

  events.length = 0;
  await assert.rejects(
    auth.requireAdmin(new Request('https://worker.example/admin', { headers: { authorization: 'Bearer wrong' } }), {
      adminToken: 'secret'
    }),
    { status: 403, message: 'forbidden' }
  );
  assert.deepEqual(events, ['check:admin:203.0.113.8:10:900000', 'record:admin:203.0.113.8:10:900000']);

  const blocked = createAuth({
    assertNotRateLimited: async (_env, key, limit, windowMs) => {
      blocked.events.push(`check:${key}:${limit}:${windowMs}`);
      throw new TestHttpError(429, 'too many attempts');
    }
  });
  await assert.rejects(
    blocked.auth.requireAdmin(
      new Request('https://worker.example/admin', { headers: { authorization: 'Bearer secret' } }),
      { adminToken: 'secret' }
    ),
    { status: 429, message: 'too many attempts' }
  );
  assert.deepEqual(blocked.events, ['check:admin:203.0.113.8:10:900000']);

  const recovering = createAuth({
    assertNotRateLimited: async (_env, key, limit, windowMs) => {
      recovering.events.push(`check:${key}:${limit}:${windowMs}`);
      return true;
    }
  });
  await recovering.auth.requireAdmin(
    new Request('https://worker.example/admin', { headers: { authorization: 'Bearer secret' } }),
    { adminToken: 'secret' }
  );
  assert.deepEqual(recovering.events, ['check:admin:203.0.113.8:10:900000', 'clear:admin:203.0.113.8']);
});

test('worker device auth performs read-only prechecks on valid requests and records IP gate before device key on failure', async () => {
  const { auth, events } = createAuth();
  const userId = '11111111-1111-4111-8111-111111111111';
  const deviceId = '22222222-2222-4222-8222-222222222222';
  const timestamp = '1700000000000';
  const url = new URL('https://worker.example/api/config?appVersion=1.7.13');
  const signature = await signDeviceRequest('GET', url, '', 'device-secret', timestamp);
  const request = new Request(url, {
    headers: {
      'x-youyu-timestamp': timestamp,
      'x-youyu-signature': signature
    }
  });

  assert.equal(
    await auth.verifyDeviceRequest(request, {}, userId, deviceId, ''),
    'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa'
  );
  assert.deepEqual(events, [
    'check:device-auth-ip:203.0.113.8:60:300000',
    `check:device-auth:203.0.113.8:${deviceId}:12:300000`
  ]);

  events.length = 0;
  const badRequest = new Request(url, {
    headers: {
      'x-youyu-timestamp': timestamp,
      'x-youyu-signature': '0'.repeat(64)
    }
  });
  await assert.rejects(auth.verifyDeviceRequest(badRequest, {}, userId, deviceId, ''), {
    status: 401,
    message: 'invalid signature'
  });
  assert.deepEqual(events, [
    'check:device-auth-ip:203.0.113.8:60:300000',
    `check:device-auth:203.0.113.8:${deviceId}:12:300000`,
    'record:device-auth-ip:203.0.113.8:60:300000',
    `record:device-auth:203.0.113.8:${deviceId}:12:300000`
  ]);

  const ipBlocked = createAuth({
    recordRateLimitFailure: async (_env, key, limit, windowMs) => {
      ipBlocked.events.push(`record:${key}:${limit}:${windowMs}`);
      if (key.startsWith('device-auth-ip:')) throw new TestHttpError(429, 'too many attempts');
    }
  });
  await assert.rejects(ipBlocked.auth.verifyDeviceRequest(badRequest, {}, userId, deviceId, ''), {
    status: 429,
    message: 'too many attempts'
  });
  assert.deepEqual(ipBlocked.events, [
    'check:device-auth-ip:203.0.113.8:60:300000',
    `check:device-auth:203.0.113.8:${deviceId}:12:300000`,
    'record:device-auth-ip:203.0.113.8:60:300000'
  ]);

  const transientFailure = createAuth({
    findDeviceSeed: async () => {
      throw new Error('D1 temporarily unavailable');
    }
  });
  await assert.rejects(transientFailure.auth.verifyDeviceRequest(request, {}, userId, deviceId, ''), /D1 temporarily/);
  assert.deepEqual(transientFailure.events, [
    'check:device-auth-ip:203.0.113.8:60:300000',
    `check:device-auth:203.0.113.8:${deviceId}:12:300000`
  ]);
});

test('timingSafeEqualStrings hashes inputs to 32 bytes and uses subtle.timingSafeEqual when present', async () => {
  assert.equal(await timingSafeEqualStrings('secret', 'secret'), true);
  assert.equal(await timingSafeEqualStrings('secret', 'secret2'), false);
  assert.equal(await timingSafeEqualStrings('', ''), true);

  let invokedWithLengths = null;
  const original = crypto.subtle.timingSafeEqual;
  crypto.subtle.timingSafeEqual = (left, right) => {
    invokedWithLengths = [left.byteLength, right.byteLength];
    return left.every((byte, index) => byte === right[index]);
  };
  try {
    assert.equal(await timingSafeEqualStrings('short', 'much-longer-secret'), false);
    assert.deepEqual(invokedWithLengths, [32, 32]);
    assert.equal(await timingSafeEqualStrings('same-secret', 'same-secret'), true);
    assert.deepEqual(invokedWithLengths, [32, 32]);
  } finally {
    if (original === undefined) delete crypto.subtle.timingSafeEqual;
    else crypto.subtle.timingSafeEqual = original;
  }
});
