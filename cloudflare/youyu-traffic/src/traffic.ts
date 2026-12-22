import { isUuid, sha256Hex } from './auth';
import { getD1Changes, isUniqueConstraintError, requireKnownUser } from './db';
import type { Env } from './env';
import {
  HttpError,
  assertOnlyFields,
  json,
  readJsonObjectWithLimit,
  readRequestTextWithLimit,
  requireJsonMediaType
} from './http';
import { verifyDeviceRequest } from './security';
import type {
  AdminPagination,
  AdminTrafficLimitInput,
  AdminTrafficLimitSummary,
  AdminTrafficTrendPoint,
  AdminTrafficTrendRow,
  TrafficReportAuditRow,
  TrafficReportDedupRow,
  TrafficReportInput,
  TrafficSummary
} from './types';
import {
  ADMIN_CONFIG_MAX_BODY_BYTES,
  ANOMALY_THRESHOLD_BYTES,
  DAY_MS,
  DEFAULT_TRAFFIC_EXPIRES_AT,
  DEFAULT_TRAFFIC_LIMIT_BYTES,
  DEFAULT_TRAFFIC_PERIOD_STARTED_AT,
  JSON_REQUEST_MAX_BODY_BYTES,
  TRAFFIC_TIME_ZONE_OFFSET_MS,
  createAdminPage,
  hasOwnField,
  monthKeyFromIndex,
  normalizeBytes,
  normalizeReportId,
  parseAdminTrafficTrendRange,
  parseAppVersion,
  parseOptionalReportTimestamp,
  parseStoredTrafficExpiresAt,
  parseStoredTrafficLimitBytes,
  parseStoredTrafficPeriodStartedAt,
  parseTrafficDelta,
  parseTrafficExpiresAt,
  parseTrafficLimitBytes,
  parseTrafficPeriodStartedAt,
  requireValidTrafficPeriod,
  safeParseJson,
  toTrafficDateKey
} from './validation';

type AdminSettingsRow = {
  trafficLimitBytes?: number | null;
  trafficPeriodStartedAt?: string | null;
  trafficExpiresAt?: string | null;
};

type TrafficTotalsRow = {
  uploadBytes?: number | null;
  downloadBytes?: number | null;
};

export type TrafficPeriodPartition = {
  headReportsRange: [string, string] | null;
  fullDaysRange: [string, string] | null;
  tailReportsRange: [string, string] | null;
};

export function partitionTrafficPeriod(startedAt: string, expiresAt: string): TrafficPeriodPartition {
  const startMs = Date.parse(startedAt);
  const endMs = Date.parse(expiresAt);
  if (!Number.isFinite(startMs) || !Number.isFinite(endMs) || startMs >= endMs) {
    return { headReportsRange: null, fullDaysRange: null, tailReportsRange: null };
  }

  const startDayIndex = Math.floor((startMs + TRAFFIC_TIME_ZONE_OFFSET_MS) / DAY_MS);
  const startDayStartUtcMs = startDayIndex * DAY_MS - TRAFFIC_TIME_ZONE_OFFSET_MS;
  const isStartAligned = startMs === startDayStartUtcMs;

  const endDayIndex = Math.floor((endMs + TRAFFIC_TIME_ZONE_OFFSET_MS) / DAY_MS);
  const endDayStartUtcMs = endDayIndex * DAY_MS - TRAFFIC_TIME_ZONE_OFFSET_MS;
  const isEndAligned = endMs === endDayStartUtcMs;

  const firstFullDayIndex = isStartAligned ? startDayIndex : startDayIndex + 1;
  const lastFullDayIndex = endDayIndex - 1;

  if (firstFullDayIndex > lastFullDayIndex) {
    return {
      headReportsRange: [new Date(startMs).toISOString(), new Date(endMs).toISOString()],
      fullDaysRange: null,
      tailReportsRange: null
    };
  }

  const nextMidnightUtcMs = (startDayIndex + 1) * DAY_MS - TRAFFIC_TIME_ZONE_OFFSET_MS;
  return {
    headReportsRange: isStartAligned
      ? null
      : [new Date(startMs).toISOString(), new Date(nextMidnightUtcMs).toISOString()],
    fullDaysRange: [dateKeyFromDayIndex(firstFullDayIndex), dateKeyFromDayIndex(lastFullDayIndex)],
    tailReportsRange: isEndAligned ? null : [new Date(endDayStartUtcMs).toISOString(), new Date(endMs).toISOString()]
  };
}

function dateKeyFromDayIndex(dayIndex: number): string {
  return new Date(dayIndex * DAY_MS).toISOString().slice(0, 10);
}

export async function reportTraffic(request: Request, env: Env): Promise<Response> {
  await requireJsonMediaType(request);
  const bodyText = await readRequestTextWithLimit(request, JSON_REQUEST_MAX_BODY_BYTES);
  const input = safeParseJson(bodyText) as TrafficReportInput;
  if (!input || typeof input !== 'object' || Array.isArray(input)) throw new HttpError(400, 'invalid json');
  assertOnlyFields(
    input,
    ['reportId', 'userId', 'deviceId', 'uploadDelta', 'downloadDelta', 'reportedAt', 'appVersion'],
    'unsupported traffic report field'
  );
  const reportId = normalizeReportId(input.reportId);
  const userId = typeof input.userId === 'string' ? input.userId.trim().toLowerCase() : '';
  const deviceId = typeof input.deviceId === 'string' ? input.deviceId.trim().toLowerCase() : '';
  const upload = parseTrafficDelta(input.uploadDelta, 'invalid upload delta');
  const download = parseTrafficDelta(input.downloadDelta, 'invalid download delta');
  const reportedAt = parseOptionalReportTimestamp(input.reportedAt);
  const now = new Date().toISOString();
  const date = toTrafficDateKey(new Date(now));

  if (!userId || !deviceId) throw new HttpError(400, 'missing identity');
  if (!isUuid(userId) || !isUuid(deviceId)) throw new HttpError(400, 'invalid identity');
  if (input.reportId === undefined || input.reportId === null || input.reportId === '') {
    throw new HttpError(400, 'missing report id');
  }
  if (!reportId) throw new HttpError(400, 'invalid report id');

  await verifyDeviceRequest(request, env, userId, deviceId, bodyText);
  const appVersion = parseAppVersion(input.appVersion);
  if (upload === 0 && download === 0) {
    const heartbeat = await env.DB.prepare(
      `UPDATE devices
       SET last_seen_at = ?, app_version = COALESCE(?, app_version)
       WHERE id = ?
         AND EXISTS (
           SELECT 1 FROM users
           WHERE users.id = devices.user_id
             AND users.status = 'active'
             AND users.merged_into_user_id IS NULL
         )`
    )
      .bind(now, appVersion, deviceId)
      .run();
    if (getD1Changes(heartbeat) === 0) throw new HttpError(409, 'device state changed');
    return json({ ok: true, traffic: await getTrafficSummary(env, deviceId, date) });
  }

  const anomaly = upload >= ANOMALY_THRESHOLD_BYTES || download >= ANOMALY_THRESHOLD_BYTES;
  const payloadHash = await createTrafficReportPayloadHash({
    deviceId,
    upload,
    download,
    reportedAt
  });
  const existingResponse = await recoverTrafficReportDuplicate(env, reportId, payloadHash, {
    deviceId,
    upload,
    download,
    reportedAt
  });
  if (existingResponse) return existingResponse;

  const writes = [
    env.DB.prepare(
      `INSERT INTO traffic_report_dedup
         (id, payload_hash, traffic_date, anomaly)
       SELECT ?, ?, ?, ?
       FROM devices
       INNER JOIN users ON users.id = devices.user_id
       WHERE devices.id = ?
         AND users.status = 'active'
         AND users.merged_into_user_id IS NULL`
    ).bind(reportId, payloadHash, date, anomaly ? 1 : 0, deviceId),
    env.DB.prepare(
      `UPDATE devices
       SET last_seen_at = ?, app_version = COALESCE(?, app_version)
       WHERE id = ?
         AND EXISTS (
           SELECT 1 FROM users
           WHERE users.id = devices.user_id
             AND users.status = 'active'
             AND users.merged_into_user_id IS NULL
         )`
    ).bind(now, appVersion, deviceId),
    env.DB.prepare(
      `INSERT INTO traffic_reports (id, user_id, device_id, upload_delta, download_delta, reported_at, created_at)
       SELECT ?, devices.user_id, devices.id, ?, ?, ?, ?
       FROM devices
       INNER JOIN users ON users.id = devices.user_id
       WHERE devices.id = ?
         AND users.status = 'active'
         AND users.merged_into_user_id IS NULL`
    ).bind(reportId, upload, download, reportedAt ?? now, now, deviceId),
    env.DB.prepare(
      `INSERT INTO traffic_daily (user_id, device_id, date, upload_bytes, download_bytes, updated_at)
       SELECT devices.user_id, devices.id, ?, ?, ?, ?
       FROM devices
       INNER JOIN users ON users.id = devices.user_id
       WHERE devices.id = ?
         AND users.status = 'active'
         AND users.merged_into_user_id IS NULL
       ON CONFLICT(user_id, device_id, date) DO UPDATE SET
         upload_bytes = upload_bytes + excluded.upload_bytes,
         download_bytes = download_bytes + excluded.download_bytes,
         updated_at = excluded.updated_at`
    ).bind(date, upload, download, now, deviceId)
  ];
  if (anomaly) {
    writes.push(
      env.DB.prepare(
        `INSERT INTO traffic_anomalies (id, user_id, device_id, date, upload_delta, download_delta, reason, created_at)
         SELECT ?, devices.user_id, devices.id, ?, ?, ?, ?, ?
         FROM devices
         INNER JOIN users ON users.id = devices.user_id
         WHERE devices.id = ?
           AND users.status = 'active'
           AND users.merged_into_user_id IS NULL`
      ).bind(crypto.randomUUID(), date, upload, download, 'traffic_spike', now, deviceId)
    );
  }

  try {
    const results = await env.DB.batch(writes);
    if (getD1Changes(results[0]) === 0) throw new HttpError(409, 'device state changed');
  } catch (error) {
    if (isUniqueConstraintError(error)) {
      const duplicateResponse = await recoverTrafficReportDuplicate(env, reportId, payloadHash, {
        deviceId,
        upload,
        download,
        reportedAt
      });
      if (duplicateResponse) return duplicateResponse;
      const auditResponse = await recoverTrafficReportFromAudit(env, reportId, payloadHash, {
        deviceId,
        upload,
        download,
        reportedAt
      });
      if (auditResponse) return auditResponse;
    }
    throw error;
  }

  const traffic = await getTrafficSummary(env, deviceId, date);
  return json({ ok: true, anomaly, traffic });
}

async function createTrafficReportPayloadHash(input: {
  deviceId: string;
  upload: number;
  download: number;
  reportedAt: string | null;
}): Promise<string> {
  // User ids can change during a merge and appVersion can change while an accepted report awaits its lost response.
  // Neither changes the traffic mutation, so the stable device and mutation-bearing fields define idempotency.
  return sha256Hex(JSON.stringify([1, input.deviceId, input.upload, input.download, input.reportedAt]));
}

async function recoverTrafficReportDuplicate(
  env: Env,
  reportId: string,
  payloadHash: string,
  input: { deviceId: string; upload: number; download: number; reportedAt: string | null }
): Promise<Response | null> {
  let existing = await getTrafficReportDedup(env, reportId);
  if (!existing) return null;

  if (existing.payloadHash) {
    if (existing.payloadHash !== payloadHash) throw new HttpError(409, 'report id conflict');
  } else {
    const legacyPayloadMatches =
      existing.legacyDeviceId === input.deviceId &&
      Number(existing.legacyUploadDelta) === input.upload &&
      Number(existing.legacyDownloadDelta) === input.download &&
      (!input.reportedAt || existing.legacyReportedAt === input.reportedAt);
    if (!legacyPayloadMatches) throw new HttpError(409, 'report id conflict');

    const sealed = await env.DB.prepare(
      `UPDATE traffic_report_dedup
       SET
         payload_hash = ?,
         legacy_device_id = NULL,
         legacy_upload_delta = NULL,
         legacy_download_delta = NULL,
         legacy_reported_at = NULL
       WHERE id = ? AND payload_hash IS NULL`
    )
      .bind(payloadHash, reportId)
      .run();
    if (getD1Changes(sealed) === 0) {
      existing = await getTrafficReportDedup(env, reportId);
      if (!existing || existing.payloadHash !== payloadHash) throw new HttpError(409, 'report id conflict');
    }
  }

  return json({
    ok: true,
    anomaly: Number(existing.anomaly) === 1,
    duplicate: true,
    traffic: await getTrafficSummary(env, input.deviceId, existing.trafficDate)
  });
}

async function getTrafficReportDedup(env: Env, reportId: string): Promise<TrafficReportDedupRow | null> {
  return env.DB.prepare(
    `SELECT
       payload_hash AS payloadHash,
       traffic_date AS trafficDate,
       anomaly,
       legacy_device_id AS legacyDeviceId,
       legacy_upload_delta AS legacyUploadDelta,
       legacy_download_delta AS legacyDownloadDelta,
       legacy_reported_at AS legacyReportedAt
     FROM traffic_report_dedup
     WHERE id = ?`
  )
    .bind(reportId)
    .first<TrafficReportDedupRow>();
}

async function recoverTrafficReportFromAudit(
  env: Env,
  reportId: string,
  payloadHash: string,
  input: { deviceId: string; upload: number; download: number; reportedAt: string | null }
): Promise<Response | null> {
  const audit = await env.DB.prepare(
    `SELECT
       device_id AS deviceId,
       upload_delta AS uploadDelta,
       download_delta AS downloadDelta,
       reported_at AS reportedAt,
       COALESCE(strftime('%Y-%m-%d', created_at, '+8 hours'), substr(created_at, 1, 10), '1970-01-01') AS trafficDate
     FROM traffic_reports
     WHERE id = ?`
  )
    .bind(reportId)
    .first<TrafficReportAuditRow>();
  if (!audit) return null;
  if (
    audit.deviceId !== input.deviceId ||
    Number(audit.uploadDelta) !== input.upload ||
    Number(audit.downloadDelta) !== input.download ||
    (input.reportedAt && audit.reportedAt !== input.reportedAt)
  ) {
    throw new HttpError(409, 'report id conflict');
  }

  const anomaly = input.upload >= ANOMALY_THRESHOLD_BYTES || input.download >= ANOMALY_THRESHOLD_BYTES;
  await env.DB.prepare(
    `INSERT OR IGNORE INTO traffic_report_dedup (id, payload_hash, traffic_date, anomaly)
     VALUES (?, ?, ?, ?)`
  )
    .bind(reportId, payloadHash, audit.trafficDate, anomaly ? 1 : 0)
    .run();
  const proof = await getTrafficReportDedup(env, reportId);
  if (!proof || proof.payloadHash !== payloadHash) throw new HttpError(409, 'report id conflict');

  return json({
    ok: true,
    anomaly,
    duplicate: true,
    traffic: await getTrafficSummary(env, input.deviceId, audit.trafficDate)
  });
}

export async function getAdminTrafficLimit(env: Env): Promise<Response> {
  return json(await getAdminTrafficLimitSummary(env));
}

export async function updateAdminTrafficLimit(request: Request, env: Env): Promise<Response> {
  const input = (await readJsonObjectWithLimit(request, ADMIN_CONFIG_MAX_BODY_BYTES)) as AdminTrafficLimitInput;
  if (
    Object.keys(input).some(
      (field) => field !== 'trafficLimitBytes' && field !== 'trafficPeriodStartedAt' && field !== 'trafficExpiresAt'
    )
  ) {
    throw new HttpError(400, 'unsupported traffic limit field');
  }
  const updatesLimit = hasOwnField(input, 'trafficLimitBytes');
  const updatesPeriodStart = hasOwnField(input, 'trafficPeriodStartedAt');
  const updatesExpiry = hasOwnField(input, 'trafficExpiresAt');
  if (!updatesLimit && !updatesPeriodStart && !updatesExpiry) throw new HttpError(400, 'invalid traffic limit');
  const current = await getAdminTrafficLimitSummary(env);
  const trafficLimitBytes = updatesLimit ? parseTrafficLimitBytes(input.trafficLimitBytes) : current.trafficLimitBytes;
  const trafficPeriodStartedAt = updatesPeriodStart
    ? parseTrafficPeriodStartedAt(input.trafficPeriodStartedAt)
    : current.trafficPeriodStartedAt;
  const trafficExpiresAt = updatesExpiry ? parseTrafficExpiresAt(input.trafficExpiresAt) : current.trafficExpiresAt;
  requireValidTrafficPeriod(trafficPeriodStartedAt, trafficExpiresAt);
  const now = new Date().toISOString();

  await env.DB.prepare(
    `INSERT INTO admin_settings
       (id, traffic_limit_bytes, traffic_period_started_at, traffic_expires_at, updated_at)
     VALUES (1, ?, ?, ?, ?)
     ON CONFLICT(id) DO UPDATE SET
       traffic_limit_bytes = excluded.traffic_limit_bytes,
       traffic_period_started_at = excluded.traffic_period_started_at,
       traffic_expires_at = excluded.traffic_expires_at,
       updated_at = excluded.updated_at`
  )
    .bind(trafficLimitBytes, trafficPeriodStartedAt, trafficExpiresAt, now)
    .run();

  return json(await getAdminTrafficLimitSummary(env));
}

async function getAdminTrafficLimitSummary(env: Env): Promise<AdminTrafficLimitSummary> {
  let settings = await queryAdminSettings(env);
  if (!settings) {
    await env.DB.prepare(
      `INSERT OR IGNORE INTO admin_settings
         (id, traffic_limit_bytes, traffic_period_started_at, traffic_expires_at, updated_at)
       VALUES (1, ?, ?, ?, ?)`
    )
      .bind(
        DEFAULT_TRAFFIC_LIMIT_BYTES,
        DEFAULT_TRAFFIC_PERIOD_STARTED_AT,
        DEFAULT_TRAFFIC_EXPIRES_AT,
        new Date().toISOString()
      )
      .run();
    settings = await queryAdminSettings(env);
  }

  const trafficLimitBytes = parseStoredTrafficLimitBytes(settings?.trafficLimitBytes);
  const trafficPeriodStartedAt = parseStoredTrafficPeriodStartedAt(settings?.trafficPeriodStartedAt);
  const trafficExpiresAt = parseStoredTrafficExpiresAt(settings?.trafficExpiresAt);
  const totals = await queryHybridPeriodTraffic(env, trafficPeriodStartedAt, trafficExpiresAt);
  const uploadBytes = normalizeBytes(totals.uploadBytes);
  const downloadBytes = normalizeBytes(totals.downloadBytes);
  const usedBytes = uploadBytes + downloadBytes;
  return {
    trafficLimitBytes,
    trafficPeriodStartedAt,
    trafficExpiresAt,
    uploadBytes,
    downloadBytes,
    usedBytes,
    remainingBytes: Math.max(trafficLimitBytes - usedBytes, 0),
    usagePercent: Math.min((usedBytes / trafficLimitBytes) * 100, 100)
  };
}

async function queryAdminSettings(env: Env): Promise<AdminSettingsRow | null> {
  return env.DB.prepare(
    `SELECT
       traffic_limit_bytes AS trafficLimitBytes,
       traffic_period_started_at AS trafficPeriodStartedAt,
       traffic_expires_at AS trafficExpiresAt
     FROM admin_settings
     WHERE id = 1`
  ).first<AdminSettingsRow>();
}

async function queryHybridPeriodTraffic(
  env: Env,
  startedAt: string,
  expiresAt: string
): Promise<{ uploadBytes: number; downloadBytes: number }> {
  const partition = partitionTrafficPeriod(startedAt, expiresAt);
  const branches: string[] = [];
  const bindings: unknown[] = [];

  if (partition.headReportsRange) {
    branches.push(
      `SELECT
         COALESCE(SUM(traffic_reports.upload_delta), 0) AS uploadBytes,
         COALESCE(SUM(traffic_reports.download_delta), 0) AS downloadBytes
       FROM traffic_reports
       INNER JOIN users ON users.id = traffic_reports.user_id
       WHERE traffic_reports.created_at >= ?
         AND traffic_reports.created_at < ?
         AND users.status = 'active'
         AND users.merged_into_user_id IS NULL`
    );
    bindings.push(partition.headReportsRange[0], partition.headReportsRange[1]);
  }

  if (partition.fullDaysRange) {
    branches.push(
      `SELECT
         COALESCE(SUM(traffic_daily.upload_bytes), 0) AS uploadBytes,
         COALESCE(SUM(traffic_daily.download_bytes), 0) AS downloadBytes
       FROM traffic_daily
       INNER JOIN users ON users.id = traffic_daily.user_id
       WHERE traffic_daily.date >= ?
         AND traffic_daily.date <= ?
         AND users.status = 'active'
         AND users.merged_into_user_id IS NULL`
    );
    bindings.push(partition.fullDaysRange[0], partition.fullDaysRange[1]);
  }

  if (partition.tailReportsRange) {
    branches.push(
      `SELECT
         COALESCE(SUM(traffic_reports.upload_delta), 0) AS uploadBytes,
         COALESCE(SUM(traffic_reports.download_delta), 0) AS downloadBytes
       FROM traffic_reports
       INNER JOIN users ON users.id = traffic_reports.user_id
       WHERE traffic_reports.created_at >= ?
         AND traffic_reports.created_at < ?
         AND users.status = 'active'
         AND users.merged_into_user_id IS NULL`
    );
    bindings.push(partition.tailReportsRange[0], partition.tailReportsRange[1]);
  }

  if (branches.length === 0) return { uploadBytes: 0, downloadBytes: 0 };

  const row = await env.DB.prepare(
    `SELECT
       COALESCE(SUM(uploadBytes), 0) AS uploadBytes,
       COALESCE(SUM(downloadBytes), 0) AS downloadBytes
     FROM (${branches.join(' UNION ALL ')})`
  )
    .bind(...bindings)
    .first<TrafficTotalsRow>();

  return {
    uploadBytes: normalizeBytes(row?.uploadBytes),
    downloadBytes: normalizeBytes(row?.downloadBytes)
  };
}

export async function getAdminTrafficTrend(env: Env, requestedRange: string | null): Promise<Response> {
  const range = parseAdminTrafficTrendRange(requestedRange);
  const now = new Date();
  const points =
    range === 'hour'
      ? await getHourlyTrafficTrend(env, now)
      : range === 'month'
        ? await getMonthlyTrafficTrend(env, now)
        : await getDailyTrafficTrend(env, now);

  return json({
    range,
    timeZone: 'Asia/Shanghai',
    generatedAt: now.toISOString(),
    points
  });
}

async function getHourlyTrafficTrend(env: Env, now: Date): Promise<AdminTrafficTrendPoint[]> {
  const shiftedNow = new Date(now.getTime() + TRAFFIC_TIME_ZONE_OFFSET_MS);
  const dayStart =
    Date.UTC(shiftedNow.getUTCFullYear(), shiftedNow.getUTCMonth(), shiftedNow.getUTCDate()) -
    TRAFFIC_TIME_ZONE_OFFSET_MS;
  const currentHour = shiftedNow.getUTCHours();
  const result = await env.DB.prepare(
    `SELECT
       strftime('%H', traffic_reports.created_at, '+8 hours') AS bucket,
       COALESCE(SUM(traffic_reports.upload_delta), 0) AS uploadBytes,
       COALESCE(SUM(traffic_reports.download_delta), 0) AS downloadBytes
     FROM traffic_reports
     INNER JOIN users ON users.id = traffic_reports.user_id
     WHERE traffic_reports.created_at >= ?
       AND traffic_reports.created_at <= ?
       AND users.status = 'active'
       AND users.merged_into_user_id IS NULL
     GROUP BY bucket
     ORDER BY bucket`
  )
    .bind(new Date(dayStart).toISOString(), now.toISOString())
    .all<AdminTrafficTrendRow>();
  const totals = trendRowsByBucket(result.results);

  return Array.from({ length: currentHour + 1 }, (_, hour) => {
    const key = String(hour).padStart(2, '0');
    const values = totals.get(key);
    return {
      key,
      label: `${key}:00`,
      uploadBytes: values?.uploadBytes ?? 0,
      downloadBytes: values?.downloadBytes ?? 0
    };
  });
}

async function getDailyTrafficTrend(env: Env, now: Date): Promise<AdminTrafficTrendPoint[]> {
  const shiftedNow = new Date(now.getTime() + TRAFFIC_TIME_ZONE_OFFSET_MS);
  const endDate = shiftedNow.toISOString().slice(0, 10);
  const startDate = new Date(shiftedNow.getTime() - 29 * DAY_MS).toISOString().slice(0, 10);
  const result = await env.DB.prepare(
    `SELECT
       traffic_daily.date AS bucket,
       COALESCE(SUM(traffic_daily.upload_bytes), 0) AS uploadBytes,
       COALESCE(SUM(traffic_daily.download_bytes), 0) AS downloadBytes
     FROM traffic_daily
     INNER JOIN users ON users.id = traffic_daily.user_id
     WHERE traffic_daily.date >= ?
       AND traffic_daily.date <= ?
       AND users.status = 'active'
       AND users.merged_into_user_id IS NULL
     GROUP BY traffic_daily.date
     ORDER BY traffic_daily.date`
  )
    .bind(startDate, endDate)
    .all<AdminTrafficTrendRow>();
  const totals = trendRowsByBucket(result.results);

  return Array.from({ length: 30 }, (_, index) => {
    const key = new Date(shiftedNow.getTime() - (29 - index) * DAY_MS).toISOString().slice(0, 10);
    const values = totals.get(key);
    return {
      key,
      label: key.slice(5).replace('-', '/'),
      uploadBytes: values?.uploadBytes ?? 0,
      downloadBytes: values?.downloadBytes ?? 0
    };
  });
}

async function getMonthlyTrafficTrend(env: Env, now: Date): Promise<AdminTrafficTrendPoint[]> {
  const shiftedNow = new Date(now.getTime() + TRAFFIC_TIME_ZONE_OFFSET_MS);
  const endMonthIndex = shiftedNow.getUTCFullYear() * 12 + shiftedNow.getUTCMonth();
  const monthKeys = Array.from({ length: 12 }, (_, index) => monthKeyFromIndex(endMonthIndex - 11 + index));
  const startDate = `${monthKeys[0]}-01`;
  const endDate = `${monthKeyFromIndex(endMonthIndex + 1)}-01`;
  const result = await env.DB.prepare(
    `SELECT
       substr(traffic_daily.date, 1, 7) AS bucket,
       COALESCE(SUM(traffic_daily.upload_bytes), 0) AS uploadBytes,
       COALESCE(SUM(traffic_daily.download_bytes), 0) AS downloadBytes
     FROM traffic_daily
     INNER JOIN users ON users.id = traffic_daily.user_id
     WHERE traffic_daily.date >= ?
       AND traffic_daily.date < ?
       AND users.status = 'active'
       AND users.merged_into_user_id IS NULL
     GROUP BY bucket
     ORDER BY bucket`
  )
    .bind(startDate, endDate)
    .all<AdminTrafficTrendRow>();
  const totals = trendRowsByBucket(result.results);

  return monthKeys.map((key) => {
    const values = totals.get(key);
    return {
      key,
      label: key.replace('-', '/'),
      uploadBytes: values?.uploadBytes ?? 0,
      downloadBytes: values?.downloadBytes ?? 0
    };
  });
}

function trendRowsByBucket(
  rows: AdminTrafficTrendRow[] | undefined
): Map<string, { uploadBytes: number; downloadBytes: number }> {
  return new Map(
    (rows ?? [])
      .filter((row) => typeof row.bucket === 'string')
      .map((row) => [
        row.bucket as string,
        {
          uploadBytes: normalizeBytes(row.uploadBytes),
          downloadBytes: normalizeBytes(row.downloadBytes)
        }
      ])
  );
}

export async function getTrafficSummary(env: Env, deviceId: string, date: string): Promise<TrafficSummary> {
  const summary = await env.DB.prepare(
    `WITH identity AS (
       SELECT user_id FROM devices WHERE id = ?
     )
     SELECT
       COALESCE((
         SELECT SUM(upload_bytes) FROM traffic_daily
         WHERE user_id = (SELECT user_id FROM identity)
       ), 0) AS totalUpload,
       COALESCE((
         SELECT SUM(download_bytes) FROM traffic_daily
         WHERE user_id = (SELECT user_id FROM identity)
       ), 0) AS totalDownload,
       COALESCE((
         SELECT SUM(upload_bytes) FROM traffic_daily
         WHERE user_id = (SELECT user_id FROM identity) AND device_id = ?
       ), 0) AS deviceTotalUpload,
       COALESCE((
         SELECT SUM(download_bytes) FROM traffic_daily
         WHERE user_id = (SELECT user_id FROM identity) AND device_id = ?
       ), 0) AS deviceTotalDownload,
       COALESCE((
         SELECT SUM(upload_bytes) FROM traffic_daily
         WHERE user_id = (SELECT user_id FROM identity) AND date = ?
       ), 0) AS todayUpload,
       COALESCE((
         SELECT SUM(download_bytes) FROM traffic_daily
         WHERE user_id = (SELECT user_id FROM identity) AND date = ?
       ), 0) AS todayDownload`
  )
    .bind(deviceId, deviceId, deviceId, date, date)
    .first<{
      totalUpload: number;
      totalDownload: number;
      deviceTotalUpload: number;
      deviceTotalDownload: number;
      todayUpload: number;
      todayDownload: number;
    }>();

  return {
    date,
    totalUpload: normalizeBytes(summary?.totalUpload),
    totalDownload: normalizeBytes(summary?.totalDownload),
    deviceTotalUpload: normalizeBytes(summary?.deviceTotalUpload),
    deviceTotalDownload: normalizeBytes(summary?.deviceTotalDownload),
    todayUpload: normalizeBytes(summary?.todayUpload),
    todayDownload: normalizeBytes(summary?.todayDownload),
    updatedAt: new Date().toISOString()
  };
}

export async function getUserTraffic(env: Env, userId: string, pagination: AdminPagination): Promise<Response> {
  await requireKnownUser(env, userId);
  const result = await env.DB.prepare(
    `SELECT
       traffic_daily.date,
       traffic_daily.device_id AS deviceId,
       devices.device_name AS deviceName,
       traffic_daily.upload_bytes AS uploadBytes,
       traffic_daily.download_bytes AS downloadBytes,
       traffic_daily.updated_at AS updatedAt
     FROM traffic_daily
     LEFT JOIN devices ON devices.id = traffic_daily.device_id
     WHERE traffic_daily.user_id = ?
     ORDER BY traffic_daily.date DESC, traffic_daily.device_id ASC
     LIMIT ? OFFSET ?`
  )
    .bind(userId, pagination.limit + 1, pagination.offset)
    .all();
  const page = createAdminPage(result.results, pagination);
  return json({ rows: page.items, page: page.metadata });
}

export async function listAnomalies(env: Env, pagination: AdminPagination): Promise<Response> {
  const result = await env.DB.prepare(
    `SELECT
       traffic_anomalies.id,
       traffic_anomalies.user_id AS userId,
       users.name AS userName,
       traffic_anomalies.device_id AS deviceId,
       devices.device_name AS deviceName,
       traffic_anomalies.date,
       traffic_anomalies.upload_delta AS uploadBytes,
       traffic_anomalies.download_delta AS downloadBytes,
       traffic_anomalies.reason,
       traffic_anomalies.created_at AS createdAt
     FROM traffic_anomalies
     LEFT JOIN users ON users.id = traffic_anomalies.user_id
     LEFT JOIN devices ON devices.id = traffic_anomalies.device_id
     ORDER BY traffic_anomalies.created_at DESC, traffic_anomalies.id ASC
     LIMIT ? OFFSET ?`
  )
    .bind(pagination.limit + 1, pagination.offset)
    .all();
  const page = createAdminPage(result.results, pagination);
  return json({ anomalies: page.items, page: page.metadata });
}
