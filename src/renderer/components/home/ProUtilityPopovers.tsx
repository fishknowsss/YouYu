import { scrollViewport, useScrollRef } from '../../desktop/scrollbar';
import { useEffect, useId, useMemo, useRef, useState } from 'react';
import type { ActiveConnection, AppSnapshot } from '../../../shared/ipc';
import { toVisibleDiagnosticText } from '../../../shared/userFacingCopy';
import { toDiagnosticActionMessage, type ActionMessage } from '../../actionMessages';
import { DesktopMaterial } from '../../desktop/Material';
import { formatBytes } from '../../desktop/updatePresentation';
import {
  formatConnectionRule,
  formatConnectionTarget,
  isDirectConnection,
  resolveConnectionExit
} from '../../utils/connection';
import { NodeNameWithFlag } from '../FlagIcon';
import { KernelToolsDialog } from '../settings/KernelToolsDialog';

type UtilityPopoverKind = 'connections' | 'diagnostics' | null;

const CONNECTIONS_PREVIEW_POLL_MS = 1500;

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
        setPreview((current) => ({
          ...current,
          loading: false,
          error: error instanceof Error && error.message ? error.message : '连接列表获取失败'
        }));
      }
      if (!document.hidden) timer = window.setTimeout(() => void poll(token), CONNECTIONS_PREVIEW_POLL_MS);
    };
    const refresh = () => {
      window.clearTimeout(timer);
      epoch++;
      if (!document.hidden) void poll(epoch);
    };
    setPreview({ ...emptyPreview, loading: true });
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

type ProUtilityPopoversProps = {
  snapshot: AppSnapshot;
  busy: boolean;
  message: ActionMessage;
  onRepair: () => void;
  onOpenConnections?: () => void;
};

export function ProUtilityPopovers({ snapshot, busy, message, onRepair, onOpenConnections }: ProUtilityPopoversProps) {
  const popoverUid = useId().replace(/:/g, '');
  const connectionsPopoverId = `${popoverUid}-connections-popover`;
  const diagnosticsPopoverId = `${popoverUid}-diagnostics-popover`;

  const running = snapshot.status === 'running';
  const failed = snapshot.status === 'failed';

  const [activePopover, setActivePopover] = useState<UtilityPopoverKind>(null);
  const [previewRows, setPreviewRows] = useState(3);
  const [toolsOpen, setToolsOpen] = useState(false);
  const utilityBarRef = useRef<HTMLDivElement>(null);
  const connectionsPopoverRef = useRef<HTMLDivElement>(null);
  const diagnosticsPopoverRef = useRef<HTMLDivElement>(null);
  const connectionsTriggerRef = useRef<HTMLButtonElement>(null);
  const diagnosticsTriggerRef = useRef<HTMLButtonElement>(null);

  const diagnosticsLogs = snapshot.diagnostics.logs;
  const logLines = useMemo(() => diagnosticsLogs.slice(-20).map(toVisibleDiagnosticText), [diagnosticsLogs]);
  const diagnosticsLogRef = useRef<HTMLDivElement>(null);
  const logScroll = useScrollRef(diagnosticsLogRef);
  const followingDiagnosticsTailRef = useRef(true);
  const [followingDiagnosticsTail, setFollowingDiagnosticsTail] = useState(true);
  const diagnosticMessage =
    message.text && (message.tone === 'error' || message.notice)
      ? message
      : snapshot.diagnostics.lastError
        ? toDiagnosticActionMessage(snapshot.diagnostics.lastError)
        : undefined;
  const errorCount = snapshot.diagnostics.errorCount ?? 0;
  const routeWarning = running ? snapshot.nodeHealth?.routeWarning?.trim() : '';
  const hasDiagnosticIssue = failed || Boolean(diagnosticMessage);
  const hasRouteWarning = !hasDiagnosticIssue && Boolean(routeWarning);

  const connectionsOpen = activePopover === 'connections';
  const diagnosticsOpen = activePopover === 'diagnostics';

  const {
    connections: previewConnections,
    count: previewCount,
    loading: previewLoading,
    error: previewError
  } = useConnectionsPreview(connectionsOpen && running, snapshot);

  const snapshotConnectionsCount = running ? (snapshot.runtime?.activeConnections ?? 0) : 0;
  const displayConnectionsCount =
    connectionsOpen && running && !previewLoading && (!previewError || previewConnections.length > 0)
      ? previewCount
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

  return (
    <>
      <div className="panel pro-utility-bar" ref={utilityBarRef} role="toolbar" aria-label="快捷抽屉">
        <button
          ref={connectionsTriggerRef}
          type="button"
          className={`pro-utility-trigger is-connections${connectionsOpen ? ' is-active' : ''}`}
          aria-expanded={connectionsOpen}
          aria-controls={connectionsPopoverId}
          aria-haspopup="dialog"
          onClick={() => {
            if (!connectionsOpen) setPreviewRows(Math.min(6, Math.max(3, snapshotConnectionsCount)));
            setActivePopover(connectionsOpen ? null : 'connections');
          }}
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
            {!running && <span className="pro-utility-brief">未连接</span>}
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
          className={`pro-utility-trigger is-diagnostics${diagnosticsOpen ? ' is-active' : ''}${hasDiagnosticIssue ? ' has-issue' : hasRouteWarning ? ' has-warning' : ''}`}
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
            <span
              className={`diagnostics-brief${hasDiagnosticIssue ? ' is-issue' : hasRouteWarning ? ' is-warning' : ''}`}
            >
              {diagnosticMessage ? diagnosticMessage.text : routeWarning || (failed ? '连接失败' : '运行正常')}
            </span>
          </span>
          <span className="pro-utility-right">
            <span className={`diagnostic-error-count${hasDiagnosticIssue && errorCount > 0 ? ' is-issue' : ''}`}>
              {hasDiagnosticIssue ? '错误' : '历史错误'} {errorCount} 条
            </span>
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
        style={{ '--preview-rows': previewRows } as React.CSSProperties}
        data-youyu-floating=""
        role="dialog"
        aria-label="活动连接"
        hidden={!connectionsOpen}
        inert={!connectionsOpen}
      >
        <DesktopMaterial kind="floating" />
        <div className="pro-popover-header">
          <div className="pro-popover-heading">
            <h3>活动连接</h3>
            <span className="pro-popover-meta">
              {!running
                ? '代理未启动'
                : previewError && previewConnections.length
                  ? '刷新失败，保留上次结果'
                  : `${displayConnectionsCount} 条`}
            </span>
          </div>
          <div className="pro-popover-actions">
            {onOpenConnections && (
              <button
                type="button"
                className="secondary-button pro-popover-link"
                onClick={() => {
                  setActivePopover(null);
                  onOpenConnections();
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
                <path d="M3 3l6 6M9 3L3 9" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
              </svg>
            </button>
          </div>
        </div>

        <div ref={scrollViewport} className="pro-popover-body popover-sheet-body pro-connections-body">
          {!running ? (
            <div className="pro-popover-empty">
              <p>代理未启动</p>
              <span>启动代理后可实时查看当前活动连接</span>
            </div>
          ) : previewError && !previewConnections.length ? (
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
        inert={!diagnosticsOpen}
      >
        <DesktopMaterial kind="floating" />
        <div className="pro-popover-header">
          <div className="pro-popover-heading">
            <h3>诊断</h3>
            <span className={`diagnostic-error-count${hasDiagnosticIssue && errorCount > 0 ? ' is-issue' : ''}`}>
              {hasDiagnosticIssue ? '错误' : '历史错误'} {errorCount} 条
            </span>
          </div>
          <div className="pro-popover-actions">
            <button
              type="button"
              className="secondary-button pro-popover-link"
              onClick={() => {
                setActivePopover(null);
                setToolsOpen(true);
              }}
            >
              日志与规则
            </button>
            {diagnosticMessage?.repairable !== false && (
              <button type="button" className="secondary-button diagnostics-repair" disabled={busy} onClick={onRepair}>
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
                <path d="M3 3l6 6M9 3L3 9" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
              </svg>
            </button>
          </div>
        </div>

        <div ref={scrollViewport} className="pro-popover-body popover-sheet-body pro-diagnostics-body">
          {diagnosticMessage && (
            <div className="diagnostics-status" aria-live="polite">
              <p className={diagnosticMessage.tone === 'error' ? 'diagnostics-error' : ''}>{diagnosticMessage.text}</p>
              {diagnosticMessage.detail && <span className="diagnostics-error-detail">{diagnosticMessage.detail}</span>}
            </div>
          )}
          <div className="diagnostics-log" ref={logScroll} onScroll={updateDiagnosticsTailState}>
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

      <KernelToolsDialog open={toolsOpen} initialTab="logs" snapshot={snapshot} onClose={() => setToolsOpen(false)} />
    </>
  );
}
