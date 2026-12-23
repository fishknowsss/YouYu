import { DesktopMaterial } from '../desktop/Material';
import { useEffect, useMemo, useRef, useState } from 'react';
import type { AppSnapshot, MihomoMode } from '../../shared/ipc';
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

const modeOptions: Array<{ key: MihomoMode; label: string }> = [
  { key: 'rule', label: '规则' },
  { key: 'global', label: '全局' },
  { key: 'direct', label: '直连' }
];

const advancedConnectionLabels: Record<ConnectionPhase, string> = {
  starting: '正在连接',
  running: '已连接',
  stopping: '正在关闭',
  stopped: '未连接',
  failed: '连接异常'
};

export function ProHome(props: ProHomeProps) {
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
  const uploadShare =
    todayTotal > 0 ? Math.max(todayUpload > 0 ? 4 : 0, Math.min(96, (todayUpload / todayTotal) * 100)) : 0;
  const rateHistory = useRateHistory(props.snapshot);
  const diagnosticsLogs = props.snapshot.diagnostics.logs;
  const logLines = useMemo(() => diagnosticsLogs.slice(-8).map(toVisibleDiagnosticText), [diagnosticsLogs]);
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
  const [manualDiagnosticsExpanded, setManualDiagnosticsExpanded] = useState<boolean | null>(null);
  const prevIssueRef = useRef(hasDiagnosticIssue);

  useEffect(() => {
    if (hasDiagnosticIssue && !prevIssueRef.current) {
      setManualDiagnosticsExpanded(true);
    }
    prevIssueRef.current = hasDiagnosticIssue;
  }, [hasDiagnosticIssue]);

  const diagnosticsExpanded = manualDiagnosticsExpanded ?? hasDiagnosticIssue;

  useEffect(() => {
    const diagnosticsLog = diagnosticsLogRef.current;
    if (!diagnosticsLog || !followingDiagnosticsTailRef.current) return;
    diagnosticsLog.scrollTop = diagnosticsLog.scrollHeight;
  }, [diagnosticsLogs, diagnosticsExpanded]);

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
        className={`home-board advanced-board ${running ? 'is-running' : ''} ${failed ? 'is-failed' : ''}${diagnosticsExpanded ? ' has-diagnostics-open' : ''}`}
      >
        <div className="connection-card pro-control-bar">
          <DesktopMaterial kind="panel" />
          <div className="connection-identity">
            <div className="pro-node-summary">
              <span className={`pro-status-dot is-${advancedPhase}`} aria-hidden="true" />
              <h2 className="pro-current-node-heading" title={props.snapshot.currentNode}>
                <NodeNameWithFlag
                  name={props.snapshot.currentNode}
                  size="md"
                  className="pro-current-node-flag"
                  showFallback
                />
              </h2>
              <span className={`connection-phase connection-phase-${advancedPhase}`} role="status" aria-live="polite">
                <span>{advancedConnectionLabels[advancedPhase]}</span>
              </span>
            </div>
          </div>

          <div className="connection-actions">
            <div className="mode-strip" aria-label="代理模式">
              <DesktopMaterial kind="selection" />
              {modeOptions.map((mode) => (
                <button
                  key={mode.key}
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

            <div className="node-mode-toggle" aria-label="节点方式">
              <DesktopMaterial kind="selection" />
              <button
                className={props.snapshot.strategy === 'manual' ? 'active' : ''}
                aria-pressed={props.snapshot.strategy === 'manual'}
                aria-disabled={props.busy || undefined}
                onClick={() => {
                  if (!props.busy) props.onOpenNodes();
                }}
              >
                手动
              </button>
              <button
                className={props.snapshot.strategy !== 'manual' ? 'active' : ''}
                aria-pressed={props.snapshot.strategy !== 'manual'}
                aria-disabled={props.busy || undefined}
                onClick={() => {
                  if (!props.busy) props.onStrategyChange('auto');
                }}
              >
                自动
              </button>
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

        <HomeNetworkOverview
          snapshot={props.snapshot}
          phase={routePhase}
          rateHistory={rateHistory}
          onOpenConnections={props.onOpenConnections}
        />

        <section className="panel runtime-panel" aria-label="流量与常用节点">
          <div className="runtime-traffic-section">
            <div className="runtime-section-head">
              <h2>流量统计</h2>
              {(subscriptionSummary || todayTotal > 0) && (
                <div className="runtime-section-meta">
                  {subscriptionSummary && (
                    <span
                      className={`subscription-quota-inline${subscriptionSummary.expired ? ' is-danger' : subscriptionSummary.expiringSoon || subscriptionSummary.nearLimit ? ' is-warning' : ''}`}
                      title={`套餐 ${formatSubscriptionCompactText(subscriptionSummary)}`}
                    >
                      {formatSubscriptionCompactText(subscriptionSummary)}
                    </span>
                  )}
                  {todayTotal > 0 && <span className="runtime-today-total">今日 {formatBytes(todayTotal)}</span>}
                </div>
              )}
            </div>
            <div className="runtime-traffic-strip">
              <div className="traffic-stat">
                <span>今日下载</span>
                <strong>{formatBytes(todayDownload)}</strong>
              </div>
              <div className="traffic-stat">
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
                <span className="node-usage-label">常用节点</span>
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
                <span className="node-usage-label">最长使用</span>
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
        </section>

        <section
          className={`panel diagnostics-panel${diagnosticsExpanded ? ' is-expanded' : ' is-collapsed'}${hasDiagnosticIssue ? ' has-issue' : ''}`}
          aria-label="诊断"
        >
          <button
            type="button"
            className="diagnostics-toggle"
            aria-expanded={diagnosticsExpanded}
            onClick={() => setManualDiagnosticsExpanded(!diagnosticsExpanded)}
          >
            <span className="diagnostics-toggle-left">
              <svg
                className={`diagnostics-chevron${diagnosticsExpanded ? ' is-open' : ''}`}
                viewBox="0 0 12 12"
                width="12"
                height="12"
                aria-hidden="true"
              >
                <path
                  d="M4.2 2.6L7.8 6l-3.6 3.4"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.5"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              </svg>
              <span className="diagnostics-title">诊断</span>
              {!(diagnosticsExpanded && diagnosticMessage) && (
                <span className={`diagnostics-brief${hasDiagnosticIssue ? ' is-issue' : ''}`}>
                  {diagnosticMessage
                    ? diagnosticMessage.text
                    : errorCount > 0
                      ? `最近发现 ${errorCount} 条异常`
                      : '运行正常'}
                </span>
              )}
            </span>
            <span className="diagnostics-toggle-right">
              <span className={`diagnostic-error-count${errorCount > 0 ? ' is-issue' : ''}`}>错误 {errorCount} 条</span>
              <span className="diagnostics-toggle-action">{diagnosticsExpanded ? '收起' : '展开'}</span>
            </span>
          </button>

          <div className="diagnostics-body" hidden={!diagnosticsExpanded}>
            {diagnosticMessage && (
              <div
                className="diagnostics-status"
                data-cloud-choice={diagnosticMessage.repairable === false || undefined}
                aria-live="polite"
              >
                <p className={diagnosticMessage.tone === 'error' ? 'diagnostics-error' : ''}>
                  {diagnosticMessage.text}
                </p>
                {diagnosticMessage.tone === 'error' && diagnosticMessage.repairable !== false && (
                  <button
                    className="secondary-button diagnostics-repair"
                    disabled={props.busy}
                    onClick={props.onRepair}
                  >
                    修复
                  </button>
                )}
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
        </section>
      </section>
    </div>
  );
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
