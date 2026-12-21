import { NodeBandwidth } from '../desktop/NodeBandwidth';
import { findFastestNodeName, isStrategyGroupNode, type NodeLayout } from '../desktop/NodeControls';
import { memo, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import type { ProxyNode } from '../../shared/ipc';

type NodeListProps = {
  nodes: ProxyNode[];
  layout?: NodeLayout;
  selectionBusy: boolean;
  testingBusy: boolean;
  switchingNode?: string;
  emptyText?: string;
  onSelect: (name: string) => void;
  onTestNode: (name: string) => void;
  onToggleFavorite?: (name: string) => void;
};

const windowThreshold = 320;
const overscan = 8;

export function NodeList(props: NodeListProps) {
  const { nodes, layout = 'list', emptyText = '先更新订阅' } = props;
  const fastest = useMemo(() => findFastestNodeName(nodes), [nodes]);
  if (!nodes.length) return <div className="empty">{emptyText}</div>;
  const row = (node: ProxyNode, index: number) => (
    <NodeRow
      key={'node:' + node.name}
      {...node}
      fastest={node.name === fastest}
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
  if (layout === 'list' && nodes.length > windowThreshold) return <WindowedNodes nodes={nodes} row={row} />;
  return (
    <div className={`node-list${layout === 'grid' ? ' is-grid' : ''}`} role="list" aria-label="节点">
      {nodes.map(row)}
    </div>
  );
}

function WindowedNodes({ nodes, row }: { nodes: ProxyNode[]; row: (node: ProxyNode, index: number) => ReactNode }) {
  const list = useRef<HTMLDivElement>(null);
  const [range, setRange] = useState({ start: 0, end: 3 * overscan });
  const [focus, setFocus] = useState<string>();
  const currentIndex = useMemo(() => nodes.findIndex((node) => node.active), [nodes]);
  const focusIndex = useMemo(() => (focus ? nodes.findIndex((node) => node.name === focus) : -1), [nodes, focus]);
  const count = nodes.length;

  useLayoutEffect(() => {
    const element = list.current!;
    const update = () => {
      const pitch = element.scrollHeight / count;
      if (!pitch) return;
      const first = Math.floor(element.scrollTop / pitch / overscan) * overscan;
      const start = Math.max(0, first - overscan);
      const end = Math.min(count, first + Math.ceil(element.clientHeight / pitch) + 2 * overscan);
      setRange((last) => (last.start === start && last.end === end ? last : { start, end }));
    };
    const observer = new ResizeObserver(update);
    observer.observe(element);
    element.addEventListener('scroll', update, { passive: true });
    update();
    return () => {
      observer.disconnect();
      element.removeEventListener('scroll', update);
    };
  }, [count]);

  const mounted = new Set([0, count - 1, currentIndex, focusIndex - 1, focusIndex, focusIndex + 1]);
  for (let i = range.start; i < range.end; i++) mounted.add(i);
  let next = 0;
  const rows: ReactNode[] = [];
  for (const index of [...mounted].sort((a, b) => a - b)) {
    if (index < 0 || index >= count) continue;
    if (index > next) {
      rows.push(
        <div
          key={next}
          aria-hidden="true"
          style={{
            height: 'calc(' + (index - next) + ' * (var(--node-height) + var(--node-gap)) - var(--node-gap))'
          }}
        />
      );
    }
    rows.push(row(nodes[index], index));
    next = index + 1;
  }
  return (
    <div
      ref={list}
      className="node-list windowed"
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
      {rows}
    </div>
  );
}

type NodeRowProps = ProxyNode & {
  index: number;
  count: number;
  fastest: boolean;
  switching: boolean;
  selectionDisabled: boolean;
  testingBusy: boolean;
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
  testState,
  fastest,
  switching,
  selectionDisabled,
  testingBusy,
  onSelect,
  onTestNode,
  onToggleFavorite
}: NodeRowProps) {
  const node = { name, active, favorite, delay, testState };
  const canFavorite = Boolean(onToggleFavorite) && !isStrategyGroupNode(node);
  const className = ['node', active ? 'active' : '', switching ? 'switching' : ''].filter(Boolean).join(' ');
  return (
    <div className={className} role="listitem" aria-posinset={index + 1} aria-setsize={count}>
      <button className="node-main" disabled={selectionDisabled} aria-pressed={active} onClick={() => onSelect(name)}>
        <span className="node-name">
          <span className="node-name-text">{name}</span>
          {active && <span className="node-current-mark">当前</span>}
          {fastest && <span className="mac-node-fastest-mark">最快</span>}
        </span>
        <span className={getDelayClass(node)}>{formatDelay(node, switching)}</span>
      </button>
      <div className="mac-node-actions">
        {canFavorite && (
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
                strokeWidth="1.4"
                strokeLinecap="round"
                strokeLinejoin="round"
              />
            </svg>
          </button>
        )}
        <button
          className="node-test"
          disabled={testingBusy || switching}
          aria-label={name + ' 测速'}
          onClick={() => onTestNode(name)}
        >
          测速
        </button>
        <NodeBandwidth nodeName={name} disabled={testingBusy || switching} />
      </div>
    </div>
  );
});

function formatDelay(node: ProxyNode, switching: boolean): string {
  if (switching) return '切换中';
  if (node.testState === 'testing') return '测速中';
  if (typeof node.delay === 'number') return `${node.delay}ms`;
  if (node.testState === 'failed') return '不可用';
  return '未测';
}

function getDelayClass(node: ProxyNode): string {
  if (node.testState === 'testing') return 'delay delay-testing';
  if (node.testState === 'failed') return 'delay delay-failed';
  if (typeof node.delay !== 'number') return 'delay delay-unknown';
  if (node.delay <= 120) return 'delay delay-good';
  if (node.delay <= 260) return 'delay delay-ok';
  return 'delay delay-bad';
}
