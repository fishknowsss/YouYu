import { memo, useDeferredValue, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type { AppSnapshot, StrategyKey } from '../../shared/ipc';
import { hasActiveSubscriptionSource } from '../../shared/subscription';
import {
  buildRegionTabs,
  type NodeRegionTab,
  isStrategyGroupNode,
  NodeLayoutToggle,
  NodeSortToggle,
  sortNodes,
  useNodeLayout,
  useNodeGroup,
  useNodeSort
} from '../desktop/NodeControls';
import { NodeNameWithFlag } from '../components/FlagIcon';
import type { DelayBatch } from '../hooks/useNodeTests';
import { NodeList } from '../components/NodeList';
import { WorkspaceHeader } from '../components/WorkspaceHeader';

type NodeSelectProps = {
  snapshot: AppSnapshot;
  busy: boolean;
  message: string;
  testingAll: boolean | DelayBatch;
  switchingNode?: string;
  selectingAuto?: boolean;
  onSelect: (name: string) => void;
  onStrategyChange?: (strategy: StrategyKey) => void;
  onTestNode: (name: string) => void;
  onTestAll: (targets?: string[]) => void;
  onCancelTestAll: () => void;
  onRefresh: (intent?: 'start') => void;
  onCancelStart?: () => void;
  onCancelRefresh?: () => void;
  onToggleFavorite?: (name: string) => void;
};

export const NodeSelect = memo(NodeSelectView, areNodeSelectPropsEqual);

function NodeSelectView({
  snapshot,
  busy,
  message,
  testingAll: task,
  switchingNode,
  selectingAuto,
  onSelect,
  onStrategyChange,
  onTestNode,
  onTestAll,
  onCancelTestAll,
  onRefresh,
  onCancelStart,
  onCancelRefresh,
  onToggleFavorite
}: NodeSelectProps) {
  const [nodeSort, setNodeSort] = useNodeSort();
  const [nodeLayout, setNodeLayout] = useNodeLayout();
  const { regionKey, favorites, choose } = useNodeGroup(snapshot.activeSubscriptionId);
  const [locate, setLocate] = useState(0);
  const [filter, setFilter] = useState('');
  const query = useDeferredValue(filter.trim().toLocaleLowerCase());
  const testingAll = Boolean(task);
  const batch = typeof task === 'object' ? task : undefined;
  const baseline = batch?.baseline ?? snapshot.nodes;
  const { regionTabs, regions, total } = useMemo(() => {
    const regions = new Map<string, string>();
    const regionTabs = buildRegionTabs(baseline, regions);
    return { regionTabs, regions, total: regions.size };
  }, [baseline]);
  const activeRegion = regionTabs.some((tab) => tab.key === regionKey) ? regionKey : 'all';
  const favoritesOnly = favorites && regionTabs.some((tab) => tab.key === 'favorites');
  const filtering = Boolean(query || activeRegion !== 'all' || favoritesOnly);
  const ordered = useMemo(() => {
    const visible = baseline.filter((node) => {
      if (isStrategyGroupNode(node) || (favoritesOnly && !node.favorite)) return false;
      if (activeRegion !== 'all' && regions.get(node.name) !== activeRegion) return false;
      return !query || node.name.toLocaleLowerCase().includes(query);
    });
    return sortNodes(visible, nodeSort);
  }, [baseline, favoritesOnly, activeRegion, regions, query, nodeSort]);

  const nodes = useMemo(() => {
    if (baseline === snapshot.nodes) return ordered;
    const live = new Map(snapshot.nodes.map((node) => [node.name, node]));
    return ordered.map((node) => live.get(node.name) ?? node);
  }, [ordered, baseline, snapshot.nodes]);

  const testProgress = useMemo(() => {
    if (!testingAll) return null;
    const count = batch?.targets.size ?? total;
    if (!count) return null;
    let completed = 0;
    for (const node of snapshot.nodes) {
      if (batch ? !batch.targets.has(node.name) : isStrategyGroupNode(node)) continue;
      if (node.testState === 'tested' || node.testState === 'failed') completed++;
    }
    return { completed, total: count };
  }, [testingAll, batch, total, snapshot.nodes]);

  const offline = snapshot.status === 'stopped' && total > 0;
  const exitDescription = offline ? (
    '离线预选，下次连接生效'
  ) : snapshot.status !== 'running' ? (
    '未连接'
  ) : snapshot.nodeListUnavailable || !snapshot.currentNode ? (
    '暂时无法读取出口'
  ) : (
    <button
      type="button"
      className="node-exit-summary"
      title="定位当前节点"
      onClick={() => {
        setFilter('');
        choose('all', false);
        setLocate((n) => n + 1);
      }}
    >
      <span>当前出口：</span>
      <NodeNameWithFlag name={snapshot.currentNode} size="sm" />
    </button>
  );
  const hasSource = hasActiveSubscriptionSource(snapshot);
  const cancel = onCancelStart ?? onCancelRefresh;
  const running = snapshot.status === 'running';
  const subscriptionEmptyText = hasSource ? (running ? '先更新订阅' : '启动后显示节点') : '先保存订阅';
  const emptyText = snapshot.nodeListUnavailable
    ? '暂时无法读取节点'
    : filtering && snapshot.nodes.length
      ? '没有匹配的节点'
      : subscriptionEmptyText;
  const hasNodes = total > 0;
  const showAutoButton = Boolean(onStrategyChange) && hasNodes;
  const canTest = snapshot.status === 'running' && !snapshot.nodeListUnavailable && hasNodes;
  const testingSingle = !testingAll && snapshot.nodes.some((node) => node.testState === 'testing');
  const isAutoStrategy = selectingAuto || snapshot.strategy === 'auto';
  const autoStrategyInfo = snapshot.strategies?.find((s) => s.key === 'auto');
  const autoActiveTarget = autoStrategyInfo?.now || (isAutoStrategy ? snapshot.currentNode : '');
  const autoButtonTitle = offline
    ? '下次连接使用自动节点'
    : isAutoStrategy && snapshot.status === 'running' && autoActiveTarget && autoActiveTarget !== '自动节点'
      ? `当前自动节点 ${autoActiveTarget}${autoStrategyInfo?.delay ? ` (${autoStrategyInfo.delay}ms)` : ''}`
      : '根据可用性和近期表现自动选择节点';
  const showSubbar = regionTabs.length > 0 || showAutoButton;
  const canStart = canTest && !busy && !testingSingle;
  const inlineNotice = message.trim() || (snapshot.nodeListUnavailable && nodes.length ? '节点列表暂未更新' : '');

  return (
    <div
      className="workspace fill-space nodes-workspace"
      data-working={canTest && (busy || testingAll || testingSingle || switchingNode) ? '' : undefined}
    >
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
            <div className="node-batch-actions">
              <button
                type="button"
                className="wide-button"
                disabled={!testingAll && (!canStart || !nodes.length || filter.trim().toLocaleLowerCase() !== query)}
                aria-label={testingAll ? '停止测速' : `${filtering ? '筛选测速' : '全部测速'}，${nodes.length} 个节点`}
                onClick={() =>
                  testingAll ? onCancelTestAll() : onTestAll(filtering ? nodes.map((node) => node.name) : undefined)
                }
              >
                {testProgress ? (
                  <>
                    停止
                    <span
                      className="node-test-progress"
                      role="status"
                      aria-live="polite"
                      style={{ minWidth: `${2 * String(testProgress.total).length + 1}ch` }}
                    >
                      <span className="node-sr-only">已测 </span>
                      {testProgress.completed}/{testProgress.total}
                    </span>
                  </>
                ) : (
                  `${filtering ? '测速' : '全部测速'} ${nodes.length}`
                )}
              </button>
              {filtering && !testingAll && (
                <button
                  type="button"
                  className="secondary-button node-batch-all"
                  title={`全部测速，${total} 个节点`}
                  aria-label={`全部测速，${total} 个节点`}
                  disabled={!canStart}
                  onClick={() => onTestAll()}
                >
                  全部
                </button>
              )}
            </div>
            <button
              className="secondary-button"
              data-waiting={busy && snapshot.status !== 'failed' ? '' : undefined}
              disabled={snapshot.status === 'failed' || (busy && !cancel)}
              onClick={cancel ?? (() => onRefresh(running ? undefined : 'start'))}
            >
              {onCancelStart ? '取消连接' : onCancelRefresh ? '取消更新' : running ? '更新订阅' : '启动并更新'}
            </button>
          </>
        }
      />
      <section className={`panel list-panel${showSubbar ? ' has-subbar' : ''}`}>
        {showSubbar && (
          <div className="node-subbar">
            {regionTabs.length > 0 && (
              <RegionStrip
                tabs={regionTabs}
                region={activeRegion}
                favorites={favoritesOnly}
                onSelect={(key) => {
                  if (key === 'favorites') choose(activeRegion, !favoritesOnly);
                  else choose(key, key !== 'all' && favoritesOnly);
                }}
              />
            )}
            <div className="node-subbar-meta">
              {showAutoButton && (
                <button
                  type="button"
                  className={`node-auto-button${isAutoStrategy ? ' active' : ''}`}
                  aria-pressed={isAutoStrategy}
                  aria-busy={selectingAuto || undefined}
                  title={autoButtonTitle}
                  aria-disabled={selectingAuto || undefined}
                  disabled={
                    Boolean(snapshot.nodeListUnavailable) || (busy && !selectingAuto) || testingAll || testingSingle
                  }
                  onClick={() => {
                    if (!selectingAuto) onStrategyChange?.('auto');
                  }}
                >
                  自动节点
                </button>
              )}
            </div>
          </div>
        )}
        <NodeList
          key={`${activeRegion}:${favoritesOnly}:${!!query}:${locate}`}
          nodes={nodes}
          offline={offline}
          fastestCandidates={baseline}
          layout={nodeLayout}
          selectionBusy={Boolean(snapshot.nodeListUnavailable) || (busy && !testingAll)}
          testingBusy={
            testingAll ? 'batch' : Boolean(snapshot.nodeListUnavailable) || snapshot.status !== 'running' || busy
          }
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

function RegionStrip({
  tabs,
  region,
  favorites,
  onSelect
}: {
  tabs: NodeRegionTab[];
  region: string;
  favorites: boolean;
  onSelect: (key: string) => void;
}) {
  const strip = useRef<HTMLDivElement>(null);
  const [edges, setEdges] = useState({ overflow: false, start: true, end: false });
  useLayoutEffect(() => {
    const list = strip.current;
    const wrapper = list?.parentElement;
    if (!list || !wrapper) return;
    function update() {
      if (!list || !wrapper) return;
      const overflow = list.scrollWidth > wrapper.clientWidth + 1;
      const start = list.scrollLeft < 1;
      const end = list.scrollLeft + list.clientWidth >= list.scrollWidth - 1;
      setEdges((old) =>
        old.overflow === overflow && old.start === start && old.end === end ? old : { overflow, start, end }
      );
    }
    update();
    const observer = typeof ResizeObserver === 'function' ? new ResizeObserver(update) : undefined;
    observer?.observe(wrapper);
    observer?.observe(list);
    list.addEventListener('scroll', update, { passive: true });
    return () => {
      observer?.disconnect();
      list.removeEventListener('scroll', update);
    };
  }, [tabs]);
  useLayoutEffect(() => {
    const list = strip.current;
    const selected = list
      ?.querySelectorAll<HTMLButtonElement>('[aria-pressed="true"]')
      .item(favorites && region !== 'all' ? 1 : 0);
    if (!list || !selected) return;
    const bounds = list.getBoundingClientRect(),
      tab = selected.getBoundingClientRect();
    if (tab.right > bounds.right) list.scrollLeft += tab.right - bounds.right;
    else if (tab.left < bounds.left) list.scrollLeft += tab.left - bounds.left;
  }, [region, favorites, edges.overflow]);
  function arrow(left: boolean) {
    return (
      edges.overflow && (
        <button
          type="button"
          className="node-region-step"
          aria-label={left ? '向左查看更多地区' : '向右查看更多地区'}
          disabled={left ? edges.start : edges.end}
          onClick={() => strip.current?.scrollBy({ left: left ? -176 : 176 })}
        >
          <svg
            viewBox="0 0 16 16"
            width="16"
            height="16"
            fill="none"
            stroke="currentColor"
            strokeWidth="1.5"
            strokeLinecap="round"
            strokeLinejoin="round"
            aria-hidden="true"
          >
            <path d={left ? 'M10 3 5 8l5 5' : 'm6 3 5 5-5 5'} />
          </svg>
        </button>
      )
    );
  }
  return (
    <div className="node-region-strip">
      {arrow(true)}
      <div className="node-region-tabs" role="group" aria-label="按地区和收藏筛选" ref={strip}>
        {tabs.map((tab) => {
          const selected = tab.key === 'favorites' ? favorites : region === tab.key && !(favorites && region === 'all');
          return (
            <button
              key={tab.key}
              type="button"
              className={selected ? 'active' : undefined}
              aria-pressed={selected}
              title={tab.key === 'favorites' ? '只看收藏，可同时筛选地区' : tab.label}
              onClick={() => onSelect(tab.key)}
            >
              {tab.label}
            </button>
          );
        })}
      </div>
      {arrow(false)}
    </div>
  );
}

function areNodeSelectPropsEqual(previous: NodeSelectProps, next: NodeSelectProps): boolean {
  return (
    previous.busy === next.busy &&
    previous.message === next.message &&
    previous.testingAll === next.testingAll &&
    previous.switchingNode === next.switchingNode &&
    previous.selectingAuto === next.selectingAuto &&
    previous.onSelect === next.onSelect &&
    previous.onStrategyChange === next.onStrategyChange &&
    previous.onTestNode === next.onTestNode &&
    previous.onTestAll === next.onTestAll &&
    previous.onCancelTestAll === next.onCancelTestAll &&
    previous.onRefresh === next.onRefresh &&
    previous.onCancelStart === next.onCancelStart &&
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
    prev.activeSubscriptionId !== next.activeSubscriptionId ||
    hasActiveSubscriptionSource(prev) !== hasActiveSubscriptionSource(next) ||
    prev.subscriptionRevision !== next.subscriptionRevision ||
    prev.nodeListUnavailable !== next.nodeListUnavailable ||
    prev.nodes.length !== next.nodes.length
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
        a.delayCheckedAt !== b.delayCheckedAt ||
        a.bandwidthMbps !== b.bandwidthMbps ||
        a.bandwidthCheckedAt !== b.bandwidthCheckedAt ||
        Boolean(a.unstable) !== Boolean(b.unstable) ||
        a.active !== b.active ||
        Boolean(a.favorite) !== Boolean(b.favorite) ||
        a.testState !== b.testState)
    )
      return false;
  }
  return true;
}
