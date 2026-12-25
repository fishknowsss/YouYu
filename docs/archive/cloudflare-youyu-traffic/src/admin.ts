import { isUuid } from './auth';
import { isUniqueConstraintError } from './db';
import type { Env } from './env';
import { HttpError, assertOnlyFields, json, readJsonObjectWithLimit } from './http';
import type { AdminPagination, UserProfileInput } from './types';
import {
  ACTIVATION_MAX_NAME_LENGTH,
  ADMIN_CONFIG_MAX_BODY_BYTES,
  createAdminPage,
  isBoundedText,
  normalizeName,
  readStoredSubscription
} from './validation';

type AdminUserProfileRow = {
  id: string;
  name: string;
  normalizedName: string;
  createdAt: string;
  updatedAt: string;
};

type AdminUserProfileAuditRow = {
  requestId: string;
  userId: string;
  newName: string;
  newNormalizedName: string;
};

type AdminListedUserRow = {
  id: string;
  name: string;
  status: string;
  canEditManagedConfig: number | boolean | null;
  canEditManagedConfigOverride: number | null;
  subscriptionState: string;
  subscriptionSource: 'global' | 'user';
  subscriptionUrl: string | null;
  devices: number;
  deviceRecords: number;
  uploadBytes: number;
  downloadBytes: number;
  lastSeenAt: string | null;
  latestAppVersion: string | null;
  appVersionReportedAt: string | null;
  anomalies: number;
  lastAnomalyAt: string | null;
  noticeRevision: number | null;
  noticeEnabled: number | null;
  noticeTone: string | null;
  noticeExpiresAt: string | null;
  noticeAcknowledgedCount: number | null;
  noticeDeviceCount: number | null;
};

export async function listUsers(env: Env, pagination: AdminPagination): Promise<Response> {
  const result = await env.DB.prepare(
    `SELECT
       users.id,
       users.name,
       users.status,
       COALESCE(
         users.can_edit_managed_config_override,
         remote_config.can_edit_managed_config,
         1
       ) = 1 AS canEditManagedConfig,
       users.can_edit_managed_config_override AS canEditManagedConfigOverride,
       CASE WHEN NULLIF(TRIM(user_remote_config.subscription_url), '') IS NULL THEN 'global' ELSE 'user' END AS subscriptionSource,
       CASE WHEN NULLIF(TRIM(user_remote_config.subscription_url), '') IS NULL
         THEN remote_config.subscription_url ELSE user_remote_config.subscription_url END AS subscriptionUrl,
       CASE
         WHEN COALESCE(user_remote_config.enabled, remote_config.enabled, 1) = 0 THEN '已停用'
         WHEN user_remote_config.user_id IS NOT NULL AND COALESCE(TRIM(user_remote_config.subscription_url), '') <> '' THEN '单独订阅'
         WHEN user_remote_config.user_id IS NOT NULL THEN '单独配置'
         WHEN COALESCE(TRIM(remote_config.subscription_url), '') <> '' THEN '跟随全局'
         ELSE '未配置'
       END AS subscriptionState,
       COALESCE(device_totals.devices, 0) AS devices,
       COALESCE(device_totals.deviceRecords, 0) AS deviceRecords,
       COALESCE(traffic_totals.uploadBytes, 0) AS uploadBytes,
       COALESCE(traffic_totals.downloadBytes, 0) AS downloadBytes,
       device_totals.lastSeenAt AS lastSeenAt,
       latest_version.app_version AS latestAppVersion,
       latest_version.last_seen_at AS appVersionReportedAt,
       COALESCE(anomaly_totals.anomalies, 0) AS anomalies,
       anomaly_totals.lastAnomalyAt AS lastAnomalyAt,
       user_notices.revision AS noticeRevision,
       user_notices.enabled AS noticeEnabled,
       user_notices.tone AS noticeTone,
       user_notices.expires_at AS noticeExpiresAt,
       (
         SELECT COUNT(*)
         FROM user_notice_acknowledgements
         WHERE user_notice_acknowledgements.user_id = users.id
           AND user_notice_acknowledgements.revision = user_notices.revision
       ) AS noticeAcknowledgedCount,
       (
         SELECT COUNT(*)
         FROM devices
         WHERE devices.user_id = users.id
       ) AS noticeDeviceCount
     FROM users
     LEFT JOIN (
       SELECT
         current_device.user_id,
         COUNT(*) AS deviceRecords,
         COUNT(DISTINCT CASE
           WHEN COALESCE(TRIM(current_device.device_key), '') <> ''
             THEN 'key:' || current_device.device_key
           WHEN COALESCE(TRIM(current_device.device_name), '') <> ''
             THEN COALESCE(
               (
                 SELECT 'key:' || keyed_device.device_key
                 FROM devices keyed_device
                 WHERE keyed_device.user_id = current_device.user_id
                   AND COALESCE(TRIM(keyed_device.device_key), '') <> ''
                   AND LOWER(TRIM(keyed_device.device_name)) = LOWER(TRIM(current_device.device_name))
                   AND LOWER(TRIM(COALESCE(keyed_device.platform, ''))) =
                     LOWER(TRIM(COALESCE(current_device.platform, '')))
                 ORDER BY keyed_device.last_seen_at DESC
                 LIMIT 1
               ),
               'legacy:' || LOWER(TRIM(current_device.device_name)) || '|' ||
                 LOWER(TRIM(COALESCE(current_device.platform, '')))
             )
           ELSE 'record:' || current_device.id
         END) AS devices,
         MAX(current_device.last_seen_at) AS lastSeenAt
       FROM devices current_device
       GROUP BY current_device.user_id
     ) device_totals ON device_totals.user_id = users.id
     LEFT JOIN (
       SELECT user_id, SUM(upload_bytes) AS uploadBytes, SUM(download_bytes) AS downloadBytes
       FROM traffic_daily
       GROUP BY user_id
     ) traffic_totals ON traffic_totals.user_id = users.id
     LEFT JOIN devices latest_version
       ON latest_version.id = (
         SELECT candidate.id
         FROM devices candidate
         WHERE candidate.user_id = users.id
           AND COALESCE(TRIM(candidate.app_version), '') <> ''
         ORDER BY candidate.last_seen_at DESC, candidate.id DESC
         LIMIT 1
       )
     LEFT JOIN (
       SELECT user_id, COUNT(*) AS anomalies, MAX(created_at) AS lastAnomalyAt
       FROM traffic_anomalies
       GROUP BY user_id
     ) anomaly_totals ON anomaly_totals.user_id = users.id
     LEFT JOIN user_remote_config ON user_remote_config.user_id = users.id
     LEFT JOIN remote_config ON remote_config.id = 1
     LEFT JOIN user_notices ON user_notices.user_id = users.id
     WHERE users.status = 'active' AND users.merged_into_user_id IS NULL
     ORDER BY downloadBytes DESC, uploadBytes DESC, lastSeenAt DESC, users.id ASC
     LIMIT ? OFFSET ?`
  )
    .bind(pagination.limit + 1, pagination.offset)
    .all();
  const page = createAdminPage(result.results, pagination);
  return json({ users: page.items.map((row) => toAdminListedUser(row as AdminListedUserRow)), page: page.metadata });
}

function toAdminListedUser(row: AdminListedUserRow) {
  const { subscriptionNeedsReview, subscriptionReviewSource } = readStoredSubscription(
    row.subscriptionUrl,
    row.subscriptionSource
  );
  return {
    id: row.id,
    name: row.name,
    status: row.status,
    canEditManagedConfig: row.canEditManagedConfig,
    canEditManagedConfigOverride: row.canEditManagedConfigOverride,
    subscriptionState: row.subscriptionState,
    subscriptionNeedsReview,
    subscriptionReviewSource,
    devices: row.devices,
    deviceRecords: row.deviceRecords,
    uploadBytes: row.uploadBytes,
    downloadBytes: row.downloadBytes,
    lastSeenAt: row.lastSeenAt,
    latestAppVersion: row.latestAppVersion,
    appVersionReportedAt: row.appVersionReportedAt,
    anomalies: row.anomalies,
    lastAnomalyAt: row.lastAnomalyAt,
    notice:
      Number.isSafeInteger(row.noticeRevision) && (row.noticeRevision ?? 0) > 0
        ? {
            revision: row.noticeRevision,
            enabled: row.noticeEnabled === 1,
            tone: row.noticeTone === 'warning' ? 'warning' : 'info',
            expiresAt: row.noticeExpiresAt,
            acknowledgedCount: Number(row.noticeAcknowledgedCount) || 0,
            deviceCount: Number(row.noticeDeviceCount) || 0
          }
        : null
  };
}

export async function getAdminUserProfile(env: Env, userId: string): Promise<Response> {
  return json({ user: toAdminUserProfile(await requireAdminUserProfile(env, userId)) });
}

export async function updateAdminUserProfile(request: Request, env: Env, userId: string): Promise<Response> {
  const input = (await readJsonObjectWithLimit(request, ADMIN_CONFIG_MAX_BODY_BYTES)) as UserProfileInput;
  assertOnlyFields(input, ['name', 'requestId'], 'unsupported profile field');
  const name = typeof input.name === 'string' ? input.name.trim() : '';
  if (!name || !isBoundedText(name, ACTIVATION_MAX_NAME_LENGTH)) throw new HttpError(400, 'invalid name');
  const normalizedName = normalizeName(name);
  if (!normalizedName) throw new HttpError(400, 'invalid name');
  const requestId =
    typeof input.requestId === 'string' && input.requestId.trim()
      ? input.requestId.trim().toLowerCase()
      : crypto.randomUUID();
  if (!isUuid(requestId)) throw new HttpError(400, 'invalid request id');

  const recovered = await recoverAdminUserProfileUpdate(env, userId, name, normalizedName, requestId);
  if (recovered) return recovered;

  const current = await requireAdminUserProfile(env, userId);
  if (current.name === name && current.normalizedName === normalizedName) {
    return json({
      ok: true,
      alreadyApplied: true,
      requestId,
      user: toAdminUserProfile(current)
    });
  }
  const now = new Date().toISOString();
  const auditId = crypto.randomUUID();
  const auditGuard = 'EXISTS (SELECT 1 FROM user_profile_audit WHERE id = ?)';
  try {
    await env.DB.batch([
      env.DB.prepare(
        `INSERT INTO user_profile_audit
           (id, request_id, user_id, old_name, new_name, old_normalized_name, new_normalized_name, renamed_at)
         SELECT ?, ?, users.id, users.name, ?, users.normalized_name, ?, ?
         FROM users
         WHERE users.id = ?
           AND users.status = 'active'
           AND users.merged_into_user_id IS NULL
           AND users.name = ?
           AND users.normalized_name = ?
           AND NOT EXISTS (
             SELECT 1 FROM users occupied
             WHERE occupied.normalized_name = ? AND occupied.id <> users.id
           )
           AND NOT EXISTS (
             SELECT 1 FROM user_name_aliases occupied
             WHERE occupied.normalized_name = ? AND occupied.user_id <> users.id
           )`
      ).bind(
        auditId,
        requestId,
        name,
        normalizedName,
        now,
        userId,
        current.name,
        current.normalizedName,
        normalizedName,
        normalizedName
      ),
      env.DB.prepare(
        `INSERT OR IGNORE INTO user_name_aliases (normalized_name, user_id, created_at)
         SELECT ?, ?, ? WHERE ${auditGuard}`
      ).bind(current.normalizedName, userId, now, auditId),
      env.DB.prepare(
        `INSERT OR IGNORE INTO user_name_aliases (normalized_name, user_id, created_at)
         SELECT ?, ?, ? WHERE ${auditGuard}`
      ).bind(normalizedName, userId, now, auditId),
      env.DB.prepare(
        `UPDATE users SET name = ?, normalized_name = ?
         WHERE id = ? AND ${auditGuard}`
      ).bind(name, normalizedName, userId, auditId)
    ]);
  } catch (error) {
    if (isUniqueConstraintError(error)) {
      const recoveredAfterConflict = await recoverAdminUserProfileUpdate(env, userId, name, normalizedName, requestId);
      if (recoveredAfterConflict) return recoveredAfterConflict;
      throw new HttpError(409, 'name conflict');
    }
    throw error;
  }

  const committed = await env.DB.prepare('SELECT id FROM user_profile_audit WHERE id = ? AND user_id = ?')
    .bind(auditId, userId)
    .first<{ id: string }>();
  if (!committed) {
    const recoveredAfterBatch = await recoverAdminUserProfileUpdate(env, userId, name, normalizedName, requestId);
    if (recoveredAfterBatch) return recoveredAfterBatch;
    const occupied = await findNameOwner(env, normalizedName);
    if (occupied && occupied !== userId) throw new HttpError(409, 'name conflict');
    throw new HttpError(409, 'profile state changed');
  }

  return json({
    ok: true,
    alreadyApplied: false,
    requestId,
    user: toAdminUserProfile(await requireAdminUserProfile(env, userId))
  });
}

async function recoverAdminUserProfileUpdate(
  env: Env,
  userId: string,
  name: string,
  normalizedName: string,
  requestId: string
): Promise<Response | null> {
  const audit = await env.DB.prepare(
    `SELECT request_id AS requestId, user_id AS userId, new_name AS newName,
            new_normalized_name AS newNormalizedName
     FROM user_profile_audit WHERE request_id = ?`
  )
    .bind(requestId)
    .first<AdminUserProfileAuditRow>();
  if (!audit) return null;
  if (audit.userId !== userId || audit.newName !== name || audit.newNormalizedName !== normalizedName) {
    throw new HttpError(409, 'profile request conflict');
  }
  return json({
    ok: true,
    alreadyApplied: true,
    requestId,
    user: toAdminUserProfile(await requireAdminUserProfile(env, userId))
  });
}

async function findNameOwner(env: Env, normalizedName: string): Promise<string | null> {
  const row = await env.DB.prepare(
    `SELECT user_id AS userId FROM user_name_aliases WHERE normalized_name = ?
     UNION ALL
     SELECT id AS userId FROM users WHERE normalized_name = ?
     LIMIT 1`
  )
    .bind(normalizedName, normalizedName)
    .first<{ userId: string }>();
  return row?.userId ?? null;
}

async function requireAdminUserProfile(env: Env, userId: string): Promise<AdminUserProfileRow> {
  const row = await env.DB.prepare(
    `SELECT
       users.id,
       users.name,
       users.normalized_name AS normalizedName,
       users.created_at AS createdAt,
       COALESCE((
         SELECT renamed_at FROM user_profile_audit
         WHERE user_id = users.id
         ORDER BY renamed_at DESC
         LIMIT 1
       ), users.created_at) AS updatedAt
     FROM users
     WHERE users.id = ? AND users.status = 'active' AND users.merged_into_user_id IS NULL`
  )
    .bind(userId)
    .first<AdminUserProfileRow>();
  if (!row) throw new HttpError(404, 'unknown user');
  return row;
}

function toAdminUserProfile(row: AdminUserProfileRow): Pick<AdminUserProfileRow, 'id' | 'name' | 'updatedAt'> {
  return { id: row.id, name: row.name, updatedAt: row.updatedAt };
}
