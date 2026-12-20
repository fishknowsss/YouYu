import { DesktopMaterial } from '../desktop/Material';
import { useEffect, useMemo, useRef, useState } from 'react';
import type { AppSnapshot, MihomoMode, StrategyKey } from '../../shared/ipc';
import { formatBytes, updatePresentation } from '../desktop/updatePresentation';
import type { UsageMode } from '../components/AppShell';
import { BrandMark } from '../components/BrandMark';
import { DashboardPanel } from '../components/DashboardPanel';
import { PowerButton, powerAction } from '../desktop/PowerButton';
import { WorkspaceHeader } from '../components/WorkspaceHeader';
import { isActionErrorMessage, isActionNoticeMessage } from '../actionMessages';
import { cloudConnectionHelp, toUserFacingDiagnostic, toVisibleDiagnosticText } from '../../shared/userFacingCopy';

type HomeProps = {
  usageMode: UsageMode;
  snapshot: AppSnapshot;
  busy: boolean;
  busyLabel: string;
  message: string;
  onQuickStart: (subscriptionUrl: string) => void;
  onStart: () => void;
  onStop: () => void;
  onRepair: () => void;
  onModeChange: (mode: MihomoMode) => void;
  onStrategyChange: (strategy: StrategyKey) => void;
  onOpenNodes: () => void;
  onUsageModeChange: (mode: UsageMode) => void;
  onCheckUpdate?: () => void;
  onInstallUpdate: () => void;
};

export function Home(props: HomeProps) {
  if (props.usageMode === 'easy') {
    return <EasyHome {...props} />;
  }

  return <AdvancedHome {...props} />;
}

function EasyHome(props: HomeProps) {
  const running = props.snapshot.status === 'running';
  const failed = props.snapshot.status === 'failed';
  const starting = props.busyLabel === '启动中' && !running;
  const stopping = props.busyLabel === '停止中';
  const action = powerAction(props.snapshot.status, props.busy, props.busyLabel);
  const primaryLabel =
    action === 'cancel'
      ? '取消连接'
      : action === 'stop'
        ? '停止使用'
        : action === 'start'
          ? '一键连接'
          : props.busyLabel || '处理中';
  const connectionPhase: EasyConnectionPhase = starting
    ? 'starting'
    : stopping && running
      ? 'stopping'
      : failed
        ? 'failed'
        : running
          ? 'running'
          : 'stopped';
  const boardClassName = [
    'home-board',
    'easy-board',
    running ? 'is-running' : '',
    failed && !starting ? 'is-failed' : '',
    starting ? 'is-starting' : '',
    stopping ? 'is-stopping' : ''
  ]
    .filter(Boolean)
    .join(' ');
  const powerButtonClassName = [
    'easy-power-button',
    running ? 'running' : failed && !starting ? 'failed' : 'idle',
    starting ? 'starting' : '',
    stopping ? 'stopping' : ''
  ]
    .filter(Boolean)
    .join(' ');

  function handlePrimaryAction() {
    if (action === 'stop' || action === 'cancel') {
      props.onStop();
      return;
    }

    props.onQuickStart(props.snapshot.subscriptionUrl);
  }

  return (
    <div className="workspace easy-workspace">
      <section className={boardClassName}>
        <div className="launch-panel">
          <button
            className={powerButtonClassName}
            data-connection-phase={connectionPhase}
            disabled={!action}
            onClick={handlePrimaryAction}
            aria-label={primaryLabel}
          >
            <span className="startup-mark">
              <BrandMark size="lg" />
            </span>
          </button>
          <EasyConnectionFeedback phase={connectionPhase} />
        </div>
        <div className="easy-notice-stack">
          {isActionNoticeMessage(props.message) && (
            <aside
              className="easy-info-notice"
              data-youyu-floating=""
              role="status"
              aria-live="polite"
              aria-atomic="true"
            >
              <DesktopMaterial kind="floating" />
              <strong>{props.message}</strong>
            </aside>
          )}
          {isActionErrorMessage(props.message) && (
            <aside
              className="easy-error-notice"
              data-cloud-choice={props.message === cloudConnectionHelp || undefined}
              data-youyu-floating=""
              role="alert"
              aria-atomic="true"
            >
              <DesktopMaterial kind="floating" />
              <strong>{props.message}</strong>
              {props.message !== cloudConnectionHelp && (
                <button disabled={props.busy} onClick={props.onRepair}>
                  修复
                </button>
              )}
            </aside>
          )}
          <EasyUpdateNotice
            snapshot={props.snapshot}
            busy={props.busy}
            busyLabel={props.busyLabel}
            onCheckUpdate={props.onCheckUpdate}
            onInstallUpdate={props.onInstallUpdate}
          />
        </div>
      </section>
    </div>
  );
}

type EasyConnectionPhase = 'starting' | 'running' | 'stopping' | 'stopped' | 'failed';

const easyConnectionLabels: Record<EasyConnectionPhase, string> = {
  starting: '正在连接',
  running: '已连接',
  stopping: '正在关闭',
  stopped: '未连接',
  failed: '连接失败'
};

function EasyConnectionFeedback({ phase }: { phase: EasyConnectionPhase }) {
  return (
    <span className={`easy-connection-feedback is-${phase}`} role="status" aria-live="polite" aria-atomic="true">
      <span className="easy-connection-visual" aria-hidden="true">
        <svg viewBox="0 0 24 24" focusable="false">
          <circle className="easy-status-loader" cx="12" cy="12" r="8.5" pathLength="100" />
          <path className="easy-status-check" d="m5.5 12.5 4.25 4.25L18.5 7.5" pathLength="1" />
          <g className="easy-status-power">
            <path d="M12 2.75v8.5" />
            <path d="M6.4 6.7a8 8 0 1 0 11.2 0" pathLength="1" />
          </g>
          <g className="easy-status-off">
            <path d="M12 2.75v8.5" />
            <path d="M6.4 6.7a8 8 0 1 0 11.2 0" />
          </g>
          <path className="easy-status-failure" d="m7 7 10 10M17 7 7 17" pathLength="1" />
        </svg>
      </span>
      <span className="easy-connection-announcement">{easyConnectionLabels[phase]}</span>
    </span>
  );
}

function EasyUpdateNotice({
  snapshot,
  busy,
  busyLabel,
  onCheckUpdate,
  onInstallUpdate
}: {
  snapshot: AppSnapshot;
  busy: boolean;
  busyLabel: string;
  onCheckUpdate?: () => void;
  onInstallUpdate: () => void;
}) {
  const { visible, active, ready, failed, installing, downloading, verifying, progress, label, text, transfer } =
    updatePresentation(snapshot.update, busy, busyLabel);
  if (!visible) return null;
  const noticeClass = installing
    ? 'is-installing'
    : downloading
      ? 'is-downloading'
      : active
        ? 'is-checking'
        : ready
          ? 'is-ready'
          : 'is-failed';

  return (
    <aside
      className={`easy-update-notice ${noticeClass}`}
      role="status"
      aria-live="polite"
      aria-atomic="true"
      aria-busy={active}
      data-youyu-floating=""
    >
      <DesktopMaterial kind="floating" />
      <div className="easy-update-copy">
        <span>软件更新</span>
        <strong>{text}</strong>
      </div>
      {downloading && (
        <>
          <div className={`easy-update-progress ${verifying ? 'is-verifying' : ''}`} aria-hidden="true">
            <span style={{ width: `${progress}%` }} />
          </div>
          <span className="easy-update-transfer">{transfer}</span>
        </>
      )}
      <div className="easy-update-action">
        {active && <span className="update-activity-spinner" aria-hidden="true" />}
        {failed && !active ? (
          <button className="wide-button" disabled={busy || !onCheckUpdate} onClick={onCheckUpdate}>
            重新检查
          </button>
        ) : ready ? (
          <button className="wide-button" disabled={busy} onClick={onInstallUpdate}>
            安装
          </button>
        ) : (
          <span className="easy-update-state">{installing ? '即将重启' : label}</span>
        )}
      </div>
    </aside>
  );
}

function AdvancedHome(props: HomeProps) {
  const running = props.snapshot.status === 'running';
  const failed = props.snapshot.status === 'failed';
  const advancedPhase = getAdvancedConnectionPhase(props, running, failed);
  const statusLabel = getStatusLabel(props.snapshot.status);
  const mostUsedNode = props.snapshot.traffic.nodeUsage.mostUsed;
  const longestUsedNode = props.snapshot.traffic.nodeUsage.longestUsed;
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
              <span>当前节点</span>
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
            <div className={`connection-phase connection-phase-${advancedPhase}`} role="status" aria-live="polite">
              <span className="connection-phase-dot" aria-hidden="true" />
              <span>{advancedConnectionLabels[advancedPhase]}</span>
            </div>
          </div>
        </div>

        <HomeNetworkOverview snapshot={props.snapshot} />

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

        <DashboardPanel className="runtime-panel" title="运行数据">
          <div className="runtime-metric-grid">
            <RuntimeMetric label="今日上传" value={formatBytes(props.snapshot.traffic.todayUpload)} />
            <RuntimeMetric label="今日下载" value={formatBytes(props.snapshot.traffic.todayDownload)} />
            <RuntimeMetric label="累计上传" value={formatBytes(props.snapshot.traffic.totalUpload)} />
            <RuntimeMetric label="累计下载" value={formatBytes(props.snapshot.traffic.totalDownload)} />
            <RuntimeMetric label="上行" value={formatRate(props.snapshot.runtime?.uploadPerSecond)} variant="compact" />
            <RuntimeMetric
              label="下行"
              value={formatRate(props.snapshot.runtime?.downloadPerSecond)}
              variant="compact"
            />
            <RuntimeMetric
              label="活动连接"
              value={`${props.snapshot.runtime?.activeConnections ?? 0}`}
              variant="compact"
            />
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

function RuntimeMetric({
  label,
  value,
  detail,
  variant = 'metric'
}: {
  label: string;
  value: string;
  detail?: string;
  variant?: 'metric' | 'compact' | 'node';
}) {
  const variantClass =
    variant === 'node' ? ' runtime-metric-node' : variant === 'compact' ? ' runtime-metric-compact' : '';
  return (
    <div className={`runtime-metric${variantClass}`}>
      <span className="label">{label}</span>
      <strong title={value}>{value}</strong>
      {detail && <small>{detail}</small>}
    </div>
  );
}

const advancedConnectionLabels: Record<EasyConnectionPhase, string> = {
  starting: '正在连接',
  running: '已连接',
  stopping: '正在关闭',
  stopped: '未连接',
  failed: '连接异常'
};

function getAdvancedConnectionPhase(props: HomeProps, running: boolean, failed: boolean): EasyConnectionPhase {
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

function HomeNetworkOverview({ snapshot }: { snapshot: AppSnapshot }) {
  const running = snapshot.status === 'running';
  const network = snapshot.network;
  const routeLabel = network?.region || network?.colo || (running ? '当前节点' : '等待连接');
  const status = running ? 'running' : snapshot.status === 'failed' ? 'failed' : 'idle';
  return (
    <section className="home-overview-grid" aria-label="网络概览">
      <div className={`route-map-panel is-${status}`}>
        <div className="route-map-heading">
          <div>
            <span className="panel-kicker">连接路径</span>
            <strong>{running ? '本地 → 代理节点' : '连接后显示线路'}</strong>
          </div>
          <span className="route-map-node">{snapshot.currentNode}</span>
        </div>
        <svg className="route-map" viewBox="0 0 520 210" role="img" aria-label={`本地到${routeLabel}的代理路径`}>
          <path
            className="route-map-land"
            d="M34 78 63 54l45 8 31 29-18 22-35-4-18 28-31-14zm148-31 39-17 43 13 13 32-25 16-5 29-42-5-14-32zm160 48 29-20 56 9 50 27-23 17-37-3-17 28-42-14z"
          />
          <path className="route-map-line" d="M104 112 C185 42 297 46 414 106" pathLength="1" />
          <circle className="route-map-pulse" cx="104" cy="112" r="8" />
          <circle className="route-map-pulse route-map-pulse-proxy" cx="414" cy="106" r="8" />
          <circle className="route-map-point" cx="104" cy="112" r="4" />
          <circle className="route-map-point route-map-point-proxy" cx="414" cy="106" r="4" />
          <text x="104" y="145" textAnchor="middle">
            本地
          </text>
          <text x="414" y="139" textAnchor="middle">
            {routeLabel}
          </text>
        </svg>
        <div className="route-map-footer">
          <span>
            <i className="connection-phase-dot" aria-hidden="true" />
            {running ? '线路正常' : snapshot.status === 'failed' ? '连接失败' : '未连接'}
          </span>
          <span>
            {formatRate(snapshot.runtime?.downloadPerSecond)} ↓ · {formatRate(snapshot.runtime?.uploadPerSecond)} ↑
          </span>
        </div>
      </div>
      <div className="network-info-panel">
        <div className="network-info-heading">
          <span className="panel-kicker">网络信息</span>
          <span>{running ? '实时' : '连接后更新'}</span>
        </div>
        <div className="network-info-list">
          <NetworkInfoItem label="出口 IP" value={network?.publicIP || '连接后检测'} />
          <NetworkInfoItem label="区域" value={network?.region || network?.colo || '等待线路信息'} />
          <NetworkInfoItem label="DNS" value={network?.dnsEndpoint || network?.dnsMode || '系统 DNS'} />
        </div>
      </div>
    </section>
  );
}

function NetworkInfoItem({ label, value }: { label: string; value: string }) {
  return (
    <div className="network-info-item">
      <span>{label}</span>
      <strong title={value}>{value}</strong>
    </div>
  );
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

const modeOptions: Array<{ key: MihomoMode; label: string }> = [
  { key: 'rule', label: '规则' },
  { key: 'global', label: '全局' },
  { key: 'direct', label: '直连' }
];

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
