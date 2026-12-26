import { memo, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import type { ActiveConnection, UserRule, UserRuleInput } from '../../../shared/ipc';
import { formatBytes, formatTransferRate } from '../../desktop/updatePresentation';
import { connectionRates, type ConnectionsFrame } from '../../hooks/useConnections';
import {
  formatConnectionRule,
  formatConnectionTarget,
  isDirectConnection,
  resolveConnectionExit
} from '../../utils/connection';
import { NodeNameWithFlag } from '../FlagIcon';
import { ConnectionActionIcon } from './ConnectionActionIcon';
import {
  deriveRuleInputForConnection,
  formatConnectionDuration,
  quickRuleActions,
  ruleKind,
  ruleMatchKey,
  type ConnectionFilter
} from './connectionRules';

export const CONNECTIONS_WINDOW_THRESHOLD = 60;
const CONNECTION_ROW_HEIGHT = 44;
const CONNECTIONS_OVERSCAN = 8;
const DEFAULT_CONNECTIONS_VIEWPORT_HEIGHT = 440;

const ExitName = memo(NodeNameWithFlag);

type ActiveConnectionsViewProps = {
  running: boolean;
  frame: ConnectionsFrame;
  visibleConnections: ActiveConnection[];
  pollError: string;
  closingAll: boolean;
  filter: ConnectionFilter;
  deferredQuery: string;
  matchedRules: Map<string, UserRule>;
  ruleBusyKeys: Set<string>;
  onClearFilters: () => void;
  onQuickRule: (input: UserRuleInput) => void;
  onCloseConnection: (id: string) => void;
};

export function ActiveConnectionsView({
  running,
  frame,
  visibleConnections,
  pollError,
  closingAll,
  filter,
  deferredQuery,
  matchedRules,
  ruleBusyKeys,
  onClearFilters,
  onQuickRule,
  onCloseConnection
}: ActiveConnectionsViewProps) {
  const connections = frame.rows;
  const [focusedId, setFocusedId] = useState<string>();
  const [windowRange, setWindowRange] = useState(() => ({
    start: 0,
    end: Math.ceil(DEFAULT_CONNECTIONS_VIEWPORT_HEIGHT / CONNECTION_ROW_HEIGHT) + 2 * CONNECTIONS_OVERSCAN
  }));
  const pressedButton = useRef<HTMLButtonElement | null>(null);
  const tableWrapRef = useRef<HTMLDivElement>(null);

  const windowed = visibleConnections.length > CONNECTIONS_WINDOW_THRESHOLD;
  const focusedIndex = useMemo(
    () => (focusedId ? visibleConnections.findIndex((item) => item.id === focusedId) : -1),
    [visibleConnections, focusedId]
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

  if (connections.length === 0) {
    return (
      <div className="empty connections-empty">
        <p>{pollError ? '读取连接失败' : '暂无活动连接'}</p>
        <span>{pollError ? '将自动重试' : '有网络请求经过代理时会在此实时显示'}</span>
      </div>
    );
  }

  if (visibleConnections.length === 0) {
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
    const rate = connectionRates(frame, conn);
    const protocol = (conn.network || conn.type || 'tcp').toUpperCase();
    const durationText = formatConnectionDuration(conn.start, frame.at);
    const rulePreview = deriveRuleInputForConnection(conn, 'DIRECT');
    const ruleKey = rulePreview ? ruleMatchKey(rulePreview) : '';
    const matchedRule = matchedRules.get(ruleKey);
    const download = formatBytes(conn.download);
    const upload = formatBytes(conn.upload);
    return (
      <tr key={conn.id} className="connection-row" data-connection-id={conn.id} aria-rowindex={index + 2}>
        <td className="col-target">
          <div className="conn-target-cell">
            <strong title={target}>{target}</strong>
            {conn.process && (
              <span className="conn-process" title={conn.process}>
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
          <span className={`conn-exit-pill${direct ? ' is-direct' : ''}`} title={fullChain}>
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
                  const isActive = matchedRule?.action === action;
                  return (
                    <button
                      key={action}
                      type="button"
                      className={`conn-rule-btn is-${action.toLowerCase()}${isActive ? ' is-active' : ''}`}
                      aria-label={`将 ${rulePreview.value} 设为${label}`}
                      aria-pressed={isActive}
                      title={isActive ? `当前规则：${label}` : `设为${label}`}
                      disabled={closingAll || ruleBusyKeys.has(ruleKey)}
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
      return visibleConnections.map((conn, index) => renderConnectionRow(conn, index));
    }
    const total = visibleConnections.length;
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
      nodes.push(renderConnectionRow(visibleConnections[index], index));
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

  return (
    <div
      ref={tableWrapRef}
      className={`connections-table-wrap${windowed ? ' is-windowed' : ''}`}
      tabIndex={0}
      role="region"
      aria-label="活动连接列表"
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
      <table className="connections-table" aria-rowcount={visibleConnections.length + 1}>
        <caption className="visually-hidden">活动连接列表</caption>
        <thead>
          <tr aria-rowindex={1}>
            <th scope="col" className="col-target">
              目标
            </th>
            <th scope="col" className="col-rule">
              规则
            </th>
            <th scope="col" className="col-exit">
              出口
            </th>
            <th scope="col" className="col-rate">
              速率
            </th>
            <th scope="col" className="col-traffic">
              流量
            </th>
            <th scope="col" className="col-duration">
              协议 / 时长
            </th>
            <th scope="col" className="col-action">
              <span className="visually-hidden">操作</span>
            </th>
          </tr>
        </thead>
        <tbody>{renderTableBody()}</tbody>
      </table>
    </div>
  );
}
