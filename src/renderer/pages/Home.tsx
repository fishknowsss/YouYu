import { DesktopMaterial } from '../desktop/Material';
import { useEffect, useMemo, useRef, useState } from 'react';
import type { AppSnapshot, MihomoMode, StrategyKey } from '../../shared/ipc';
import { updateInstallingMessage } from '../../shared/updateProgress';
import type { UsageMode } from '../components/AppShell';
import { BrandMark } from '../components/BrandMark';
import { DashboardPanel } from '../components/DashboardPanel';
import { PowerButton } from '../desktop/PowerButton';
import { WorkspaceHeader } from '../components/WorkspaceHeader';
import { isActionErrorMessage, isActionNoticeMessage } from '../actionMessages';
import { formatUpdateUserMessage, toUserFacingDiagnostic, toVisibleDiagnosticText } from '../../shared/userFacingCopy';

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
  const primaryLabel = props.busy ? props.busyLabel || '处理中' : running ? '停止使用' : '一键连接';
  const connectionPhase: EasyConnectionPhase = starting ? 'starting' : stopping ? 'stopping' : failed ? 'failed' : running ? 'running' : 'stopped';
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
    if (running) {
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
            className={powerButtonClassName} data-connection-phase={connectionPhase}
            disabled={props.busy}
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
            <aside className="easy-info-notice" data-youyu-floating="" role="status" aria-live="polite" aria-atomic="true"><DesktopMaterial kind="floating" />
              <strong>{props.message}</strong>
            </aside>
          )}
          {isActionErrorMessage(props.message) && (
            <aside className="easy-error-notice" data-youyu-floating="" role="alert" aria-atomic="true"><DesktopMaterial kind="floating" />
              <strong>{props.message}</strong>
              <button disabled={props.busy} onClick={props.onRepair}>
                修复
              </button>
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
  const update = snapshot.update;
  const visible =
    update.status === 'checking' ||
    update.status === 'available' ||
    update.status === 'downloading' ||
    update.status === 'downloaded' ||
    update.status === 'installing' ||
    update.status === 'failed';
  if (!visible) return null;

  const installing = update.status === 'installing';
  const confirming = busy && busyLabel === '确认新版中' && update.status === 'downloaded';
  const downloaded = update.status === 'downloaded' && !installing && !confirming;
  const downloading = update.status === 'downloading';
  const checking = update.status === 'checking';
  const failed = update.status === 'failed';
  const active = checking || confirming || downloading || installing;
  const version = update.downloadedVersion || update.availableVersion;
  const verifying = update.downloadPhase === 'verifying';
  const downloadingFullPackage = update.downloadPhase === 'full-download';
  const text = installing
    ? updateInstallingMessage
    : confirming
      ? '正在确认最新版'
      : checking
        ? '正在检查更新'
        : downloaded
          ? update.failureKind === 'refresh-check-failed'
            ? '未能确认最新版，请重试'
            : update.message
              ? formatUpdateUserMessage(update) || '安装未开始，请重试'
              : `已下载 ${version ?? '新版本'}`
          : downloading
            ? update.message
              ? update.message
              : verifying
                ? '校验更新包'
                : version
                  ? `${downloadingFullPackage ? '下载完整包' : '下载更新'} ${version}`
                  : downloadingFullPackage
                    ? '下载完整包'
                    : '下载更新'
            : failed
              ? formatUpdateUserMessage(update) || '安装未完成，请重新检查'
              : version
                ? `发现 ${version}`
                : '发现更新';
  const progress = getDisplayUpdateProgress(update);
  const noticeClass = installing
    ? 'is-installing'
    : checking || confirming
      ? 'is-checking'
      : downloaded
        ? 'is-ready'
        : failed
          ? 'is-failed'
          : downloading
            ? 'is-downloading'
            : 'is-available';
  const stateLabel = installing
    ? '即将重启'
    : confirming
      ? '确认中'
      : checking
        ? '检查中'
        : verifying
          ? '校验中'
          : downloadingFullPackage
            ? '完整包'
            : downloading
              ? '下载中'
              : '准备中';

  return (
    <aside
      className={`easy-update-notice ${noticeClass}`}
      role="status"
      aria-live="polite"
      aria-atomic="true"
      aria-busy={active} data-youyu-floating="">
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
          <span className="easy-update-transfer">{formatUpdateTransfer(update)}</span>
        </>
      )}
      <div className="easy-update-action">
        {active && <span className="update-activity-spinner" aria-hidden="true" />}
        {failed ? (
          <button className="wide-button" disabled={busy || !onCheckUpdate} onClick={onCheckUpdate}>
            重新检查
          </button>
        ) : downloaded ? (
          <button className="wide-button" disabled={busy} onClick={onInstallUpdate}>
            安装
          </button>
        ) : (
          <span className="easy-update-state">{stateLabel}</span>
        )}
      </div>
    </aside>
  );
}

function AdvancedHome(props: HomeProps) {
  const running = props.snapshot.status === 'running';
  const failed = props.snapshot.status === 'failed';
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
              返回小白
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
        <div className="connection-card"><DesktopMaterial kind="panel" />
          <div className="connection-identity">
            <div>
              <span>当前节点</span>
              <h2 title={props.snapshot.currentNode}>{props.snapshot.currentNode}</h2>
            </div>
          </div>
          <div className="connection-actions">
            <NodeHealth snapshot={props.snapshot} />
            <div className="node-mode-toggle" aria-label="节点方式"><DesktopMaterial kind="selection" />
              <button
                className={props.snapshot.strategy === 'manual' ? 'active' : ''}
                aria-pressed={props.snapshot.strategy === 'manual'}
                aria-disabled={props.busy || undefined}
                onClick={() => { if (!props.busy) props.onOpenNodes(); }}
              >
                手动
              </button>
              <button
                className={props.snapshot.strategy !== 'manual' ? 'active' : ''}
                aria-pressed={props.snapshot.strategy !== 'manual'}
                aria-disabled={props.busy || undefined}
                onClick={() => { if (!props.busy) props.onStrategyChange('auto'); }}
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
          <div className="mode-strip" aria-label="代理模式"><DesktopMaterial kind="selection" />
            {modeOptions.map((mode) => (
              <button
                key={mode.key}
                className={props.snapshot.mode === mode.key ? 'active' : ''}
                aria-pressed={props.snapshot.mode === mode.key}
                aria-disabled={props.busy || undefined}
                onClick={() => { if (!props.busy && props.snapshot.mode !== mode.key) props.onModeChange(mode.key); }}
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
              <div className="diagnostics-status" aria-live="polite">
                <p className={isActionErrorMessage(diagnosticMessage) ? 'diagnostics-error' : ''}>
                  {diagnosticMessage}
                </p>
                {isActionErrorMessage(diagnosticMessage) && (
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
  variant?: 'metric' | 'node';
}) {
  return (
    <div className={`runtime-metric${variant === 'node' ? ' runtime-metric-node' : ''}`}>
      <span className="label">{label}</span>
      <strong title={value}>{value}</strong>
      {detail && <small>{detail}</small>}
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
      <div className="connection-health connection-health-single" aria-label="节点状态 检测中">
        <div className="node-health-metric node-health-summary is-testing">
          <strong>检测中</strong>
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

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes}B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)}KB`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / 1024 / 1024).toFixed(1)}MB`;
  return `${(bytes / 1024 / 1024 / 1024).toFixed(1)}GB`;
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

function getDisplayUpdateProgress(update: AppSnapshot['update']): number {
  if (typeof update.percent !== 'number') return 0;
  return Math.max(0, Math.min(100, Math.round(update.percent)));
}

function formatUpdateTransfer(update: AppSnapshot['update']): string {
  if (update.downloadPhase === 'verifying') return '下载完成，正在校验';
  if (typeof update.transferredBytes !== 'number' || typeof update.totalBytes !== 'number' || update.totalBytes <= 0) {
    return typeof update.percent === 'number' ? `${Math.round(update.percent)}%` : '准备下载';
  }
  return `${formatBytes(update.transferredBytes)} / ${formatBytes(update.totalBytes)}`;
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
