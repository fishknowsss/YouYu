import type { SubscriptionUserinfo } from '../../shared/ipc';

export type SubscriptionBudgetTone = 'success' | 'warning' | 'danger';

export type SubscriptionBudgetInput = {
  totalBytes?: number;
  remainingBytes?: number;
  remainingDays?: number;
  expired?: boolean;
};

export type SubscriptionBudgetAssessment = {
  tone: SubscriptionBudgetTone;
  statusLabel: string;
  remainingPercent?: number;
  inferredCycleDays?: number;
  expectedRemainingRatio?: number;
  paceRatio?: number;
  dailyAllowanceBytes?: number;
  dailyAllowanceText?: string;
};

export type SubscriptionInfoSummary = {
  usedBytes: number;
  totalBytes?: number;
  totalText?: string;
  remainingBytes?: number;
  percent?: number;
  remainingPercent?: number;
  remainingRatio?: number;
  usageText?: string;
  remainingText?: string;
  remainingQuotaText?: string;
  remainingDays?: number;
  expireText?: string;
  expired: boolean;
  expiringSoon: boolean;
  nearLimit: boolean;
  exhausted: boolean;
  budget: SubscriptionBudgetAssessment;
};

const dayMs = 24 * 60 * 60 * 1000;
const EPS = 1e-9;

export function formatQuotaBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0B';
  if (bytes < 1024) return `${Math.round(bytes)}B`;
  if (bytes < 1024 ** 2) return `${trimDecimal(bytes / 1024)}KB`;
  if (bytes < 1024 ** 3) return `${trimDecimal(bytes / 1024 ** 2)}MB`;
  if (bytes < 1024 ** 4) return `${trimDecimal(bytes / 1024 ** 3)}GB`;
  return `${trimDecimal(bytes / 1024 ** 4)}TB`;
}

export function inferSubscriptionCycleDays(remainingDays: number): number {
  if (!Number.isFinite(remainingDays) || remainingDays <= 31) return 30;
  if (remainingDays <= 92) return 90;
  if (remainingDays <= 184) return 180;
  if (remainingDays <= 366) return 365;
  return Math.ceil(remainingDays / 365) * 365;
}

export function evaluateSubscriptionBudget(input: SubscriptionBudgetInput): SubscriptionBudgetAssessment {
  const hasTotal = typeof input.totalBytes === 'number' && Number.isFinite(input.totalBytes) && input.totalBytes > 0;
  const remainingBytes = hasTotal
    ? Math.max(0, Math.min(input.totalBytes!, Number.isFinite(input.remainingBytes) ? input.remainingBytes! : 0))
    : undefined;
  const remainingRatio = hasTotal ? remainingBytes! / input.totalBytes! : undefined;
  const remainingPercent =
    remainingRatio !== undefined
      ? remainingBytes! > 0
        ? Math.min(100, Math.max(1, Math.round(remainingRatio * 100)))
        : 0
      : undefined;
  const hasValidDays =
    typeof input.remainingDays === 'number' && Number.isFinite(input.remainingDays) && input.remainingDays > 0;
  const inferredCycleDays = hasValidDays ? inferSubscriptionCycleDays(input.remainingDays!) : undefined;
  const expectedRemainingRatio =
    hasValidDays && inferredCycleDays ? Math.min(1, input.remainingDays! / inferredCycleDays) : undefined;
  const paceRatio =
    remainingRatio !== undefined && expectedRemainingRatio !== undefined && expectedRemainingRatio > 0
      ? remainingRatio / expectedRemainingRatio
      : undefined;
  const dailyAllowanceBytes =
    hasValidDays && remainingBytes !== undefined && remainingBytes > 0
      ? remainingBytes / input.remainingDays!
      : undefined;
  const dailyAllowanceText = dailyAllowanceBytes !== undefined ? formatQuotaBytes(dailyAllowanceBytes) : undefined;

  const base = {
    remainingPercent,
    inferredCycleDays,
    expectedRemainingRatio,
    paceRatio,
    dailyAllowanceBytes,
    dailyAllowanceText
  };

  if (input.expired) {
    return { ...base, tone: 'danger', statusLabel: '已过期' };
  }

  if (hasTotal && remainingBytes! <= 0) {
    return { ...base, tone: 'danger', statusLabel: '流量耗尽' };
  }

  if (hasValidDays) {
    if (remainingRatio !== undefined) {
      if (remainingRatio <= 0.1 + EPS) {
        return { ...base, tone: 'danger', statusLabel: '余量偏紧' };
      }
      if (paceRatio !== undefined && paceRatio < 0.65 - EPS) {
        return { ...base, tone: 'danger', statusLabel: '消耗过快' };
      }
      if (input.remainingDays! <= 7) {
        return { ...base, tone: 'warning', statusLabel: '临期' };
      }
      if (remainingRatio <= 0.25 + EPS) {
        return { ...base, tone: 'warning', statusLabel: '余量偏紧' };
      }
      if (paceRatio !== undefined && paceRatio < 0.9 - EPS) {
        return { ...base, tone: 'warning', statusLabel: '节奏偏快' };
      }
      return { ...base, tone: 'success', statusLabel: '充裕' };
    }
    if (input.remainingDays! <= 7) {
      return { ...base, tone: 'warning', statusLabel: '临期' };
    }
    return { ...base, tone: 'success', statusLabel: '正常' };
  }

  if (remainingRatio !== undefined) {
    if (remainingRatio <= 0.15 + EPS) {
      return { ...base, tone: 'danger', statusLabel: '余量偏紧' };
    }
    if (remainingRatio <= 0.35 + EPS) {
      return { ...base, tone: 'warning', statusLabel: '余量偏少' };
    }
    return { ...base, tone: 'success', statusLabel: '充裕' };
  }

  return { ...base, tone: 'success', statusLabel: '正常' };
}

export function formatSubscriptionInfo(
  userinfo?: SubscriptionUserinfo,
  nowMs = Date.now()
): SubscriptionInfoSummary | null {
  if (!userinfo) return null;
  const total =
    typeof userinfo.total === 'number' && Number.isFinite(userinfo.total) && userinfo.total > 0
      ? userinfo.total
      : undefined;
  const expireRaw =
    typeof userinfo.expire === 'number' && Number.isFinite(userinfo.expire) && userinfo.expire > 0
      ? userinfo.expire
      : undefined;
  if (!total && !expireRaw) return null;

  const upload =
    typeof userinfo.upload === 'number' && Number.isFinite(userinfo.upload) ? Math.max(0, userinfo.upload) : 0;
  const download =
    typeof userinfo.download === 'number' && Number.isFinite(userinfo.download) ? Math.max(0, userinfo.download) : 0;
  const usedBytes = upload + download;

  let totalText: string | undefined;
  let remainingBytes: number | undefined;
  let remainingText: string | undefined;
  let remainingQuotaText: string | undefined;
  let percent: number | undefined;
  let remainingPercent: number | undefined;
  let remainingRatio: number | undefined;
  let usageText: string | undefined;
  let nearLimit = false;
  let exhausted = false;
  if (total) {
    totalText = formatQuotaBytes(total);
    remainingBytes = Math.max(0, total - usedBytes);
    remainingText = formatQuotaBytes(remainingBytes);
    remainingRatio = Math.max(0, Math.min(1, remainingBytes / total));
    percent = Math.min(100, Math.max(0, Math.round((usedBytes / total) * 100)));
    remainingPercent = remainingBytes > 0 ? Math.min(100, Math.max(1, Math.round(remainingRatio * 100))) : 0;
    usageText = `${formatQuotaBytes(usedBytes)} / ${totalText}`;
    remainingQuotaText = `${remainingText} / ${totalText}`;
    exhausted = usedBytes >= total;
    nearLimit = percent >= 85;
  }

  let remainingDays: number | undefined;
  let expireText: string | undefined;
  let expired = false;
  let expiringSoon = false;
  if (expireRaw) {
    const expireMs = expireRaw > 1e12 ? expireRaw : expireRaw * 1000;
    const remainingMs = expireMs - nowMs;
    if (remainingMs <= 0) {
      expired = true;
      remainingDays = 0;
      expireText = '已过期';
    } else {
      remainingDays = Math.ceil(remainingMs / dayMs);
      if (remainingDays <= 7) expiringSoon = true;
      if (remainingDays <= 90) {
        expireText = `剩余 ${remainingDays} 天`;
      } else {
        expireText = `${formatDateYMD(expireMs)} 到期`;
      }
    }
  }

  const budget = evaluateSubscriptionBudget({
    totalBytes: total,
    remainingBytes,
    remainingDays,
    expired
  });

  return {
    usedBytes,
    totalBytes: total,
    totalText,
    remainingBytes,
    percent,
    remainingPercent,
    remainingRatio,
    usageText,
    remainingText,
    remainingQuotaText,
    remainingDays,
    expireText,
    expired,
    expiringSoon,
    nearLimit,
    exhausted,
    budget
  };
}

export function formatSubscriptionCompactText(summary: SubscriptionInfoSummary): string {
  return [summary.remainingQuotaText && `剩余 ${summary.remainingQuotaText}`, summary.expireText]
    .filter(Boolean)
    .join('，');
}

function trimDecimal(value: number): string {
  const fixed = value >= 100 ? value.toFixed(0) : value.toFixed(1);
  return fixed.endsWith('.0') ? fixed.slice(0, -2) : fixed;
}

function formatDateYMD(timestampMs: number): string {
  const date = new Date(timestampMs);
  const year = date.getFullYear();
  const month = String(date.getMonth() + 1).padStart(2, '0');
  const day = String(date.getDate()).padStart(2, '0');
  return `${year}-${month}-${day}`;
}
