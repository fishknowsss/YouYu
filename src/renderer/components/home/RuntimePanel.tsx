import { useEffect, useMemo, useState } from 'react';
import type { AppSnapshot } from '../../../shared/ipc';
import { getActiveSubscription } from '../../../shared/subscription';
import { isStrategyGroupNode } from '../../desktop/NodeControls';
import { formatBytes } from '../../desktop/updatePresentation';
import { formatSubscriptionInfo } from '../../utils/subscriptionInfo';
import { SegmentedControl } from '../../desktop/SettingsControls';
import { NodeNameWithFlag } from '../FlagIcon';

type SubscriptionFallbackInput = Pick<
  AppSnapshot,
  'subscriptions' | 'activeSubscriptionId' | 'nodes' | 'subscriptionUrl' | 'favoriteNodes'
>;

function summarizeSubscriptionFallback(snapshot: SubscriptionFallbackInput) {
  const nodes = snapshot.nodes ?? [];
  const favoriteNodes = snapshot.favoriteNodes ?? [];
  const subscriptionUrl = snapshot.subscriptionUrl ?? '';
  const activeProfile = getActiveSubscription(snapshot);
  const selectableNodes = nodes.filter((node) => !isStrategyGroupNode(node));
  const nodeCount = selectableNodes.length > 0 ? selectableNodes.length : (activeProfile?.nodeCount ?? 0);
  const hasUrl = Boolean(subscriptionUrl.trim());
  const hasSource = Boolean(activeProfile || hasUrl);

  let sourceLabel = '未配置订阅';
  if (activeProfile) {
    sourceLabel = activeProfile.name;
  } else if (subscriptionUrl.trim()) {
    sourceLabel = '当前订阅';
  }

  let statusLabel = '未配置';
  let detailText = '尚未添加订阅，前往设置添加订阅链接或手动节点';
  if (activeProfile?.kind === 'manual') {
    statusLabel = '手动节点';
    detailText = '使用自定义节点列表，无远程套餐流量信息';
  } else if (hasSource) {
    statusLabel = '无流量配额';
    detailText = '当前订阅未提供套餐配额，代理连接与节点切换不受影响';
  }

  const metaParts: string[] = [];
  if (nodeCount > 0) metaParts.push(`共 ${nodeCount} 个节点`);
  if (favoriteNodes.length > 0) metaParts.push(`收藏 ${favoriteNodes.length}`);
  const metaText = metaParts.length > 0 ? metaParts.join('，') : hasSource ? '待刷新节点' : '暂无节点';

  return { hasSource, sourceLabel, statusLabel, detailText, metaText };
}

function formatDuration(durationMs: number): string {
  const totalMinutes = Math.max(0, Math.round(durationMs / 60000));
  const hours = Math.floor(totalMinutes / 60);
  const minutes = totalMinutes % 60;
  if (hours > 0 && minutes > 0) return `${hours}小时${minutes}分`;
  if (hours > 0) return `${hours}小时`;
  if (minutes > 0) return `${minutes}分钟`;
  return '不足1分钟';
}

function TrafficRing({
  scopeLabel,
  download,
  upload
}: {
  scopeLabel: '今日' | '累计';
  download: number;
  upload: number;
}) {
  const down = Number.isFinite(download) && download > 0 ? download : 0;
  const up = Number.isFinite(upload) && upload > 0 ? upload : 0;
  const total = down + up;
  const rounded = total ? Math.round((down / total) * 100) : 0;
  const perimeter = Math.PI * 54;
  function segment(direction: 'down' | 'up', bytes: number) {
    if (!bytes) return null;
    const length = (bytes / total) * perimeter;
    return (
      <circle
        className={`traffic-viz-${direction}`}
        cx="32"
        cy="32"
        r="27"
        strokeDasharray={`${length} ${perimeter}`}
        transform={direction === 'up' ? 'translate(0 64) scale(1 -1)' : undefined}
      />
    );
  }
  function ratio(value: number, bytes: number, other: number) {
    if (!total) return '—';
    if (value === 0 && bytes) return '<1%';
    if (value === 100 && other) return '>99%';
    return value + '%';
  }
  const downShare = ratio(rounded, down, up);
  const upShare = ratio(100 - rounded, up, down);
  const totalText = formatBytes(total);
  const downText = formatBytes(down);
  const upText = formatBytes(up);
  return (
    <div
      className="traffic-viz-row"
      data-traffic-scope={scopeLabel}
      role="group"
      aria-label={
        total
          ? `${scopeLabel}流量 ${totalText}，下载 ${downText}（${downShare}），上传 ${upText}（${upShare}）`
          : `${scopeLabel}暂无流量`
      }
    >
      <div className="traffic-ring">
        <svg viewBox="0 0 64 64" aria-hidden="true" fill="none" strokeWidth="6">
          <circle className="traffic-viz-track" cx="32" cy="32" r="27" />
          {segment('down', down)}
          {segment('up', up)}
          {Math.min(up, down) > total * 0.025 && (
            <g transform="translate(32 32)" stroke="var(--panel)" strokeWidth="2">
              <path d="M24 0h7" />
              <path d="M24 0h7" transform={`rotate(${(360 * down) / total})`} />
            </g>
          )}
        </svg>
        <span>{scopeLabel}</span>
      </div>
      <div className="traffic-readings">
        <strong>{totalText}</strong>
        <span className="traffic-viz-value is-down">
          <span>↓</span> {downText}
        </span>
        <span className="traffic-viz-ratio">{downShare}</span>
        <span className="traffic-viz-value is-up">
          <span>↑</span> {upText}
        </span>
        <span className="traffic-viz-ratio">{upShare}</span>
      </div>
    </div>
  );
}

export function RuntimePanel({
  snapshot,
  all = false,
  onAll,
  onOpenUsage
}: {
  snapshot: AppSnapshot;
  all?: boolean;
  onAll?: (all: boolean) => void;
  onOpenUsage?: () => void;
}) {
  const scoped = !all && snapshot.subscriptionTraffic ? snapshot.subscriptionTraffic : snapshot.traffic;
  const traffic = scoped.proxy ?? scoped;
  const mostUsedNode = scoped.nodeUsage.mostUsed;
  const longestUsedNode = scoped.nodeUsage.longestUsed;
  const { todayUpload, todayDownload, totalUpload, totalDownload } = traffic;
  const [now, setNow] = useState(Date.now);
  const subscriptionSummary = useMemo(
    () => formatSubscriptionInfo(snapshot.subscriptionUserinfo, now, snapshot.subscriptionPace),
    [snapshot.subscriptionUserinfo, now, snapshot.subscriptionPace]
  );
  const nextChange = subscriptionSummary?.nextChangeAt;
  useEffect(() => {
    if (!nextChange) return;
    const update = () => setNow(Date.now());
    const timer = window.setTimeout(update, Math.max(0, nextChange - Date.now()));
    document.addEventListener('visibilitychange', update);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener('visibilitychange', update);
    };
  }, [nextChange]);
  const { subscriptions, activeSubscriptionId, nodes, subscriptionUrl, favoriteNodes } = snapshot;
  const subscriptionFallback = useMemo(
    () =>
      summarizeSubscriptionFallback({
        subscriptions,
        activeSubscriptionId,
        nodes,
        subscriptionUrl,
        favoriteNodes
      }),
    [subscriptions, activeSubscriptionId, nodes, subscriptionUrl, favoriteNodes]
  );
  const quotaTone = subscriptionSummary?.budget.quotaTone;

  return (
    <section
      className={`panel runtime-panel${subscriptionSummary ? ' has-subscription' : ' is-subscription-summary'}`}
      aria-label="流量与常用节点"
    >
      <div className="runtime-main-grid">
        <div className="runtime-traffic-section">
          <div className="runtime-section-head">
            <h2>
              {!snapshot.activeSubscriptionId && !scoped.proxy && scoped.totalUpload + scoped.totalDownload > 0
                ? '本机汇总'
                : '流量统计'}
            </h2>
            {snapshot.subscriptionTraffic && (
              <SegmentedControl
                className="usage-scope"
                label="流量和节点统计范围，累计跨套餐周期"
                value={all ? 'all' : 'current'}
                options={[
                  { value: 'current', label: '本订阅', title: '本订阅在本机的代理流量，跨套餐周期' },
                  { value: 'all', label: '全部', title: '本机所有订阅的代理流量，跨套餐周期' }
                ]}
                onChange={(value) => onAll?.(value === 'all')}
              />
            )}
          </div>
          <div className="traffic-viz-rows">
            <TrafficRing scopeLabel="今日" download={todayDownload} upload={todayUpload} />
            <TrafficRing scopeLabel="累计" download={totalDownload} upload={totalUpload} />
          </div>
          <div
            className="traffic-average"
            title="按北京时间统计，最多取昨天及之前的 7 天。记录不足 7 天时，从首个记录日算起，期间没有流量的日期按零计算。"
          >
            {traffic.averageDays ? (
              <>
                <span>过去 {traffic.averageDays} 天日均</span>
                <span>
                  <i className="traffic-viz-swatch" />
                  下载 <b>{formatBytes(traffic.averageDownload ?? 0)}</b>
                </span>
                <span>
                  <i className="traffic-viz-swatch" />
                  上传 <b>{formatBytes(traffic.averageUpload ?? 0)}</b>
                </span>
              </>
            ) : (
              <span>有完整一天的记录后显示日均用量</span>
            )}
            <button type="button" aria-label="查看流量明细" onClick={onOpenUsage}>
              明细{' '}
              <svg aria-hidden="true" width="12" height="12" viewBox="0 0 12 12">
                <path
                  d="m4 2 4 4-4 4"
                  stroke="currentColor"
                  strokeWidth="1.5"
                  fill="none"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              </svg>
            </button>
          </div>
        </div>

        <div className="runtime-nodes-section">
          <div className="runtime-section-head">
            <h2>节点使用</h2>
          </div>
          <div className="runtime-nodes-list">
            <div className="node-usage-row">
              <span className="node-usage-label">最常</span>
              <div className="node-usage-name">
                {mostUsedNode ? (
                  <NodeNameWithFlag name={mostUsedNode.name} size="sm" />
                ) : (
                  <span className="node-usage-empty">暂无</span>
                )}
              </div>
              <span className="node-usage-meta">
                {mostUsedNode ? formatBytes(mostUsedNode.upload + mostUsedNode.download) : '—'}
              </span>
            </div>
            <div className="node-usage-row">
              <span className="node-usage-label">最长</span>
              <div className="node-usage-name">
                {longestUsedNode ? (
                  <NodeNameWithFlag name={longestUsedNode.name} size="sm" />
                ) : (
                  <span className="node-usage-empty">暂无</span>
                )}
              </div>
              <span className="node-usage-meta">
                {longestUsedNode ? formatDuration(longestUsedNode.durationMs) : '—'}
              </span>
            </div>
          </div>
        </div>
      </div>

      <div
        className={`runtime-subscription${subscriptionSummary ? '' : ' is-summary'}`}
        data-subscription-state={subscriptionSummary ? 'quota' : 'summary'}
        data-budget-tone={quotaTone}
        aria-label="订阅套餐"
      >
        {subscriptionSummary ? (
          <>
            <div className="runtime-subscription-head">
              <div className="runtime-subscription-left">
                <span className="runtime-subscription-title">订阅套餐</span>
                <span
                  className={`runtime-subscription-status is-${subscriptionSummary.budget.tone}`}
                  data-budget-tone={subscriptionSummary.budget.tone}
                  title={subscriptionSummary.budget.explanation}
                >
                  {subscriptionSummary.budget.statusLabel}
                </span>
                {subscriptionSummary.remainingQuotaText ? (
                  <span
                    className="subscription-quota-inline"
                    title={
                      subscriptionSummary.usageText
                        ? `剩余 ${subscriptionSummary.remainingQuotaText}，已用 ${subscriptionSummary.usageText}`
                        : `剩余 ${subscriptionSummary.remainingQuotaText}`
                    }
                  >
                    剩余 {subscriptionSummary.remainingQuotaText}
                  </span>
                ) : (
                  <span className="runtime-subscription-source">
                    {subscriptionFallback.hasSource ? subscriptionFallback.sourceLabel : '按期订阅'}
                  </span>
                )}
              </div>
              <div className="runtime-subscription-right">
                {subscriptionSummary.budget.dailyAllowanceText &&
                  !subscriptionSummary.expired &&
                  !subscriptionSummary.exhausted && (
                    <span className="runtime-subscription-daily">
                      剩余日均可用 {subscriptionSummary.budget.dailyAllowanceText.replace(/([KMGT]?B)$/, ' $1')}
                    </span>
                  )}
                {subscriptionSummary.remainingPercent !== undefined && (
                  <span className="runtime-subscription-percent">剩余 {subscriptionSummary.budget.percentText}</span>
                )}
                {subscriptionSummary.expireText && (
                  <span
                    className={`runtime-subscription-expire${subscriptionSummary.expired ? ' is-danger' : subscriptionSummary.expiringSoon ? ' is-warning' : ''}`}
                  >
                    {subscriptionSummary.expireText}
                  </span>
                )}
              </div>
            </div>
            <div className="runtime-subscription-foot">
              {subscriptionSummary.remainingPercent !== undefined ? (
                <progress
                  className="runtime-subscription-progress"
                  max={100}
                  value={subscriptionSummary.remainingPercent}
                  aria-label="订阅剩余流量比例"
                  aria-valuetext={`剩余 ${subscriptionSummary.remainingQuotaText ?? ''}（${subscriptionSummary.budget.percentText}）`}
                />
              ) : (
                <p className="runtime-subscription-summary-line">未提供流量配额，{subscriptionFallback.metaText}</p>
              )}
            </div>
          </>
        ) : (
          <>
            <div className="runtime-subscription-head">
              <div className="runtime-subscription-left">
                <span className="runtime-subscription-title">订阅套餐</span>
                <span className="runtime-subscription-status is-neutral">{subscriptionFallback.statusLabel}</span>
                {subscriptionFallback.hasSource && (
                  <span className="runtime-subscription-source" title={subscriptionFallback.sourceLabel}>
                    {subscriptionFallback.sourceLabel}
                  </span>
                )}
              </div>
              <div className="runtime-subscription-right">
                <span className="runtime-subscription-meta">{subscriptionFallback.metaText}</span>
              </div>
            </div>
            <div className="runtime-subscription-foot">
              <p className="runtime-subscription-summary-line">{subscriptionFallback.detailText}</p>
            </div>
          </>
        )}
      </div>
    </section>
  );
}
