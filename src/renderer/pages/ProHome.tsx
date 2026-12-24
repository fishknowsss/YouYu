import { DesktopMaterial } from '../desktop/Material';
import { useEffect, useId, useMemo, useRef, useState } from 'react';
import type { ActiveConnection, AppSnapshot, MihomoMode } from '../../shared/ipc';
import { formatBytes } from '../desktop/updatePresentation';
import { NodeNameWithFlag } from '../components/FlagIcon';
import { HomeNetworkOverview, type RateSample, type RoutePhase } from '../components/HomeNetworkOverview';
import { PowerButton } from '../desktop/PowerButton';
import { WorkspaceHeader } from '../components/WorkspaceHeader';
import { toDiagnosticActionMessage } from '../actionMessages';
import { toVisibleDiagnosticText } from '../../shared/userFacingCopy';
import { formatSubscriptionCompactText, formatSubscriptionInfo } from '../utils/subscriptionInfo';
import type { ConnectionPhase, HomeProps } from './Home';

export type ProHomeProps = HomeProps & {
  onOpenConnections?: () => void;
};

type UtilityPopoverKind = 'connections' | 'diagnostics' | null;

const CONNECTIONS_PREVIEW_POLL_MS = 1500;
const CONNECTIONS_PREVIEW_LIMIT = 24;

const modeOptions: Array<{ key: MihomoMode; label: string }> = [
  { key: 'rule', label: '规则' },
  { key: 'global', label: '全局' },
  { key: 'direct', label: '直连' }
];

const groupLikeChainNames = new Set(['自动选择', '节点选择', '故障转移', '负载均衡', 'PROXY', 'GLOBAL', 'FINAL']);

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
  const todayUpload = props.snapshot.traffic.todayUpload;
  const todayDownload = props.snapshot.traffic.todayDownload;
  const todayTotal = todayUpload + todayDownload;
  const subscriptionSummary = useMemo(
    () => formatSubscriptionInfo(props.snapshot.subscriptionUserinfo),
    [props.snapshot.subscriptionUserinfo]
  );
  const subscriptionTone = subscriptionSummary
    ? subscriptionSummary.expired || subscriptionSummary.exhausted || (subscriptionSummary.percent ?? 0) >= 95
      ? 'danger'
      : subscriptionSummary.expiringSoon || subscriptionSummary.nearLimit
        ? 'warning'
        : undefined
    : undefined;
  const uploadShare =
    todayTotal > 0 ? Math.max(todayUpload > 0 ? 4 : 0, Math.min(96, (todayUpload / todayTotal) * 100)) : 0;
  const rateHistory = useRateHistory(props.snapshot);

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
    loading: previewLoading,
    error: previewError
  } = useConnectionsPreview(connectionsOpen, running);

  const snapshotConnectionsCount = running ? (props.snapshot.runtime?.activeConnections ?? 0) : 0;
  const displayConnectionsCount =
    connectionsOpen && running && !previewLoading && !previewError
      ? previewConnections.length
      : snapshotConnectionsCount;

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

  const visiblePreviewConnections = useMemo(() => {
    if (previewConnections.length <= 1) return previewConnections;
    return [...previewConnections]
      .sort((a, b) => b.download + b.upload - (a.download + a.upload))
      .slice(0, CONNECTIONS_PREVIEW_LIMIT);
  }, [previewConnections]);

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
            <div className="mode-strip" aria-label="代理模式">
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

        <HomeNetworkOverview snapshot={props.snapshot} phase={routePhase} rateHistory={rateHistory} />

        <section
          className={`panel runtime-panel${subscriptionSummary ? ' has-subscription' : ''}`}
          aria-label="流量与常用节点"
        >
          <div className="runtime-main-grid">
            <div className="runtime-traffic-section">
              <div className="runtime-section-head">
                <h2>流量统计</h2>
                {todayTotal > 0 && <span className="runtime-today-total">今日 {formatBytes(todayTotal)}</span>}
              </div>
              <div className="runtime-traffic-strip">
                <div className="traffic-stat is-down">
                  <span>今日下载</span>
                  <strong>{formatBytes(todayDownload)}</strong>
                </div>
                <div className="traffic-stat is-up">
                  <span>今日上传</span>
                  <strong>{formatBytes(todayUpload)}</strong>
                </div>
                <div className="traffic-stat">
                  <span>累计下载</span>
                  <strong>{formatBytes(props.snapshot.traffic.totalDownload)}</strong>
                </div>
                <div className="traffic-stat">
                  <span>累计上传</span>
                  <strong>{formatBytes(props.snapshot.traffic.totalUpload)}</strong>
                </div>
              </div>
              <div
                className={`runtime-share-bar ${todayTotal > 0 ? 'has-data' : ''}`}
                role="presentation"
                aria-hidden="true"
              >
                {todayTotal > 0 && (
                  <>
                    <span className="runtime-share-down" style={{ width: `${100 - uploadShare}%` }} />
                    <span className="runtime-share-up" style={{ width: `${uploadShare}%` }} />
                  </>
                )}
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

          {subscriptionSummary && (
            <div
              className={`runtime-subscription${subscriptionTone ? ` is-${subscriptionTone}` : ''}`}
              aria-label="订阅套餐"
            >
              <div className="runtime-subscription-head">
                <div className="runtime-subscription-left">
                  <span className="runtime-subscription-title">订阅套餐</span>
                  {subscriptionSummary.usageText && (
                    <span
                      className={`subscription-quota-inline${subscriptionTone ? ` is-${subscriptionTone}` : ''}`}
                      title={`套餐 ${formatSubscriptionCompactText(subscriptionSummary)}`}
                    >
                      {subscriptionSummary.usageText}
                    </span>
                  )}
                  {subscriptionSummary.remainingText && (
                    <span className="runtime-subscription-remaining">剩余 {subscriptionSummary.remainingText}</span>
                  )}
                </div>
                <div className="runtime-subscription-right">
                  {subscriptionSummary.percent !== undefined && (
                    <span className="runtime-subscription-percent">{subscriptionSummary.percent}%</span>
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
              {subscriptionSummary.percent !== undefined && (
                <div
                  className="runtime-subscription-track"
                  role="progressbar"
                  aria-label="订阅流量已用比例"
                  aria-valuenow={subscriptionSummary.percent}
                  aria-valuemin={0}
                  aria-valuemax={100}
                >
                  <span
                    className="runtime-subscription-fill"
                    style={{
                      width: `${Math.max(subscriptionSummary.usedBytes > 0 ? 2 : 0, subscriptionSummary.percent)}%`
                    }}
                  />
                </div>
              )}
            </div>
          )}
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
            ) : visiblePreviewConnections.length === 0 ? (
              <div className="pro-popover-empty">
                <p>暂无活动连接</p>
                <span>有网络请求经过代理时会在此实时显示</span>
              </div>
            ) : (
              <div className="pro-connections-list" role="list" aria-label="活动连接预览">
                {visiblePreviewConnections.map((conn) => {
                  const target = formatPreviewTarget(conn);
                  const ruleLabel = formatPreviewRule(conn);
                  const exit = resolvePreviewExit(conn.chains);
                  const direct = isPreviewDirect(conn);
                  return (
                    <div key={conn.id} className="pro-connection-item" role="listitem">
                      <div className="pro-connection-target">
                        <strong title={target}>{target}</strong>
                        <span className="pro-connection-rule" title={ruleLabel}>
                          {conn.process ? `${conn.process} · ${ruleLabel}` : ruleLabel}
                        </span>
                      </div>
                      <span
                        className={`pro-connection-exit${direct ? ' is-direct' : ''}`}
                        title={conn.chains?.join(' → ') || exit}
                      >
                        <NodeNameWithFlag name={exit} size="sm" />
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

function useConnectionsPreview(open: boolean, running: boolean) {
  const [connections, setConnections] = useState<ActiveConnection[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    if (!open || !running) {
      setLoading(false);
      setError('');
      if (!running) setConnections([]);
      return;
    }

    let active = true;
    let timer: number | undefined;
    let inFlight = false;

    const clearTimer = () => {
      if (timer !== undefined) {
        window.clearTimeout(timer);
        timer = undefined;
      }
    };

    const scheduleNext = () => {
      clearTimer();
      if (!active || document.hidden) return;
      timer = window.setTimeout(() => {
        timer = undefined;
        void fetchOnce();
      }, CONNECTIONS_PREVIEW_POLL_MS);
    };

    const fetchOnce = async () => {
      if (!active || inFlight) return;
      const api = window.youyu;
      if (!api?.getConnections) {
        setLoading(false);
        return;
      }
      inFlight = true;
      try {
        const result = await api.getConnections();
        if (!active) return;
        setConnections(Array.isArray(result?.connections) ? result.connections : []);
        setError('');
      } catch (err) {
        if (!active) return;
        setError(err instanceof Error && err.message ? err.message : '连接列表获取失败');
      } finally {
        inFlight = false;
        if (active) {
          setLoading(false);
          if (!document.hidden) scheduleNext();
        }
      }
    };

    const handleVisibility = () => {
      if (document.hidden) {
        clearTimer();
      } else {
        void fetchOnce();
      }
    };

    setLoading(true);
    document.addEventListener('visibilitychange', handleVisibility);
    if (!document.hidden) void fetchOnce();

    return () => {
      active = false;
      clearTimer();
      document.removeEventListener('visibilitychange', handleVisibility);
    };
  }, [open, running]);

  return { connections, loading, error };
}

function useRateHistory(snapshot: AppSnapshot): RateSample[] {
  const running = snapshot.status === 'running';
  const down = Math.max(0, snapshot.runtime?.downloadPerSecond ?? 0);
  const up = Math.max(0, snapshot.runtime?.uploadPerSecond ?? 0);
  const downTotal = snapshot.runtime?.downloadTotal ?? 0;
  const upTotal = snapshot.runtime?.uploadTotal ?? 0;
  const [history, setHistory] = useState<RateSample[]>(() => (running && (down > 0 || up > 0) ? [{ down, up }] : []));

  useEffect(() => {
    if (!running) {
      setHistory((prev) => (prev.length === 0 ? prev : []));
      return;
    }
    setHistory((prev) => {
      if (prev.length === 0 && down === 0 && up === 0) return prev;
      return [...prev.slice(-59), { down, up }];
    });
  }, [running, down, up, downTotal, upTotal]);

  return history;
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
  if (status === 'failed') return '异常';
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

function formatPreviewTarget(conn: Pick<ActiveConnection, 'host' | 'destinationIP' | 'destinationPort'>): string {
  const host = conn.host.trim() || conn.destinationIP?.trim() || '未知目标';
  return conn.destinationPort ? `${host}:${conn.destinationPort}` : host;
}

function formatPreviewRule(conn: Pick<ActiveConnection, 'rule' | 'rulePayload'>): string {
  const rule = conn.rule.trim();
  const payload = conn.rulePayload?.trim();
  if (!rule) return '—';
  return payload ? `${rule} · ${payload}` : rule;
}

function isPreviewDirect(conn: Pick<ActiveConnection, 'chains' | 'rule'>): boolean {
  if (!conn.chains || conn.chains.length === 0) {
    return conn.rule.trim().toUpperCase() === 'DIRECT';
  }
  return conn.chains.some((item) => /^(DIRECT|直连)$/i.test(item.trim()));
}

function resolvePreviewExit(chains: string[]): string {
  const clean = (chains ?? []).map((item) => item.trim()).filter(Boolean);
  if (clean.length === 0) return 'DIRECT';
  if (clean.length === 1) return clean[0];
  const firstIsGroup = groupLikeChainNames.has(clean[0]);
  const lastIsGroup = groupLikeChainNames.has(clean[clean.length - 1]);
  if (firstIsGroup && !lastIsGroup) return clean[clean.length - 1];
  return clean[0];
}
