import { createAdminNoticeBoundary } from './adminNotice';
import { isUuid, sha256Hex } from './auth';
import { chunkItems, getD1Changes, isUniqueConstraintError, requireKnownUser } from './db';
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
import type { RemoteUserNotice, UserNoticeAcknowledgementInput } from './types';
import { ADMIN_CONFIG_MAX_BODY_BYTES, JSON_REQUEST_MAX_BODY_BYTES, cleanOptional, safeParseJson } from './validation';

const NOTICE_QUERY_CHUNK_SIZE = 80;
const NOTICE_PREPARE_ROWS_PER_STATEMENT = 25;
const NOTICE_WRITE_CHUNK_SIZE = 25;
const NOTICE_WRITE_CHUNKS_PER_BATCH = 2;
const NOTICE_TARGET_UPDATE_ROWS_PER_STATEMENT = 15;
const NOTICE_RESET_CHUNK_SIZE = 40;

type AdminUserNotice = RemoteUserNotice & { enabled: boolean; durationMinutes: number };

type AdminUserNoticeRow = {
  revision: number;
  enabled: number;
  message: string;
  tone: string;
  expiresAt: string;
  updatedAt: string;
  durationMinutes: number | null;
};

type AdminUserNoticeAuditRow = {
  id?: string;
  requestId: string;
  userId: string;
  revision: number;
  enabled: number;
  message: string;
  tone: string;
  durationMinutes: number;
  expiresAt: string;
  updatedAt: string;
};

type AdminNoticeBatchRow = {
  operation: string;
  payloadHash: string;
  targetCount: number;
};

type AdminNoticeBatchTargetRow = {
  userId: string;
  status: 'pending' | 'sent' | 'failed';
  error: string | null;
  resultJson: string | null;
};

type AdminNoticeAcknowledgementRow = {
  deviceId: string;
  deviceName: string | null;
  lastSeenAt: string;
  acknowledgedAt: string | null;
};

type AdminNoticeAcknowledgement = {
  deviceId: string;
  deviceName: string;
  lastSeenAt: string;
  acknowledgedAt: string | null;
};

type PendingNoticeTarget = {
  userId: string;
  requestId: string;
  auditId: string;
};

type TargetStatusUpdate = {
  userId: string;
  status: 'sent' | 'failed';
  error: string | null;
  resultJson: string | null;
};

export const adminNoticeBoundary = createAdminNoticeBoundary({
  createHttpError: (status, message) => new HttpError(status, message),
  assertOnlyFields,
  isUuid,
  randomUuid: () => crypto.randomUUID(),
  sha256Hex
});

export async function getAdminUserNotice(env: Env, userId: string): Promise<Response> {
  await requireKnownUser(env, userId);
  const notice = await getAdminUserNoticeRow(env, userId);
  const acknowledgements = await listAdminNoticeAcknowledgements(env, userId, notice?.revision ?? null);
  return json({
    notice,
    acknowledgements,
    acknowledgedCount: acknowledgements.filter((entry) => entry.acknowledgedAt).length,
    deviceCount: acknowledgements.length
  });
}

export async function updateAdminUserNotice(request: Request, env: Env, userId: string): Promise<Response> {
  const command = adminNoticeBoundary.parseUpdate(await readJsonObjectWithLimit(request, ADMIN_CONFIG_MAX_BODY_BYTES));
  const applied = await applyAdminUserNotice(env, userId, command);
  return json({
    ok: true,
    alreadyApplied: applied.alreadyApplied,
    requestId: applied.requestId,
    notice: applied.notice
  });
}

export async function resetAdminUserNotice(env: Env, userId: string): Promise<Response> {
  await requireKnownUser(env, userId);
  const cleared = await clearAdminUserNotice(env, userId);
  return json({ ok: true, cleared, notice: await getAdminUserNoticeRow(env, userId) });
}

export async function broadcastAdminUserNotices(request: Request, env: Env): Promise<Response> {
  const command = adminNoticeBoundary.parseBroadcast(
    await readJsonObjectWithLimit(request, ADMIN_CONFIG_MAX_BODY_BYTES)
  );
  const { userIds, message, tone, durationMinutes, requestId } = command;
  const payloadHash = await adminNoticeBoundary.hashBatchPayload(command);
  await prepareAdminNoticeBatch(env, requestId, 'broadcast', payloadHash, userIds);

  const storedTargets = await loadAdminNoticeBatchTargets(env, requestId);
  const noticeByUser = new Map<string, AdminUserNotice>();
  const failureByUser = new Map<string, string>();
  const targetUpdates: TargetStatusUpdate[] = [];
  const pendingUserIds: string[] = [];
  let sent = 0;
  let alreadyAppliedCount = 0;

  for (const userId of userIds) {
    const storedTarget = storedTargets.get(userId);
    const storedNotice = storedTarget?.status === 'sent' ? parseStoredBatchNotice(storedTarget.resultJson) : null;
    if (storedNotice) {
      noticeByUser.set(userId, storedNotice);
      alreadyAppliedCount += 1;
      continue;
    }
    pendingUserIds.push(userId);
  }

  if (pendingUserIds.length > 0) {
    const derivedEntries = await Promise.all(
      pendingUserIds.map(async (userId) => ({
        userId,
        requestId: await adminNoticeBoundary.deriveRequestId(requestId, userId),
        auditId: crypto.randomUUID()
      }))
    );

    const existingAudits = await loadNoticeAuditsByRequestIds(
      env,
      derivedEntries.map((entry) => entry.requestId)
    );
    const toWrite: PendingNoticeTarget[] = [];

    for (const entry of derivedEntries) {
      const audit = existingAudits.get(entry.requestId);
      if (!audit) {
        toWrite.push(entry);
        continue;
      }
      if (
        audit.userId !== entry.userId ||
        audit.enabled !== 1 ||
        audit.message !== message ||
        audit.tone !== tone ||
        audit.durationMinutes !== durationMinutes
      ) {
        failureByUser.set(entry.userId, 'notice request conflict');
        targetUpdates.push({
          userId: entry.userId,
          status: 'failed',
          error: 'notice request conflict',
          resultJson: null
        });
        continue;
      }
      const recovered = toAdminUserNotice(audit);
      noticeByUser.set(entry.userId, recovered);
      alreadyAppliedCount += 1;
      targetUpdates.push({
        userId: entry.userId,
        status: 'sent',
        error: null,
        resultJson: JSON.stringify(recovered)
      });
    }

    if (toWrite.length > 0) {
      const nowDate = new Date();
      const now = nowDate.toISOString();
      const expiresAt = new Date(nowDate.getTime() + durationMinutes * 60 * 1000).toISOString();
      const chunkGroups = chunkItems(chunkItems(toWrite, NOTICE_WRITE_CHUNK_SIZE), NOTICE_WRITE_CHUNKS_PER_BATCH);
      const batchWritten: PendingNoticeTarget[] = [];

      for (const chunks of chunkGroups) {
        const statements: D1PreparedStatement[] = [];
        for (const chunk of chunks) {
          statements.push(...buildBroadcastChunkStatements(env, chunk, message, tone, durationMinutes, expiresAt, now));
        }
        try {
          await env.DB.batch(statements);
          for (const chunk of chunks) batchWritten.push(...chunk);
        } catch (error) {
          if (!isUniqueConstraintError(error)) throw error;
          // Fall back to per-user application only for a batch that hit a concurrent unique conflict.
          for (const chunk of chunks) {
            for (const target of chunk) {
              try {
                const applied = await applyAdminUserNotice(env, target.userId, {
                  enabled: true,
                  message,
                  tone,
                  durationMinutes,
                  requestId: target.requestId
                });
                noticeByUser.set(target.userId, applied.notice);
                targetUpdates.push({
                  userId: target.userId,
                  status: 'sent',
                  error: null,
                  resultJson: JSON.stringify(applied.notice)
                });
                if (applied.alreadyApplied) alreadyAppliedCount += 1;
                else sent += 1;
              } catch (targetError) {
                const batchError = toAdminNoticeBatchError(targetError);
                failureByUser.set(target.userId, batchError);
                targetUpdates.push({
                  userId: target.userId,
                  status: 'failed',
                  error: batchError,
                  resultJson: null
                });
              }
            }
          }
        }
      }

      if (batchWritten.length > 0) {
        const committedById = await loadNoticeAuditsByIds(
          env,
          batchWritten.map((target) => target.auditId)
        );
        const missingUsers: PendingNoticeTarget[] = [];
        for (const target of batchWritten) {
          const committed = committedById.get(target.auditId);
          if (committed && committed.userId === target.userId) {
            const notice = toAdminUserNotice(committed);
            noticeByUser.set(target.userId, notice);
            sent += 1;
            targetUpdates.push({
              userId: target.userId,
              status: 'sent',
              error: null,
              resultJson: JSON.stringify(notice)
            });
          } else {
            missingUsers.push(target);
          }
        }

        if (missingUsers.length > 0) {
          const activeUserIds = await loadActiveUserIds(
            env,
            missingUsers.map((target) => target.userId)
          );
          for (const target of missingUsers) {
            const batchError = activeUserIds.has(target.userId) ? 'notice state changed' : 'unknown user';
            failureByUser.set(target.userId, batchError);
            targetUpdates.push({
              userId: target.userId,
              status: 'failed',
              error: batchError,
              resultJson: null
            });
          }
        }
      }
    }

    if (targetUpdates.length > 0) {
      await persistAdminNoticeBatchTargetUpdates(env, requestId, targetUpdates);
    }
  }

  const notices: Array<{ userId: string; notice: AdminUserNotice }> = [];
  const failed: Array<{ userId: string; error: string }> = [];
  for (const userId of userIds) {
    const notice = noticeByUser.get(userId);
    if (notice) notices.push({ userId, notice });
    const failure = failureByUser.get(userId);
    if (failure) failed.push({ userId, error: failure });
  }

  return json({
    ok: failed.length === 0,
    alreadyApplied: alreadyAppliedCount,
    requestId,
    sent,
    failed,
    notices
  });
}

export async function resetAdminUserNotices(request: Request, env: Env): Promise<Response> {
  const command = adminNoticeBoundary.parseReset(await readJsonObjectWithLimit(request, ADMIN_CONFIG_MAX_BODY_BYTES));
  const { userIds, requestId } = command;
  const payloadHash = await adminNoticeBoundary.hashBatchPayload(command);
  await prepareAdminNoticeBatch(env, requestId, 'reset', payloadHash, userIds);

  const storedTargets = await loadAdminNoticeBatchTargets(env, requestId);
  const pendingUserIds: string[] = [];
  let sent = 0;
  let alreadyApplied = 0;
  let cleared = 0;

  for (const userId of userIds) {
    if (storedTargets.get(userId)?.status === 'sent') {
      alreadyApplied += 1;
      continue;
    }
    pendingUserIds.push(userId);
  }

  const failureByUser = new Map<string, string>();
  if (pendingUserIds.length > 0) {
    const activeUserIds = await loadActiveUserIds(env, pendingUserIds);
    const activeTargets: string[] = [];
    const unknownTargets: string[] = [];
    for (const userId of pendingUserIds) {
      if (activeUserIds.has(userId)) activeTargets.push(userId);
      else unknownTargets.push(userId);
    }

    const now = new Date().toISOString();
    const clearedResultJson = JSON.stringify({ cleared: true });
    for (const chunk of chunkItems(activeTargets, NOTICE_RESET_CHUNK_SIZE)) {
      const placeholders = chunk.map(() => '?').join(', ');
      const statements: D1PreparedStatement[] = [
        ...chunk.map((userId) =>
          env.DB.prepare(
            `UPDATE user_notices
             SET revision = revision + 1, enabled = 0, updated_at = ?
             WHERE user_id = ? AND enabled <> 0`
          ).bind(now, userId)
        ),
        env.DB.prepare(`DELETE FROM user_notice_acknowledgements WHERE user_id IN (${placeholders})`).bind(...chunk),
        env.DB.prepare(
          `UPDATE admin_notice_batch_targets
           SET status = 'sent', error = NULL, result_json = ?, updated_at = ?
           WHERE request_id = ? AND user_id IN (${placeholders})`
        ).bind(clearedResultJson, now, requestId, ...chunk),
        env.DB.prepare('UPDATE admin_notice_batches SET updated_at = ? WHERE request_id = ?').bind(now, requestId)
      ];
      const results = await env.DB.batch(statements);
      for (let index = 0; index < chunk.length; index += 1) {
        if (getD1Changes(results[index]) > 0) {
          sent += 1;
          cleared += 1;
        } else {
          alreadyApplied += 1;
        }
      }
    }

    if (unknownTargets.length > 0) {
      for (const userId of unknownTargets) {
        failureByUser.set(userId, 'unknown user');
      }
      await persistAdminNoticeBatchTargetUpdates(
        env,
        requestId,
        unknownTargets.map((userId) => ({
          userId,
          status: 'failed',
          error: 'unknown user',
          resultJson: null
        }))
      );
    }
  }

  const failed: Array<{ userId: string; error: string }> = [];
  for (const userId of userIds) {
    const error = failureByUser.get(userId);
    if (error) failed.push({ userId, error });
  }

  return json({
    ok: failed.length === 0,
    requestId,
    sent,
    failed,
    alreadyApplied,
    cleared
  });
}

async function prepareAdminNoticeBatch(
  env: Env,
  requestId: string,
  operation: 'broadcast' | 'reset',
  payloadHash: string,
  userIds: string[]
): Promise<void> {
  const now = new Date().toISOString();
  await env.DB.prepare(
    `INSERT OR IGNORE INTO admin_notice_batches
       (request_id, operation, payload_hash, target_count, created_at, updated_at)
     VALUES (?, ?, ?, ?, ?, ?)`
  )
    .bind(requestId, operation, payloadHash, userIds.length, now, now)
    .run();
  const stored = await env.DB.prepare(
    `SELECT operation, payload_hash AS payloadHash, target_count AS targetCount
     FROM admin_notice_batches
     WHERE request_id = ?`
  )
    .bind(requestId)
    .first<AdminNoticeBatchRow>();
  if (
    !stored ||
    stored.operation !== operation ||
    stored.payloadHash !== payloadHash ||
    stored.targetCount !== userIds.length
  ) {
    throw new HttpError(409, 'notice request conflict');
  }

  const statements = chunkItems(userIds, NOTICE_PREPARE_ROWS_PER_STATEMENT).map((chunk) => {
    const placeholders = chunk.map(() => "(?, ?, 'pending', NULL, NULL, ?)").join(', ');
    const bindings: unknown[] = [];
    for (const userId of chunk) {
      bindings.push(requestId, userId, now);
    }
    return env.DB.prepare(
      `INSERT OR IGNORE INTO admin_notice_batch_targets
         (request_id, user_id, status, error, result_json, updated_at)
       VALUES ${placeholders}`
    ).bind(...bindings);
  });
  if (statements.length > 0) {
    await env.DB.batch(statements);
  }
}

async function loadAdminNoticeBatchTargets(
  env: Env,
  requestId: string
): Promise<Map<string, AdminNoticeBatchTargetRow>> {
  const result = await env.DB.prepare(
    `SELECT user_id AS userId, status, error, result_json AS resultJson
     FROM admin_notice_batch_targets
     WHERE request_id = ?`
  )
    .bind(requestId)
    .all<AdminNoticeBatchTargetRow>();
  return new Map((result.results ?? []).map((row) => [row.userId, row]));
}

async function loadNoticeAuditsByRequestIds(
  env: Env,
  requestIds: string[]
): Promise<Map<string, AdminUserNoticeAuditRow>> {
  const audits = new Map<string, AdminUserNoticeAuditRow>();
  for (const chunk of chunkItems(requestIds, NOTICE_QUERY_CHUNK_SIZE)) {
    const placeholders = chunk.map(() => '?').join(', ');
    const result = await env.DB.prepare(
      `SELECT
         request_id AS requestId,
         user_id AS userId,
         revision,
         enabled,
         message,
         tone,
         duration_minutes AS durationMinutes,
         expires_at AS expiresAt,
         updated_at AS updatedAt
       FROM user_notice_audit
       WHERE request_id IN (${placeholders})`
    )
      .bind(...chunk)
      .all<AdminUserNoticeAuditRow>();
    for (const row of result.results ?? []) {
      audits.set(row.requestId, row);
    }
  }
  return audits;
}

async function loadNoticeAuditsByIds(env: Env, auditIds: string[]): Promise<Map<string, AdminUserNoticeAuditRow>> {
  const audits = new Map<string, AdminUserNoticeAuditRow>();
  for (const chunk of chunkItems(auditIds, NOTICE_QUERY_CHUNK_SIZE)) {
    const placeholders = chunk.map(() => '?').join(', ');
    const result = await env.DB.prepare(
      `SELECT
         id,
         request_id AS requestId,
         user_id AS userId,
         revision,
         enabled,
         message,
         tone,
         duration_minutes AS durationMinutes,
         expires_at AS expiresAt,
         updated_at AS updatedAt
       FROM user_notice_audit
       WHERE id IN (${placeholders})`
    )
      .bind(...chunk)
      .all<AdminUserNoticeAuditRow>();
    for (const row of result.results ?? []) {
      if (row.id) audits.set(row.id, row);
    }
  }
  return audits;
}

async function loadActiveUserIds(env: Env, userIds: string[]): Promise<Set<string>> {
  const active = new Set<string>();
  for (const chunk of chunkItems(userIds, NOTICE_QUERY_CHUNK_SIZE)) {
    const placeholders = chunk.map(() => '?').join(', ');
    const result = await env.DB.prepare(
      `SELECT id FROM users
       WHERE id IN (${placeholders})
         AND status = 'active'
         AND merged_into_user_id IS NULL`
    )
      .bind(...chunk)
      .all<{ id: string }>();
    for (const row of result.results ?? []) {
      active.add(row.id);
    }
  }
  return active;
}

function buildBroadcastChunkStatements(
  env: Env,
  targets: PendingNoticeTarget[],
  message: string,
  tone: 'info' | 'warning',
  durationMinutes: number,
  expiresAt: string,
  now: string
): D1PreparedStatement[] {
  const auditValues = targets.map(() => '(?, ?, ?)').join(', ');
  const auditBindings: unknown[] = [];
  for (const target of targets) {
    auditBindings.push(target.auditId, target.requestId, target.userId);
  }
  auditBindings.push(1, message, tone, durationMinutes, expiresAt, now);

  const noticeValues = targets.map(() => '(?, ?)').join(', ');
  const noticeBindings: unknown[] = [];
  for (const target of targets) {
    noticeBindings.push(target.auditId, target.userId);
  }
  noticeBindings.push(1, message, tone, expiresAt, now);

  const idPlaceholders = targets.map(() => '?').join(', ');
  const auditIds = targets.map((target) => target.auditId);
  const userIds = targets.map((target) => target.userId);

  return [
    env.DB.prepare(
      `WITH targets(audit_id, request_id, user_id) AS (
         VALUES ${auditValues}
       )
       INSERT INTO user_notice_audit
         (id, request_id, user_id, revision, enabled, message, tone, duration_minutes, expires_at, updated_at)
       SELECT targets.audit_id, targets.request_id, users.id, 1, ?, ?, ?, ?, ?, ?
       FROM targets
       INNER JOIN users ON users.id = targets.user_id
       WHERE users.status = 'active' AND users.merged_into_user_id IS NULL`
    ).bind(...auditBindings),
    env.DB.prepare(
      `WITH targets(audit_id, user_id) AS (
         VALUES ${noticeValues}
       )
       INSERT INTO user_notices (user_id, revision, enabled, message, tone, expires_at, updated_at)
       SELECT users.id, 1, ?, ?, ?, ?, ?
       FROM targets
       INNER JOIN users ON users.id = targets.user_id
       WHERE users.status = 'active'
         AND users.merged_into_user_id IS NULL
         AND EXISTS (SELECT 1 FROM user_notice_audit WHERE id = targets.audit_id)
       ON CONFLICT(user_id) DO UPDATE SET
         revision = user_notices.revision + 1,
         enabled = excluded.enabled,
         message = excluded.message,
         tone = excluded.tone,
         expires_at = excluded.expires_at,
         updated_at = excluded.updated_at`
    ).bind(...noticeBindings),
    env.DB.prepare(
      `UPDATE user_notice_audit
       SET revision = (SELECT revision FROM user_notices WHERE user_notices.user_id = user_notice_audit.user_id)
       WHERE id IN (${idPlaceholders})
         AND EXISTS (SELECT 1 FROM user_notices WHERE user_notices.user_id = user_notice_audit.user_id)`
    ).bind(...auditIds),
    env.DB.prepare(
      `DELETE FROM user_notice_acknowledgements
       WHERE user_id IN (${idPlaceholders})
         AND revision <> COALESCE(
           (SELECT revision FROM user_notices WHERE user_notices.user_id = user_notice_acknowledgements.user_id),
           -1
         )`
    ).bind(...userIds)
  ];
}

async function persistAdminNoticeBatchTargetUpdates(
  env: Env,
  requestId: string,
  updates: TargetStatusUpdate[]
): Promise<void> {
  const now = new Date().toISOString();
  const statements: D1PreparedStatement[] = chunkItems(updates, NOTICE_TARGET_UPDATE_ROWS_PER_STATEMENT).map(
    (chunk) => {
      const placeholders = chunk.map(() => '(?, ?, ?, ?, ?, ?)').join(', ');
      const bindings: unknown[] = [];
      for (const update of chunk) {
        bindings.push(requestId, update.userId, update.status, update.error, update.resultJson, now);
      }
      return env.DB.prepare(
        `INSERT INTO admin_notice_batch_targets
           (request_id, user_id, status, error, result_json, updated_at)
         VALUES ${placeholders}
         ON CONFLICT(request_id, user_id) DO UPDATE SET
           status = excluded.status,
           error = excluded.error,
           result_json = excluded.result_json,
           updated_at = excluded.updated_at`
      ).bind(...bindings);
    }
  );
  statements.push(
    env.DB.prepare('UPDATE admin_notice_batches SET updated_at = ? WHERE request_id = ?').bind(now, requestId)
  );
  await env.DB.batch(statements);
}

function parseStoredBatchNotice(value: string | null): AdminUserNotice | null {
  if (!value) return null;
  const parsed = safeParseJson(value);
  if (!parsed || typeof parsed !== 'object') return null;
  return parsed as AdminUserNotice;
}

function toAdminNoticeBatchError(error: unknown): string {
  return error instanceof HttpError ? error.message : 'internal error';
}

async function applyAdminUserNotice(
  env: Env,
  userId: string,
  input: {
    enabled: boolean;
    message: string;
    tone: 'info' | 'warning';
    durationMinutes: number;
    requestId: string;
  }
): Promise<{
  alreadyApplied: boolean;
  requestId: string;
  notice: AdminUserNotice;
}> {
  const recovered = await recoverAdminUserNoticeUpdate(env, userId, input);
  if (recovered) return recovered;

  const nowDate = new Date();
  const now = nowDate.toISOString();
  const expiresAt = new Date(nowDate.getTime() + input.durationMinutes * 60 * 1000).toISOString();
  const auditId = crypto.randomUUID();
  const auditGuard = 'EXISTS (SELECT 1 FROM user_notice_audit WHERE id = ?)';

  try {
    await env.DB.batch([
      env.DB.prepare(
        `INSERT INTO user_notice_audit
           (id, request_id, user_id, revision, enabled, message, tone, duration_minutes, expires_at, updated_at)
         SELECT ?, ?, users.id, 1, ?, ?, ?, ?, ?, ?
         FROM users
         WHERE users.id = ? AND users.status = 'active' AND users.merged_into_user_id IS NULL`
      ).bind(
        auditId,
        input.requestId,
        input.enabled ? 1 : 0,
        input.message,
        input.tone,
        input.durationMinutes,
        expiresAt,
        now,
        userId
      ),
      env.DB.prepare(
        `INSERT INTO user_notices (user_id, revision, enabled, message, tone, expires_at, updated_at)
         SELECT users.id, 1, ?, ?, ?, ?, ?
         FROM users
         WHERE users.id = ?
           AND users.status = 'active'
           AND users.merged_into_user_id IS NULL
           AND ${auditGuard}
         ON CONFLICT(user_id) DO UPDATE SET
           revision = user_notices.revision + 1,
           enabled = excluded.enabled,
           message = excluded.message,
           tone = excluded.tone,
           expires_at = excluded.expires_at,
           updated_at = excluded.updated_at`
      ).bind(input.enabled ? 1 : 0, input.message, input.tone, expiresAt, now, userId, auditId),
      env.DB.prepare(
        `UPDATE user_notice_audit
         SET revision = (SELECT revision FROM user_notices WHERE user_id = ?)
         WHERE id = ?
           AND user_id = ?
           AND EXISTS (SELECT 1 FROM user_notices WHERE user_id = ?)`
      ).bind(userId, auditId, userId, userId),
      env.DB.prepare(
        `DELETE FROM user_notice_acknowledgements
         WHERE user_id = ?
           AND revision <> COALESCE((SELECT revision FROM user_notices WHERE user_id = ?), -1)`
      ).bind(userId, userId)
    ]);
  } catch (error) {
    if (isUniqueConstraintError(error)) {
      const recoveredAfterConflict = await recoverAdminUserNoticeUpdate(env, userId, input);
      if (recoveredAfterConflict) return recoveredAfterConflict;
    }
    throw error;
  }

  const committed = await getAdminUserNoticeAuditById(env, auditId, userId);
  if (!committed) {
    await requireKnownUser(env, userId);
    throw new HttpError(409, 'notice state changed');
  }
  return {
    alreadyApplied: false,
    requestId: input.requestId,
    notice: toAdminUserNotice(committed)
  };
}

async function recoverAdminUserNoticeUpdate(
  env: Env,
  userId: string,
  expected: {
    enabled: boolean;
    message: string;
    tone: 'info' | 'warning';
    durationMinutes: number;
    requestId: string;
  }
): Promise<{
  alreadyApplied: true;
  requestId: string;
  notice: AdminUserNotice;
} | null> {
  const audit = await env.DB.prepare(
    `SELECT
       request_id AS requestId,
       user_id AS userId,
       revision,
       enabled,
       message,
       tone,
       duration_minutes AS durationMinutes,
       expires_at AS expiresAt,
       updated_at AS updatedAt
     FROM user_notice_audit
     WHERE request_id = ?`
  )
    .bind(expected.requestId)
    .first<AdminUserNoticeAuditRow>();
  if (!audit) return null;
  if (
    audit.userId !== userId ||
    (audit.enabled === 1) !== expected.enabled ||
    audit.message !== expected.message ||
    audit.tone !== expected.tone ||
    audit.durationMinutes !== expected.durationMinutes
  ) {
    throw new HttpError(409, 'notice request conflict');
  }
  return {
    alreadyApplied: true,
    requestId: expected.requestId,
    notice: toAdminUserNotice(audit)
  };
}

async function getAdminUserNoticeAuditById(
  env: Env,
  auditId: string,
  userId: string
): Promise<AdminUserNoticeAuditRow | null> {
  return env.DB.prepare(
    `SELECT
       request_id AS requestId,
       user_id AS userId,
       revision,
       enabled,
       message,
       tone,
       duration_minutes AS durationMinutes,
       expires_at AS expiresAt,
       updated_at AS updatedAt
     FROM user_notice_audit
     WHERE id = ? AND user_id = ?`
  )
    .bind(auditId, userId)
    .first<AdminUserNoticeAuditRow>();
}

async function clearAdminUserNotice(env: Env, userId: string): Promise<boolean> {
  const now = new Date().toISOString();
  const results = await env.DB.batch([
    env.DB.prepare(
      `UPDATE user_notices
       SET revision = revision + 1, enabled = 0, updated_at = ?
       WHERE user_id = ?`
    ).bind(now, userId),
    env.DB.prepare('DELETE FROM user_notice_acknowledgements WHERE user_id = ?').bind(userId)
  ]);
  return getD1Changes(results[0]) > 0;
}

async function getAdminUserNoticeRow(env: Env, userId: string): Promise<AdminUserNotice | null> {
  const row = await env.DB.prepare(
    `SELECT
       user_notices.revision,
       user_notices.enabled,
       user_notices.message,
       user_notices.tone,
       user_notices.expires_at AS expiresAt,
       user_notices.updated_at AS updatedAt,
       user_notice_audit.duration_minutes AS durationMinutes
     FROM user_notices
     LEFT JOIN user_notice_audit
       ON user_notice_audit.user_id = user_notices.user_id
      AND user_notice_audit.revision = user_notices.revision
     WHERE user_notices.user_id = ?`
  )
    .bind(userId)
    .first<AdminUserNoticeRow>();
  if (!row) return null;
  return toAdminUserNotice(row);
}

function toAdminUserNotice(
  row: Pick<
    AdminUserNoticeRow,
    'revision' | 'enabled' | 'message' | 'tone' | 'expiresAt' | 'updatedAt' | 'durationMinutes'
  >
): AdminUserNotice {
  return {
    revision: row.revision,
    enabled: row.enabled === 1,
    message: row.message,
    tone: row.tone === 'warning' ? 'warning' : 'info',
    expiresAt: row.expiresAt,
    updatedAt: row.updatedAt,
    durationMinutes: adminNoticeBoundary.normalizeStoredDurationMinutes(row.durationMinutes)
  };
}

async function listAdminNoticeAcknowledgements(
  env: Env,
  userId: string,
  revision: number | null
): Promise<AdminNoticeAcknowledgement[]> {
  const result = await env.DB.prepare(
    `SELECT
       devices.id AS deviceId,
       devices.device_name AS deviceName,
       devices.last_seen_at AS lastSeenAt,
       user_notice_acknowledgements.acknowledged_at AS acknowledgedAt
     FROM devices
     LEFT JOIN user_notice_acknowledgements
       ON user_notice_acknowledgements.device_id = devices.id
      AND user_notice_acknowledgements.user_id = devices.user_id
      AND user_notice_acknowledgements.revision = ?
     WHERE devices.user_id = ?
     ORDER BY devices.last_seen_at DESC, devices.id ASC`
  )
    .bind(revision ?? -1, userId)
    .all<AdminNoticeAcknowledgementRow>();
  return (result.results ?? []).map((row) => ({
    deviceId: row.deviceId,
    deviceName: cleanOptional(row.deviceName) ?? '未命名设备',
    lastSeenAt: row.lastSeenAt,
    acknowledgedAt: cleanOptional(row.acknowledgedAt)
  }));
}

export async function acknowledgeUserNotice(request: Request, env: Env): Promise<Response> {
  await requireJsonMediaType(request);
  const bodyText = await readRequestTextWithLimit(request, JSON_REQUEST_MAX_BODY_BYTES);
  const input = safeParseJson(bodyText) as UserNoticeAcknowledgementInput;
  if (!input || typeof input !== 'object' || Array.isArray(input)) throw new HttpError(400, 'invalid json');
  assertOnlyFields(input, ['userId', 'deviceId', 'revision'], 'unsupported notice acknowledgement field');
  const userId = typeof input.userId === 'string' ? input.userId.trim().toLowerCase() : '';
  const deviceId = typeof input.deviceId === 'string' ? input.deviceId.trim().toLowerCase() : '';
  const revision = adminNoticeBoundary.parseRevision(input.revision);
  if (!userId || !deviceId) throw new HttpError(400, 'missing identity');
  if (!isUuid(userId) || !isUuid(deviceId)) throw new HttpError(400, 'invalid identity');
  const canonicalUserId = await verifyDeviceRequest(request, env, userId, deviceId, bodyText);
  const now = new Date().toISOString();
  const result = await env.DB.prepare(
    `INSERT INTO user_notice_acknowledgements (user_id, revision, device_id, acknowledged_at)
     SELECT devices.user_id, user_notices.revision, devices.id, ?
     FROM devices
     INNER JOIN user_notices ON user_notices.user_id = devices.user_id
     INNER JOIN users ON users.id = devices.user_id
     WHERE devices.id = ?
       AND devices.user_id = ?
       AND users.status = 'active'
       AND users.merged_into_user_id IS NULL
       AND user_notices.revision = ?
       AND user_notices.enabled = 1
       AND user_notices.expires_at > ?
     ON CONFLICT(user_id, revision, device_id) DO NOTHING`
  )
    .bind(now, deviceId, canonicalUserId, revision, now)
    .run();
  if (getD1Changes(result) === 0) {
    const existing = await env.DB.prepare(
      `SELECT 1 AS acknowledged
       FROM user_notice_acknowledgements
       WHERE user_id = ? AND revision = ? AND device_id = ?`
    )
      .bind(canonicalUserId, revision, deviceId)
      .first<{ acknowledged: number }>();
    if (!existing) throw new HttpError(409, 'notice state changed');
  }
  return json({ ok: true, revision });
}
