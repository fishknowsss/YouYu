import { isUuid, sha256Hex } from './auth';
import { getD1Changes, requireKnownUser } from './db';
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
  AdminRemoteConfigInput,
  ClientConfigUpdateInput,
  EffectiveClientState,
  EffectiveDeviceConfigRow,
  ManagedConfigPermissionInput,
  ManagedConfigPermissionState,
  RemoteConfigInput,
  RemoteConfigRow,
  RemoteControlConfig,
  RemoteUserNotice,
  RemoteUserProfile,
  StoredSubscription,
  UserRemoteConfigRow
} from './types';
import {
  ADMIN_CONFIG_MAX_BODY_BYTES,
  ANOMALY_THRESHOLD_BYTES,
  JSON_REQUEST_MAX_BODY_BYTES,
  assertSupportedAdminRemoteConfigInput,
  assertSupportedRemoteConfigInput,
  cleanOptional,
  hasOwnField,
  normalizeOptionalPreferredRegion,
  normalizeOptionalRegionFallback,
  normalizeOptionalRuleProfile,
  normalizePreferredRegion,
  normalizeRegionFallback,
  normalizeRuleProfile,
  readStoredSubscription,
  parseAppVersion,
  parseNullableConfigChoice,
  parseNullableSubscriptionUrl,
  safeParseJson
} from './validation';

const DEVICE_REQUEST_NONCE_TTL_MS = 10 * 60 * 1000;

type DeviceRequestNonceRow = {
  requestHash: string;
  claimToken: string;
  completedAt: string | null;
  responseJson: string | null;
};

export async function getClientConfig(request: Request, env: Env): Promise<Response> {
  const url = new URL(request.url);
  const userId = url.searchParams.get('userId')?.trim() ?? '';
  const deviceId = url.searchParams.get('deviceId')?.trim() ?? '';
  if (!userId || !deviceId) throw new HttpError(400, 'missing identity');

  if (url.searchParams.getAll('appVersion').length > 1) throw new HttpError(400, 'invalid app version');
  const appVersion = parseAppVersion(url.searchParams.get('appVersion'));
  const canonicalUserId = await verifyDeviceRequest(request, env, userId, deviceId, '');
  await updateDeviceVersionHeartbeat(env, canonicalUserId, deviceId, appVersion);
  const state = await getEffectiveClientStateForDevice(env, deviceId, canonicalUserId);
  return json({
    config: state.config,
    profile: { ...state.profile, userId },
    ...(state.notice ? { notice: state.notice } : {})
  });
}

export async function updateClientConfig(request: Request, env: Env): Promise<Response> {
  await requireJsonMediaType(request);
  const bodyText = await readRequestTextWithLimit(request, JSON_REQUEST_MAX_BODY_BYTES);
  const parsed = safeParseJson(bodyText);
  if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) throw new HttpError(400, 'invalid json');
  const input = parsed as ClientConfigUpdateInput;
  assertOnlyFields(
    input,
    ['userId', 'deviceId', 'requestId', 'subscriptionUrl', 'ruleProfile'],
    'unsupported client config field'
  );
  const userId = cleanOptional(input.userId);
  const deviceId = cleanOptional(input.deviceId);
  if (!userId || !deviceId) throw new HttpError(400, 'missing identity');
  const requestId = parseClientConfigRequestId(request, input.requestId);
  if (!hasOwnField(input, 'subscriptionUrl') && !hasOwnField(input, 'ruleProfile')) {
    throw new HttpError(400, 'missing client config');
  }

  const canonicalUserId = await verifyDeviceRequest(request, env, userId, deviceId, bodyText, requestId);
  const global = await getGlobalRemoteConfig(env);
  const columns: string[] = [];
  const selectExpressions: string[] = [];
  const bindings: unknown[] = [];
  const desired = hasOwnField(input, 'subscriptionUrl')
    ? parseNullableSubscriptionUrl(input.subscriptionUrl, 'client')
    : undefined;
  if (desired !== undefined) {
    columns.push('subscription_url');
    selectExpressions.push('CASE WHEN ? IS remote_config.subscription_url THEN NULL ELSE ? END');
    bindings.push(desired, desired);
  }
  if (hasOwnField(input, 'ruleProfile')) {
    const desired = parseNullableConfigChoice(input.ruleProfile, ['ruleset', 'subscription'], 'invalid rule profile');
    if (!desired) throw new HttpError(400, 'invalid rule profile');
    columns.push('rule_profile');
    selectExpressions.push(
      `CASE
         WHEN ? = CASE
           WHEN LOWER(TRIM(COALESCE(remote_config.rule_profile, ''))) = 'subscription'
             THEN 'subscription'
           ELSE 'ruleset'
         END
         THEN NULL
         ELSE ?
       END`
    );
    bindings.push(desired, desired);
  }

  const nowDate = new Date();
  const now = nowDate.toISOString();
  const requestHash = requestId ? await sha256Hex(bodyText) : null;
  if (requestId && requestHash) {
    const existing = await getDeviceRequestNonce(env, deviceId, requestId, now);
    if (existing) {
      assertMatchingConfigRequest(existing, requestHash);
      if (existing.completedAt) {
        return json({
          ...(await getConfigRequestReplayPayload(env, existing, deviceId, userId, canonicalUserId)),
          requestId,
          alreadyApplied: true
        });
      }
    }
  }

  // A rejected update must not claim a nonce or commit changes that cannot be delivered.
  if (desired === undefined || (desired === null && global.subscriptionNeedsReview)) {
    const current = await getUserRemoteConfig(env, canonicalUserId);
    const subscription = desired === null ? global : effectiveSubscription(global, current);
    if (subscription.subscriptionNeedsReview && (desired === null || (current?.enabled ?? global.enabled))) {
      if (!(await getUserManagedConfigPermission(env, canonicalUserId)).effective) {
        throw new HttpError(403, 'managed config editing forbidden');
      }
      throw new HttpError(409, 'subscription requires review');
    }
  }

  const nonceGuard = requestId
    ? `AND EXISTS (
         SELECT 1 FROM device_request_nonces
         WHERE device_id = ? AND request_id = ? AND claim_token = ? AND expires_at > ?
       )`
    : '';
  const configStatement = env.DB.prepare(
    `INSERT INTO user_remote_config (user_id, ${columns.join(', ')}, updated_at)
     SELECT users.id, ${selectExpressions.join(', ')}, ?
     FROM users
     INNER JOIN remote_config ON remote_config.id = 1
     WHERE users.id = ?
       AND EXISTS (SELECT 1 FROM devices WHERE id = ? AND user_id = users.id)
       AND users.status = 'active'
       AND users.merged_into_user_id IS NULL
       AND COALESCE(
         users.can_edit_managed_config_override,
         remote_config.can_edit_managed_config,
         1
       ) = 1
       ${nonceGuard}
     ON CONFLICT(user_id) DO UPDATE SET
       ${columns.map((column) => `${column} = excluded.${column}`).join(', ')},
       updated_at = excluded.updated_at`
  );
  let result: unknown;
  let claimToken: string | null = null;
  if (requestId && requestHash) {
    claimToken = crypto.randomUUID();
    const expiresAt = new Date(nowDate.getTime() + DEVICE_REQUEST_NONCE_TTL_MS).toISOString();
    const results = await env.DB.batch([
      env.DB.prepare(
        `INSERT INTO device_request_nonces
           (device_id, request_id, operation, request_hash, claim_token, created_at, expires_at, completed_at, response_json)
         VALUES (?, ?, 'config-update', ?, ?, ?, ?, NULL, NULL)
         ON CONFLICT(device_id, request_id) DO UPDATE SET
           operation = excluded.operation,
           request_hash = excluded.request_hash,
           claim_token = excluded.claim_token,
           created_at = excluded.created_at,
           expires_at = excluded.expires_at,
           completed_at = NULL,
           response_json = NULL
         WHERE device_request_nonces.expires_at <= ?`
      ).bind(deviceId, requestId, requestHash, claimToken, now, expiresAt, now),
      configStatement.bind(...bindings, now, canonicalUserId, deviceId, deviceId, requestId, claimToken, now)
    ]);
    result = results[1];
    const stored = await getDeviceRequestNonce(env, deviceId, requestId, now);
    if (!stored) throw new HttpError(409, 'device state changed');
    assertMatchingConfigRequest(stored, requestHash);
    if (stored.claimToken !== claimToken) {
      if (!stored.completedAt) throw new HttpError(409, 'config request in progress');
      return json({
        ...(await getConfigRequestReplayPayload(env, stored, deviceId, userId, canonicalUserId)),
        requestId,
        alreadyApplied: true
      });
    }
  } else {
    result = await configStatement.bind(...bindings, now, canonicalUserId, deviceId).run();
  }
  if (getD1Changes(result) === 0) {
    if (requestId && claimToken) {
      await env.DB.prepare(
        'DELETE FROM device_request_nonces WHERE device_id = ? AND request_id = ? AND claim_token = ?'
      )
        .bind(deviceId, requestId, claimToken)
        .run();
    }
    const user = await env.DB.prepare(
      `SELECT
         users.status,
         users.merged_into_user_id AS mergedIntoUserId,
         COALESCE(
           users.can_edit_managed_config_override,
           remote_config.can_edit_managed_config,
           1
         ) AS canEditManagedConfig
       FROM users
       LEFT JOIN remote_config ON remote_config.id = 1
       WHERE users.id = ?`
    )
      .bind(canonicalUserId)
      .first<{ status?: string; mergedIntoUserId?: string | null; canEditManagedConfig?: number }>();
    if (user?.status === 'active' && !user.mergedIntoUserId && user.canEditManagedConfig !== 1) {
      throw new HttpError(403, 'managed config editing forbidden');
    }
    throw new HttpError(409, 'device state changed');
  }

  await deleteEmptyUserRemoteConfig(env, canonicalUserId);

  const state = await getEffectiveClientStateForDevice(env, deviceId, canonicalUserId);
  const responsePayload = {
    config: state.config,
    profile: { ...state.profile, userId },
    ...(state.notice ? { notice: state.notice } : {})
  };
  if (requestId && claimToken) {
    const completedAt = new Date().toISOString();
    await env.DB.prepare(
      `UPDATE device_request_nonces
       SET completed_at = ?, response_json = ?
       WHERE device_id = ? AND request_id = ? AND claim_token = ? AND completed_at IS NULL AND expires_at > ?`
    )
      .bind(completedAt, JSON.stringify(responsePayload), deviceId, requestId, claimToken, completedAt)
      .run();
    return json({ ...responsePayload, requestId, alreadyApplied: false });
  }
  return json(responsePayload);
}

function parseClientConfigRequestId(request: Request, value: unknown): string | undefined {
  const bodyRequestId = typeof value === 'string' ? value.trim().toLowerCase() : '';
  const headerRequestId = request.headers.get('x-youyu-request-id')?.trim().toLowerCase() ?? '';
  if (!bodyRequestId && !headerRequestId) return undefined;
  if (!bodyRequestId || !headerRequestId || bodyRequestId !== headerRequestId || !isUuid(bodyRequestId)) {
    throw new HttpError(400, 'invalid request id');
  }
  return bodyRequestId;
}

async function getDeviceRequestNonce(
  env: Env,
  deviceId: string,
  requestId: string,
  now: string
): Promise<DeviceRequestNonceRow | null> {
  return env.DB.prepare(
    `SELECT
       request_hash AS requestHash,
       claim_token AS claimToken,
       completed_at AS completedAt,
       response_json AS responseJson
     FROM device_request_nonces
     WHERE device_id = ? AND request_id = ? AND expires_at > ?`
  )
    .bind(deviceId, requestId, now)
    .first<DeviceRequestNonceRow>();
}

function assertMatchingConfigRequest(nonce: DeviceRequestNonceRow, requestHash: string): void {
  if (nonce.requestHash !== requestHash) {
    throw new HttpError(409, 'config request conflict');
  }
}

async function getConfigRequestReplayPayload(
  env: Env,
  nonce: DeviceRequestNonceRow,
  deviceId: string,
  userId: string,
  canonicalUserId: string
): Promise<Record<string, unknown>> {
  const stored = userId === canonicalUserId && nonce.responseJson ? safeParseJson(nonce.responseJson) : null;
  if (stored && typeof stored === 'object' && 'config' in stored) {
    const config = stored.config;
    // Nonces issued by the previous Worker may contain a URL no longer accepted by desktop clients.
    if (config && typeof config === 'object' && !Array.isArray(config)) {
      const subscription = readStoredSubscription('subscriptionUrl' in config ? config.subscriptionUrl : null, 'user');
      if (!subscription.subscriptionNeedsReview) {
        return { ...stored, config: { ...config, subscriptionUrl: subscription.subscriptionUrl } };
      }
    }
  }
  const state = await getEffectiveClientStateForDevice(env, deviceId, canonicalUserId);
  return {
    config: state.config,
    profile: { ...state.profile, userId },
    ...(state.notice ? { notice: state.notice } : {})
  };
}

async function updateDeviceVersionHeartbeat(
  env: Env,
  userId: string,
  deviceId: string,
  appVersion: string | null
): Promise<void> {
  const now = new Date().toISOString();
  const heartbeat = await env.DB.prepare(
    `UPDATE devices
     SET last_seen_at = ?, app_version = COALESCE(?, app_version)
     WHERE id = ?
       AND user_id = ?
       AND EXISTS (
         SELECT 1 FROM users
         WHERE users.id = devices.user_id
           AND users.status = 'active'
           AND users.merged_into_user_id IS NULL
       )`
  )
    .bind(now, appVersion, deviceId, userId)
    .run();
  if (getD1Changes(heartbeat) === 0) throw new HttpError(409, 'device state changed');
}

export async function getAdminConfig(env: Env): Promise<Response> {
  return json({ config: await getGlobalRemoteConfig(env) });
}

export async function updateAdminConfig(request: Request, env: Env): Promise<Response> {
  const input = (await readJsonObjectWithLimit(request, ADMIN_CONFIG_MAX_BODY_BYTES)) as AdminRemoteConfigInput;
  assertSupportedAdminRemoteConfigInput(input);
  const assignments: string[] = [];
  const bindings: unknown[] = [];
  const assign = (column: string, value: unknown): void => {
    assignments.push(`${column} = ?`);
    bindings.push(value);
  };

  if (hasOwnField(input, 'enabled')) {
    if (typeof input.enabled !== 'boolean') throw new HttpError(400, 'invalid enabled');
    assign('enabled', input.enabled ? 1 : 0);
  }
  if (hasOwnField(input, 'canEditManagedConfig')) {
    if (typeof input.canEditManagedConfig !== 'boolean') {
      throw new HttpError(400, 'invalid managed config permission');
    }
    assign('can_edit_managed_config', input.canEditManagedConfig ? 1 : 0);
  }
  if (hasOwnField(input, 'subscriptionUrl')) {
    assign('subscription_url', parseNullableSubscriptionUrl(input.subscriptionUrl));
  }
  if (hasOwnField(input, 'ruleProfile')) {
    assign(
      'rule_profile',
      parseNullableConfigChoice(input.ruleProfile, ['ruleset', 'subscription'], 'invalid rule profile')
    );
  }
  if (hasOwnField(input, 'preferredRegion')) {
    assign(
      'preferred_region',
      parseNullableConfigChoice(
        input.preferredRegion,
        ['auto', 'jp', 'hk', 'tw', 'sg', 'us', 'kr'],
        'invalid preferred region'
      ) ?? 'jp'
    );
  }
  if (hasOwnField(input, 'regionFallback')) {
    assign(
      'region_fallback',
      parseNullableConfigChoice(input.regionFallback, ['strict', 'global'], 'invalid region fallback') ?? 'global'
    );
  }

  if (assignments.length === 0) return json({ config: await getGlobalRemoteConfig(env) });

  const now = new Date().toISOString();
  await env.DB.prepare(
    `INSERT OR IGNORE INTO remote_config
       (id, version, enabled, can_edit_managed_config, subscription_url, rule_profile, preferred_region, region_fallback, preferred_node, preferred_strategy, direct_rules, proxy_rules, anomaly_threshold_bytes, updated_at)
     VALUES (1, 1, 1, 1, NULL, NULL, 'jp', 'global', NULL, NULL, '[]', '[]', 1073741824, ?)`
  )
    .bind(now)
    .run();

  assignments.push('version = version + 1', 'updated_at = ?');
  bindings.push(now);
  await env.DB.prepare(`UPDATE remote_config SET ${assignments.join(', ')} WHERE id = 1`)
    .bind(...bindings)
    .run();

  return json({ config: await getGlobalRemoteConfig(env) });
}

export async function getAdminUserConfig(env: Env, userId: string): Promise<Response> {
  await requireKnownUser(env, userId);
  const [override, global, permission] = await Promise.all([
    getUserRemoteConfig(env, userId),
    getGlobalRemoteConfig(env),
    getUserManagedConfigPermission(env, userId)
  ]);
  await requireKnownUser(env, userId);
  const effective = effectiveRemoteConfig(global, override, permission.effective);
  return json({
    canEditManagedConfig: effective.canEditManagedConfig,
    canEditManagedConfigOverride: permission.override,
    override,
    effective
  });
}

export async function updateAdminManagedConfigPermission(
  request: Request,
  env: Env,
  userId: string
): Promise<Response> {
  const input = (await readJsonObjectWithLimit(request, ADMIN_CONFIG_MAX_BODY_BYTES)) as ManagedConfigPermissionInput;
  assertOnlyFields(input, ['canEditManagedConfig'], 'unsupported config permission field');
  if (input.canEditManagedConfig !== null && typeof input.canEditManagedConfig !== 'boolean') {
    throw new HttpError(400, 'invalid managed config permission');
  }
  const result = await env.DB.prepare(
    `UPDATE users
     SET can_edit_managed_config_override = ?
     WHERE id = ? AND status = 'active' AND merged_into_user_id IS NULL`
  )
    .bind(typeof input.canEditManagedConfig === 'boolean' ? (input.canEditManagedConfig ? 1 : 0) : null, userId)
    .run();
  if (getD1Changes(result) === 0) throw new HttpError(404, 'unknown user');
  const permission = await getUserManagedConfigPermission(env, userId);
  return json({
    ok: true,
    canEditManagedConfig: permission.effective,
    canEditManagedConfigOverride: permission.override
  });
}

export async function updateAdminUserConfig(request: Request, env: Env, userId: string): Promise<Response> {
  const input = (await readJsonObjectWithLimit(request, ADMIN_CONFIG_MAX_BODY_BYTES)) as RemoteConfigInput;
  assertSupportedRemoteConfigInput(input);
  const columns: string[] = [];
  const bindings: unknown[] = [];
  const assign = (column: string, value: unknown): void => {
    columns.push(column);
    bindings.push(value);
  };

  if (hasOwnField(input, 'enabled')) {
    if (input.enabled !== null && typeof input.enabled !== 'boolean') throw new HttpError(400, 'invalid enabled');
    assign('enabled', typeof input.enabled === 'boolean' ? (input.enabled ? 1 : 0) : null);
  }
  if (hasOwnField(input, 'subscriptionUrl')) {
    const address = parseNullableSubscriptionUrl(input.subscriptionUrl);
    if (address === null) await requireGlobalSubscriptionReady(env);
    assign('subscription_url', address);
  }
  if (hasOwnField(input, 'ruleProfile')) {
    assign(
      'rule_profile',
      parseNullableConfigChoice(input.ruleProfile, ['ruleset', 'subscription'], 'invalid rule profile')
    );
  }
  if (hasOwnField(input, 'preferredRegion')) {
    assign(
      'preferred_region',
      parseNullableConfigChoice(
        input.preferredRegion,
        ['auto', 'jp', 'hk', 'tw', 'sg', 'us', 'kr'],
        'invalid preferred region'
      )
    );
  }
  if (hasOwnField(input, 'regionFallback')) {
    assign(
      'region_fallback',
      parseNullableConfigChoice(input.regionFallback, ['strict', 'global'], 'invalid region fallback')
    );
  }

  if (columns.length > 0) {
    const now = new Date().toISOString();
    const result = await env.DB.prepare(
      `INSERT INTO user_remote_config (user_id, ${columns.join(', ')}, updated_at)
       SELECT users.id, ${columns.map(() => '?').join(', ')}, ?
       FROM users
       WHERE users.id = ? AND users.status = 'active' AND users.merged_into_user_id IS NULL
       ON CONFLICT(user_id) DO UPDATE SET
         ${columns.map((column) => `${column} = excluded.${column}`).join(', ')},
         updated_at = excluded.updated_at`
    )
      .bind(...bindings, now, userId)
      .run();
    if (getD1Changes(result) === 0) throw new HttpError(404, 'unknown user');
  } else {
    await requireKnownUser(env, userId);
  }

  await deleteEmptyUserRemoteConfig(env, userId);

  return getAdminUserConfig(env, userId);
}

async function requireGlobalSubscriptionReady(env: Env): Promise<RemoteControlConfig> {
  const global = await getGlobalRemoteConfig(env);
  if (global.subscriptionNeedsReview) throw new HttpError(409, 'subscription requires review');
  return global;
}

export async function syncGlobalConfigToUsers(env: Env): Promise<Response> {
  const config = await requireGlobalSubscriptionReady(env);
  const result = await env.DB.prepare(
    'DELETE FROM user_remote_config WHERE EXISTS (SELECT 1 FROM remote_config WHERE id = 1 AND version = ?)'
  )
    .bind(config.version)
    .run();
  const clearedUsers = getD1Changes(result);
  if (!clearedUsers && (await getGlobalRemoteConfig(env)).version !== config.version) {
    throw new HttpError(409, 'config conflict');
  }
  return json({ ok: true, clearedUsers, config });
}

export async function resetAdminUserConfig(env: Env, userId: string): Promise<Response> {
  await requireKnownUser(env, userId);
  await requireGlobalSubscriptionReady(env);
  await env.DB.prepare(
    `DELETE FROM user_remote_config
       WHERE user_id = ?
         AND EXISTS (
           SELECT 1 FROM users
           WHERE id = ? AND status = 'active' AND merged_into_user_id IS NULL
         )`
  )
    .bind(userId, userId)
    .run();
  return getAdminUserConfig(env, userId);
}

async function getGlobalRemoteConfig(env: Env): Promise<RemoteControlConfig> {
  const row = await env.DB.prepare('SELECT * FROM remote_config WHERE id = 1').first<RemoteConfigRow>();
  if (!row) {
    const now = new Date().toISOString();
    await env.DB.prepare(
      `INSERT OR IGNORE INTO remote_config
       (id, version, enabled, can_edit_managed_config, subscription_url, rule_profile, preferred_region, region_fallback, preferred_node, preferred_strategy, direct_rules, proxy_rules, anomaly_threshold_bytes, updated_at)
       VALUES (1, 1, 1, 1, NULL, NULL, 'jp', 'global', NULL, NULL, '[]', '[]', 1073741824, ?)`
    )
      .bind(now)
      .run();
    return {
      version: 1,
      enabled: true,
      configSource: 'global',
      canEditManagedConfig: true,
      subscriptionUrl: undefined,
      ruleProfile: 'ruleset',
      preferredRegion: 'jp',
      regionFallback: 'global',
      directRules: [],
      proxyRules: [],
      anomalyThresholdBytes: ANOMALY_THRESHOLD_BYTES,
      updatedAt: now
    };
  }

  return normalizeRemoteConfigRow(row);
}

async function getUserRemoteConfig(env: Env, userId: string): Promise<Partial<RemoteControlConfig> | null> {
  const row = await env.DB.prepare('SELECT * FROM user_remote_config WHERE user_id = ?')
    .bind(userId)
    .first<UserRemoteConfigRow>();
  return row ? normalizeUserConfigRow(row) : null;
}

function normalizeUserConfigRow(row: UserRemoteConfigRow): Partial<RemoteControlConfig> {
  return {
    enabled: typeof row.enabled === 'number' ? row.enabled === 1 : undefined,
    ...readStoredSubscription(row.subscription_url, 'user'),
    ruleProfile: normalizeOptionalRuleProfile(row.rule_profile),
    preferredRegion: normalizeOptionalPreferredRegion(row.preferred_region),
    regionFallback: normalizeOptionalRegionFallback(row.region_fallback),
    updatedAt: row.updated_at ?? undefined
  };
}

async function deleteEmptyUserRemoteConfig(env: Env, userId: string): Promise<void> {
  await env.DB.prepare(
    `DELETE FROM user_remote_config
     WHERE user_id = ?
       AND enabled IS NULL
       AND subscription_url IS NULL
       AND rule_profile IS NULL
       AND preferred_region IS NULL
       AND region_fallback IS NULL
       AND preferred_node IS NULL
       AND preferred_strategy IS NULL
       AND direct_rules IS NULL
       AND proxy_rules IS NULL`
  )
    .bind(userId)
    .run();
}

async function getUserManagedConfigPermission(env: Env, userId: string): Promise<ManagedConfigPermissionState> {
  const row = await env.DB.prepare(
    `SELECT
       users.can_edit_managed_config_override AS permissionOverride,
       COALESCE(
         users.can_edit_managed_config_override,
         remote_config.can_edit_managed_config,
         1
       ) AS effectivePermission
     FROM users
     LEFT JOIN remote_config ON remote_config.id = 1
     WHERE users.id = ? AND users.status = 'active' AND users.merged_into_user_id IS NULL`
  )
    .bind(userId)
    .first<{ permissionOverride?: number | null; effectivePermission?: number | null }>();
  if (!row) throw new HttpError(404, 'unknown user');
  return {
    override: typeof row.permissionOverride === 'number' ? row.permissionOverride === 1 : null,
    effective: row.effectivePermission !== 0
  };
}

// Only an absent personal subscription inherits the global one. Never silently replace a rejected address.
function effectiveSubscription(global: StoredSubscription, override: StoredSubscription | null): StoredSubscription {
  return override?.subscriptionNeedsReview || override?.subscriptionUrl ? override : global;
}

function effectiveRemoteConfig(
  global: RemoteControlConfig,
  override: Partial<RemoteControlConfig> | null,
  canEditManagedConfig: boolean
): RemoteControlConfig {
  if (!override) return { ...global, canEditManagedConfig };
  const sub = effectiveSubscription(global, override);
  return {
    ...global,
    canEditManagedConfig,
    enabled: override.enabled ?? global.enabled,
    subscriptionUrl: sub.subscriptionUrl,
    subscriptionNeedsReview: sub.subscriptionNeedsReview,
    subscriptionReviewSource: sub.subscriptionReviewSource,
    ruleProfile: override.ruleProfile ?? global.ruleProfile,
    preferredRegion: override.preferredRegion ?? global.preferredRegion,
    regionFallback: override.regionFallback ?? global.regionFallback,
    updatedAt: override.updatedAt ?? global.updatedAt,
    configSource: 'user'
  };
}

async function getEffectiveClientStateForDevice(
  env: Env,
  deviceId: string,
  canonicalUserId: string
): Promise<EffectiveClientState> {
  await getGlobalRemoteConfig(env);
  const row = await env.DB.prepare(
    `SELECT
       remote_config.version,
       remote_config.enabled,
       remote_config.can_edit_managed_config,
       remote_config.subscription_url,
       remote_config.rule_profile,
       remote_config.preferred_region,
       remote_config.region_fallback,
       remote_config.updated_at,
       user_remote_config.enabled AS user_enabled,
       user_remote_config.subscription_url AS user_subscription_url,
       user_remote_config.rule_profile AS user_rule_profile,
       user_remote_config.preferred_region AS user_preferred_region,
       user_remote_config.region_fallback AS user_region_fallback,
       user_remote_config.updated_at AS user_updated_at,
       users.can_edit_managed_config_override AS user_can_edit_managed_config_override,
       users.id AS user_id,
       users.name AS user_name,
       COALESCE((
         SELECT renamed_at FROM user_profile_audit
         WHERE user_id = users.id
         ORDER BY renamed_at DESC
         LIMIT 1
       ), users.created_at) AS profile_updated_at,
       user_notices.revision AS notice_revision,
       user_notices.enabled AS notice_enabled,
       user_notices.message AS notice_message,
       user_notices.tone AS notice_tone,
       user_notices.expires_at AS notice_expires_at,
       user_notices.updated_at AS notice_updated_at,
       user_notice_acknowledgements.acknowledged_at AS notice_acknowledged_at
     FROM devices
     INNER JOIN users ON users.id = devices.user_id
     INNER JOIN users signed_owner ON signed_owner.id = ?
       AND COALESCE(signed_owner.merged_into_user_id, signed_owner.id) = devices.user_id
     INNER JOIN remote_config ON remote_config.id = 1
     LEFT JOIN user_remote_config ON user_remote_config.user_id = devices.user_id
     LEFT JOIN user_notices ON user_notices.user_id = devices.user_id
     LEFT JOIN user_notice_acknowledgements
       ON user_notice_acknowledgements.user_id = devices.user_id
      AND user_notice_acknowledgements.revision = user_notices.revision
      AND user_notice_acknowledgements.device_id = devices.id
     WHERE devices.id = ?
       AND users.status = 'active'
       AND users.merged_into_user_id IS NULL`
  )
    .bind(canonicalUserId, deviceId)
    .first<EffectiveDeviceConfigRow>();
  if (!row) throw new HttpError(409, 'device state changed');

  const global = normalizeRemoteConfigRow(row);
  const canEditManagedConfig =
    typeof row.user_can_edit_managed_config_override === 'number'
      ? row.user_can_edit_managed_config_override === 1
      : global.canEditManagedConfig;
  const override =
    row.user_updated_at != null
      ? normalizeUserConfigRow({
          enabled: row.user_enabled,
          subscription_url: row.user_subscription_url,
          rule_profile: row.user_rule_profile,
          preferred_region: row.user_preferred_region,
          region_fallback: row.user_region_fallback,
          updated_at: row.user_updated_at
        })
      : null;
  const {
    subscriptionNeedsReview,
    subscriptionReviewSource: _source,
    ...config
  } = effectiveRemoteConfig(global, override, canEditManagedConfig);
  // Omitting a blocked URL in a successful reply would switch running clients to their local subscription.
  if (config.enabled && subscriptionNeedsReview) throw new HttpError(409, 'subscription requires review');
  const userId = cleanOptional(row.user_id);
  const name = cleanOptional(row.user_name);
  if (!userId || !name) throw new HttpError(409, 'device state changed');
  const profile: RemoteUserProfile = {
    userId,
    name,
    updatedAt: row.profile_updated_at ?? new Date(0).toISOString()
  };
  const notice = normalizeRemoteNoticeRow(row);
  return { config, profile, ...(notice ? { notice } : {}) };
}

function normalizeRemoteNoticeRow(row: EffectiveDeviceConfigRow, now = new Date()): RemoteUserNotice | undefined {
  if (row.notice_enabled !== 1 || row.notice_acknowledged_at) return undefined;
  const revision = row.notice_revision;
  const message = cleanOptional(row.notice_message);
  const tone = row.notice_tone === 'warning' ? 'warning' : row.notice_tone === 'info' ? 'info' : undefined;
  const expiresAt = cleanOptional(row.notice_expires_at);
  const updatedAt = cleanOptional(row.notice_updated_at);
  if (!Number.isSafeInteger(revision) || (revision ?? 0) <= 0 || !message || !tone || !expiresAt || !updatedAt) {
    return undefined;
  }
  const expires = Date.parse(expiresAt);
  if (!Number.isFinite(expires) || expires <= now.getTime()) return undefined;
  return { revision: revision!, message, tone, expiresAt, updatedAt };
}

function normalizeRemoteConfigRow(row: RemoteConfigRow): RemoteControlConfig {
  return {
    version: typeof row.version === 'number' && row.version > 0 ? row.version : 1,
    enabled: row.enabled !== 0,
    configSource: 'global',
    canEditManagedConfig: row.can_edit_managed_config !== 0,
    ...readStoredSubscription(row.subscription_url, 'global'),
    ruleProfile: normalizeRuleProfile(row.rule_profile),
    preferredRegion: normalizePreferredRegion(row.preferred_region),
    regionFallback: normalizeRegionFallback(row.region_fallback),
    directRules: [],
    proxyRules: [],
    anomalyThresholdBytes: ANOMALY_THRESHOLD_BYTES,
    updatedAt: row.updated_at ?? new Date(0).toISOString()
  };
}
