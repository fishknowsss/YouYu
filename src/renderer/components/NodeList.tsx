import { NodeBandwidth } from '../desktop/NodeBandwidth';
import { findFastestNodeName } from '../desktop/NodeControls';
import { memo, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import type { ProxyNode } from '../../shared/ipc';

type NodeListProps = {
  nodes: ProxyNode[];
  selectionBusy: boolean;
  testingBusy: boolean;
  switchingNode?: string;
  emptyText?: string;
  onSelect: (name: string) => void;
  onTestNode: (name: string) => void;
};

// Short lists cost less to render directly. For large subscriptions, keep
// the same scrolling element, row controls and DOM order as the full list.
const windowThreshold = 320;
const overscan = 8;

export function NodeList(props: NodeListProps) {
  const { nodes, emptyText = '先更新订阅' } = props;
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
      index={index}
      count={nodes.length}
    />
  );
  if (nodes.length > windowThreshold) return <WindowedNodes nodes={nodes} row={row} />;
  return (
    <div className="node-list" role="list" aria-label="节点">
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
      // Work in CSS pixels, including system scaling. A missing final gap is
      // smaller than one row and covered by the overscan in both directions.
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

  // Tab and Shift+Tab can enter from either end. A keyboard focus and its
  // neighbours survive an independent mouse scroll or a re-sort.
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
};

const NodeRow = memo(function NodeRow({
  index,
  count,
  name,
  active,
  delay,
  testState,
  fastest,
  switching,
  selectionDisabled,
  testingBusy,
  onSelect,
  onTestNode
}: NodeRowProps) {
  const node = { name, active, delay, testState };
  const className = ['node', active ? 'active' : '', switching ? 'switching' : ''].filter(Boolean).join(' ');
  return (
    <div className={className} role="listitem" aria-posinset={index + 1} aria-setsize={count}>
      <button className="node-main" disabled={selectionDisabled} aria-pressed={active} onClick={() => onSelect(name)}>
        <span className="node-name">
          {name}
          {active && <span className="node-current-mark">当前</span>}
          {fastest && <span className="mac-node-fastest-mark">最快</span>}
        </span>
        <span className={getDelayClass(node)}>{formatDelay(node, switching)}</span>
      </button>
      <div className="mac-node-actions">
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
