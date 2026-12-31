import { scrollViewport, useScrollRef } from '../../desktop/scrollbar';
import { ChoiceMenu } from '../../desktop/ChoiceMenu';
import { memo, useCallback, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import type { ActiveConnection, UserRule, UserRuleInput } from '../../../shared/ipc';
import { formatBytes, formatTransferRate } from '../../desktop/updatePresentation';
import { connectionRates, type ConnectionsFrame } from '../../hooks/useConnections';
import {
  formatConnectionRule,
  formatConnectionTarget,
  isAIAutoAvoidanceConnection,
  isDirectConnection,
  resolveConnectionExit
} from '../../utils/connection';
import { copyTextToClipboard, formatCopyAnnouncement, useModalDialog } from '../../utils/dialogLightDismiss';
import { NodeNameWithFlag } from '../FlagIcon';
import { ConnectionActionIcon } from './ConnectionActionIcon';
import {
  deriveRuleInputForConnection,
  formatConnectionDuration,
  quickRuleActions,
  quickScopes,
  ruleScope,
  sortByMeasure,
  ruleKind,
  ruleMatchKey,
  type ConnectionFilter
} from './connectionRules';

export const CONNECTIONS_WINDOW_THRESHOLD = 60;
const CONNECTION_ROW_HEIGHT = 44;
const CONNECTIONS_OVERSCAN = 8;
const DEFAULT_CONNECTIONS_VIEWPORT_HEIGHT = 440;

const ExitName = memo(NodeNameWithFlag);
const textCollator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' });

type SortKey = 'target' | 'rate' | 'traffic' | 'duration';
type SortDirection = 'ascending' | 'descending';
type SortState = { key: SortKey; direction: SortDirection } | null;

const sortColumnLabels: Record<SortKey, string> = {
  target: '目标',
  rate: '速率',
  traffic: '流量',
  duration: '时长'
};

type ActiveConnectionsViewProps = {
  running: boolean;
  frame: ConnectionsFrame;
  visibleConnections: ActiveConnection[];
  pollError: string;
  closingAll: boolean;
  filter: ConnectionFilter;
  deferredQuery: string;
  matchedRules: Map<string, UserRule>;
  ruleChanges: Map<string, UserRuleInput['action']>;
  onClearFilters: () => void;
  onQuickRule: (input: UserRuleInput) => void;
  onCloseConnection: (id: string) => void;
};

function ProcessIcon({ frame, name }: { frame: ConnectionsFrame; name: string }) {
  const src = frame.appIcons?.[name];
  return typeof src === 'string' && src.startsWith('data:image/png;base64,') ? (
    <img alt="" className="conn-app-icon" src={src} width={14} height={14} />
  ) : null;
}

export function ActiveConnectionsView({
  running,
  frame,
  visibleConnections,
  pollError,
  closingAll,
  filter,
  deferredQuery,
  matchedRules,
  ruleChanges,
  onClearFilters,
  onQuickRule,
  onCloseConnection
}: ActiveConnectionsViewProps) {
  const connections = frame.rows;
  const [focusedId, setFocusedId] = useState<string>();
  const [sortState, setSortState] = useState<SortState>(null);
  const [sortAnnouncement, setSortAnnouncement] = useState('');
  const [selectedConn, setSelectedConn] = useState<ActiveConnection | null>(null);
  const [windowRange, setWindowRange] = useState(() => ({
    start: 0,
    end: Math.ceil(DEFAULT_CONNECTIONS_VIEWPORT_HEIGHT / CONNECTION_ROW_HEIGHT) + 2 * CONNECTIONS_OVERSCAN
  }));
  const pressedButton = useRef<HTMLButtonElement | null>(null);
  const tableWrapRef = useRef<HTMLDivElement>(null);
  const tableScroll = useScrollRef(tableWrapRef);

  const sortedConnections = useMemo(() => {
    if (!sortState) return visibleConnections;
    const factor = sortState.direction === 'ascending' ? 1 : -1;
    switch (sortState.key) {
      case 'duration':
        return sortByMeasure(
          visibleConnections,
          (row) => {
            const time = Date.parse(row.start);
            return Number.isFinite(time) ? frame.at - time : -1;
          },
          factor
        );
      case 'rate':
        return sortByMeasure(
          visibleConnections,
          (row) => {
            const r = connectionRates(frame, row);
            return r ? r.upload + r.download : -1;
          },
          factor
        );
      case 'traffic':
        return visibleConnections.slice().sort((a, b) => factor * (a.download + a.upload - b.download - b.upload));
      case 'target':
        return visibleConnections
          .map((row) => ({ row, target: formatConnectionTarget(row) }))
          .sort((a, b) => factor * textCollator.compare(a.target, b.target))
          .map((item) => item.row);
    }
  }, [visibleConnections, sortState, frame]);

  const liveSelectedConn = useMemo(() => {
    if (!selectedConn) return null;
    return connections.find((item) => item.id === selectedConn.id && item.start === selectedConn.start) ?? null;
  }, [connections, selectedConn]);

  useEffect(() => {
    if (selectedConn && !liveSelectedConn) setSelectedConn(null);
  }, [liveSelectedConn, selectedConn]);
  function toggleSort(key: SortKey) {
    setSortState((prev) => {
      const nextDirection: SortDirection =
        prev?.key === key && prev.direction === 'ascending' ? 'descending' : 'ascending';
      const dirLabel = nextDirection === 'ascending' ? '升序' : '降序';
      setSortAnnouncement(`已按${sortColumnLabels[key]}${dirLabel}排列，共 ${visibleConnections.length} 条`);
      return { key, direction: nextDirection };
    });
  }

  const windowed = sortedConnections.length > CONNECTIONS_WINDOW_THRESHOLD;
  const focusedIndex = useMemo(
    () => (focusedId ? sortedConnections.findIndex((item) => item.id === focusedId) : -1),
    [sortedConnections, focusedId]
  );

  useLayoutEffect(() => {
    if (!windowed) return;
    const wrap = tableWrapRef.current;
    if (!wrap) return;
    const update = () => {
      const viewportHeight = wrap.clientHeight > 0 ? wrap.clientHeight : DEFAULT_CONNECTIONS_VIEWPORT_HEIGHT;
      const start = Math.max(0, Math.floor(wrap.scrollTop / CONNECTION_ROW_HEIGHT) - CONNECTIONS_OVERSCAN);
      const end = Math.ceil((wrap.scrollTop + viewportHeight) / CONNECTION_ROW_HEIGHT) + CONNECTIONS_OVERSCAN;
      setWindowRange((last) => (last.start === start && last.end === end ? last : { start, end }));
    };
    const observer = typeof ResizeObserver === 'function' ? new ResizeObserver(update) : undefined;
    observer?.observe(wrap);
    wrap.addEventListener('scroll', update, { passive: true });
    update();
    return () => {
      observer?.disconnect();
      wrap.removeEventListener('scroll', update);
    };
  }, [windowed]);

  useLayoutEffect(() => {
    const wrap = tableWrapRef.current;
    if (wrap?.scrollTop) {
      wrap.scrollTop = 0;
      setWindowRange({
        start: 0,
        end:
          Math.ceil((wrap.clientHeight || DEFAULT_CONNECTIONS_VIEWPORT_HEIGHT) / CONNECTION_ROW_HEIGHT) +
          CONNECTIONS_OVERSCAN
      });
    }
  }, [filter, deferredQuery]);

  if (!running) {
    return (
      <div className="empty connections-empty">
        <p>代理未启动</p>
        <span>前往首页启动代理后，可实时查看与管理活动连接</span>
      </div>
    );
  }

  const loading = !frame.at && !pollError;
  if (!loading && connections.length === 0) {
    return (
      <div className="empty connections-empty">
        <p>{pollError ? '读取连接失败' : '暂无活动连接'}</p>
        <span>{pollError ? '将自动重试' : '有网络请求经过代理时会在此实时显示'}</span>
      </div>
    );
  }

  if (!loading && visibleConnections.length === 0) {
    return (
      <div className="empty connections-empty">
        <p>没有匹配的连接</p>
        <button type="button" className="secondary-button connections-clear-filter" onClick={onClearFilters}>
          清除筛选
        </button>
      </div>
    );
  }

  function renderConnectionRow(conn: ActiveConnection, index: number): ReactNode {
    const target = formatConnectionTarget(conn);
    const ruleText = formatConnectionRule(conn);
    const { exit, fullChain } = resolveConnectionExit(conn.chains);
    const direct = isDirectConnection(conn);
    const aiAuto = isAIAutoAvoidanceConnection(conn);
    const rate = connectionRates(frame, conn);
    const protocol = (conn.network || conn.type || 'tcp').toUpperCase();
    const durationText = formatConnectionDuration(conn.start, frame.at);
    const rulePreview = deriveRuleInputForConnection(conn, 'DIRECT');
    const ruleKey = rulePreview ? ruleMatchKey(rulePreview) : '';
    const matchedRule = matchedRules.get(ruleKey);
    const applying = ruleChanges.get(ruleKey);
    const download = formatBytes(conn.download);
    const upload = formatBytes(conn.upload);
    return (
      <tr key={conn.id} className="connection-row" data-connection-id={conn.id} aria-rowindex={index + 2}>
        <td className="col-target">
          <div className="conn-target-cell">
            <button
              type="button"
              className="conn-target-trigger"
              aria-label={`查看 ${target} 连接详情`}
              onContextMenu={(event) => {
                event.preventDefault();
                setSelectedConn(conn);
              }}
              onClick={() => setSelectedConn(conn)}
            >
              <strong title={target}>{target}</strong>
            </button>
            {conn.process && (
              <span className="conn-process" title={conn.process}>
                <ProcessIcon frame={frame} name={conn.process} />
                {conn.process}
              </span>
            )}
          </div>
        </td>
        <td className="col-rule">
          <div className="conn-rule-cell" title={ruleText}>
            {conn.rulePayload?.trim() ? (
              <>
                <span className="conn-rule-payload">{conn.rulePayload.trim()}</span>
                <span className="conn-rule-kind">{ruleKind(conn.rule.trim())}</span>
              </>
            ) : (
              <span className="conn-rule-payload">{ruleKind(conn.rule.trim())}</span>
            )}
          </div>
        </td>
        <td className="col-exit">
          <span
            className={`conn-exit-pill${direct ? ' is-direct' : ''}${aiAuto ? ' is-ai-auto' : ''}`}
            title={aiAuto ? `AI 自动避坑：${fullChain}` : fullChain}
          >
            {aiAuto && <span className="conn-ai-badge">AI避坑</span>}
            <ExitName name={direct ? '直连' : exit} size="sm" />
          </span>
        </td>
        <td className="col-rate">
          <div className="conn-rate-cell">
            <span className="conn-rate-value conn-traffic-down">
              ↓ {rate ? formatTransferRate(rate.download) : '—'}
            </span>
            <span className="conn-rate-value conn-traffic-up">↑ {rate ? formatTransferRate(rate.upload) : '—'}</span>
          </div>
        </td>
        <td className="col-traffic">
          <div className="conn-traffic-cell" title={`下载 ${download} / 上传 ${upload}`}>
            <span className="conn-traffic-down">↓ {download}</span>
            <span className="conn-traffic-up">↑ {upload}</span>
          </div>
        </td>
        <td className="col-duration">
          <span className="conn-proto" title={protocol}>
            {protocol}
          </span>
          <span className="conn-duration-text" title={durationText}>
            {durationText}
          </span>
        </td>
        <td className="col-action">
          <div className="conn-row-actions">
            {rulePreview && (
              <div className="conn-rule-actions" role="group" aria-label={`为 ${rulePreview.value} 添加规则`}>
                {quickRuleActions.map(({ action, label }) => {
                  const isActive = (applying ?? matchedRule?.action) === action;
                  return (
                    <button
                      key={action}
                      type="button"
                      className={`conn-rule-btn is-${action.toLowerCase()}${isActive ? ' is-active' : ''}`}
                      aria-label={`将 ${rulePreview.value} 设为${label}`}
                      aria-pressed={isActive}
                      title={`${ruleScope(rulePreview)} 设为${label}，右键选择范围`}
                      onContextMenu={(event) => {
                        event.preventDefault();
                        setSelectedConn(conn);
                      }}
                      aria-busy={applying === action || undefined}
                      aria-disabled={!!applying || undefined}
                      disabled={closingAll}
                      onClick={() => onQuickRule({ ...rulePreview, action })}
                    >
                      <ConnectionActionIcon kind={action} />
                    </button>
                  );
                })}
              </div>
            )}
            <button
              type="button"
              className="conn-close-btn"
              aria-label={`断开 ${target}`}
              title="断开连接"
              disabled={closingAll}
              onClick={() => onCloseConnection(conn.id)}
            >
              <ConnectionActionIcon kind="CLOSE" />
            </button>
          </div>
        </td>
      </tr>
    );
  }

  function renderTableBody(): ReactNode {
    if (!windowed) {
      return sortedConnections.map((conn, index) => renderConnectionRow(conn, index));
    }
    const total = sortedConnections.length;
    const start = Math.min(windowRange.start, Math.max(0, total - (windowRange.end - windowRange.start)));
    const end = Math.min(total, Math.max(windowRange.end, start + 1));
    const nodes: ReactNode[] = [];
    let cursor = 0;
    function addRow(index: number) {
      if (index > cursor) {
        nodes.push(
          <tr key={`spacer-${cursor}`} className="connections-spacer" aria-hidden="true">
            <td colSpan={7} style={{ height: `${(index - cursor) * CONNECTION_ROW_HEIGHT}px` }} />
          </tr>
        );
      }
      nodes.push(renderConnectionRow(sortedConnections[index], index));
      cursor = index + 1;
    }
    if (focusedIndex >= 0 && focusedIndex < start) addRow(focusedIndex);
    for (let index = start; index < end; index++) addRow(index);
    if (focusedIndex >= end) addRow(focusedIndex);
    if (cursor < total) {
      nodes.push(
        <tr key={`spacer-tail-${cursor}`} className="connections-spacer" aria-hidden="true">
          <td colSpan={7} style={{ height: `${(total - cursor) * CONNECTION_ROW_HEIGHT}px` }} />
        </tr>
      );
    }
    return nodes;
  }

  function renderSortableHeader(key: SortKey, label: string, className: string) {
    const ariaSort = sortState?.key === key ? sortState.direction : undefined;
    return (
      <th scope="col" className={className} aria-sort={ariaSort}>
        <button type="button" className="conn-sort-btn" aria-description="Sortable" onClick={() => toggleSort(key)}>
          <span>{label}</span>
          <svg className="conn-sort-icon" viewBox="0 0 12 12" width="10" height="10" aria-hidden="true">
            <path d="M6 2.5 9 6H3l3-3.5Z" className="conn-sort-up" />
            <path d="M6 9.5 3 6h6l-3 3.5Z" className="conn-sort-down" />
          </svg>
        </button>
      </th>
    );
  }

  return (
    <>
      <div className="visually-hidden" role="status" aria-live="polite" aria-atomic="true">
        {sortAnnouncement}
      </div>
      <div
        ref={tableScroll}
        className={`connections-table-wrap${windowed ? ' is-windowed' : ''}`}
        tabIndex={0}
        role="region"
        aria-label="活动连接列表"
        aria-busy={loading || undefined}
        onPointerDownCapture={(event) => {
          pressedButton.current = (event.target as Element).closest('button');
        }}
        onPointerCancel={() => {
          pressedButton.current = null;
        }}
        onClickCapture={(event) => {
          const button = (event.target as Element).closest('button');
          if (event.detail && button && pressedButton.current !== button) {
            event.preventDefault();
            event.stopPropagation();
          }
          pressedButton.current = null;
        }}
        onFocusCapture={(event) => {
          const id = event.target.closest<HTMLElement>('[data-connection-id]')?.dataset.connectionId;
          setFocusedId(id);
        }}
        onBlurCapture={(event) => {
          if (!event.currentTarget.contains(event.relatedTarget)) setFocusedId(undefined);
        }}
      >
        <table className="connections-table" aria-rowcount={sortedConnections.length + 1}>
          <caption className="visually-hidden">活动连接列表</caption>
          <thead>
            <tr aria-rowindex={1}>
              {renderSortableHeader('target', '目标', 'col-target')}
              <th scope="col" className="col-rule">
                规则
              </th>
              <th scope="col" className="col-exit">
                出口
              </th>
              {renderSortableHeader('rate', '速率', 'col-rate')}
              {renderSortableHeader('traffic', '流量', 'col-traffic')}
              {renderSortableHeader('duration', '协议 / 时长', 'col-duration')}
              <th scope="col" className="col-action">
                <span className="visually-hidden">操作</span>
              </th>
            </tr>
          </thead>
          <tbody>{renderTableBody()}</tbody>
        </table>
      </div>
      <ConnectionDetailDialog
        conn={liveSelectedConn}
        frame={frame}
        closingAll={closingAll}
        onQuickRule={onQuickRule}
        onCloseConnection={(id) => {
          onCloseConnection(id);
          setSelectedConn(null);
        }}
        onDismiss={() => setSelectedConn(null)}
      />
    </>
  );
}

function ConnectionDetailDialog({
  conn,
  frame,
  closingAll,
  onQuickRule,
  onCloseConnection,
  onDismiss
}: {
  conn: ActiveConnection | null;
  frame: ConnectionsFrame;
  closingAll: boolean;
  onQuickRule: (input: UserRuleInput) => void;
  onCloseConnection: (id: string) => void;
  onDismiss: () => void;
}) {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const [copyNote, setCopyNote] = useState('');
  const copyTimerRef = useRef<number | undefined>(undefined);

  useEffect(() => () => window.clearTimeout(copyTimerRef.current), []);

  const handleDismiss = useCallback(() => {
    setCopyNote('');
    onDismiss();
  }, [onDismiss]);

  useModalDialog(dialogRef, Boolean(conn), handleDismiss);

  const target = conn ? formatConnectionTarget(conn) : '';
  const fullTarget = conn
    ? conn.destinationPort
      ? `${conn.host?.trim() || conn.destinationIP?.trim() || '未知目标'}:${conn.destinationPort}`
      : target
    : '';
  const { exit, fullChain } = conn ? resolveConnectionExit(conn.chains) : { exit: '', fullChain: '' };
  const aiAuto = conn ? isAIAutoAvoidanceConnection(conn) : false;
  const ruleText = conn ? formatConnectionRule(conn) : '';
  const rate = conn ? connectionRates(frame, conn) : undefined;
  const [root, setRoot] = useState('');
  const [scope, setScope] = useState('');
  const host = conn?.host?.trim().toLowerCase().replace(/\.+$/, '');
  useEffect(() => {
    let stale = false;
    setRoot('');
    setScope('');
    if (host && !host.includes(':') && !/^[0-9.]+$/.test(host))
      void window.youyu
        ?.getRuleDomain?.(host)
        .then((value) => {
          if (!stale) setRoot(value);
        })
        .catch(() => {});
    return () => {
      stale = true;
    };
  }, [conn?.id, host]);
  const choices = conn ? quickScopes(conn, root) : [];
  const rulePreview = choices.find((item) => ruleMatchKey(item.input) === scope)?.input ?? choices[0]?.input;

  async function handleCopy(label: string, value: string) {
    const ok = await copyTextToClipboard(value);
    setCopyNote(formatCopyAnnouncement(ok, `已复制${label}`, '复制失败'));
    window.clearTimeout(copyTimerRef.current);
    copyTimerRef.current = window.setTimeout(() => setCopyNote(''), 2000);
  }

  return (
    <dialog
      ref={dialogRef}
      className="settings-modal-dialog conn-detail-dialog"
      aria-labelledby={titleId}
      {...({ closedby: 'any' } as Record<string, string>)}
    >
      {conn && (
        <>
          <div className="settings-modal-head">
            <div>
              <h1 id={titleId} className="settings-confirm-title">
                连接详情
              </h1>
              <p className="settings-modal-subtitle">
                {(conn.network || conn.type || 'tcp').toUpperCase()}
                {conn.type ? ` · ${conn.type}` : ''} · 已持续 {formatConnectionDuration(conn.start, frame.at)}
              </p>
            </div>
            <button type="button" className="pro-popover-close" aria-label="关闭连接详情" onClick={handleDismiss}>
              <svg viewBox="0 0 12 12" width="12" height="12" aria-hidden="true">
                <path d="M3 3l6 6M9 3L3 9" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
              </svg>
            </button>
          </div>

          <dl ref={scrollViewport} className="conn-detail-grid">
            <div className="conn-detail-row">
              <dt>完整目标</dt>
              <dd>
                <code className="conn-detail-code">{fullTarget}</code>
                <button
                  type="button"
                  className="settings-inline-copy"
                  onClick={() => void handleCopy('目标地址', conn.host || fullTarget)}
                >
                  复制
                </button>
              </dd>
            </div>
            {conn.destinationIP && (
              <div className="conn-detail-row">
                <dt>目标 IP</dt>
                <dd>
                  <code className="conn-detail-code">{conn.destinationIP}</code>
                  <button
                    type="button"
                    className="settings-inline-copy"
                    onClick={() => void handleCopy('目标 IP', conn.destinationIP!)}
                  >
                    复制
                  </button>
                </dd>
              </div>
            )}
            {conn.sourceIP && (
              <div className="conn-detail-row">
                <dt>来源地址</dt>
                <dd>
                  <code className="conn-detail-code">{conn.sourceIP}</code>
                </dd>
              </div>
            )}
            {conn.process && (
              <div className="conn-detail-row">
                <dt>来源进程</dt>
                <dd>
                  <span>
                    <ProcessIcon frame={frame} name={conn.process} />
                    {conn.process}
                  </span>
                </dd>
              </div>
            )}
            <div className="conn-detail-row">
              <dt>命中规则</dt>
              <dd>
                <span>{ruleText}</span>
              </dd>
            </div>
            <div className="conn-detail-row">
              <dt>策略链</dt>
              <dd>
                <span className="conn-detail-chain">{fullChain}</span>
                {aiAuto && <span className="conn-ai-badge">AI 避坑 → {exit}</span>}
              </dd>
            </div>
            <div className="conn-detail-row">
              <dt>流量 / 速率</dt>
              <dd>
                <span>
                  ↓ {formatBytes(conn.download)} / ↑ {formatBytes(conn.upload)}
                  {rate ? `（↓ ${formatTransferRate(rate.download)} · ↑ ${formatTransferRate(rate.upload)}）` : ''}
                </span>
              </dd>
            </div>
            {rulePreview && (
              <div className="conn-detail-row">
                <dt>规则范围</dt>
                <dd className="conn-rule-scope">
                  <ChoiceMenu
                    label="规则范围"
                    value={ruleMatchKey(rulePreview)}
                    options={choices.map(({ label, input }) => ({ value: ruleMatchKey(input), label }))}
                    onChange={setScope}
                  />
                  <span>{ruleScope(rulePreview)}</span>
                </dd>
              </div>
            )}
          </dl>

          <div className="conn-detail-footer">
            <span className="conn-detail-copy-status" role="status" aria-live="polite">
              {copyNote}
            </span>
            <div className="conn-detail-actions">
              <button
                type="button"
                className="secondary-button is-tiny"
                onClick={() =>
                  void handleCopy(
                    '连接摘要',
                    `目标: ${target}\n目标 IP: ${conn.destinationIP || '—'}\n进程: ${conn.process || '—'}\n规则: ${ruleText}\n策略链: ${fullChain}`
                  )
                }
              >
                复制全部
              </button>
              {rulePreview &&
                quickRuleActions.map(({ action, label }) => (
                  <button
                    key={action}
                    type="button"
                    className="secondary-button is-tiny"
                    onClick={() => {
                      onQuickRule({ ...rulePreview, action });
                      onDismiss();
                    }}
                  >
                    设为{label}
                  </button>
                ))}
              <button
                type="button"
                className="secondary-button is-tiny is-danger-subtle"
                disabled={closingAll}
                onClick={() => onCloseConnection(conn.id)}
              >
                断开
              </button>
            </div>
          </div>
        </>
      )}
    </dialog>
  );
}
