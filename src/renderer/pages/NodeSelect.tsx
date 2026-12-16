import { memo, useDeferredValue, useMemo, useState } from 'react';
import type { AppSnapshot } from '../../shared/ipc';
import { NodeSortToggle, sortNodes, useNodeSort } from '../desktop/NodeControls';
import { NodeList } from '../components/NodeList';
import { WorkspaceHeader } from '../components/WorkspaceHeader';

type NodeSelectProps = {
  snapshot: AppSnapshot;
  busy: boolean;
  message: string;
  testingAll: boolean;
  switchingNode?: string;
  onSelect: (name: string) => void;
  onTestNode: (name: string) => void;
  onTestAll: () => void;
  onCancelTestAll: () => void;
  onRefresh: () => void;
  onCancelRefresh?: () => void;
};

export const NodeSelect = memo(NodeSelectView, areNodeSelectPropsEqual);

function NodeSelectView({
  snapshot,
  busy,
  message,
  testingAll,
  switchingNode,
  onSelect,
  onTestNode,
  onTestAll,
  onCancelTestAll,
  onRefresh,
  onCancelRefresh
}: NodeSelectProps) {
  const [nodeSort, setNodeSort] = useNodeSort();
  const [filter, setFilter] = useState('');
  const query = useDeferredValue(filter.trim().toLocaleLowerCase());
  const nodes = useMemo(() => {
    const visible = query
      ? snapshot.nodes.filter((node) => node.name.toLocaleLowerCase().includes(query))
      : snapshot.nodes;
    return sortNodes(visible, nodeSort);
  }, [snapshot.nodes, query, nodeSort]);
  const exitDescription =
    snapshot.status !== 'running'
      ? '未连接'
      : snapshot.nodeListUnavailable || !snapshot.currentNode
        ? '暂时无法读取出口'
        : '当前出口：' + snapshot.currentNode;
  const subscriptionEmptyText = snapshot.subscriptionUrl
    ? snapshot.status === 'running'
      ? '先更新订阅'
      : '启动后显示节点'
    : '先保存订阅';
  const emptyText = snapshot.nodeListUnavailable
    ? '暂时无法读取节点'
    : query && snapshot.nodes.length
      ? '没有匹配的节点'
      : subscriptionEmptyText;

  return (
    <div className="workspace fill-space">
      <WorkspaceHeader
        title="节点"
        description={exitDescription}
        actions={
          <>
            <NodeSortToggle sort={nodeSort} onChange={setNodeSort} />
            <input
              className="node-filter"
              type="search"
              aria-label="筛选节点"
              placeholder="筛选节点"
              value={filter}
              onChange={(event) => setFilter(event.target.value)}
            />
            <button
              className="wide-button"
              disabled={
                !testingAll &&
                (busy || snapshot.nodeListUnavailable || (snapshot.status === 'running' && !snapshot.nodes.length))
              }
              onClick={testingAll ? onCancelTestAll : onTestAll}
            >
              {testingAll ? '停止' : '全部测速'}
            </button>
            <button
              className="secondary-button"
              disabled={busy && !onCancelRefresh}
              onClick={onCancelRefresh ?? onRefresh}
            >
              {onCancelRefresh
                ? snapshot.status === 'running'
                  ? '取消更新'
                  : '取消连接'
                : snapshot.status === 'running'
                  ? '更新订阅'
                  : '启动并更新'}
            </button>
          </>
        }
      />
      <section className="panel list-panel">
        <NodeList
          nodes={nodes}
          selectionBusy={Boolean(snapshot.nodeListUnavailable) || (busy && !testingAll)}
          testingBusy={Boolean(snapshot.nodeListUnavailable) || busy}
          switchingNode={switchingNode}
          emptyText={emptyText}
          onSelect={onSelect}
          onTestNode={onTestNode}
        />
      </section>
      <p className="inline-message" role="status">
        {message || (snapshot.nodeListUnavailable && nodes.length ? '节点列表暂未更新' : ' ')}
      </p>
    </div>
  );
}

function areNodeSelectPropsEqual(previous: NodeSelectProps, next: NodeSelectProps): boolean {
  return (
    previous.busy === next.busy &&
    previous.message === next.message &&
    previous.testingAll === next.testingAll &&
    previous.switchingNode === next.switchingNode &&
    previous.onSelect === next.onSelect &&
    previous.onTestNode === next.onTestNode &&
    previous.onTestAll === next.onTestAll &&
    previous.onCancelTestAll === next.onCancelTestAll &&
    previous.onRefresh === next.onRefresh &&
    previous.onCancelRefresh === next.onCancelRefresh &&
    sameNodeView(previous.snapshot, next.snapshot)
  );
}

export function sameNodeView(prev: AppSnapshot, next: AppSnapshot): boolean {
  if (prev === next) return true;
  if (
    prev.status !== next.status ||
    prev.currentNode !== next.currentNode ||
    prev.subscriptionUrl !== next.subscriptionUrl ||
    prev.subscriptionRevision !== next.subscriptionRevision ||
    prev.nodeListUnavailable !== next.nodeListUnavailable ||
    prev.nodes.length !== next.nodes.length
  )
    return false;
  if (prev.nodes === next.nodes) return true;
  for (let i = 0; i < prev.nodes.length; i++) {
    const a = prev.nodes[i],
      b = next.nodes[i];
    if (a !== b && (a.name !== b.name || a.delay !== b.delay || a.active !== b.active || a.testState !== b.testState))
      return false;
  }
  return true;
}
