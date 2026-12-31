import type { SubscriptionPace, SubscriptionUserinfo } from '../../shared/ipc';

export type SubscriptionBudgetTone = 'success' | 'warning' | 'danger';

export type SubscriptionBudgetInput = {
  totalBytes?: number;
  remainingBytes?: number;
  remainingDays?: number;
  expired?: boolean;
  pace?: SubscriptionPace;
};

export type SubscriptionBudgetAssessment = {
  quotaTone?: SubscriptionBudgetTone;
  tone: SubscriptionBudgetTone | 'neutral';
  statusLabel: string;
  explanation: string;
  remainingPercent?: number;
  percentText?: string;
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
  nextChangeAt?: number;
  expired: boolean;
  expiringSoon: boolean;
  nearLimit: boolean;
  exhausted: boolean;
  budget: SubscriptionBudgetAssessment;
};

const dayMs = 24 * 60 * 60 * 1000;

export function formatQuotaBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0B';
  if (bytes < 1024) return `${Math.round(bytes)}B`;
  if (bytes < 1024 ** 2) return `${trimDecimal(bytes / 1024)}KB`;
  if (bytes < 1024 ** 3) return `${trimDecimal(bytes / 1024 ** 2)}MB`;
  if (bytes < 1024 ** 4) return `${trimDecimal(bytes / 1024 ** 3)}GB`;
  return `${trimDecimal(bytes / 1024 ** 4)}TB`;
}

export function evaluateSubscriptionBudget(input: SubscriptionBudgetInput): SubscriptionBudgetAssessment {
  const { totalBytes, remainingBytes, remainingDays, pace } = input;
  const ratio =
    totalBytes && totalBytes > 0 && remainingBytes !== undefined && Number.isFinite(remainingBytes)
      ? Math.max(0, Math.min(1, remainingBytes / totalBytes))
      : undefined;
  const remainingPercent = ratio === undefined ? undefined : ratio > 0 ? Math.max(1, Math.round(ratio * 100)) : 0;
  const quotaTone: SubscriptionBudgetTone | undefined =
    ratio === undefined ? undefined : ratio >= 0.5 ? 'success' : ratio <= 0.15 ? 'danger' : 'warning';
  let percentText = remainingPercent === undefined ? undefined : remainingPercent + '%';
  if (quotaTone === 'warning' && remainingPercent === 50) percentText = '<50%';
  if (quotaTone === 'warning' && remainingPercent === 15) percentText = '>15%';
  if (ratio && ratio < 0.01) percentText = '<1%';
  const dailyAllowanceBytes =
    ratio && remainingBytes && remainingDays && remainingDays > 0 && Number.isFinite(remainingDays)
      ? remainingBytes / remainingDays
      : undefined;
  const dailyAllowanceText = dailyAllowanceBytes ? formatQuotaBytes(dailyAllowanceBytes) : undefined;
  const base = { remainingPercent, percentText, quotaTone, dailyAllowanceBytes, dailyAllowanceText };
  if (input.expired) return { ...base, tone: 'danger', statusLabel: '已过期', explanation: '订阅已到期。' };
  if (ratio === 0) return { ...base, tone: 'danger', statusLabel: '流量耗尽', explanation: '套餐流量已用完。' };
  if (
    !dailyAllowanceBytes ||
    !pace ||
    pace.elapsedSeconds < 86400 ||
    !Number.isFinite(pace.dailyBytes) ||
    pace.dailyBytes < 0
  ) {
    return {
      ...base,
      tone: 'neutral',
      statusLabel: '待估算',
      explanation: dailyAllowanceBytes
        ? '需要同一订阅至少两次相隔 24 小时的用量记录。刷新订阅后更新。'
        : '服务商未提供完整的流量配额和到期时间。'
    };
  }
  const explanation = `截至 ${formatDateYMD(pace.observedAt * 1000)}，${trimDecimal(pace.elapsedSeconds / 86400)} 天内服务商日均扣量 ${formatQuotaBytes(pace.dailyBytes)}，到期前日均可用 ${dailyAllowanceText}。`;
  if (pace.dailyBytes >= dailyAllowanceBytes * 2)
    return { ...base, tone: 'danger', statusLabel: '预计不足', explanation };
  if (pace.dailyBytes > dailyAllowanceBytes * 1.2)
    return { ...base, tone: 'warning', statusLabel: '节奏偏快', explanation };
  return { ...base, tone: 'success', statusLabel: '余量充裕', explanation };
}

export function formatSubscriptionInfo(
  userinfo?: SubscriptionUserinfo,
  nowMs = Date.now(),
  pace?: SubscriptionPace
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
    usageText = `${formatQuotaBytes(usedBytes)} / ${totalText}`;
    remainingQuotaText = `${remainingText} / ${totalText}`;
    exhausted = usedBytes >= total;
    nearLimit = remainingRatio <= 0.15;
  }

  let remainingDays: number | undefined;
  let expireText: string | undefined;
  let nextChangeAt: number | undefined;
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
      nextChangeAt = expireMs - (remainingDays - 1) * dayMs;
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
    pace,
    expired
  });

  return {
    usedBytes,
    totalBytes: total,
    totalText,
    remainingBytes,
    percent,
    remainingPercent: budget.remainingPercent,
    remainingRatio,
    usageText,
    remainingText,
    remainingQuotaText,
    remainingDays,
    expireText,
    nextChangeAt,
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
