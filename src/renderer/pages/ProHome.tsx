import { DesktopMaterial } from '../desktop/Material';
import { useEffect, useMemo, useRef, useState } from 'react';
import type { AppSnapshot, MihomoMode } from '../../shared/ipc';
import { formatBytes } from '../desktop/updatePresentation';
import { DashboardPanel } from '../components/DashboardPanel';
import { HomeNetworkOverview, type RateSample, type RoutePhase } from '../components/HomeNetworkOverview';
import { PowerButton } from '../desktop/PowerButton';
import { WorkspaceHeader } from '../components/WorkspaceHeader';
import { isActionErrorMessage, isActionNoticeMessage } from '../actionMessages';
import { cloudConnectionHelp, toUserFacingDiagnostic, toVisibleDiagnosticText } from '../../shared/userFacingCopy';
import { formatSubscriptionCompactText, formatSubscriptionInfo } from '../utils/subscriptionInfo';
import type { ConnectionPhase, HomeProps } from './Home';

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

export function ProHome(props: HomeProps) {
  const running = props.snapshot.status === 'running';
  const failed = props.snapshot.status === 'failed';
  const advancedPhase = getAdvancedConnectionPhase(props, running, failed);
  const routePhase: RoutePhase =
    running && props.busy && (props.busyLabel === '选择中' || props.busyLabel === '切换中')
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
  const logLines = useMemo(() => diagnosticsLogs.slice(-7).map(toVisibleDiagnosticText), [diagnosticsLogs]);
  const diagnosticsLogRef = useRef<HTMLDivElement>(null);
  const followingDiagnosticsTailRef = useRef(true);
  const [followingDiagnosticsTail, setFollowingDiagnosticsTail] = useState(true);
  const rawDiagnosticMessage =
    isActionErrorMessage(props.message) || isActionNoticeMessage(props.message)
      ? props.message
      : props.snapshot.diagnostics.lastError;
  const diagnosticMessage = rawDiagnosticMessage
    ? isActionNoticeMessage(rawDiagnosticMessage)
      ? rawDiagnosticMessage
      : toUserFacingDiagnostic(rawDiagnosticMessage)
    : undefined;

  useEffect(() => {
    const diagnosticsLog = diagnosticsLogRef.current;
    if (!diagnosticsLog || !followingDiagnosticsTailRef.current) return;
    diagnosticsLog.scrollTop = diagnosticsLog.scrollHeight;
  }, [diagnosticsLogs]);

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

      <section className={`home-board advanced-board ${running ? 'is-running' : ''} ${failed ? 'is-failed' : ''}`}>
        <div className="connection-card">
          <DesktopMaterial kind="panel" />
          <div className="connection-identity">
            <div>
              <div className="connection-identity-head">
                <span>当前节点</span>
                <span className={`connection-phase connection-phase-${advancedPhase}`} role="status" aria-live="polite">
                  <span className="connection-phase-dot" aria-hidden="true" />
                  <span>{advancedConnectionLabels[advancedPhase]}</span>
                </span>
                {subscriptionSummary && (
                  <span
                    className={`subscription-quota-inline${subscriptionSummary.expired ? ' is-danger' : subscriptionSummary.expiringSoon || subscriptionSummary.nearLimit ? ' is-warning' : ''}`}
                    title={`套餐 ${formatSubscriptionCompactText(subscriptionSummary)}`}
                  >
                    {formatSubscriptionCompactText(subscriptionSummary)}
                  </span>
                )}
              </div>
              <h2 title={props.snapshot.currentNode}>{props.snapshot.currentNode}</h2>
            </div>
          </div>
          <div className="connection-actions">
            <NodeHealth snapshot={props.snapshot} />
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
              busyLabel={props.busyLabel}
              status={props.snapshot.status}
              busy={props.busy}
              onStart={props.onStart}
              onStop={props.onStop}
            />
          </div>
        </div>

        <section className="panel mode-panel">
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
        </section>

        <HomeNetworkOverview snapshot={props.snapshot} phase={routePhase} rateHistory={rateHistory} />

        <DashboardPanel
          className="runtime-panel"
          title="运行数据"
          meta={
            todayTotal > 0 ? <span className="runtime-today-total">今日 {formatBytes(todayTotal)}</span> : undefined
          }
        >
          <div className="runtime-metric-grid">
            <div className="runtime-traffic-row">
              <RuntimeMetric label="今日上传" value={formatBytes(todayUpload)} variant="quad" />
              <RuntimeMetric label="今日下载" value={formatBytes(todayDownload)} variant="quad" />
              <RuntimeMetric label="累计上传" value={formatBytes(props.snapshot.traffic.totalUpload)} variant="quad" />
              <RuntimeMetric
                label="累计下载"
                value={formatBytes(props.snapshot.traffic.totalDownload)}
                variant="quad"
              />
            </div>
            <div
              className={`runtime-share-bar ${todayTotal > 0 ? 'has-data' : ''}`}
              role="presentation"
              aria-hidden="true"
            >
              {todayTotal > 0 && (
                <>
                  <span className="runtime-share-up" style={{ width: `${uploadShare}%` }} />
                  <span className="runtime-share-down" style={{ width: `${100 - uploadShare}%` }} />
                </>
              )}
            </div>
            <div className="runtime-live-row">
              <RuntimeMetric
                label="实时上行"
                value={formatRate(props.snapshot.runtime?.uploadPerSecond)}
                variant="compact"
              />
              <RuntimeMetric
                label="实时下行"
                value={formatRate(props.snapshot.runtime?.downloadPerSecond)}
                variant="compact"
              />
              <RuntimeMetric
                label="活动连接"
                value={`${props.snapshot.runtime?.activeConnections ?? 0}`}
                variant="compact"
              />
            </div>
            <div className="runtime-node-row">
              <RuntimeMetric
                label="常用节点"
                value={mostUsedNode?.name ?? '暂无'}
                detail={mostUsedNode ? formatBytes(mostUsedNode.upload + mostUsedNode.download) : undefined}
                variant="node"
              />
              <RuntimeMetric
                label="最长使用"
                value={longestUsedNode?.name ?? '暂无'}
                detail={longestUsedNode ? formatDuration(longestUsedNode.durationMs) : undefined}
                variant="node"
              />
            </div>
          </div>
        </DashboardPanel>

        <DashboardPanel
          className="diagnostics-panel"
          title="诊断"
          meta={<span className="diagnostic-error-count">错误 {props.snapshot.diagnostics.errorCount ?? 0} 条</span>}
        >
          <div className="diagnostics-body">
            {diagnosticMessage && (
              <div
                className="diagnostics-status"
                data-cloud-choice={diagnosticMessage === cloudConnectionHelp || undefined}
                aria-live="polite"
              >
                <p className={isActionErrorMessage(diagnosticMessage) ? 'diagnostics-error' : ''}>
                  {diagnosticMessage}
                </p>
                {isActionErrorMessage(diagnosticMessage) && diagnosticMessage !== cloudConnectionHelp && (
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
        </DashboardPanel>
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
      return [...prev.slice(-17), { down, up }];
    });
  }, [running, down, up, downTotal, upTotal]);

  return history;
}

function RuntimeMetric({
  label,
  value,
  detail,
  variant = 'metric'
}: {
  label: string;
  value: string;
  detail?: string;
  variant?: 'metric' | 'quad' | 'compact' | 'node';
}) {
  const variantClass =
    variant === 'node'
      ? ' runtime-metric-node'
      : variant === 'compact'
        ? ' runtime-metric-compact'
        : variant === 'quad'
          ? ' runtime-metric-quad'
          : '';
  return (
    <div className={`runtime-metric${variantClass}`}>
      <span className="label">{label}</span>
      <strong title={value}>{value}</strong>
      {detail && <small>{detail}</small>}
    </div>
  );
}

function getAdvancedConnectionPhase(props: HomeProps, running: boolean, failed: boolean): ConnectionPhase {
  if (props.busy && props.busyLabel === '启动中' && !running) return 'starting';
  if (props.busy && props.busyLabel === '停止中' && running) return 'stopping';
  if (running) return 'running';
  if (failed) return 'failed';
  return 'stopped';
}

function formatRate(bytesPerSecond = 0): string {
  if (!Number.isFinite(bytesPerSecond) || bytesPerSecond <= 0) return '0B/s';
  return `${formatBytes(bytesPerSecond)}/s`;
}

function NodeHealth({ snapshot }: { snapshot: AppSnapshot }) {
  const health = snapshot.nodeHealth;
  if (snapshot.status !== 'running') {
    return (
      <div className="connection-health connection-health-single" aria-label="节点状态 未连接">
        <div className="node-health-metric node-health-summary is-muted">
          <strong>未连接</strong>
        </div>
      </div>
    );
  }
  if (health.delayStatus === 'untested' && health.availability.status === 'untested') {
    return (
      <div className="connection-health connection-health-single" aria-label="节点状态 未测">
        <div className="node-health-metric node-health-summary is-muted">
          <strong>未测</strong>
        </div>
      </div>
    );
  }
  return (
    <div className="connection-health" aria-label="节点状态">
      <div
        className={`node-health-metric ${getDelayToneClass(health.delay, health.delayStatus)}`}
        aria-label={`延迟 ${formatDelay(health)}`}
      >
        <strong>{formatDelay(health)}</strong>
      </div>
      <div
        className={`node-health-metric ${getAvailabilityToneClass(health.availability)}`}
        aria-label={`可用度 ${formatAvailability(health.availability)}`}
      >
        <strong>{formatAvailability(health.availability)}</strong>
      </div>
    </div>
  );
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

function formatDelay(health: AppSnapshot['nodeHealth']): string {
  if (health.delayStatus === 'testing') return '测试中';
  if (health.delayStatus === 'failed') return '失败';
  if (typeof health.delay === 'number') return `${health.delay} ms`;
  return '未测';
}

function formatAvailability(availability: AppSnapshot['nodeHealth']['availability']): string {
  if (availability.status === 'testing') return '测试中';
  if (availability.status === 'failed') return '失败';
  if (availability.tone === 'danger') return '不良';
  if (availability.tone === 'warning') return '一般';
  if (availability.tone === 'success') return '优秀';
  return '未测';
}

function getDelayToneClass(delay: number | undefined, status: AppSnapshot['nodeHealth']['delayStatus']): string {
  if (status === 'testing') return 'is-testing';
  if (status === 'failed') return 'is-danger';
  if (typeof delay !== 'number') return 'is-muted';
  if (delay <= 120) return 'is-success';
  if (delay <= 260) return 'is-warning';
  return 'is-danger';
}

function getAvailabilityToneClass(availability: AppSnapshot['nodeHealth']['availability']): string {
  if (availability.status === 'testing') return 'is-testing';
  if (availability.status === 'failed') return 'is-danger';
  if (availability.tone === 'success') return 'is-success';
  if (availability.tone === 'warning') return 'is-warning';
  if (availability.tone === 'danger') return 'is-danger';
  return 'is-muted';
}
