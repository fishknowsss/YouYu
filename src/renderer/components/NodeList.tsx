import { NodeBandwidth } from '../desktop/NodeBandwidth';
import { findFastestNodeName } from '../desktop/NodeControls';
import { memo } from 'react';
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

export function NodeList({
  nodes,
  selectionBusy,
  testingBusy,
  switchingNode,
  emptyText = '先更新订阅',
  onSelect,
  onTestNode
}: NodeListProps) {
  if (nodes.length === 0) {
    return <div className="empty">{emptyText}</div>;
  }

  const fastestNodeName = findFastestNodeName(nodes);
  return (
    <div className="node-list">
      {nodes.map((node) => (
        <NodeRow
          key={node.name}
          name={node.name}
          active={node.active}
          delay={node.delay}
          testState={node.testState}
          fastest={node.name === fastestNodeName}
          switching={switchingNode === node.name}
          selectionDisabled={selectionBusy || Boolean(switchingNode)}
          testingBusy={testingBusy}
          onSelect={onSelect}
          onTestNode={onTestNode}
        />
      ))}
    </div>
  );
}

type NodeRowProps = ProxyNode & {
  fastest: boolean;
  switching: boolean;
  selectionDisabled: boolean;
  testingBusy: boolean;
  onSelect: NodeListProps['onSelect'];
  onTestNode: NodeListProps['onTestNode'];
};

const NodeRow = memo(function NodeRow({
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
    <div className={className}>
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
