export type ActivateInput = {
  name?: string;
  passphrase?: string;
  deviceSeed?: string;
  deviceKey?: string;
  deviceName?: string;
  platform?: string;
  appVersion?: string;
};

export type TrafficReportInput = {
  reportId?: string;
  userId?: string;
  deviceId?: string;
  uploadDelta?: number;
  downloadDelta?: number;
  reportedAt?: string;
  appVersion?: string;
};

export type TrafficReportDedupRow = {
  payloadHash: string | null;
  trafficDate: string;
  anomaly: number;
  legacyDeviceId: string | null;
  legacyUploadDelta: number | null;
  legacyDownloadDelta: number | null;
  legacyReportedAt: string | null;
};

export type TrafficReportAuditRow = {
  deviceId: string;
  uploadDelta: number;
  downloadDelta: number;
  reportedAt: string;
  trafficDate: string;
};

export type TrafficSummary = {
  date: string;
  totalUpload: number;
  totalDownload: number;
  deviceTotalUpload: number;
  deviceTotalDownload: number;
  todayUpload: number;
  todayDownload: number;
  updatedAt: string;
};

export type RemoteConfigInput = {
  enabled?: boolean | null;
  subscriptionUrl?: string | null;
  ruleProfile?: string | null;
  preferredRegion?: string | null;
  regionFallback?: string | null;
};

export type AdminRemoteConfigInput = RemoteConfigInput & {
  canEditManagedConfig?: unknown;
};

export type ClientConfigUpdateInput = {
  userId?: unknown;
  deviceId?: unknown;
  requestId?: unknown;
  subscriptionUrl?: unknown;
  ruleProfile?: unknown;
};

export type ManagedConfigPermissionInput = {
  canEditManagedConfig?: unknown;
};

export type UserProfileInput = {
  name?: unknown;
  requestId?: unknown;
};

export type UserNoticeAcknowledgementInput = {
  userId?: unknown;
  deviceId?: unknown;
  revision?: unknown;
};

export type AdminTrafficLimitInput = {
  trafficLimitBytes?: unknown;
  trafficPeriodStartedAt?: unknown;
  trafficExpiresAt?: unknown;
};

export type AdminTrafficLimitSummary = {
  trafficLimitBytes: number;
  trafficPeriodStartedAt: string;
  trafficExpiresAt: string;
  uploadBytes: number;
  downloadBytes: number;
  usedBytes: number;
  remainingBytes: number;
  usagePercent: number;
};

export type AdminTrafficTrendRange = 'hour' | 'day' | 'month';

export type AdminTrafficTrendRow = {
  bucket?: string | null;
  uploadBytes?: number | null;
  downloadBytes?: number | null;
};

export type AdminTrafficTrendPoint = {
  key: string;
  label: string;
  uploadBytes: number;
  downloadBytes: number;
};

export type RemoteConfigRow = {
  version?: number;
  enabled?: number | null;
  can_edit_managed_config?: number | null;
  subscription_url?: string | null;
  rule_profile?: string | null;
  preferred_region?: string | null;
  region_fallback?: string | null;
  preferred_node?: string | null;
  preferred_strategy?: string | null;
  direct_rules?: string | null;
  proxy_rules?: string | null;
  anomaly_threshold_bytes?: number | null;
  updated_at?: string | null;
};

export type UserRemoteConfigRow = {
  enabled?: number | null;
  subscription_url?: string | null;
  rule_profile?: string | null;
  preferred_region?: string | null;
  region_fallback?: string | null;
  preferred_node?: string | null;
  preferred_strategy?: string | null;
  direct_rules?: string | null;
  proxy_rules?: string | null;
  updated_at?: string | null;
};

export type EffectiveDeviceConfigRow = RemoteConfigRow & {
  user_enabled?: number | null;
  user_subscription_url?: string | null;
  user_rule_profile?: string | null;
  user_preferred_region?: string | null;
  user_region_fallback?: string | null;
  user_updated_at?: string | null;
  user_can_edit_managed_config_override?: number | null;
  user_id?: string | null;
  user_name?: string | null;
  profile_updated_at?: string | null;
  notice_revision?: number | null;
  notice_enabled?: number | null;
  notice_message?: string | null;
  notice_tone?: string | null;
  notice_expires_at?: string | null;
  notice_updated_at?: string | null;
  notice_acknowledged_at?: string | null;
};

export type StoredSubscription = {
  subscriptionUrl?: string;
  subscriptionNeedsReview?: true;
  subscriptionReviewSource?: 'global' | 'user';
};

export type RemoteControlConfig = StoredSubscription & {
  version: number;
  enabled: boolean;
  configSource: 'global' | 'user';
  canEditManagedConfig: boolean;
  ruleProfile?: string;
  preferredRegion: 'auto' | 'jp' | 'hk' | 'tw' | 'sg' | 'us' | 'kr';
  regionFallback: 'strict' | 'global';
  directRules: string[];
  proxyRules: string[];
  anomalyThresholdBytes: number;
  updatedAt: string;
};

export type ManagedConfigPermissionState = {
  override: boolean | null;
  effective: boolean;
};

export type RemoteUserProfile = {
  userId: string;
  name: string;
  updatedAt: string;
};

export type RemoteUserNotice = {
  revision: number;
  message: string;
  tone: 'info' | 'warning';
  expiresAt: string;
  updatedAt: string;
};

export type EffectiveClientState = {
  config: RemoteControlConfig;
  profile: RemoteUserProfile;
  notice?: RemoteUserNotice;
};

export type UserMergeInput = {
  targetUserId?: string;
  configResolution?: 'keep_target' | 'use_source' | 'reset_to_global';
  requestId?: string;
};

export type AdminPagination = {
  limit: number;
  offset: number;
};

export type TrafficReportDedupCapacity = {
  rowCount: number;
  estimatedBytes: number;
  oldestTrafficDate: string | null;
  newestTrafficDate: string | null;
  rowBudget: number;
  byteBudget: number;
  overBudget: boolean;
};

export type RetentionCleanupResult = {
  cutoff: string;
  deletedReportRows: number;
  deletedAnomalyRows: number;
  deletedRateLimitRows: number;
  deletedNonceRows: number;
  reportBatchLimitReached: boolean;
  anomalyBatchLimitReached: boolean;
  rateLimitBatchLimitReached: boolean;
  nonceBatchLimitReached: boolean;
  dedupCapacity: TrafficReportDedupCapacity;
};
