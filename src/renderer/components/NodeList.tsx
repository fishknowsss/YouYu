import { useScrollRef } from '../desktop/scrollbar';
import { NodeBandwidth } from '../desktop/NodeBandwidth';
import { findFastestNodeName, isStrategyGroupNode, type NodeLayout } from '../desktop/NodeControls';
import {
  memo,
  useEffectEvent,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
  type ReactNode
} from 'react';
import type { ProxyNode } from '../../shared/ipc';
import { NodeNameWithFlag } from './FlagIcon';

type NodeListProps = {
  nodes: ProxyNode[];
  fastestCandidates?: ProxyNode[];
  offline?: boolean;
  layout?: NodeLayout;
  selectionBusy: boolean;
  testingBusy: boolean | 'batch';
  switchingNode?: string;
  emptyText?: string;
  onSelect: (name: string) => void;
  onTestNode: (name: string) => void;
  onToggleFavorite?: (name: string) => void;
};

export const NODE_WINDOW_THRESHOLD = 60;
const NODE_GAP = 8;
const LIST_ROW_HEIGHT = 54;
const GRID_ROW_HEIGHT = 82;
const GRID_MIN_COL_WIDTH = 264;
const LIST_OVERSCAN_ROWS = 8;
const GRID_OVERSCAN_ROWS = 4;
const DEFAULT_VIEWPORT_HEIGHT = 480;
const DEFAULT_GRID_COLUMNS = 2;

export function resolveGridColumns(containerWidth: number): number {
  if (!Number.isFinite(containerWidth) || containerWidth <= 0) return DEFAULT_GRID_COLUMNS;
  const innerWidth = Math.max(0, containerWidth - 2);
  return Math.max(1, Math.floor((innerWidth + NODE_GAP) / (GRID_MIN_COL_WIDTH + NODE_GAP)));
}

function useListPosition(layout: NodeLayout, nodes: ProxyNode[], mounted = true) {
  const list = useRef<HTMLDivElement>(null);
  const first = useRef<number | undefined>(undefined);
  const activeIndex = useEffectEvent(() => nodes.findIndex((node) => node.active));
  useLayoutEffect(() => {
    const element = list.current;
    if (!element || !mounted) {
      first.current = undefined;
      return;
    }
    const grid = layout === 'grid';
    const pitch = grid ? GRID_ROW_HEIGHT + NODE_GAP : LIST_ROW_HEIGHT + NODE_GAP;
    const columns = () => (grid ? resolveGridColumns(element.clientWidth) : 1);
    // The same pixel offset can land hundreds of nodes away after a layout change.
    if (first.current === undefined) {
      const index = activeIndex();
      if (index > 0) {
        const center = Math.floor(index / columns()) * pitch + (pitch - NODE_GAP) / 2;
        element.scrollTop = Math.max(0, center - (element.clientHeight || DEFAULT_VIEWPORT_HEIGHT) / 2);
      }
    } else if (first.current) element.scrollTop = Math.floor(first.current / columns()) * pitch;
    const remember = () => {
      const width = columns();
      const index = Math.max(0, Math.ceil(element.scrollTop / pitch)) * width;
      if (first.current === undefined || first.current < index || first.current >= index + width) first.current = index;
    };
    remember();
    element.addEventListener('scroll', remember, { passive: true });
    return () => element.removeEventListener('scroll', remember);
  }, [layout, mounted]);
  return list;
}

export function NodeList(props: NodeListProps) {
  const { nodes, layout = 'list', emptyText = '先更新订阅' } = props;
  const list = useListPosition(layout, nodes, nodes.length > 0 && nodes.length <= NODE_WINDOW_THRESHOLD);
  const listScroll = useScrollRef(list);
  const candidates = props.fastestCandidates ?? nodes;
  const fastest = useMemo(() => findFastestNodeName(candidates), [candidates]);
  if (!nodes.length) return <div className="empty">{emptyText}</div>;
  const row = (node: ProxyNode, index: number) => (
    <NodeRow
      key={'node:' + node.name}
      {...node}
      fastest={node.name === fastest}
      offline={props.offline}
      switching={props.switchingNode === node.name}
      selectionDisabled={props.selectionBusy || Boolean(props.switchingNode)}
      testingBusy={props.testingBusy}
      onSelect={props.onSelect}
      onTestNode={props.onTestNode}
      onToggleFavorite={props.onToggleFavorite}
      index={index}
      count={nodes.length}
    />
  );
  if (nodes.length > NODE_WINDOW_THRESHOLD) {
    return <WindowedNodes nodes={nodes} layout={layout} row={row} />;
  }
  return (
    <div ref={listScroll} className={`node-list${layout === 'grid' ? ' is-grid' : ''}`} role="list" aria-label="节点">
      {nodes.map(row)}
    </div>
  );
}

function WindowedNodes({
  nodes,
  layout,
  row
}: {
  nodes: ProxyNode[];
  layout: NodeLayout;
  row: (node: ProxyNode, index: number) => ReactNode;
}) {
  const list = useListPosition(layout, nodes);
  const listScroll = useScrollRef(list);
  const isGrid = layout === 'grid';
  const rowHeight = isGrid ? GRID_ROW_HEIGHT : LIST_ROW_HEIGHT;
  const gap = NODE_GAP;
  const pitch = rowHeight + gap;
  const overscanRows = isGrid ? GRID_OVERSCAN_ROWS : LIST_OVERSCAN_ROWS;
  const count = nodes.length;

  const [windowState, setWindowState] = useState(() => ({
    columns: isGrid ? DEFAULT_GRID_COLUMNS : 1,
    startRow: 0,
    endRow: Math.ceil(DEFAULT_VIEWPORT_HEIGHT / pitch) + 2 * overscanRows
  }));
  const [focus, setFocus] = useState<string>();
  const currentIndex = useMemo(() => nodes.findIndex((node) => node.active), [nodes]);
  const focusIndex = useMemo(() => (focus ? nodes.findIndex((node) => node.name === focus) : -1), [nodes, focus]);

  useLayoutEffect(() => {
    const element = list.current;
    if (!element) return;
    const update = () => {
      const columns = isGrid ? resolveGridColumns(element.clientWidth) : 1;
      const totalRows = Math.max(1, Math.ceil(count / columns));
      const viewportHeight = element.clientHeight > 0 ? element.clientHeight : DEFAULT_VIEWPORT_HEIGHT;
      const firstRow = Math.floor(element.scrollTop / pitch);
      const startRow = Math.max(0, firstRow - overscanRows);
      const endRow = Math.min(totalRows, Math.ceil((element.scrollTop + viewportHeight) / pitch) + overscanRows);
      setWindowState((last) =>
        last.columns === columns && last.startRow === startRow && last.endRow === endRow
          ? last
          : { columns, startRow, endRow }
      );
    };
    const observer = typeof ResizeObserver === 'function' ? new ResizeObserver(update) : undefined;
    observer?.observe(element);
    element.addEventListener('scroll', update, { passive: true });
    update();
    return () => {
      observer?.disconnect();
      element.removeEventListener('scroll', update);
    };
  }, [count, isGrid, list, overscanRows, pitch]);

  const columns = isGrid ? Math.max(1, windowState.columns) : 1;
  const totalRows = Math.max(1, Math.ceil(count / columns));
  const clampedStartRow = Math.min(windowState.startRow, totalRows - 1);
  const clampedEndRow = Math.min(totalRows, Math.max(windowState.endRow, clampedStartRow + 1));

  const mountedRows = new Set<number>([0, totalRows - 1]);
  if (currentIndex >= 0) mountedRows.add(Math.floor(currentIndex / columns));
  if (focusIndex >= 0) {
    const focusRow = Math.floor(focusIndex / columns);
    mountedRows.add(focusRow - 1);
    mountedRows.add(focusRow);
    mountedRows.add(focusRow + 1);
  }
  for (let r = clampedStartRow; r < clampedEndRow; r += 1) mountedRows.add(r);

  const sortedRows = [...mountedRows].filter((r) => r >= 0 && r < totalRows).sort((a, b) => a - b);
  let nextRow = 0;
  const items: ReactNode[] = [];
  for (const rowIndex of sortedRows) {
    if (rowIndex > nextRow) {
      const skippedRows = rowIndex - nextRow;
      items.push(
        <div
          key={`spacer-${nextRow}`}
          className="node-window-spacer"
          aria-hidden="true"
          style={{ height: `${skippedRows * pitch - gap}px` }}
        />
      );
    }
    const rowStart = rowIndex * columns;
    const rowEnd = Math.min(count, rowStart + columns);
    for (let index = rowStart; index < rowEnd; index += 1) {
      items.push(row(nodes[index], index));
    }
    nextRow = rowIndex + 1;
  }

  return (
    <div
      ref={listScroll}
      className={isGrid ? 'node-list is-grid windowed' : 'node-list windowed'}
      style={isGrid ? ({ '--node-grid-cols': columns } as CSSProperties) : undefined}
      role="list"
      aria-label="节点"
      onFocusCapture={(event) => {
        const position = event.target.closest('[aria-posinset]')?.getAttribute('aria-posinset');
        setFocus(nodes[Number(position) - 1]?.name);
      }}
      onBlurCapture={(event) => {
        if (!event.currentTarget.contains(event.relatedTarget)) setFocus(undefined);
      }}
    >
      {/* Keep the scroll extent stable while WebKit removes the old spacer before inserting the new one. */}
      <div role="presentation" className="node-window-content" style={{ height: totalRows * pitch - gap }}>
        {items}
      </div>
    </div>
  );
}

type NodeRowProps = ProxyNode & {
  index: number;
  count: number;
  fastest: boolean;
  offline?: boolean;
  switching: boolean;
  selectionDisabled: boolean;
  testingBusy: NodeListProps['testingBusy'];
  onSelect: NodeListProps['onSelect'];
  onTestNode: NodeListProps['onTestNode'];
  onToggleFavorite?: NodeListProps['onToggleFavorite'];
};

const NodeRow = memo(function NodeRow({
  index,
  count,
  name,
  active,
  favorite,
  delay,
  unstable,
  testState,
  fastest,
  offline,
  delayCheckedAt,
  bandwidthCheckedAt,
  bandwidthMbps,
  switching,
  selectionDisabled,
  testingBusy,
  onSelect,
  onTestNode,
  onToggleFavorite
}: NodeRowProps) {
  const node = { name, active, favorite, delay, unstable, testState };
  const delayTime = offline && historyTime(delayCheckedAt);
  const bandwidthTime = offline && historyTime(bandwidthCheckedAt);
  const showFavoriteSlot = Boolean(onToggleFavorite);
  const group = isStrategyGroupNode(node);
  const canFavorite = showFavoriteSlot && !group;
  const className = ['node', active ? 'active' : '', switching ? 'switching' : ''].filter(Boolean).join(' ');
  const delayState = getDelayButtonState(node, testingBusy === 'batch');
  const delayClassName = [
    'node-test',
    'node-metric-btn',
    'node-delay-btn',
    delayState.tone,
    delayState.unstable ? 'is-unstable' : '',
    delayState.reading ? 'has-reading' : ''
  ]
    .filter(Boolean)
    .join(' ');
  return (
    <div className={className} role="listitem" aria-posinset={index + 1} aria-setsize={count}>
      <div className={`node-lead${showFavoriteSlot ? ' has-favorite-slot' : ''}`}>
        {canFavorite ? (
          <button
            type="button"
            className={`node-favorite${favorite ? ' is-favorite' : ''}`}
            aria-pressed={Boolean(favorite)}
            aria-label={favorite ? `取消收藏 ${name}` : `收藏 ${name}`}
            title={favorite ? '取消收藏' : '收藏'}
            onClick={(event) => {
              event.stopPropagation();
              onToggleFavorite?.(name);
            }}
          >
            <svg viewBox="0 0 16 16" width="14" height="14" aria-hidden="true">
              <path
                d="M8 1.9 9.85 5.65l4.15.6-3 2.92.71 4.13L8 11.35 4.29 13.3l.71-4.13-3-2.92 4.15-.6Z"
                fill={favorite ? 'currentColor' : 'none'}
                stroke="currentColor"
                strokeWidth="1.45"
                strokeLinecap="round"
                strokeLinejoin="round"
              />
            </svg>
          </button>
        ) : showFavoriteSlot ? (
          <span className="node-favorite-spacer" aria-hidden="true" />
        ) : null}
        <button
          type="button"
          className="node-main"
          disabled={selectionDisabled && !switching}
          aria-disabled={switching || undefined}
          aria-busy={switching || undefined}
          aria-pressed={active}
          onClick={() => {
            if (!selectionDisabled) onSelect(name);
          }}
        >
          <span className="node-name">
            <NodeNameWithFlag name={name} size="sm" className="node-name-flag" textClassName="node-name-text" />
            {switching ? (
              <span className="node-switching-mark">切换中</span>
            ) : (
              active && <span className="node-current-mark">{offline ? '预选' : '当前'}</span>
            )}
            {fastest && <span className="mac-node-fastest-mark">最快</span>}
          </span>
        </button>
      </div>
      {!group && (
        <div className="mac-node-actions">
          <button
            type="button"
            className={delayClassName}
            disabled={testingBusy === 'batch' || (!delayState.testing && (testingBusy || switching))}
            aria-label={delayTime ? `${name} 历史延迟 ${delayState.reading}，${delayTime}` : delayState.ariaLabel}
            aria-busy={delayState.testing || undefined}
            title={delayTime ? `历史延迟 ${delayState.reading}，${delayTime}` : delayState.title}
            onClick={() => onTestNode(name)}
          >
            {delayState.testing ? (
              <svg
                className="node-metric-icon node-metric-spinner"
                viewBox="0 0 16 16"
                width="14"
                height="14"
                fill="none"
                aria-hidden="true"
              >
                <circle cx="8" cy="8" r="5.2" stroke="currentColor" strokeWidth="1.5" opacity="0.24" />
                <path d="M8 2.8a5.2 5.2 0 0 1 5.2 5.2" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
              </svg>
            ) : delayState.unstable ? (
              <svg
                className="node-metric-icon"
                viewBox="0 0 16 16"
                width="14"
                height="14"
                fill="none"
                stroke="currentColor"
                strokeWidth="1.5"
                strokeLinecap="round"
                strokeLinejoin="round"
                aria-hidden="true"
              >
                <path d="M8 2.4 13.8 12.8H2.2L8 2.4Z" />
                <path d="M8 6.4v2.9M8 11.2h.01" />
              </svg>
            ) : (
              <svg
                className="node-metric-icon"
                viewBox="0 0 16 16"
                width="14"
                height="14"
                fill="none"
                stroke="currentColor"
                strokeWidth="1.5"
                strokeLinecap="round"
                strokeLinejoin="round"
                aria-hidden="true"
              >
                <path d="M2 5h12m-3-3 3 3-3 3M14 11H2m3 3-3-3 3-3" />
              </svg>
            )}
            {!delayState.reading && <span>延迟</span>}
            {delayState.reading && (
              <span className="node-metric-value">
                {delayState.reading.endsWith('ms') ? (
                  <>
                    {delayState.reading.slice(0, -2)}
                    <span className="node-metric-unit">ms</span>
                  </>
                ) : (
                  delayState.reading
                )}
              </span>
            )}
            {delayTime && <span className="node-metric-time">{delayTime}</span>}
          </button>
          <NodeBandwidth
            nodeName={name}
            disabled={Boolean(testingBusy) || switching}
            historical={bandwidthTime && bandwidthMbps ? { mbps: bandwidthMbps, time: bandwidthTime } : undefined}
          />
        </div>
      )}
    </div>
  );
});

export function historyTime(value?: string) {
  if (!value) return;
  const date = new Date(value);
  if (!Number.isFinite(date.getTime())) return;
  const two = (n: number) => String(n).padStart(2, '0');
  return `${two(date.getMonth() + 1)}/${two(date.getDate())} ${two(date.getHours())}:${two(date.getMinutes())}`;
}

export function getDelayButtonState(node: ProxyNode, batch: boolean) {
  if (node.testState === 'testing') {
    return {
      testing: true,
      unstable: false,
      reading: batch ? '测试中' : '取消',
      tone: 'is-testing',
      title: batch ? '正在测速' : '取消测速',
      ariaLabel: batch ? `正在测试 ${node.name} 延迟` : `取消测试 ${node.name} 延迟`
    };
  }
  if (node.testState === 'failed') {
    return {
      testing: false,
      unstable: false,
      reading: '不可用',
      tone: 'is-failed',
      title: '测试延迟',
      ariaLabel: `测试 ${node.name} 延迟，不可用`
    };
  }
  if (typeof node.delay === 'number' && node.delay > 0) {
    if (node.unstable) {
      const reading = `~${node.delay}ms`;
      return {
        testing: false,
        unstable: true,
        reading,
        tone: 'is-ok',
        title: '部分测速源超时，线路可能抖动，点击重测',
        ariaLabel: `测试 ${node.name} 延迟，当前 ${node.delay}ms，部分测速源失败可能不稳定`
      };
    }
    const reading = `${node.delay}ms`;
    const tone = node.delay <= 120 ? 'is-good' : node.delay <= 260 ? 'is-ok' : 'is-bad';
    return {
      testing: false,
      unstable: false,
      reading,
      tone,
      title: '测试延迟',
      ariaLabel: `测试 ${node.name} 延迟，当前 ${reading}`
    };
  }
  return {
    testing: false,
    unstable: false,
    reading: '',
    tone: '',
    title: '测试延迟',
    ariaLabel: `测试 ${node.name} 延迟`
  };
}
