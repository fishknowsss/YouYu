import { useCallback, useState } from 'react';
import { SegmentedControl } from './SettingsControls';
import type { ProxyNode } from '../../shared/ipc';
import { isStrategyGroupName, regionGroups, resolveRegionGroup } from '../../shared/regionCatalog';

export type NodeSort = 'default' | 'delay';
export type NodeLayout = 'list' | 'grid';

export type NodeRegionTab = {
  key: string;
  label: string;
  count: number;
};

const SORT_STORAGE_KEY = 'youyu:mac:node-sort';
const LAYOUT_STORAGE_KEY = 'youyu:node-layout';

function readStorage<T extends string>(key: string, valid: readonly T[], fallback: T): T {
  try {
    const value = localStorage.getItem(key) as T | null;
    return value && valid.includes(value) ? value : fallback;
  } catch {
    return fallback;
  }
}

function writeStorage(key: string, value: string): void {
  try {
    localStorage.setItem(key, value);
  } catch {
    // Restricted storage environment.
  }
}

export function useNodeGroup(profile?: string) {
  const key = 'youyu:node-group:' + (profile ?? 'local');
  const [group, setGroup] = useState(() => {
    try {
      return localStorage.getItem(key) || 'all';
    } catch {
      return 'all';
    }
  });
  const choose = (region: string, favorites: boolean) => {
    const value = (favorites ? 'favorites:' : '') + region;
    setGroup(value);
    writeStorage(key, value);
  };
  return { regionKey: group.replace(/^favorites:/, ''), favorites: group.startsWith('favorites:'), choose };
}

export function useNodeSort(): [NodeSort, (next: NodeSort) => void] {
  const [sort, setSortState] = useState<NodeSort>(() => readStorage(SORT_STORAGE_KEY, ['default', 'delay'], 'default'));
  const setSort = useCallback((next: NodeSort) => {
    setSortState(next);
    writeStorage(SORT_STORAGE_KEY, next);
  }, []);
  return [sort, setSort];
}

export function useNodeLayout(): [NodeLayout, (next: NodeLayout) => void] {
  const [layout, setLayoutState] = useState<NodeLayout>(() =>
    readStorage(LAYOUT_STORAGE_KEY, ['list', 'grid'], 'list')
  );
  const setLayout = useCallback((next: NodeLayout) => {
    setLayoutState(next);
    writeStorage(LAYOUT_STORAGE_KEY, next);
  }, []);
  return [layout, setLayout];
}

export function isStrategyGroupNode(node: Pick<ProxyNode, 'name'>): boolean {
  return isStrategyGroupName(node.name);
}

export function extractNodeRegion(name: string): { key: string; label: string } | null {
  return resolveRegionGroup(name);
}

export function buildRegionTabs(nodes: ProxyNode[], regions?: Map<string, string>): NodeRegionTab[] {
  const counts = new Map<string, { label: string; count: number }>();
  let favoriteCount = 0;
  let total = 0;
  for (const node of nodes) {
    if (isStrategyGroupNode(node)) continue;
    total++;
    if (node.favorite) favoriteCount += 1;
    const region = extractNodeRegion(node.name);
    if (!region) continue;
    regions?.set(node.name, region.key);
    const entry = counts.get(region.key);
    if (entry) entry.count += 1;
    else counts.set(region.key, { label: region.label, count: 1 });
  }
  if (counts.size < 2 && favoriteCount === 0) return [];
  const tabs: NodeRegionTab[] = [{ key: 'all', label: '全部', count: total }];
  if (favoriteCount > 0) {
    tabs.push({ key: 'favorites', label: '已收藏', count: favoriteCount });
  }
  if (counts.size >= 2) {
    for (const group of regionGroups) {
      const entry = counts.get(group.key);
      if (entry) tabs.push({ key: group.key, label: entry.label, count: entry.count });
    }
  }
  return tabs;
}

function nodeGroupRank(node: ProxyNode): number {
  if (isStrategyGroupNode(node)) return 0;
  if (node.favorite) return 1;
  return 2;
}

function delayRank(node: ProxyNode): number {
  if (isStrategyGroupNode(node)) return -1;
  if (node.testState === 'failed') return 3;
  if (typeof node.delay === 'number' && node.delay > 0) return node.unstable ? 1 : 0;
  return 2;
}

export function sortNodes(nodes: ProxyNode[], sort: NodeSort): ProxyNode[] {
  if (nodes.length < 2) return nodes;
  const hasFavorite = nodes.some((node) => Boolean(node.favorite) && !isStrategyGroupNode(node));
  if (sort !== 'delay' && !hasFavorite) return nodes;
  const rank = sort === 'delay' ? delayRank : nodeGroupRank;
  return nodes
    .map((node) => ({ node, rank: rank(node) }))
    .sort((a, b) => {
      const diff = a.rank - b.rank;
      if (diff || sort !== 'delay' || (a.rank !== 0 && a.rank !== 1)) return diff;
      return (a.node.delay ?? 0) - (b.node.delay ?? 0);
    })
    .map(({ node }) => node);
}

export function findFastestNodeName(nodes: ProxyNode[]): string | undefined {
  let validCount = 0;
  let bestName: string | undefined;
  let bestDelay = Number.POSITIVE_INFINITY;
  for (const node of nodes) {
    if (isStrategyGroupNode(node) || node.testState === 'failed' || node.testState === 'testing' || node.unstable)
      continue;
    if (typeof node.delay !== 'number' || node.delay <= 0) continue;
    validCount += 1;
    if (node.delay < bestDelay) {
      bestDelay = node.delay;
      bestName = node.name;
    }
  }
  return validCount >= 2 ? bestName : undefined;
}

const sortOptions = [
  { value: 'default', label: '默认' },
  { value: 'delay', label: '按延迟' }
] as const;

const layoutOptions = [
  {
    value: 'list',
    label: '列表视图',
    icon: (
      <svg viewBox="0 0 16 16" aria-hidden="true">
        <path d="M2.5 4h11M2.5 8h11M2.5 12h11" />
      </svg>
    )
  },
  {
    value: 'grid',
    label: '网格视图',
    icon: (
      <svg viewBox="0 0 16 16" aria-hidden="true">
        <rect x="2.2" y="2.2" width="4.6" height="4.6" rx="1" />
        <rect x="9.2" y="2.2" width="4.6" height="4.6" rx="1" />
        <rect x="2.2" y="9.2" width="4.6" height="4.6" rx="1" />
        <rect x="9.2" y="9.2" width="4.6" height="4.6" rx="1" />
      </svg>
    )
  }
] as const;

export function NodeSortToggle({ sort, onChange }: { sort: NodeSort; onChange: (next: NodeSort) => void }) {
  return (
    <SegmentedControl
      label="节点排序"
      className="mac-node-sort"
      value={sort}
      options={sortOptions}
      onChange={onChange}
    />
  );
}

export function NodeLayoutToggle({ layout, onChange }: { layout: NodeLayout; onChange: (next: NodeLayout) => void }) {
  return (
    <SegmentedControl
      label="视图布局"
      className="node-layout-toggle"
      value={layout}
      options={layoutOptions}
      onChange={onChange}
    />
  );
}
