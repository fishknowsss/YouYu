import { isUuid } from './auth';
import { isUniqueConstraintError } from './db';
import type { Env } from './env';
import { HttpError, assertOnlyFields, json, readJsonObjectWithLimit } from './http';
import type { UserMergeInput } from './types';
import {
  ADMIN_CONFIG_MAX_BODY_BYTES,
  cleanOptional,
  normalizeOptionalPreferredRegion,
  normalizeOptionalRegionFallback,
  normalizeOptionalRuleProfile
} from './validation';

type AdminMergeUserRow = {
  id: string;
  name: string;
  status: string;
  mergedIntoUserId: string | null;
  canEditManagedConfigOverride: number | null;
};

type AdminMergeConfigRow = {
  enabled: number | null;
  subscriptionUrl: string | null;
  ruleProfile: string | null;
  preferredRegion: string | null;
  regionFallback: string | null;
  updatedAt: string;
};

type AdminMergeAuditRow = {
  requestId: string;
  sourceUserId: string;
  targetUserId: string;
  configResolution: string;
  mergedAt: string;
};

type AdminMergeNoticeRow = {
  revision: number;
  enabled: number;
  message: string;
  tone: string;
  expiresAt: string;
  updatedAt: string;
};

export async function previewAdminUserMerge(request: Request, env: Env, sourceUserId: string): Promise<Response> {
  const targetUserId = new URL(request.url).searchParams.get('targetUserId')?.trim() ?? '';
  const context = await getAdminUserMergeContext(env, sourceUserId, targetUserId);
  return json({
    source: {
      id: context.source.id,
      name: context.source.name,
      status: context.source.status,
      mergedIntoUserId: context.source.mergedIntoUserId
    },
    target: {
      id: context.target.id,
      name: context.target.name,
      status: context.target.status,
      mergedIntoUserId: context.target.mergedIntoUserId
    },
    config: {
      conflict: context.configConflict,
      sourceHasOverride: context.sourceHasOverride,
      targetHasOverride: context.targetHasOverride,
      recommendedResolution: context.recommendedResolution
    }
  });
}

export async function mergeAdminUser(request: Request, env: Env, sourceUserId: string): Promise<Response> {
  const input = (await readJsonObjectWithLimit(request, ADMIN_CONFIG_MAX_BODY_BYTES)) as UserMergeInput;
  assertOnlyFields(input, ['targetUserId', 'configResolution', 'requestId'], 'unsupported merge field');
  const targetUserId = typeof input.targetUserId === 'string' ? input.targetUserId.trim().toLowerCase() : '';
  if (!targetUserId || !isUuid(targetUserId)) throw new HttpError(400, 'invalid target user');
  const requestId =
    typeof input.requestId === 'string' && input.requestId.trim()
      ? input.requestId.trim().toLowerCase()
      : crypto.randomUUID();
  if (!isUuid(requestId)) throw new HttpError(400, 'invalid request id');
  const allowedResolutions = new Set(['keep_target', 'use_source', 'reset_to_global']);
  if (input.configResolution !== undefined && !allowedResolutions.has(input.configResolution)) {
    throw new HttpError(400, 'invalid config resolution');
  }

  const recoveredAtEntry = await recoverAdminUserMerge(env, sourceUserId, targetUserId, requestId);
  if (recoveredAtEntry) return recoveredAtEntry;

  const existingSource = await getAdminMergeUser(env, sourceUserId);
  if (!existingSource) throw new HttpError(404, 'unknown user');
  if (existingSource.mergedIntoUserId) {
    const recoveredAfterSourceRead = await recoverAdminUserMerge(env, sourceUserId, targetUserId, requestId);
    if (recoveredAfterSourceRead) return recoveredAfterSourceRead;
    if (existingSource.mergedIntoUserId !== targetUserId) throw new HttpError(409, 'user already merged');
    return json({
      ok: true,
      alreadyMerged: true,
      sourceUserId,
      targetUserId,
      requestId,
      configResolution: input.configResolution ?? 'keep_target'
    });
  }

  let context: Awaited<ReturnType<typeof getAdminUserMergeContext>>;
  try {
    context = await getAdminUserMergeContext(env, sourceUserId, targetUserId);
  } catch (error) {
    if (error instanceof HttpError && (error.status === 404 || error.status === 409)) {
      const recoveredAfterContextRead = await recoverAdminUserMerge(env, sourceUserId, targetUserId, requestId);
      if (recoveredAfterContextRead) return recoveredAfterContextRead;
    }
    throw error;
  }
  if (context.configConflict && !input.configResolution) throw new HttpError(409, 'config conflict');
  const configResolution = input.configResolution ?? context.recommendedResolution;
  const now = new Date().toISOString();
  const auditId = crypto.randomUUID();
  const auditGuard = 'EXISTS (SELECT 1 FROM user_merge_audit WHERE id = ?)';
  const statements = [
    env.DB.prepare(
      `INSERT INTO user_merge_audit
         (id, request_id, source_user_id, target_user_id, source_name, target_name, config_resolution, merged_at)
       SELECT ?, ?, source.id, target.id, source.name, target.name, ?, ?
       FROM users source
       INNER JOIN users target ON target.id = ?
       WHERE source.id = ?
         AND source.status = 'active'
         AND source.merged_into_user_id IS NULL
         AND target.status = 'active'
         AND target.merged_into_user_id IS NULL
         AND source.can_edit_managed_config_override IS ?
         AND target.can_edit_managed_config_override IS ?
         AND COALESCE((
           SELECT json_array(enabled, subscription_url, rule_profile, preferred_region, region_fallback, updated_at)
           FROM user_remote_config
           WHERE user_id = source.id
         ), '') = ?
         AND COALESCE((
           SELECT json_array(enabled, subscription_url, rule_profile, preferred_region, region_fallback, updated_at)
           FROM user_remote_config
           WHERE user_id = target.id
         ), '') = ?
         AND COALESCE((
           SELECT json_array(revision, enabled, message, tone, expires_at, updated_at)
           FROM user_notices
           WHERE user_id = source.id
         ), '') = ?
         AND COALESCE((
           SELECT json_array(revision, enabled, message, tone, expires_at, updated_at)
           FROM user_notices
           WHERE user_id = target.id
         ), '') = ?`
    ).bind(
      auditId,
      requestId,
      configResolution,
      now,
      context.target.id,
      context.source.id,
      context.source.canEditManagedConfigOverride,
      context.target.canEditManagedConfigOverride,
      getAdminMergeConfigFingerprint(context.sourceConfig),
      getAdminMergeConfigFingerprint(context.targetConfig),
      getAdminMergeNoticeFingerprint(context.sourceNotice),
      getAdminMergeNoticeFingerprint(context.targetNotice)
    ),
    env.DB.prepare(
      `INSERT INTO traffic_daily (user_id, device_id, date, upload_bytes, download_bytes, updated_at)
       SELECT ?, device_id, date, upload_bytes, download_bytes, updated_at
       FROM traffic_daily
       WHERE user_id = ? AND ${auditGuard}
       ON CONFLICT(user_id, device_id, date) DO UPDATE SET
         upload_bytes = traffic_daily.upload_bytes + excluded.upload_bytes,
         download_bytes = traffic_daily.download_bytes + excluded.download_bytes,
         updated_at = CASE
           WHEN excluded.updated_at > traffic_daily.updated_at THEN excluded.updated_at
           ELSE traffic_daily.updated_at
         END`
    ).bind(context.target.id, context.source.id, auditId),
    env.DB.prepare(`DELETE FROM traffic_daily WHERE user_id = ? AND ${auditGuard}`).bind(context.source.id, auditId),
    env.DB.prepare(`UPDATE traffic_reports SET user_id = ? WHERE user_id = ? AND ${auditGuard}`).bind(
      context.target.id,
      context.source.id,
      auditId
    ),
    env.DB.prepare(`UPDATE traffic_anomalies SET user_id = ? WHERE user_id = ? AND ${auditGuard}`).bind(
      context.target.id,
      context.source.id,
      auditId
    ),
    env.DB.prepare(`UPDATE devices SET user_id = ? WHERE user_id = ? AND ${auditGuard}`).bind(
      context.target.id,
      context.source.id,
      auditId
    ),
    env.DB.prepare(
      `INSERT OR IGNORE INTO user_name_aliases (normalized_name, user_id, created_at)
       SELECT normalized_name, ?, ? FROM users WHERE id = ? AND ${auditGuard}`
    ).bind(context.target.id, now, context.source.id, auditId),
    env.DB.prepare(`UPDATE user_name_aliases SET user_id = ? WHERE user_id = ? AND ${auditGuard}`).bind(
      context.target.id,
      context.source.id,
      auditId
    )
  ];

  if (context.sourceNotice && !context.targetNotice) {
    const transferredNoticeAuditId = crypto.randomUUID();
    const transferredNoticeRequestId = crypto.randomUUID();
    statements.push(
      env.DB.prepare(
        `INSERT INTO user_notices (user_id, revision, enabled, message, tone, expires_at, updated_at)
         SELECT ?, revision, enabled, message, tone, expires_at, updated_at
         FROM user_notices
         WHERE user_id = ? AND ${auditGuard}`
      ).bind(context.target.id, context.source.id, auditId),
      env.DB.prepare(
        `INSERT INTO user_notice_audit
           (id, request_id, user_id, revision, enabled, message, tone, duration_minutes, expires_at, updated_at)
         SELECT ?, ?, ?, source_audit.revision, source_audit.enabled, source_audit.message, source_audit.tone,
                source_audit.duration_minutes, source_audit.expires_at, source_audit.updated_at
         FROM user_notice_audit source_audit
         INNER JOIN user_notices source_notice
           ON source_notice.user_id = source_audit.user_id
          AND source_notice.revision = source_audit.revision
         WHERE source_audit.user_id = ? AND ${auditGuard}`
      ).bind(transferredNoticeAuditId, transferredNoticeRequestId, context.target.id, context.source.id, auditId),
      env.DB.prepare(
        `INSERT OR IGNORE INTO user_notice_acknowledgements (user_id, revision, device_id, acknowledged_at)
         SELECT ?, revision, device_id, acknowledged_at
         FROM user_notice_acknowledgements
         WHERE user_id = ? AND ${auditGuard}`
      ).bind(context.target.id, context.source.id, auditId)
    );
  }
  statements.push(
    env.DB.prepare(`DELETE FROM user_notice_acknowledgements WHERE user_id = ? AND ${auditGuard}`).bind(
      context.source.id,
      auditId
    ),
    env.DB.prepare(`DELETE FROM user_notices WHERE user_id = ? AND ${auditGuard}`).bind(context.source.id, auditId)
  );

  if (configResolution === 'use_source') {
    if (context.sourceConfig) {
      statements.push(
        env.DB.prepare(
          `INSERT INTO user_remote_config
             (user_id, enabled, subscription_url, rule_profile, preferred_region, region_fallback, preferred_node, preferred_strategy, direct_rules, proxy_rules, updated_at)
           SELECT ?, enabled, subscription_url, rule_profile, preferred_region, region_fallback, NULL, NULL, NULL, NULL, ?
           FROM user_remote_config
           WHERE user_id = ? AND ${auditGuard}
           ON CONFLICT(user_id) DO UPDATE SET
             enabled = excluded.enabled,
             subscription_url = excluded.subscription_url,
             rule_profile = excluded.rule_profile,
             preferred_region = excluded.preferred_region,
             region_fallback = excluded.region_fallback,
             preferred_node = NULL,
             preferred_strategy = NULL,
             direct_rules = NULL,
             proxy_rules = NULL,
             updated_at = excluded.updated_at`
        ).bind(context.target.id, now, context.source.id, auditId)
      );
    } else {
      statements.push(
        env.DB.prepare(`DELETE FROM user_remote_config WHERE user_id = ? AND ${auditGuard}`).bind(
          context.target.id,
          auditId
        )
      );
    }
    statements.push(
      env.DB.prepare(
        `UPDATE users
         SET can_edit_managed_config_override = (
           SELECT can_edit_managed_config_override FROM users WHERE id = ?
         )
         WHERE id = ? AND ${auditGuard}`
      ).bind(context.source.id, context.target.id, auditId)
    );
  } else if (configResolution === 'reset_to_global') {
    statements.push(
      env.DB.prepare(`DELETE FROM user_remote_config WHERE user_id = ? AND ${auditGuard}`).bind(
        context.target.id,
        auditId
      ),
      env.DB.prepare(
        `UPDATE users
         SET can_edit_managed_config_override = NULL
         WHERE id = ? AND ${auditGuard}`
      ).bind(context.target.id, auditId)
    );
  } else {
    statements.push(
      env.DB.prepare(
        `UPDATE users
         SET can_edit_managed_config_override = COALESCE(
           can_edit_managed_config_override,
           (SELECT can_edit_managed_config_override FROM users WHERE id = ?)
         )
         WHERE id = ? AND ${auditGuard}`
      ).bind(context.source.id, context.target.id, auditId)
    );
  }

  statements.push(
    env.DB.prepare(`DELETE FROM user_remote_config WHERE user_id = ? AND ${auditGuard}`).bind(
      context.source.id,
      auditId
    ),
    env.DB.prepare(`UPDATE users SET merged_into_user_id = ? WHERE merged_into_user_id = ? AND ${auditGuard}`).bind(
      context.target.id,
      context.source.id,
      auditId
    ),
    env.DB.prepare(
      `UPDATE users
       SET status = 'merged', merged_into_user_id = ?, can_edit_managed_config_override = NULL
       WHERE id = ? AND status = 'active' AND merged_into_user_id IS NULL AND ${auditGuard}`
    ).bind(context.target.id, context.source.id, auditId)
  );

  try {
    await env.DB.batch(statements);
  } catch (error) {
    if (isUniqueConstraintError(error)) {
      const recoveredAfterConflict = await recoverAdminUserMerge(env, sourceUserId, targetUserId, requestId);
      if (recoveredAfterConflict) return recoveredAfterConflict;
      throw new HttpError(409, 'merge state changed');
    }
    throw error;
  }

  const committedAudit = await env.DB.prepare(
    'SELECT id FROM user_merge_audit WHERE id = ? AND source_user_id = ? AND target_user_id = ?'
  )
    .bind(auditId, context.source.id, context.target.id)
    .first<{ id: string }>();
  if (!committedAudit) {
    const recoveredAfterBatch = await recoverAdminUserMerge(env, sourceUserId, targetUserId, requestId);
    if (recoveredAfterBatch) return recoveredAfterBatch;
    throw new HttpError(409, 'merge state changed');
  }

  return json({
    ok: true,
    sourceUserId: context.source.id,
    targetUserId: context.target.id,
    requestId,
    configResolution,
    mergedAt: now
  });
}

async function getAdminUserMergeContext(env: Env, sourceUserId: string, targetUserId: string) {
  if (!isUuid(sourceUserId) || !isUuid(targetUserId)) throw new HttpError(400, 'invalid user');
  if (sourceUserId === targetUserId) throw new HttpError(400, 'same user');
  const [source, target, sourceConfig, targetConfig, sourceNotice, targetNotice] = await Promise.all([
    getAdminMergeUser(env, sourceUserId),
    getAdminMergeUser(env, targetUserId),
    getAdminMergeConfig(env, sourceUserId),
    getAdminMergeConfig(env, targetUserId),
    getAdminMergeNotice(env, sourceUserId),
    getAdminMergeNotice(env, targetUserId)
  ]);
  if (!source || source.status !== 'active' || source.mergedIntoUserId) throw new HttpError(404, 'unknown user');
  if (!target || target.status !== 'active' || target.mergedIntoUserId) throw new HttpError(404, 'unknown target user');

  const sourceHasOverride = Boolean(sourceConfig || source.canEditManagedConfigOverride !== null);
  const targetHasOverride = Boolean(targetConfig || target.canEditManagedConfigOverride !== null);
  const configConflict = Boolean(
    sourceHasOverride &&
    targetHasOverride &&
    !sameAdminMergeOverrides(
      sourceConfig,
      source.canEditManagedConfigOverride,
      targetConfig,
      target.canEditManagedConfigOverride
    )
  );
  const recommendedResolution: NonNullable<UserMergeInput['configResolution']> =
    sourceHasOverride && !targetHasOverride ? 'use_source' : 'keep_target';
  return {
    source,
    target,
    sourceConfig,
    targetConfig,
    sourceNotice,
    targetNotice,
    sourceHasOverride,
    targetHasOverride,
    configConflict,
    recommendedResolution
  };
}

async function getAdminMergeUser(env: Env, userId: string): Promise<AdminMergeUserRow | null> {
  return env.DB.prepare(
    `SELECT
       id,
       name,
       status,
       merged_into_user_id AS mergedIntoUserId,
       can_edit_managed_config_override AS canEditManagedConfigOverride
     FROM users
     WHERE id = ?`
  )
    .bind(userId)
    .first<AdminMergeUserRow>();
}

async function getAdminMergeConfig(env: Env, userId: string): Promise<AdminMergeConfigRow | null> {
  return env.DB.prepare(
    `SELECT enabled, subscription_url AS subscriptionUrl, rule_profile AS ruleProfile,
            preferred_region AS preferredRegion, region_fallback AS regionFallback, updated_at AS updatedAt
     FROM user_remote_config
     WHERE user_id = ?`
  )
    .bind(userId)
    .first<AdminMergeConfigRow>();
}

async function getAdminMergeNotice(env: Env, userId: string): Promise<AdminMergeNoticeRow | null> {
  return env.DB.prepare(
    `SELECT revision, enabled, message, tone, expires_at AS expiresAt, updated_at AS updatedAt
     FROM user_notices WHERE user_id = ?`
  )
    .bind(userId)
    .first<AdminMergeNoticeRow>();
}

async function recoverAdminUserMerge(
  env: Env,
  sourceUserId: string,
  targetUserId: string,
  requestId: string
): Promise<Response | null> {
  const audits = await env.DB.prepare(
    `SELECT
       request_id AS requestId,
       source_user_id AS sourceUserId,
       target_user_id AS targetUserId,
       config_resolution AS configResolution,
       merged_at AS mergedAt
     FROM user_merge_audit
     WHERE request_id = ? OR source_user_id = ?`
  )
    .bind(requestId, sourceUserId)
    .all<AdminMergeAuditRow>();
  const requestAudit = audits.results.find((audit) => audit.requestId === requestId);
  if (requestAudit && (requestAudit.sourceUserId !== sourceUserId || requestAudit.targetUserId !== targetUserId)) {
    throw new HttpError(409, 'merge request conflict');
  }
  const sourceAudit = audits.results.find((audit) => audit.sourceUserId === sourceUserId);
  if (sourceAudit && sourceAudit.targetUserId !== targetUserId) {
    throw new HttpError(409, 'user already merged');
  }
  const audit = requestAudit ?? sourceAudit;
  if (!audit) return null;
  return json({
    ok: true,
    alreadyMerged: true,
    sourceUserId: audit.sourceUserId,
    targetUserId: audit.targetUserId,
    requestId: audit.requestId,
    configResolution: audit.configResolution,
    mergedAt: audit.mergedAt
  });
}

function getAdminMergeConfigFingerprint(config: AdminMergeConfigRow | null): string {
  return config
    ? JSON.stringify([
        config.enabled,
        config.subscriptionUrl,
        config.ruleProfile,
        config.preferredRegion,
        config.regionFallback,
        config.updatedAt
      ])
    : '';
}

function getAdminMergeNoticeFingerprint(notice: AdminMergeNoticeRow | null): string {
  return notice
    ? JSON.stringify([notice.revision, notice.enabled, notice.message, notice.tone, notice.expiresAt, notice.updatedAt])
    : '';
}

function sameAdminMergeOverrides(
  leftConfig: AdminMergeConfigRow | null,
  leftPermission: number | null,
  rightConfig: AdminMergeConfigRow | null,
  rightPermission: number | null
): boolean {
  if (leftPermission !== rightPermission) return false;
  if (!leftConfig && !rightConfig) return true;
  if (!leftConfig || !rightConfig) return false;
  return sameAdminMergeConfig(leftConfig, rightConfig);
}

function sameAdminMergeConfig(left: AdminMergeConfigRow, right: AdminMergeConfigRow): boolean {
  return (
    left.enabled === right.enabled &&
    cleanOptional(left.subscriptionUrl) === cleanOptional(right.subscriptionUrl) &&
    normalizeOptionalRuleProfile(left.ruleProfile) === normalizeOptionalRuleProfile(right.ruleProfile) &&
    normalizeOptionalPreferredRegion(left.preferredRegion) ===
      normalizeOptionalPreferredRegion(right.preferredRegion) &&
    normalizeOptionalRegionFallback(left.regionFallback) === normalizeOptionalRegionFallback(right.regionFallback)
  );
}
