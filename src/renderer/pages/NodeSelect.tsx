import { memo, useDeferredValue, useMemo, useState } from 'react';
import type { AppSnapshot, StrategyKey } from '../../shared/ipc';
import { hasActiveSubscriptionSource } from '../../shared/subscription';
import {
  buildRegionTabs,
  extractNodeRegion,
  isStrategyGroupNode,
  NodeLayoutToggle,
  NodeSortToggle,
  sortNodes,
  useNodeLayout,
  useNodeSort
} from '../desktop/NodeControls';
import { NodeNameWithFlag } from '../components/FlagIcon';
import { NodeList } from '../components/NodeList';
import { WorkspaceHeader } from '../components/WorkspaceHeader';
import { formatSubscriptionCompactText, formatSubscriptionInfo } from '../utils/subscriptionInfo';

type NodeSelectProps = {
  snapshot: AppSnapshot;
  busy: boolean;
  message: string;
  testingAll: boolean;
  switchingNode?: string;
  onSelect: (name: string) => void;
  onStrategyChange?: (strategy: StrategyKey) => void;
  onTestNode: (name: string) => void;
  onTestAll: () => void;
  onCancelTestAll: () => void;
  onRefresh: () => void;
  onCancelRefresh?: () => void;
  onToggleFavorite?: (name: string) => void;
};

export const NodeSelect = memo(NodeSelectView, areNodeSelectPropsEqual);

function NodeSelectView({
  snapshot,
  busy,
  message,
  testingAll,
  switchingNode,
  onSelect,
  onStrategyChange,
  onTestNode,
  onTestAll,
  onCancelTestAll,
  onRefresh,
  onCancelRefresh,
  onToggleFavorite
}: NodeSelectProps) {
  const [nodeSort, setNodeSort] = useNodeSort();
  const [nodeLayout, setNodeLayout] = useNodeLayout();
  const [regionKey, setRegionKey] = useState('all');
  const [filter, setFilter] = useState('');
  const query = useDeferredValue(filter.trim().toLocaleLowerCase());
  const regionTabs = useMemo(() => buildRegionTabs(snapshot.nodes), [snapshot.nodes]);
  const activeRegion = regionTabs.some((tab) => tab.key === regionKey) ? regionKey : 'all';
  const subscriptionSummary = useMemo(
    () => formatSubscriptionInfo(snapshot.subscriptionUserinfo),
    [snapshot.subscriptionUserinfo]
  );

  const nodes = useMemo(() => {
    const visible = snapshot.nodes.filter((node) => {
      if (activeRegion === 'favorites') {
        if (!node.favorite || isStrategyGroupNode(node)) return false;
      } else if (activeRegion !== 'all' && extractNodeRegion(node.name)?.key !== activeRegion) {
        return false;
      }
      if (query && !node.name.toLocaleLowerCase().includes(query)) return false;
      return true;
    });
    return sortNodes(visible, nodeSort);
  }, [snapshot.nodes, activeRegion, query, nodeSort]);

  const testProgress = useMemo(() => {
    if (!testingAll) return null;
    const targets = snapshot.nodes.filter((node) => !isStrategyGroupNode(node));
    const total = targets.length || snapshot.nodes.length;
    if (total === 0) return null;
    const completed = (targets.length ? targets : snapshot.nodes).filter(
      (node) => node.testState === 'tested' || node.testState === 'failed'
    ).length;
    return { completed, total, ratio: Math.min(1, completed / total) };
  }, [testingAll, snapshot.nodes]);

  const exitDescription =
    snapshot.status !== 'running' ? (
      '未连接'
    ) : snapshot.nodeListUnavailable || !snapshot.currentNode ? (
      '暂时无法读取出口'
    ) : (
      <span className="node-exit-summary">
        <span>当前出口：</span>
        <NodeNameWithFlag name={snapshot.currentNode} size="sm" />
      </span>
    );
  const hasSource = hasActiveSubscriptionSource(snapshot);
  const subscriptionEmptyText = hasSource
    ? snapshot.status === 'running'
      ? '先更新订阅'
      : '启动后显示节点'
    : '先保存订阅';
  const emptyText = snapshot.nodeListUnavailable
    ? '暂时无法读取节点'
    : (query || activeRegion !== 'all') && snapshot.nodes.length
      ? '没有匹配的节点'
      : subscriptionEmptyText;
  const showAutoButton = Boolean(onStrategyChange) && snapshot.nodes.length > 0;
  const isAutoStrategy = snapshot.strategy === 'auto';
  const showSubbar = regionTabs.length > 0 || testProgress !== null || subscriptionSummary !== null || showAutoButton;
  const inlineNotice = message.trim() || (snapshot.nodeListUnavailable && nodes.length ? '节点列表暂未更新' : '');

  return (
    <div className="workspace fill-space nodes-workspace">
      <WorkspaceHeader
        title="节点"
        description={exitDescription}
        actions={
          <>
            <input
              className="node-filter"
              type="search"
              aria-label="筛选节点"
              placeholder="筛选节点"
              value={filter}
              onChange={(event) => setFilter(event.target.value)}
            />
            <NodeSortToggle sort={nodeSort} onChange={setNodeSort} />
            <NodeLayoutToggle layout={nodeLayout} onChange={setNodeLayout} />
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
      <section className={`panel list-panel${showSubbar ? ' has-subbar' : ''}`}>
        {showSubbar && (
          <div className="node-subbar">
            {regionTabs.length > 0 && (
              <div className="node-region-tabs" role="group" aria-label="按地区筛选">
                {regionTabs.map((tab) => (
                  <button
                    key={tab.key}
                    type="button"
                    className={activeRegion === tab.key ? 'active' : undefined}
                    aria-pressed={activeRegion === tab.key}
                    onClick={() => setRegionKey(tab.key)}
                  >
                    <span>{tab.label}</span>
                    <small>{tab.count}</small>
                  </button>
                ))}
              </div>
            )}
            <div className="node-subbar-meta">
              {testProgress ? (
                <div className="node-test-progress" role="status" aria-live="polite">
                  <span>
                    已测 {testProgress.completed}/{testProgress.total}
                  </span>
                  <span className="node-test-track" aria-hidden="true">
                    <span style={{ transform: `scaleX(${Math.max(0.06, testProgress.ratio)})` }} />
                  </span>
                </div>
              ) : (
                subscriptionSummary && (
                  <div
                    className={`subscription-quota-inline${subscriptionSummary.expired ? ' is-danger' : subscriptionSummary.expiringSoon || subscriptionSummary.nearLimit ? ' is-warning' : ''}`}
                    title={formatSubscriptionCompactText(subscriptionSummary)}
                  >
                    <span>{formatSubscriptionCompactText(subscriptionSummary)}</span>
                  </div>
                )
              )}
              {showAutoButton && (
                <button
                  type="button"
                  className={`node-auto-button${isAutoStrategy ? ' active' : ''}`}
                  aria-pressed={isAutoStrategy}
                  disabled={Boolean(snapshot.nodeListUnavailable) || (busy && !testingAll)}
                  onClick={() => onStrategyChange?.('auto')}
                >
                  自动选点
                </button>
              )}
            </div>
          </div>
        )}
        <NodeList
          nodes={nodes}
          layout={nodeLayout}
          selectionBusy={Boolean(snapshot.nodeListUnavailable) || (busy && !testingAll)}
          testingBusy={Boolean(snapshot.nodeListUnavailable) || busy}
          switchingNode={switchingNode}
          emptyText={emptyText}
          onSelect={onSelect}
          onTestNode={onTestNode}
          onToggleFavorite={onToggleFavorite}
        />
        <div className="node-inline-toast-live" aria-live="polite" aria-atomic="true">
          {inlineNotice && (
            <p className="node-inline-toast" role="status">
              {inlineNotice}
            </p>
          )}
        </div>
      </section>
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
    previous.onStrategyChange === next.onStrategyChange &&
    previous.onTestNode === next.onTestNode &&
    previous.onTestAll === next.onTestAll &&
    previous.onCancelTestAll === next.onCancelTestAll &&
    previous.onRefresh === next.onRefresh &&
    previous.onCancelRefresh === next.onCancelRefresh &&
    previous.onToggleFavorite === next.onToggleFavorite &&
    sameNodeView(previous.snapshot, next.snapshot)
  );
}

export function sameNodeView(prev: AppSnapshot, next: AppSnapshot): boolean {
  if (prev === next) return true;
  if (
    prev.status !== next.status ||
    prev.strategy !== next.strategy ||
    prev.currentNode !== next.currentNode ||
    prev.subscriptionUrl !== next.subscriptionUrl ||
    prev.remoteSubscriptionUrl !== next.remoteSubscriptionUrl ||
    prev.activeSubscriptionId !== next.activeSubscriptionId ||
    hasActiveSubscriptionSource(prev) !== hasActiveSubscriptionSource(next) ||
    prev.subscriptionRevision !== next.subscriptionRevision ||
    prev.nodeListUnavailable !== next.nodeListUnavailable ||
    prev.nodes.length !== next.nodes.length ||
    !sameSubscriptionUserinfo(prev.subscriptionUserinfo, next.subscriptionUserinfo)
  )
    return false;
  if (prev.nodes === next.nodes) return true;
  for (let i = 0; i < prev.nodes.length; i++) {
    const a = prev.nodes[i],
      b = next.nodes[i];
    if (
      a !== b &&
      (a.name !== b.name ||
        a.delay !== b.delay ||
        a.active !== b.active ||
        Boolean(a.favorite) !== Boolean(b.favorite) ||
        a.testState !== b.testState)
    )
      return false;
  }
  return true;
}

function sameSubscriptionUserinfo(
  a: AppSnapshot['subscriptionUserinfo'],
  b: AppSnapshot['subscriptionUserinfo']
): boolean {
  if (a === b) return true;
  if (!a || !b) return false;
  return a.upload === b.upload && a.download === b.download && a.total === b.total && a.expire === b.expire;
}
