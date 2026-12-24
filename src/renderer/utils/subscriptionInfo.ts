import type { SubscriptionUserinfo } from '../../shared/ipc';

export type SubscriptionInfoSummary = {
  usedBytes: number;
  totalBytes?: number;
  remainingBytes?: number;
  percent?: number;
  usageText?: string;
  remainingText?: string;
  remainingDays?: number;
  expireText?: string;
  expired: boolean;
  expiringSoon: boolean;
  nearLimit: boolean;
  exhausted: boolean;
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

  let remainingBytes: number | undefined;
  let remainingText: string | undefined;
  let percent: number | undefined;
  let usageText: string | undefined;
  let nearLimit = false;
  let exhausted = false;
  if (total) {
    remainingBytes = Math.max(0, total - usedBytes);
    remainingText = formatQuotaBytes(remainingBytes);
    percent = Math.min(100, Math.max(0, Math.round((usedBytes / total) * 100)));
    usageText = `${formatQuotaBytes(usedBytes)} / ${formatQuotaBytes(total)}`;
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

  return {
    usedBytes,
    totalBytes: total,
    remainingBytes,
    percent,
    usageText,
    remainingText,
    remainingDays,
    expireText,
    expired,
    expiringSoon,
    nearLimit,
    exhausted
  };
}

export function formatSubscriptionCompactText(summary: SubscriptionInfoSummary): string {
  return [summary.usageText, summary.expireText].filter(Boolean).join(' · ');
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
