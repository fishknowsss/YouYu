import { isUuid, timingSafeEqualStrings } from './auth';
import { isUniqueConstraintError } from './db';
import type { Env } from './env';
import { HttpError, assertOnlyFields, json, readJsonObjectWithLimit } from './http';
import { assertNotRateLimited, clearRateLimit, getClientIp, recordRateLimitFailure } from './rateLimit';
import { getTrafficSummary } from './traffic';
import type { ActivateInput } from './types';
import {
  ACTIVATION_MAX_DEVICE_NAME_LENGTH,
  ACTIVATION_MAX_NAME_LENGTH,
  ACTIVATION_MAX_PLATFORM_LENGTH,
  JSON_REQUEST_MAX_BODY_BYTES,
  isBoundedText,
  normalizeActivationText,
  normalizeName,
  parseAppVersion,
  toTrafficDateKey
} from './validation';

const ACTIVATE_NAME_FAILURE_LIMIT = 8;
const ACTIVATE_IP_FAILURE_LIMIT = 24;
const ACTIVATE_FAILURE_WINDOW_MS = 15 * 60 * 1000;

export async function activate(request: Request, env: Env): Promise<Response> {
  const input = (await readJsonObjectWithLimit(request, JSON_REQUEST_MAX_BODY_BYTES)) as ActivateInput;
  assertOnlyFields(
    input,
    ['name', 'passphrase', 'deviceSeed', 'deviceKey', 'deviceName', 'platform', 'appVersion'],
    'unsupported activation field'
  );
  const name = typeof input.name === 'string' ? input.name.trim() : '';
  if (!name) throw new HttpError(400, 'missing name');
  if (!isBoundedText(name, ACTIVATION_MAX_NAME_LENGTH)) throw new HttpError(400, 'invalid name');

  const normalizedName = normalizeName(name);
  if (!normalizedName) throw new HttpError(400, 'invalid name');

  if (input.passphrase !== undefined && typeof input.passphrase !== 'string') {
    throw new HttpError(400, 'invalid passphrase');
  }
  const passphrase = typeof input.passphrase === 'string' ? input.passphrase.trim() : '';
  if (passphrase && !isBoundedText(passphrase, 512)) throw new HttpError(400, 'invalid passphrase');
  const deviceSeed = typeof input.deviceSeed === 'string' ? input.deviceSeed.trim() : '';
  if (!deviceSeed) throw new HttpError(400, 'missing device');
  if (!isUuid(deviceSeed)) throw new HttpError(400, 'invalid device');
  const deviceKey = typeof input.deviceKey === 'string' ? input.deviceKey.trim().toLowerCase() : '';
  if (deviceKey && !isUuid(deviceKey)) throw new HttpError(400, 'invalid device key');

  const deviceName = normalizeActivationText(
    input.deviceName,
    ACTIVATION_MAX_DEVICE_NAME_LENGTH,
    'invalid device name'
  );
  const platform = normalizeActivationText(input.platform, ACTIVATION_MAX_PLATFORM_LENGTH, 'invalid platform');
  if (platform && !/^[A-Za-z0-9._-]+$/.test(platform)) throw new HttpError(400, 'invalid platform');
  const appVersion = parseAppVersion(input.appVersion);

  const now = new Date().toISOString();

  const expectedPassphrase = env.REGISTRATION_PASSPHRASE?.trim();
  if (!expectedPassphrase) {
    throw new HttpError(503, 'registration disabled');
  }
  const clientIp = getClientIp(request);
  const rateLimitKey = `activate:${clientIp}:${normalizedName || 'unknown'}`;
  const ipRateLimitKey = `activate:${clientIp}`;
  const [ipHadFailure, nameHadFailure] = await Promise.all([
    assertNotRateLimited(env, ipRateLimitKey, ACTIVATE_IP_FAILURE_LIMIT, ACTIVATE_FAILURE_WINDOW_MS),
    assertNotRateLimited(env, rateLimitKey, ACTIVATE_NAME_FAILURE_LIMIT, ACTIVATE_FAILURE_WINDOW_MS)
  ]);

  if (!(await timingSafeEqualStrings(passphrase, expectedPassphrase))) {
    await recordRateLimitFailure(env, ipRateLimitKey, ACTIVATE_IP_FAILURE_LIMIT, ACTIVATE_FAILURE_WINDOW_MS);
    await recordRateLimitFailure(env, rateLimitKey, ACTIVATE_NAME_FAILURE_LIMIT, ACTIVATE_FAILURE_WINDOW_MS);
    throw new HttpError(403, 'invalid passphrase');
  }
  if (nameHadFailure) await clearRateLimit(env, rateLimitKey);
  if (ipHadFailure) await clearRateLimit(env, ipRateLimitKey);

  const proposedUserId = crypto.randomUUID();
  const proposedDeviceId = crypto.randomUUID();

  try {
    await env.DB.batch([
      env.DB.prepare(
        `INSERT OR IGNORE INTO users (id, name, normalized_name, status, created_at)
         SELECT ?, ?, ?, ?, ?
         WHERE NOT EXISTS (
           SELECT 1 FROM user_name_aliases WHERE normalized_name = ?
         )`
      ).bind(proposedUserId, name, normalizedName, 'active', now, normalizedName),
      env.DB.prepare(
        `INSERT OR IGNORE INTO user_name_aliases (normalized_name, user_id, created_at)
         SELECT users.normalized_name, COALESCE(users.merged_into_user_id, users.id), ?
         FROM users
         WHERE users.normalized_name = ?`
      ).bind(now, normalizedName),
      env.DB.prepare(
        `INSERT OR IGNORE INTO devices
           (id, user_id, device_seed, device_key, device_name, platform, app_version, first_seen_at, last_seen_at)
         SELECT ?, canonical.id, ?, ?, ?, ?, ?, ?, ?
         FROM user_name_aliases names
         INNER JOIN users requested ON requested.id = names.user_id
         INNER JOIN users canonical ON canonical.id = COALESCE(requested.merged_into_user_id, requested.id)
         WHERE names.normalized_name = ?
           AND canonical.status = 'active'
           AND canonical.merged_into_user_id IS NULL`
      ).bind(
        proposedDeviceId,
        deviceSeed,
        deviceKey || null,
        deviceName,
        platform,
        appVersion,
        now,
        now,
        normalizedName
      ),
      env.DB.prepare(
        `UPDATE devices
         SET user_id = (
               SELECT canonical.id
               FROM user_name_aliases names
               INNER JOIN users requested ON requested.id = names.user_id
               INNER JOIN users canonical ON canonical.id = COALESCE(requested.merged_into_user_id, requested.id)
               WHERE names.normalized_name = ?
                 AND canonical.status = 'active'
                 AND canonical.merged_into_user_id IS NULL
             ),
             device_seed = ?,
             device_key = COALESCE(?, device_key),
             device_name = ?, platform = ?, app_version = ?, last_seen_at = ?
         WHERE id = COALESCE(
           (SELECT id FROM devices WHERE device_key = ?),
           (SELECT id FROM devices WHERE device_seed = ?)
         )
           AND EXISTS (
             SELECT 1
             FROM user_name_aliases names
             INNER JOIN users requested ON requested.id = names.user_id
             INNER JOIN users canonical ON canonical.id = COALESCE(requested.merged_into_user_id, requested.id)
             WHERE names.normalized_name = ?
               AND canonical.status = 'active'
               AND canonical.merged_into_user_id IS NULL
           )`
      ).bind(
        normalizedName,
        deviceSeed,
        deviceKey || null,
        deviceName,
        platform,
        appVersion,
        now,
        deviceKey || null,
        deviceSeed,
        normalizedName
      )
    ]);
  } catch (error) {
    if (isUniqueConstraintError(error)) {
      throw new HttpError(409, 'registration conflict');
    }
    throw error;
  }

  const registration = await env.DB.prepare(
    `SELECT canonical.id AS userId, canonical.name, devices.id AS deviceId
     FROM user_name_aliases names
     INNER JOIN users requested ON requested.id = names.user_id
     INNER JOIN users canonical ON canonical.id = COALESCE(requested.merged_into_user_id, requested.id)
     INNER JOIN devices ON devices.user_id = canonical.id
     WHERE names.normalized_name = ?
       AND canonical.status = 'active'
       AND canonical.merged_into_user_id IS NULL
       AND devices.device_seed = ?`
  )
    .bind(normalizedName, deviceSeed)
    .first<{ userId: string; name: string; deviceId: string }>();
  if (!registration) throw new HttpError(409, 'registration conflict');

  const traffic = await getTrafficSummary(env, registration.deviceId, toTrafficDateKey(new Date(now)));

  return json({
    userId: registration.userId,
    deviceId: registration.deviceId,
    name: registration.name,
    traffic
  });
}
