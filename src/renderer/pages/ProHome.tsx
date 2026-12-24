import {
  formatConnectionTarget,
  formatConnectionRule,
  isDirectConnection,
  resolveConnectionExit
} from '../utils/connection';
import { isStrategyGroupNode } from '../desktop/NodeControls';
import { getActiveSubscription } from '../../shared/subscription';
import { DesktopMaterial } from '../desktop/Material';
import { useEffect, useId, useMemo, useRef, useState } from 'react';
import type { ActiveConnection, AppSnapshot, MihomoMode } from '../../shared/ipc';
import { formatBytes } from '../desktop/updatePresentation';
import { NodeNameWithFlag } from '../components/FlagIcon';
import { HomeNetworkOverview, type RoutePhase } from '../components/HomeNetworkOverview';
import { PowerButton } from '../desktop/PowerButton';
import { WorkspaceHeader } from '../components/WorkspaceHeader';
import { toDiagnosticActionMessage } from '../actionMessages';
import { toVisibleDiagnosticText } from '../../shared/userFacingCopy';
import { formatSubscriptionInfo } from '../utils/subscriptionInfo';
import type { ConnectionPhase, HomeProps } from './Home';

export type ProHomeProps = HomeProps & {
  onOpenConnections?: () => void;
};

type UtilityPopoverKind = 'connections' | 'diagnostics' | null;

const CONNECTIONS_PREVIEW_POLL_MS = 1500;

const modeOptions: Array<{ key: MihomoMode; label: string }> = [
  { key: 'rule', label: '规则' },
  { key: 'global', label: '全局' },
  { key: 'direct', label: '直连' }
];

type SubscriptionFallbackInput = Pick<
  AppSnapshot,
  | 'subscriptions'
  | 'activeSubscriptionId'
  | 'nodes'
  | 'subscriptionUrl'
  | 'remoteSubscriptionUrl'
  | 'cloudEnabled'
  | 'favoriteNodes'
>;

function summarizeSubscriptionFallback(snapshot: SubscriptionFallbackInput) {
  const nodes = snapshot.nodes ?? [];
  const favoriteNodes = snapshot.favoriteNodes ?? [];
  const subscriptionUrl = snapshot.subscriptionUrl ?? '';
  const activeProfile = getActiveSubscription(snapshot);
  const selectableNodes = nodes.filter((node) => !isStrategyGroupNode(node));
  const nodeCount = selectableNodes.length > 0 ? selectableNodes.length : (activeProfile?.nodeCount ?? 0);
  const hasUrl = Boolean(subscriptionUrl.trim() || snapshot.remoteSubscriptionUrl?.trim());
  const hasSource = Boolean(activeProfile || hasUrl);

  let sourceLabel = '未配置订阅';
  if (activeProfile) {
    sourceLabel = activeProfile.name;
  } else if (snapshot.remoteSubscriptionUrl?.trim()) {
    sourceLabel = '托管订阅';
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

export function ProHome(props: ProHomeProps) {
  const popoverUid = useId().replace(/:/g, '');
  const connectionsPopoverId = `${popoverUid}-connections-popover`;
  const diagnosticsPopoverId = `${popoverUid}-diagnostics-popover`;

  const running = props.snapshot.status === 'running';
  const failed = props.snapshot.status === 'failed';
  const advancedPhase = getAdvancedConnectionPhase(props, running, failed);
  const routePhase: RoutePhase =
    running &&
    props.busy &&
    (props.operationKind === 'switch-strategy' || props.operationKind === 'switch-subscription')
      ? 'switching'
      : advancedPhase;
  const statusLabel = getStatusLabel(props.snapshot.status);
  const mostUsedNode = props.snapshot.traffic.nodeUsage.mostUsed;
  const longestUsedNode = props.snapshot.traffic.nodeUsage.longestUsed;
  const { todayUpload, todayDownload, totalUpload, totalDownload } = props.snapshot.traffic;
  const subscriptionSummary = useMemo(
    () => formatSubscriptionInfo(props.snapshot.subscriptionUserinfo),
    [props.snapshot.subscriptionUserinfo]
  );
  const {
    subscriptions,
    activeSubscriptionId,
    nodes,
    subscriptionUrl,
    remoteSubscriptionUrl,
    cloudEnabled,
    favoriteNodes
  } = props.snapshot;
  const subscriptionFallback = useMemo(
    () =>
      summarizeSubscriptionFallback({
        subscriptions,
        activeSubscriptionId,
        nodes,
        subscriptionUrl,
        remoteSubscriptionUrl,
        cloudEnabled,
        favoriteNodes
      }),
    [subscriptions, activeSubscriptionId, nodes, subscriptionUrl, remoteSubscriptionUrl, cloudEnabled, favoriteNodes]
  );
  const subscriptionTone = subscriptionSummary?.budget.tone;

  const [activePopover, setActivePopover] = useState<UtilityPopoverKind>(null);
  const utilityBarRef = useRef<HTMLDivElement>(null);
  const connectionsPopoverRef = useRef<HTMLDivElement>(null);
  const diagnosticsPopoverRef = useRef<HTMLDivElement>(null);
  const connectionsTriggerRef = useRef<HTMLButtonElement>(null);
  const diagnosticsTriggerRef = useRef<HTMLButtonElement>(null);

  const diagnosticsLogs = props.snapshot.diagnostics.logs;
  const logLines = useMemo(() => diagnosticsLogs.slice(-20).map(toVisibleDiagnosticText), [diagnosticsLogs]);
  const diagnosticsLogRef = useRef<HTMLDivElement>(null);
  const followingDiagnosticsTailRef = useRef(true);
  const [followingDiagnosticsTail, setFollowingDiagnosticsTail] = useState(true);
  const diagnosticMessage =
    props.message.text && (props.message.tone === 'error' || props.message.notice)
      ? props.message
      : props.snapshot.diagnostics.lastError
        ? toDiagnosticActionMessage(props.snapshot.diagnostics.lastError)
        : undefined;
  const errorCount = props.snapshot.diagnostics.errorCount ?? 0;
  const hasDiagnosticIssue = failed || errorCount > 0 || Boolean(diagnosticMessage);

  const connectionsOpen = activePopover === 'connections';
  const diagnosticsOpen = activePopover === 'diagnostics';

  const {
    connections: previewConnections,
    count: previewCount,
    loading: previewLoading,
    error: previewError
  } = useConnectionsPreview(connectionsOpen && running, props.snapshot);

  const snapshotConnectionsCount = running ? (props.snapshot.runtime?.activeConnections ?? 0) : 0;
  const displayConnectionsCount =
    connectionsOpen && running && !previewLoading && !previewError ? previewCount : snapshotConnectionsCount;

  useEffect(() => {
    const diagnosticsLog = diagnosticsLogRef.current;
    if (!diagnosticsLog || !followingDiagnosticsTailRef.current) return;
    diagnosticsLog.scrollTop = diagnosticsLog.scrollHeight;
  }, [diagnosticsLogs, diagnosticsOpen]);

  useEffect(() => {
    if (!activePopover) return;

    const handlePointerDown = (event: PointerEvent | MouseEvent) => {
      const target = event.target;
      if (!(target instanceof Node)) return;
      if (
        utilityBarRef.current?.contains(target) ||
        connectionsPopoverRef.current?.contains(target) ||
        diagnosticsPopoverRef.current?.contains(target)
      ) {
        return;
      }
      setActivePopover(null);
    };

    const handleKeyDown = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return;
      event.preventDefault();
      const returnTarget =
        activePopover === 'connections' ? connectionsTriggerRef.current : diagnosticsTriggerRef.current;
      setActivePopover(null);
      returnTarget?.focus();
    };

    document.addEventListener('pointerdown', handlePointerDown);
    document.addEventListener('mousedown', handlePointerDown);
    document.addEventListener('keydown', handleKeyDown);
    return () => {
      document.removeEventListener('pointerdown', handlePointerDown);
      document.removeEventListener('mousedown', handlePointerDown);
      document.removeEventListener('keydown', handleKeyDown);
    };
  }, [activePopover]);

  function closePopover(returnFocusTo: 'connections' | 'diagnostics') {
    setActivePopover(null);
    const trigger = returnFocusTo === 'connections' ? connectionsTriggerRef.current : diagnosticsTriggerRef.current;
    trigger?.focus();
  }

  function updateDiagnosticsTailState() {
    const diagnosticsLog = diagnosticsLogRef.current;
    if (!diagnosticsLog) return;
    const atBottom = diagnosticsLog.scrollHeight - diagnosticsLog.scrollTop - diagnosticsLog.clientHeight <= 16;
    followingDiagnosticsTailRef.current = atBottom;
    setFollowingDiagnosticsTail(atBottom);
  }

  function jumpToDiagnosticsTail() {
    const diagnosticsLog = diagnosticsLogRef.current;
    if (!diagnosticsLog) return;
    diagnosticsLog.scrollTop = diagnosticsLog.scrollHeight;
    followingDiagnosticsTailRef.current = true;
    setFollowingDiagnosticsTail(true);
  }

  return (
    <div className="workspace advanced-workspace">
      <WorkspaceHeader
        title="控制台"
        description="代理状态与节点"
        actions={
          <>
            <button className="secondary-button original-mode-return" onClick={() => props.onUsageModeChange('easy')}>
              返回简洁视图
            </button>
            <span
              className={`status-badge ${props.snapshot.status}`}
              role="status"
              aria-live="polite"
              aria-atomic="true"
            >
              {statusLabel}
            </span>
          </>
        }
      />

      <section
        className={`home-board advanced-board ${running ? 'is-running' : ''} ${failed ? 'is-failed' : ''}`}
        data-connection-phase={advancedPhase}
      >
        <div className="connection-card pro-control-bar" data-connection-phase={advancedPhase}>
          <DesktopMaterial kind="panel" />
          <div className="connection-identity">
            <button
              type="button"
              className="pro-node-trigger"
              title={props.snapshot.currentNode}
              aria-label={`当前节点 ${props.snapshot.currentNode}，切换节点`}
              onClick={props.onOpenNodes}
            >
              <NodeNameWithFlag
                name={props.snapshot.currentNode}
                size="md"
                className="pro-current-node-flag"
                showFallback
              />
              <svg className="pro-node-trigger-chevron" viewBox="0 0 12 12" width="12" height="12" aria-hidden="true">
                <path
                  d="M4.4 2.6L7.8 6L4.4 9.4"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.55"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              </svg>
            </button>
          </div>

          <div className="connection-actions">
            <div className="mode-strip" role="group" aria-label="代理模式">
              <DesktopMaterial kind="selection" />
              {modeOptions.map((mode) => (
                <button
                  key={mode.key}
                  type="button"
                  className={props.snapshot.mode === mode.key ? 'active' : ''}
                  aria-pressed={props.snapshot.mode === mode.key}
                  aria-disabled={props.busy || undefined}
                  onClick={() => {
                    if (!props.busy && props.snapshot.mode !== mode.key) props.onModeChange(mode.key);
                  }}
                >
                  {mode.label}
                </button>
              ))}
            </div>

            <PowerButton
              operationKind={props.operationKind}
              status={props.snapshot.status}
              busy={props.busy}
              onStart={props.onStart}
              onStop={props.onStop}
            />
          </div>
        </div>

        <HomeNetworkOverview snapshot={props.snapshot} phase={routePhase} />

        <section
          className={`panel runtime-panel${subscriptionSummary ? ' has-subscription' : ' is-subscription-summary'}`}
          aria-label="流量与常用节点"
        >
          <div className="runtime-main-grid">
            <div className="runtime-traffic-section">
              <div className="runtime-section-head">
                <h2>流量统计</h2>
                <div className="traffic-viz-legend" aria-hidden="true">
                  <span className="traffic-viz-legend-item is-down">
                    <i className="traffic-viz-swatch" />
                    下载
                  </span>
                  <span className="traffic-viz-legend-item is-up">
                    <i className="traffic-viz-swatch" />
                    上传
                  </span>
                </div>
              </div>
              <div className="traffic-viz-rows">
                <TrafficRing scopeLabel="今日" download={todayDownload} upload={todayUpload} />
                <TrafficRing scopeLabel="累计" download={totalDownload} upload={totalUpload} />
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
            className={`runtime-subscription${subscriptionTone ? ` is-${subscriptionTone}` : ' is-summary'}`}
            data-subscription-state={subscriptionSummary ? 'quota' : 'summary'}
            data-budget-tone={subscriptionTone}
            aria-label="订阅套餐"
          >
            {subscriptionSummary ? (
              <>
                <div className="runtime-subscription-head">
                  <div className="runtime-subscription-left">
                    <span className="runtime-subscription-title">订阅套餐</span>
                    <span className={`runtime-subscription-status is-${subscriptionSummary.budget.tone}`}>
                      {subscriptionSummary.budget.statusLabel}
                    </span>
                    {subscriptionSummary.remainingQuotaText ? (
                      <span
                        className={`subscription-quota-inline is-${subscriptionSummary.budget.tone}`}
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
                          日均 {subscriptionSummary.budget.dailyAllowanceText}
                        </span>
                      )}
                    {subscriptionSummary.remainingPercent !== undefined && (
                      <span className="runtime-subscription-percent">剩余 {subscriptionSummary.remainingPercent}%</span>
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
                      aria-valuetext={`剩余 ${subscriptionSummary.remainingQuotaText ?? ''}（${subscriptionSummary.remainingPercent}%），状态${subscriptionSummary.budget.statusLabel}`}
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

        <div className="panel pro-utility-bar" ref={utilityBarRef} role="toolbar" aria-label="快捷抽屉">
          <button
            ref={connectionsTriggerRef}
            type="button"
            className={`pro-utility-trigger is-connections${connectionsOpen ? ' is-active' : ''}`}
            aria-expanded={connectionsOpen}
            aria-controls={connectionsPopoverId}
            aria-haspopup="dialog"
            onClick={() => setActivePopover((prev) => (prev === 'connections' ? null : 'connections'))}
          >
            <span className="pro-utility-left">
              <svg className="pro-utility-icon" viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
                <path
                  d="M2.5 5.5h8.2m0 0L8.4 3.2m2.3 2.3L8.4 7.8M13.5 10.5H5.3m0 0l2.3-2.3m-2.3 2.3l2.3 2.3"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.45"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              </svg>
              <span className="pro-utility-title">活动连接</span>
              <span className="pro-utility-brief">{running ? `${displayConnectionsCount} 条活跃` : '未连接'}</span>
            </span>
            <span className="pro-utility-right">
              <span className={`pro-utility-count${running && displayConnectionsCount > 0 ? ' is-live' : ''}`}>
                {displayConnectionsCount}
              </span>
              <svg
                className={`pro-utility-chevron${connectionsOpen ? ' is-open' : ''}`}
                viewBox="0 0 12 12"
                width="12"
                height="12"
                aria-hidden="true"
              >
                <path
                  d="M2.6 7.6L6 4.2L9.4 7.6"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.5"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              </svg>
            </span>
          </button>

          <button
            ref={diagnosticsTriggerRef}
            type="button"
            className={`pro-utility-trigger is-diagnostics${diagnosticsOpen ? ' is-active' : ''}${hasDiagnosticIssue ? ' has-issue' : ''}`}
            aria-expanded={diagnosticsOpen}
            aria-controls={diagnosticsPopoverId}
            aria-haspopup="dialog"
            onClick={() => setActivePopover((prev) => (prev === 'diagnostics' ? null : 'diagnostics'))}
          >
            <span className="pro-utility-left">
              <svg className="pro-utility-icon" viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
                <path
                  d="M2 8.2h2.4l1.5-3.4l2.4 6.4l1.7-3.8l1.2 0.8H14"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.45"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              </svg>
              <span className="pro-utility-title">诊断</span>
              <span className={`diagnostics-brief${hasDiagnosticIssue ? ' is-issue' : ''}`}>
                {diagnosticMessage
                  ? diagnosticMessage.text
                  : errorCount > 0
                    ? `最近发现 ${errorCount} 条异常`
                    : '运行正常'}
              </span>
            </span>
            <span className="pro-utility-right">
              <span className={`diagnostic-error-count${errorCount > 0 ? ' is-issue' : ''}`}>错误 {errorCount} 条</span>
              <svg
                className={`pro-utility-chevron${diagnosticsOpen ? ' is-open' : ''}`}
                viewBox="0 0 12 12"
                width="12"
                height="12"
                aria-hidden="true"
              >
                <path
                  d="M2.6 7.6L6 4.2L9.4 7.6"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.5"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              </svg>
            </span>
          </button>
        </div>

        <div
          id={connectionsPopoverId}
          ref={connectionsPopoverRef}
          className="pro-popover-sheet pro-connections-popover"
          data-youyu-floating=""
          role="dialog"
          aria-label="活动连接"
          hidden={!connectionsOpen}
        >
          <DesktopMaterial kind="floating" />
          <div className="pro-popover-header">
            <div className="pro-popover-heading">
              <h3>活动连接</h3>
              <span className="pro-popover-meta">{running ? `${displayConnectionsCount} 条` : '代理未启动'}</span>
            </div>
            <div className="pro-popover-actions">
              {props.onOpenConnections && (
                <button
                  type="button"
                  className="secondary-button pro-popover-link"
                  onClick={() => {
                    setActivePopover(null);
                    props.onOpenConnections?.();
                  }}
                >
                  查看全部
                </button>
              )}
              <button
                type="button"
                className="pro-popover-close"
                aria-label="关闭活动连接"
                onClick={() => closePopover('connections')}
              >
                <svg viewBox="0 0 12 12" width="12" height="12" aria-hidden="true">
                  <path
                    d="M3 3l6 6M9 3L3 9"
                    fill="none"
                    stroke="currentColor"
                    strokeWidth="1.5"
                    strokeLinecap="round"
                  />
                </svg>
              </button>
            </div>
          </div>

          <div className="pro-popover-body popover-sheet-body pro-connections-body">
            {!running ? (
              <div className="pro-popover-empty">
                <p>代理未启动</p>
                <span>启动代理后可实时查看当前活动连接</span>
              </div>
            ) : previewError ? (
              <div className="pro-popover-empty is-error">
                <p>无法读取连接列表</p>
                <span>{previewError}</span>
              </div>
            ) : previewLoading && previewConnections.length === 0 ? (
              <div className="pro-popover-empty">
                <p>正在加载连接…</p>
              </div>
            ) : previewConnections.length === 0 ? (
              <div className="pro-popover-empty">
                <p>暂无活动连接</p>
                <span>有网络请求经过代理时会在此实时显示</span>
              </div>
            ) : (
              <div className="pro-connections-list" role="list" aria-label="活动连接预览">
                {previewConnections.map((conn) => {
                  const target = formatConnectionTarget(conn);
                  const ruleLabel = formatConnectionRule(conn);
                  const { exit, fullChain } = resolveConnectionExit(conn.chains);
                  const direct = isDirectConnection(conn);
                  return (
                    <div key={conn.id} className="pro-connection-item" role="listitem">
                      <div className="pro-connection-target">
                        <strong title={target}>{target}</strong>
                        <span className="pro-connection-rule" title={ruleLabel}>
                          {conn.process ? `${conn.process}  ${ruleLabel}` : ruleLabel}
                        </span>
                      </div>
                      <span className={`pro-connection-exit${direct ? ' is-direct' : ''}`} title={fullChain}>
                        <NodeNameWithFlag name={direct ? '直连' : exit} size="sm" />
                      </span>
                      <div
                        className="pro-connection-traffic"
                        title={`下载 ${formatBytes(conn.download)} / 上传 ${formatBytes(conn.upload)}`}
                      >
                        <span className="is-down">↓ {formatBytes(conn.download)}</span>
                        <span className="is-up">↑ {formatBytes(conn.upload)}</span>
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </div>
        </div>

        <div
          id={diagnosticsPopoverId}
          ref={diagnosticsPopoverRef}
          className={`pro-popover-sheet pro-diagnostics-popover${hasDiagnosticIssue ? ' has-issue' : ''}`}
          data-youyu-floating=""
          role="dialog"
          aria-label="诊断"
          hidden={!diagnosticsOpen}
        >
          <DesktopMaterial kind="floating" />
          <div className="pro-popover-header">
            <div className="pro-popover-heading">
              <h3>诊断</h3>
              <span className={`diagnostic-error-count${errorCount > 0 ? ' is-issue' : ''}`}>错误 {errorCount} 条</span>
            </div>
            <div className="pro-popover-actions">
              {diagnosticMessage?.repairable !== false && (
                <button
                  type="button"
                  className="secondary-button diagnostics-repair"
                  disabled={props.busy}
                  onClick={props.onRepair}
                >
                  一键修复
                </button>
              )}
              <button
                type="button"
                className="pro-popover-close"
                aria-label="关闭诊断"
                onClick={() => closePopover('diagnostics')}
              >
                <svg viewBox="0 0 12 12" width="12" height="12" aria-hidden="true">
                  <path
                    d="M3 3l6 6M9 3L3 9"
                    fill="none"
                    stroke="currentColor"
                    strokeWidth="1.5"
                    strokeLinecap="round"
                  />
                </svg>
              </button>
            </div>
          </div>

          <div className="pro-popover-body popover-sheet-body pro-diagnostics-body">
            {diagnosticMessage && (
              <div
                className="diagnostics-status"
                data-cloud-choice={diagnosticMessage.repairable === false || undefined}
                aria-live="polite"
              >
                <p className={diagnosticMessage.tone === 'error' ? 'diagnostics-error' : ''}>
                  {diagnosticMessage.text}
                </p>
              </div>
            )}
            <div className="diagnostics-log" ref={diagnosticsLogRef} onScroll={updateDiagnosticsTailState}>
              {logLines.length ? (
                logLines.map((line, index) => <span key={`${index}-${line}`}>{line}</span>)
              ) : (
                <span>暂无日志</span>
              )}
            </div>
            {!followingDiagnosticsTail && (
              <button type="button" className="diagnostics-tail-button" onClick={jumpToDiagnosticsTail}>
                回到底部
              </button>
            )}
          </div>
        </div>
      </section>
    </div>
  );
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

type Preview = {
  connections: ActiveConnection[];
  count: number;
  loading: boolean;
  error: string;
};

const emptyPreview: Preview = { connections: [], count: 0, loading: false, error: '' };

function useConnectionsPreview(open: boolean, snapshot: AppSnapshot) {
  const [preview, setPreview] = useState(emptyPreview);
  useEffect(() => {
    const read = window.youyu?.getConnections;
    if (!open || !read) {
      setPreview(emptyPreview);
      return;
    }

    let epoch = 0;
    let timer: number | undefined;
    const poll = async (token: number) => {
      try {
        const result = await read('preview');
        if (epoch !== token) return;
        const { connections, totalCount = connections.length } = result;
        setPreview({ connections, count: totalCount, loading: false, error: '' });
      } catch (error) {
        if (epoch !== token) return;
        setPreview({
          ...emptyPreview,
          error: error instanceof Error && error.message ? error.message : '连接列表获取失败'
        });
      }
      if (!document.hidden) timer = window.setTimeout(() => void poll(token), CONNECTIONS_PREVIEW_POLL_MS);
    };
    const refresh = () => {
      window.clearTimeout(timer);
      epoch++;
      setPreview(document.hidden ? emptyPreview : { ...emptyPreview, loading: true });
      if (!document.hidden) void poll(epoch);
    };
    refresh();
    document.addEventListener('visibilitychange', refresh);
    return () => {
      epoch++;
      window.clearTimeout(timer);
      document.removeEventListener('visibilitychange', refresh);
    };
  }, [open, snapshot.activeSubscriptionId, snapshot.subscriptionRevision, snapshot.network?.mixedPort]);
  return preview;
}

function getAdvancedConnectionPhase(props: HomeProps, running: boolean, failed: boolean): ConnectionPhase {
  if (props.busy && props.operationKind === 'start' && !running) return 'starting';
  if (props.busy && props.operationKind === 'stop' && running) return 'stopping';
  if (running) return 'running';
  if (failed) return 'failed';
  return 'stopped';
}

function getStatusLabel(status: AppSnapshot['status']): string {
  if (status === 'running') return '运行中';
  if (status === 'failed') return '待恢复网络';
  return '已停止';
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
