import { useCallback, useState } from 'react';
import type { ProxyNode } from '../../../src/shared/ipc';

export type MacNodeSort = 'default' | 'delay';

const STORAGE_KEY = 'youyu:mac:node-sort';

function readInitialSort(): MacNodeSort {
  try {
    return localStorage.getItem(STORAGE_KEY) === 'delay' ? 'delay' : 'default';
  } catch {
    return 'default';
  }
}

export function useMacNodeSort(): [MacNodeSort, (next: MacNodeSort) => void] {
  const [sort, setSortState] = useState<MacNodeSort>(readInitialSort);
  const setSort = useCallback((next: MacNodeSort) => {
    setSortState(next);
    try {
      localStorage.setItem(STORAGE_KEY, next);
    } catch {
      // Ignore storage failures in restricted contexts.
    }
  }, []);
  return [sort, setSort];
}

function isStrategyGroupNode(node: ProxyNode): boolean {
  const name = node.name.trim();
  return name === '自动选择' || name === 'DIRECT' || name === 'REJECT';
}

function delayRank(node: ProxyNode): number {
  if (isStrategyGroupNode(node)) return -1;
  if (node.testState === 'failed') return 2;
  if (typeof node.delay === 'number' && node.delay > 0) return 0;
  return 1;
}

export function sortMacNodes(nodes: ProxyNode[], sort: MacNodeSort): ProxyNode[] {
  if (sort !== 'delay' || nodes.length < 2) return nodes;
  return nodes
    .map((node, index) => ({ node, index }))
    .sort((a, b) => {
      const ra = delayRank(a.node);
      const rb = delayRank(b.node);
      if (ra !== rb) return ra - rb;
      if (ra === 0) {
        const da = a.node.delay ?? Number.POSITIVE_INFINITY;
        const db = b.node.delay ?? Number.POSITIVE_INFINITY;
        if (da !== db) return da - db;
      }
      return a.index - b.index;
    })
    .map((entry) => entry.node);
}

export function findFastestNodeName(nodes: ProxyNode[]): string | undefined {
  let validCount = 0;
  let bestName: string | undefined;
  let bestDelay = Number.POSITIVE_INFINITY;
  for (const node of nodes) {
    if (isStrategyGroupNode(node) || node.testState === 'failed') continue;
    if (typeof node.delay !== 'number' || node.delay <= 0) continue;
    validCount += 1;
    if (node.delay < bestDelay) {
      bestDelay = node.delay;
      bestName = node.name;
    }
  }
  return validCount >= 2 ? bestName : undefined;
}

export function MacNodeSortToggle({
  sort,
  onChange
}: {
  sort: MacNodeSort;
  onChange: (next: MacNodeSort) => void;
}) {
  return (
    <div className="mac-node-sort" role="group" aria-label="节点排序">
      <button
        type="button"
        className={sort === 'default' ? 'active' : undefined}
        aria-pressed={sort === 'default'}
        onClick={() => onChange('default')}
      >
        默认
      </button>
      <button
        type="button"
        className={sort === 'delay' ? 'active' : undefined}
        aria-pressed={sort === 'delay'}
        onClick={() => onChange('delay')}
      >
        按延迟
      </button>
    </div>
  );
}
