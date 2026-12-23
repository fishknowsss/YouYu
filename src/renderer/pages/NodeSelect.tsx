import { memo, useDeferredValue, useMemo, useState } from 'react';
import type { AppSnapshot, PolicyGroupView, ProxyNode } from '../../shared/ipc';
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
  onSelectGroupNode?: (group: string, node: string) => void;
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
  onSelectGroupNode,
  onTestNode,
  onTestAll,
  onCancelTestAll,
  onRefresh,
  onCancelRefresh,
  onToggleFavorite
}: NodeSelectProps) {
  const [nodeSort, setNodeSort] = useNodeSort();
  const [nodeLayout, setNodeLayout] = useNodeLayout();
  const [selectedGroupName, setSelectedGroupName] = useState('');
  const [regionKey, setRegionKey] = useState('all');
  const [filter, setFilter] = useState('');
  const query = useDeferredValue(filter.trim().toLocaleLowerCase());
  const policyGroups = useMemo(() => snapshot.policyGroups ?? [], [snapshot.policyGroups]);
  const activePolicyGroup = useMemo(
    () => (selectedGroupName ? policyGroups.find((group) => group.name === selectedGroupName) : undefined),
    [policyGroups, selectedGroupName]
  );
  const baseSelectableNodes = useMemo<ProxyNode[]>(
    () => buildSelectableNodes(snapshot.nodes, activePolicyGroup),
    [activePolicyGroup, snapshot.nodes]
  );
  const regionTabs = useMemo(() => buildRegionTabs(baseSelectableNodes), [baseSelectableNodes]);
  const activeRegion = regionTabs.some((tab) => tab.key === regionKey) ? regionKey : 'all';
  const subscriptionSummary = useMemo(
    () => formatSubscriptionInfo(snapshot.subscriptionUserinfo),
    [snapshot.subscriptionUserinfo]
  );

  const nodes = useMemo(() => {
    const visible = baseSelectableNodes.filter((node) => {
      if (activeRegion === 'favorites') {
        if (!node.favorite || isStrategyGroupNode(node)) return false;
      } else if (activeRegion !== 'all' && extractNodeRegion(node.name)?.key !== activeRegion) {
        return false;
      }
      if (query && !node.name.toLocaleLowerCase().includes(query)) return false;
      return true;
    });
    return sortNodes(visible, nodeSort);
  }, [baseSelectableNodes, activeRegion, query, nodeSort]);

  function handleSelectGroupTarget(group: string, node: string) {
    if (onSelectGroupNode) {
      onSelectGroupNode(group, node);
      return;
    }
    void window.youyu?.selectGroupNode(group, node);
  }

  function handleNodeSelect(name: string) {
    if (activePolicyGroup) {
      handleSelectGroupTarget(activePolicyGroup.name, name);
      return;
    }
    onSelect(name);
  }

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
    : (query || activeRegion !== 'all') && baseSelectableNodes.length
      ? '没有匹配的节点'
      : subscriptionEmptyText;
  const showPolicyBar = policyGroups.length > 0;
  const showSubbar = regionTabs.length > 0 || testProgress !== null || subscriptionSummary !== null;

  return (
    <div className="workspace fill-space">
      <WorkspaceHeader
        title="节点"
        description={exitDescription}
        actions={
          <>
            <NodeSortToggle sort={nodeSort} onChange={setNodeSort} />
            <NodeLayoutToggle layout={nodeLayout} onChange={setNodeLayout} />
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
      <section
        className={`panel list-panel${showPolicyBar && showSubbar ? ' has-two-bars' : showPolicyBar || showSubbar ? ' has-subbar' : ''}`}
      >
        {showPolicyBar && (
          <div className="node-policy-bar">
            <div className="node-policy-tabs" role="group" aria-label="策略组">
              <button
                type="button"
                className={!activePolicyGroup ? 'active' : undefined}
                aria-pressed={!activePolicyGroup}
                onClick={() => setSelectedGroupName('')}
              >
                节点选择
              </button>
              {policyGroups.map((group) => {
                const selected = activePolicyGroup?.name === group.name;
                return (
                  <button
                    key={group.name}
                    type="button"
                    className={`${selected ? 'active' : ''}${group.isCustom ? ' is-custom' : ''}`.trim() || undefined}
                    aria-pressed={selected}
                    onClick={() => setSelectedGroupName(group.name)}
                  >
                    <span>{group.name}</span>
                    {group.isCustom && <i className="policy-custom-dot" aria-hidden="true" />}
                  </button>
                );
              })}
            </div>
            {activePolicyGroup && (
              <div className="node-policy-status">
                <span className="node-policy-current">
                  {activePolicyGroup.isCustom ? (
                    <>
                      <span>独立：</span>
                      <NodeNameWithFlag name={activePolicyGroup.current} size="sm" />
                    </>
                  ) : (
                    <>
                      <span>跟随主组</span>
                      {activePolicyGroup.resolvedNode && (
                        <>
                          <span> · </span>
                          <NodeNameWithFlag name={activePolicyGroup.resolvedNode} size="sm" />
                        </>
                      )}
                    </>
                  )}
                </span>
                {activePolicyGroup.isCustom && (
                  <button
                    type="button"
                    className="secondary-button node-policy-reset"
                    disabled={Boolean(switchingNode) || (busy && !testingAll)}
                    onClick={() => handleSelectGroupTarget(activePolicyGroup.name, '')}
                  >
                    跟随主组
                  </button>
                )}
              </div>
            )}
          </div>
        )}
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
          </div>
        )}
        <NodeList
          nodes={nodes}
          layout={nodeLayout}
          selectionBusy={Boolean(snapshot.nodeListUnavailable) || (busy && !testingAll)}
          testingBusy={Boolean(snapshot.nodeListUnavailable) || busy}
          switchingNode={switchingNode}
          emptyText={emptyText}
          onSelect={handleNodeSelect}
          onTestNode={onTestNode}
          onToggleFavorite={onToggleFavorite}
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
    previous.onSelectGroupNode === next.onSelectGroupNode &&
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
    prev.currentNode !== next.currentNode ||
    prev.subscriptionUrl !== next.subscriptionUrl ||
    prev.remoteSubscriptionUrl !== next.remoteSubscriptionUrl ||
    prev.activeSubscriptionId !== next.activeSubscriptionId ||
    hasActiveSubscriptionSource(prev) !== hasActiveSubscriptionSource(next) ||
    prev.subscriptionRevision !== next.subscriptionRevision ||
    prev.nodeListUnavailable !== next.nodeListUnavailable ||
    prev.nodes.length !== next.nodes.length ||
    !sameSubscriptionUserinfo(prev.subscriptionUserinfo, next.subscriptionUserinfo) ||
    !samePolicyGroups(prev.policyGroups, next.policyGroups)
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

function buildSelectableNodes(nodes: ProxyNode[], activePolicyGroup?: PolicyGroupView): ProxyNode[] {
  if (!activePolicyGroup) return nodes;
  const activeTarget = activePolicyGroup.current;
  const concreteNodes = nodes
    .filter((node) => !isStrategyGroupNode(node))
    .map((node) => ({
      ...node,
      active: node.name === activeTarget
    }));
  const quickTargets: ProxyNode[] = [];
  if (activePolicyGroup.options.includes('DIRECT') && !concreteNodes.some((node) => node.name === 'DIRECT')) {
    quickTargets.push({
      name: 'DIRECT',
      active: activeTarget === 'DIRECT'
    });
  }
  return [...quickTargets, ...concreteNodes];
}

function samePolicyGroups(a?: PolicyGroupView[], b?: PolicyGroupView[]): boolean {
  if (a === b) return true;
  const listA = a ?? [];
  const listB = b ?? [];
  if (listA.length !== listB.length) return false;
  for (let i = 0; i < listA.length; i++) {
    const x = listA[i];
    const y = listB[i];
    if (
      x !== y &&
      (x.name !== y.name ||
        x.current !== y.current ||
        x.defaultTarget !== y.defaultTarget ||
        x.isCustom !== y.isCustom ||
        x.resolvedNode !== y.resolvedNode ||
        x.options.length !== y.options.length)
    ) {
      return false;
    }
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
