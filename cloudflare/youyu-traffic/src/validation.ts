import { isUuid } from './auth';
import { HttpError } from './http';
import type {
  AdminPagination,
  AdminRemoteConfigInput,
  AdminTrafficTrendRange,
  RemoteConfigInput,
  RemoteControlConfig
} from './types';

export const JSON_REQUEST_MAX_BODY_BYTES = 16 * 1024;
export const ADMIN_CONFIG_MAX_BODY_BYTES = 64 * 1024;
export const ADMIN_COLLECTION_MAX_PAGE_SIZE = 200;
export const ADMIN_COLLECTION_MAX_OFFSET = 1_000_000;
export const ADMIN_USERS_DEFAULT_PAGE_SIZE = 200;
export const ADMIN_TRAFFIC_DEFAULT_PAGE_SIZE = 60;
export const ADMIN_ANOMALIES_DEFAULT_PAGE_SIZE = 100;
export const ACTIVATION_MAX_NAME_LENGTH = 80;
export const ACTIVATION_MAX_DEVICE_NAME_LENGTH = 120;
export const ACTIVATION_MAX_PLATFORM_LENGTH = 32;
export const ACTIVATION_MAX_APP_VERSION_LENGTH = 64;
export const SUBSCRIPTION_URL_MAX_LENGTH = 8192;
export const TRAFFIC_TIME_ZONE_OFFSET_MS = 8 * 60 * 60 * 1000;
export const ANOMALY_THRESHOLD_BYTES = 1024 * 1024 * 1024;
export const DEFAULT_TRAFFIC_LIMIT_BYTES = 648 * 1024 * 1024 * 1024;
export const DEFAULT_TRAFFIC_PERIOD_STARTED_AT = '2026-08-12T00:25:00.000Z';
export const DEFAULT_TRAFFIC_EXPIRES_AT = '2026-09-11T00:25:00.000Z';
export const HOUR_MS = 60 * 60 * 1000;
export const DAY_MS = 24 * HOUR_MS;

const textEncoder = new TextEncoder();

export function hasOwnField(value: object, key: string): boolean {
  return Object.prototype.hasOwnProperty.call(value, key);
}

export function cleanOptional(value: unknown): string | null {
  const text = typeof value === 'string' ? value.trim() : '';
  return text || null;
}

export function safeParseJson(value: string): unknown {
  try {
    return JSON.parse(value);
  } catch {
    return undefined;
  }
}

export function normalizeBytes(value: unknown): number {
  return typeof value === 'number' && Number.isFinite(value) && value > 0 ? Math.floor(value) : 0;
}

export function hasControlCharacters(value: string): boolean {
  return Array.from(value).some((character) => {
    const codePoint = character.codePointAt(0) ?? 0;
    return codePoint <= 31 || (codePoint >= 127 && codePoint <= 159);
  });
}

export function isBoundedText(value: string, maxLength: number): boolean {
  return Array.from(value).length <= maxLength && !hasControlCharacters(value);
}

export function normalizeName(value: string): string {
  return value.replace(/\s+/g, '').toLowerCase();
}

export function normalizeActivationText(value: unknown, maxLength: number, errorMessage: string): string | null {
  if (typeof value === 'undefined' || value === null || value === '') return null;
  if (typeof value !== 'string') throw new HttpError(400, errorMessage);
  const text = value.trim();
  if (!text) return null;
  if (!isBoundedText(text, maxLength)) throw new HttpError(400, errorMessage);
  return text;
}

export function parseAppVersion(value: unknown): string | null {
  const appVersion = normalizeActivationText(value, ACTIVATION_MAX_APP_VERSION_LENGTH, 'invalid app version');
  if (appVersion && !/^[A-Za-z0-9][A-Za-z0-9.+_-]*$/.test(appVersion)) {
    throw new HttpError(400, 'invalid app version');
  }
  return appVersion;
}

export function normalizeReportId(value: unknown): string | undefined {
  const text = typeof value === 'string' ? value.trim().toLowerCase() : '';
  return isUuid(text) ? text : undefined;
}

export function parseTrafficDelta(value: unknown, errorMessage: string): number {
  if (typeof value !== 'number' || !Number.isSafeInteger(value) || value < 0) {
    throw new HttpError(400, errorMessage);
  }
  return value;
}

export function parseOptionalReportTimestamp(value: unknown): string | null {
  if (value === undefined || value === null || value === '') return null;
  if (typeof value !== 'string' || value.length > 40 || hasControlCharacters(value)) {
    throw new HttpError(400, 'invalid reported at');
  }
  return parseStrictIsoDateTime(value.trim(), 'invalid reported at');
}

export function parseTrafficLimitBytes(value: unknown): number {
  if (typeof value !== 'number' || !Number.isSafeInteger(value) || value <= 0) {
    throw new HttpError(400, 'invalid traffic limit');
  }
  return value;
}

export function parseStoredTrafficLimitBytes(value: unknown): number {
  return typeof value === 'number' && Number.isSafeInteger(value) && value > 0 ? value : DEFAULT_TRAFFIC_LIMIT_BYTES;
}

export function parseTrafficExpiresAt(value: unknown): string {
  if (typeof value !== 'string') throw new HttpError(400, 'invalid traffic expiry');
  return parseStrictIsoDateTime(value.trim(), 'invalid traffic expiry');
}

export function parseTrafficPeriodStartedAt(value: unknown): string {
  if (typeof value !== 'string') throw new HttpError(400, 'invalid traffic period start');
  return parseStrictIsoDateTime(value.trim(), 'invalid traffic period start');
}

export function requireValidTrafficPeriod(startedAt: string, expiresAt: string): void {
  if (new Date(startedAt).getTime() >= new Date(expiresAt).getTime()) {
    throw new HttpError(400, 'invalid traffic period');
  }
}

export function parseStrictIsoDateTime(text: string, errorMessage: string): string {
  const match = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.(\d{1,3}))?(?:Z|([+-])(\d{2}):(\d{2}))$/.exec(
    text
  );
  if (!match) throw new HttpError(400, errorMessage);
  const milliseconds = Number((match[7] ?? '').padEnd(3, '0'));
  const nominal = new Date(
    Date.UTC(
      Number(match[1]),
      Number(match[2]) - 1,
      Number(match[3]),
      Number(match[4]),
      Number(match[5]),
      Number(match[6]),
      milliseconds
    )
  );
  if (
    nominal.getUTCFullYear() !== Number(match[1]) ||
    nominal.getUTCMonth() !== Number(match[2]) - 1 ||
    nominal.getUTCDate() !== Number(match[3]) ||
    nominal.getUTCHours() !== Number(match[4]) ||
    nominal.getUTCMinutes() !== Number(match[5]) ||
    nominal.getUTCSeconds() !== Number(match[6])
  ) {
    throw new HttpError(400, errorMessage);
  }
  if (match[8] && (Number(match[9]) > 23 || Number(match[10]) > 59)) {
    throw new HttpError(400, errorMessage);
  }
  const date = new Date(text);
  if (!Number.isFinite(date.getTime())) throw new HttpError(400, errorMessage);
  return date.toISOString();
}

export function parseStoredTrafficExpiresAt(value: unknown): string {
  try {
    return parseTrafficExpiresAt(value);
  } catch {
    return DEFAULT_TRAFFIC_EXPIRES_AT;
  }
}

export function parseStoredTrafficPeriodStartedAt(value: unknown): string {
  try {
    return parseTrafficPeriodStartedAt(value);
  } catch {
    return DEFAULT_TRAFFIC_PERIOD_STARTED_AT;
  }
}

export function parseAdminTrafficTrendRange(value: string | null): AdminTrafficTrendRange {
  if (value === null || value === '') return 'day';
  if (value === 'hour' || value === 'day' || value === 'month') return value;
  throw new HttpError(400, 'invalid traffic trend range');
}

export function parseAdminPagination(url: URL, defaultLimit: number): AdminPagination {
  for (const key of url.searchParams.keys()) {
    if (key !== 'limit' && key !== 'offset') throw new HttpError(400, 'invalid pagination');
  }
  if (url.searchParams.getAll('limit').length > 1 || url.searchParams.getAll('offset').length > 1) {
    throw new HttpError(400, 'invalid pagination');
  }

  const limit = parsePaginationInteger(url.searchParams.get('limit'), defaultLimit, 1, ADMIN_COLLECTION_MAX_PAGE_SIZE);
  const offset = parsePaginationInteger(url.searchParams.get('offset'), 0, 0, ADMIN_COLLECTION_MAX_OFFSET);
  return { limit, offset };
}

function parsePaginationInteger(value: string | null, fallback: number, minimum: number, maximum: number): number {
  if (value === null || value === '') return fallback;
  if (!/^(?:0|[1-9]\d*)$/.test(value)) throw new HttpError(400, 'invalid pagination');
  const parsed = Number(value);
  if (!Number.isSafeInteger(parsed) || parsed < minimum || parsed > maximum) {
    throw new HttpError(400, 'invalid pagination');
  }
  return parsed;
}

export function createAdminPage<T>(
  rows: T[],
  pagination: AdminPagination
): {
  items: T[];
  metadata: {
    limit: number;
    offset: number;
    returned: number;
    hasMore: boolean;
    nextOffset: number | null;
  };
} {
  const hasMore = rows.length > pagination.limit;
  const items = hasMore ? rows.slice(0, pagination.limit) : rows;
  return {
    items,
    metadata: {
      limit: pagination.limit,
      offset: pagination.offset,
      returned: items.length,
      hasMore,
      nextOffset: hasMore ? pagination.offset + items.length : null
    }
  };
}

export function parseNullableConfigChoice(value: unknown, choices: string[], errorMessage: string): string | null {
  if (value === null) return null;
  if (typeof value !== 'string') throw new HttpError(400, errorMessage);
  const text = value.trim();
  if (!choices.includes(text)) throw new HttpError(400, errorMessage);
  return text;
}

export function assertSupportedRemoteConfigInput(input: RemoteConfigInput): void {
  const supportedFields = new Set(['enabled', 'subscriptionUrl', 'ruleProfile', 'preferredRegion', 'regionFallback']);
  if (Object.keys(input).some((field) => !supportedFields.has(field))) {
    throw new HttpError(400, 'unsupported config field');
  }
}

export function assertSupportedAdminRemoteConfigInput(input: AdminRemoteConfigInput): void {
  const supportedFields = new Set([
    'enabled',
    'canEditManagedConfig',
    'subscriptionUrl',
    'ruleProfile',
    'preferredRegion',
    'regionFallback'
  ]);
  if (Object.keys(input).some((field) => !supportedFields.has(field))) {
    throw new HttpError(400, 'unsupported config field');
  }
}

export function normalizeRuleProfile(value: unknown): 'ruleset' | 'subscription' {
  return cleanOptional(value) === 'subscription' ? 'subscription' : 'ruleset';
}

export function normalizeOptionalRuleProfile(value: unknown): 'ruleset' | 'subscription' | undefined {
  const profile = cleanOptional(value);
  if (!profile) return undefined;
  return profile === 'subscription' ? 'subscription' : 'ruleset';
}

export function normalizePreferredRegion(value: unknown): RemoteControlConfig['preferredRegion'] {
  return normalizeOptionalPreferredRegion(value) ?? 'jp';
}

export function normalizeOptionalPreferredRegion(value: unknown): RemoteControlConfig['preferredRegion'] | undefined {
  const region = cleanOptional(value);
  return region && ['auto', 'jp', 'hk', 'tw', 'sg', 'us', 'kr'].includes(region)
    ? (region as RemoteControlConfig['preferredRegion'])
    : undefined;
}

export function normalizeRegionFallback(value: unknown): RemoteControlConfig['regionFallback'] {
  return normalizeOptionalRegionFallback(value) ?? 'global';
}

export function normalizeOptionalRegionFallback(value: unknown): RemoteControlConfig['regionFallback'] | undefined {
  const fallback = cleanOptional(value);
  return fallback === 'strict' || fallback === 'global' ? fallback : undefined;
}

function extractHttpsAuthority(urlText: string): string | null {
  if (!/^https:\/\//i.test(urlText)) return null;
  const afterScheme = urlText.slice('https://'.length);
  const authorityEnd = afterScheme.search(/[/?#]/);
  return authorityEnd >= 0 ? afterScheme.slice(0, authorityEnd) : afterScheme;
}

export function normalizeSubscriptionUrl(raw: string): string | null {
  if (!raw || hasControlCharacters(raw)) return null;
  const hashIndex = raw.indexOf('#');
  const stripped = hashIndex >= 0 ? raw.slice(0, hashIndex) : raw;
  if (!stripped || stripped !== stripped.trim()) return null;
  if (textEncoder.encode(stripped).byteLength > SUBSCRIPTION_URL_MAX_LENGTH) return null;
  // Reject missing authority (https:///path), userinfo (https://@host), and backslashes to match Go url.Parse.
  const authority = extractHttpsAuthority(stripped);
  if (!authority || authority.includes('@') || authority.includes('\\')) return null;
  try {
    const url = new URL(stripped);
    if (url.protocol !== 'https:' || !url.hostname) return null;
    if (url.username !== '' || url.password !== '' || url.hash !== '') return null;
    return stripped;
  } catch {
    return null;
  }
}

export function parseNullableSubscriptionUrl(value: unknown): string | null {
  if (value === null) return null;
  if (typeof value !== 'string') throw new HttpError(400, 'invalid subscription url');
  const trimmed = value.trim();
  if (!trimmed) return null;
  const normalized = normalizeSubscriptionUrl(trimmed);
  if (!normalized) throw new HttpError(400, 'invalid subscription url');
  return normalized;
}

export function normalizeStoredSubscriptionUrl(value: unknown): string | undefined {
  const text = cleanOptional(value);
  if (!text) return undefined;
  return normalizeSubscriptionUrl(text) ?? undefined;
}

export function toTrafficDateKey(date: Date): string {
  return new Date(date.getTime() + TRAFFIC_TIME_ZONE_OFFSET_MS).toISOString().slice(0, 10);
}

export function monthKeyFromIndex(index: number): string {
  const year = Math.floor(index / 12);
  const month = index - year * 12 + 1;
  return `${String(year).padStart(4, '0')}-${String(month).padStart(2, '0')}`;
}
