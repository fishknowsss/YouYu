import { Fragment, memo, useLayoutEffect, useMemo, useRef, useState } from 'react';
import type {
  AppSnapshot,
  ConnectivityCategory,
  ConnectivityResult,
  ConnectivityServiceKey,
  ConnectivityStatus
} from '../../shared/ipc';
import { connectivityServices as services } from '../../shared/connectivity';
import { NodeNameWithFlag } from '../components/FlagIcon';
import { WorkspaceHeader } from '../components/WorkspaceHeader';
import { CurrentBandwidth } from '../desktop/NodeBandwidth';
import { followTestSession } from '../testSession';
import { createOperationRequest } from '../operationRequest';

type TestPageProps = {
  snapshot: AppSnapshot;
};

type TestRow = ConnectivityResult & {
  testing?: boolean;
  stopping?: boolean;
};

type TestResults = Record<ConnectivityServiceKey, TestRow>;
type RunKey = ConnectivityServiceKey | 'all';
type Run = { id: string; stopping: boolean; restored?: boolean };
type TestCategoryFilter = 'all' | 'ai' | 'special' | 'global' | 'issues';

const maxCacheEntries = 12;
const connectivityCache = new Map<string, { results: TestResults; activeKey: ConnectivityServiceKey }>();

const categoryFilters: Array<{ key: TestCategoryFilter; label: string }> = [
  { key: 'all', label: '全部' },
  { key: 'ai', label: 'AI' },
  { key: 'special', label: '专项' },
  { key: 'global', label: '国际' },
  { key: 'issues', label: '异常' }
];

export function useConnectivityCacheLifecycle(snapshot: AppSnapshot) {
  useLayoutEffect(() => {
    function clear() {
      connectivityCache.clear();
    }
    window.addEventListener('pagehide', clear);
    return () => {
      window.removeEventListener('pagehide', clear);
      clear();
    };
  }, [
    snapshot.status,
    snapshot.subscriptionUrl,
    snapshot.subscriptionRevision,
    snapshot.activeSubscriptionId,
    snapshot.currentNode,
    snapshot.mode,
    snapshot.strategy
  ]);
}

export const TestPage = memo(TestPageView, areTestPagePropsEqual);

function TestPageView({ snapshot }: TestPageProps) {
  const cacheKey = getConnectivityCacheKey(snapshot);
  return <TestPageContent key={cacheKey} snapshot={snapshot} cacheKey={cacheKey} />;
}

function areTestPagePropsEqual(previous: TestPageProps, next: TestPageProps): boolean {
  return getConnectivityCacheKey(previous.snapshot) === getConnectivityCacheKey(next.snapshot);
}

function TestPageContent({ snapshot, cacheKey }: TestPageProps & { cacheKey: string }) {
  const [results, setResults] = useState<TestResults>(() => getCachedResults(cacheKey));
  const [activeKey, setActiveKey] = useState<ConnectivityServiceKey>(() => getCachedActiveKey(cacheKey));
  const [categoryFilter, setCategoryFilter] = useState<TestCategoryFilter>('all');
  const [copied, setCopied] = useState(false);
  const [batch, setBatch] = useState<'idle' | 'testing' | 'stopping'>('idle');
  const busyAll = batch !== 'idle';
  const activeRef = useRef(true);
  const copyTimerRef = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const [runs] = useState(() => new Map<RunKey, Run>());
  const proxyReady = snapshot.status === 'running';
  const allRows = useMemo(() => services.map((service) => results[service.key]), [results]);
  const busySingle = !busyAll && allRows.some((row) => row.testing);
  const rows = filterTestRows(allRows, categoryFilter, busyAll);
  const active = rows.find((row) => row.key === activeKey) ?? rows[0] ?? results[activeKey];
  const summary = useMemo(() => getSummary(allRows), [allRows]);
  const testedCount = allRows.filter((row) => row.status !== 'untested').length;
  const nodeName = snapshot.mode === 'direct' || snapshot.strategy === 'direct' ? '直连' : snapshot.currentNode;

  useLayoutEffect(() => {
    activeRef.current = true;
    function discard() {
      clearTimeout(copyTimerRef.current);
      for (const run of runs.values()) {
        if (!run.stopping) void window.youyu?.cancelOperation?.(run.id).catch(() => false);
      }
      runs.clear();
    }
    function suspend() {
      discard();
      connectivityCache.clear();
      setResults(initialResults);
      setBatch('idle');
      setCopied(false);
    }
    const detach =
      proxyReady &&
      followTestSession('sites', (state) => {
        const owned = new Set<RunKey>();
        for (const [key, run] of runs) {
          if (run.restored) runs.delete(key);
          else owned.add(key);
        }
        if (owned.has('all')) return false;
        const next = createInitialResults();
        for (const task of state.running ?? []) {
          const key = (task.target || 'all') as RunKey;
          if (owned.has(key)) continue;
          runs.set(key, { id: task.requestId, stopping: false, restored: true });
          if (key === 'all') {
            for (const row of Object.values(next)) row.testing = true;
          } else if (next[key]) next[key].testing = true;
        }
        for (const row of state.sites ?? []) if (next[row.key]) next[row.key] = row;
        const current = getCachedResults(cacheKey);
        for (const key of owned) if (key !== 'all') next[key] = current[key];
        if (state.sites || state.running || Object.values(current).some((row) => row.testing)) {
          setCachedResults(cacheKey, next);
          setResults(next);
          setBatch(runs.has('all') ? 'testing' : 'idle');
        }
        return Array.from(runs.values()).some((run) => run.restored);
      });
    if (!detach) window.addEventListener('pagehide', suspend);
    return () => {
      activeRef.current = false;
      if (detach) {
        detach();
        clearTimeout(copyTimerRef.current);
        runs.clear();
        return;
      }
      window.removeEventListener('pagehide', suspend);
      discard();
      setCachedResults(cacheKey, finishPending(getCachedResults(cacheKey), 'all'));
    };
  }, [cacheKey, runs, proxyReady]);

  function commitResults(next: TestResults) {
    setCachedResults(cacheKey, next);
    setResults(next);
    setCopied(false);
  }

  async function test(key: RunKey) {
    const api = window.youyu;
    if (!api || !proxyReady || runs.has('all') || (key === 'all' ? runs.size : runs.has(key))) return;
    const request = createOperationRequest();
    const run = { id: request.requestId, stopping: false };
    runs.set(key, run);
    const ownsRequest = () => !run.stopping && runs.get(key) === run;
    if (key === 'all') {
      setBatch('testing');
      commitResults(createInitialResults(true));
    } else {
      selectActiveKey(key);
      commitResults({ ...getCachedResults(cacheKey), [key]: { ...initialResults[key], testing: true } });
    }

    function publish(incoming: ConnectivityResult[]) {
      if (!ownsRequest()) return;
      const next = { ...getCachedResults(cacheKey) };
      for (const result of incoming) {
        const row = next[result.key];
        if ((key === 'all' || result.key === key) && row?.testing)
          next[result.key] = { ...row, ...result, testing: false };
      }
      commitResults(next);
    }

    let failure: unknown = '未收到测试结果';
    try {
      if (key === 'all') publish(await api.testAllConnectivity(request, (result) => publish([result])));
      else publish([await api.testConnectivity(key, request)]);
    } catch (error) {
      failure = error;
    }
    if (!ownsRequest()) return;
    runs.delete(key);
    if (key === 'all') setBatch('idle');
    commitResults(finishPending(getCachedResults(cacheKey), key, failure));
  }

  async function stop(key: RunKey) {
    const run = runs.get(key);
    if (!run || run.stopping) return;
    run.stopping = true;
    if (key === 'all') setBatch('stopping');
    else {
      const current = getCachedResults(cacheKey);
      commitResults({ ...current, [key]: { ...current[key], stopping: true } });
    }
    await window.youyu?.cancelOperation?.(run.id).catch(() => false);
    if (runs.get(key) !== run) return;
    runs.delete(key);
    if (key === 'all') setBatch('idle');
    commitResults(finishPending(getCachedResults(cacheKey), key));
  }

  async function copySummary() {
    if (testedCount === 0 || !navigator.clipboard?.writeText) return;
    try {
      await navigator.clipboard.writeText(formatSummaryText(nodeName, allRows, summary));
      if (!activeRef.current || results !== getCachedResults(cacheKey)) return;
      setCopied(true);
      clearTimeout(copyTimerRef.current);
      copyTimerRef.current = setTimeout(() => {
        if (activeRef.current) setCopied(false);
      }, 1800);
    } catch {
      // Clipboard denied in headless/sandbox environments.
    }
  }

  function selectActiveKey(key: ConnectivityServiceKey) {
    setCachedActiveKey(cacheKey, key);
    setActiveKey(key);
  }

  const headerDescription = !proxyReady ? (
    '开启代理后可测各站点连通状态'
  ) : (
    <span className="test-header-node">
      <span>当前线路</span>
      <NodeNameWithFlag name={nodeName} size="sm" />
      {busyAll && <span className="test-progress">{`已测 ${testedCount}/${services.length}`}</span>}
    </span>
  );

  return (
    <section className="workspace advanced-workspace test-workspace" aria-label="测试">
      <WorkspaceHeader
        title="测试"
        description={headerDescription}
        actions={
          <>
            <CurrentBandwidth snapshot={snapshot} />
            <button
              type="button"
              className="secondary-button test-copy-button"
              disabled={testedCount === 0}
              onClick={() => void copySummary()}
            >
              {copied ? '已复制' : '复制摘要'}
            </button>
            <button
              type="button"
              className="wide-button"
              disabled={!window.youyu?.testAllConnectivity || !proxyReady || batch === 'stopping' || busySingle}
              onClick={() => void (busyAll ? stop('all') : test('all'))}
              aria-pressed={busyAll}
              data-waiting={busySingle || undefined}
              title={busyAll ? '停止站点测试' : `测试全部 ${services.length} 个站点`}
            >
              {batch === 'stopping' ? '停止中' : busyAll ? '停止' : '测全部'}
            </button>
          </>
        }
      />

      <div className="test-panel">
        <div className="test-overview-bar">
          <div className="test-summary" aria-label="测试概览">
            <SummaryItem label="可用" value={summary.available} tone="available" />
            <SummaryItem label="受限" value={summary.blocked} tone="failed" />
            <SummaryItem label="出口" value={summary.ipCount} />
            <SummaryItem label="平均" value={summary.averageMs ? `${summary.averageMs} ms` : '-'} />
          </div>
          <div className="test-filter-tabs" role="group" aria-label="站点分类筛选">
            {categoryFilters.map((item) => (
              <button
                key={item.key}
                type="button"
                className={categoryFilter === item.key ? 'active' : undefined}
                aria-pressed={categoryFilter === item.key}
                onClick={() => setCategoryFilter(item.key)}
              >
                {item.label}
              </button>
            ))}
          </div>
        </div>

        <div className="route-test-table" role="table" aria-label="网站分流测试">
          <div className="route-test-head" role="rowgroup">
            <div className="route-test-head-row" role="row">
              <span role="columnheader">网站</span>
              <span role="columnheader">类型</span>
              <span role="columnheader">状态</span>
              <span role="columnheader">出口 IP</span>
              <span role="columnheader">归属地</span>
              <span role="columnheader">耗时</span>
              <span role="columnheader">策略链</span>
              <span role="columnheader" aria-label="操作" />
            </div>
          </div>
          <div className={`route-test-body${categoryFilter !== 'all' ? ' is-filtered' : ''}`} role="rowgroup">
            {rows.length === 0 ? (
              <div className="route-test-empty">
                {categoryFilter === 'issues' ? '当前没有受限或失败站点' : '该分类下暂无站点'}
              </div>
            ) : (
              rows.map((row) => {
                const isUntested = !row.testing && row.status === 'untested';
                const hasTiming = typeof row.timings.totalMs === 'number' && row.timings.totalMs > 0;
                const hasChains = Boolean(row.chains?.length);
                const retryLabel = row.stopping
                  ? '取消中'
                  : !row.testing
                    ? '重新测试'
                    : busyAll
                      ? '正在测试'
                      : '取消测试';
                return (
                  <div
                    key={row.key}
                    className={`route-test-row ${active.key === row.key ? 'active' : ''}`}
                    role="row"
                    tabIndex={0}
                    aria-selected={active.key === row.key}
                    onClick={() => selectActiveKey(row.key)}
                    onKeyDown={(event) => {
                      if (event.target === event.currentTarget && (event.key === 'Enter' || event.key === ' ')) {
                        event.preventDefault();
                        selectActiveKey(row.key);
                      }
                    }}
                  >
                    <span className="test-service-name" role="cell">
                      {row.name}
                    </span>
                    <span className={`test-category ${row.category ?? 'global'}`} role="cell">
                      {getCategoryText(row.category)}
                    </span>
                    <span
                      className={`test-status ${getStatusClass(row.status, row.testing)}`}
                      role="cell"
                      aria-label={isUntested ? '未测' : undefined}
                    >
                      {isUntested ? <span aria-hidden="true">-</span> : row.testing ? '测试中' : row.statusText}
                    </span>
                    <span
                      className={`test-ip${row.ip ? '' : ' is-empty'}`}
                      role="cell"
                      aria-label={row.ip ? undefined : isUntested ? '未测' : '暂无'}
                    >
                      {row.ip || <span aria-hidden="true">-</span>}
                    </span>
                    <span
                      className={`test-region${row.region ? '' : ' is-empty'}`}
                      role="cell"
                      aria-label={row.region ? undefined : isUntested ? '未测' : '暂无'}
                    >
                      {row.region || <span aria-hidden="true">-</span>}
                    </span>
                    <span
                      className={`test-number${hasTiming ? '' : ' is-empty'}`}
                      role="cell"
                      aria-label={hasTiming ? undefined : isUntested ? '未测' : '暂无'}
                    >
                      {hasTiming ? formatMs(row.timings.totalMs) : <span aria-hidden="true">-</span>}
                    </span>
                    <span
                      className={`test-chain${hasChains ? '' : ' is-empty'}`}
                      role="cell"
                      aria-label={hasChains ? undefined : isUntested ? '未测' : '暂无'}
                    >
                      {row.chains?.length ? (
                        row.chains.map((item, idx) => (
                          <Fragment key={`${row.key}-chain-${idx}`}>
                            {idx > 0 && <span className="test-chain-sep"> / </span>}
                            <NodeNameWithFlag name={item} size="sm" />
                          </Fragment>
                        ))
                      ) : (
                        <span aria-hidden="true">-</span>
                      )}
                    </span>
                    <span className="test-retry-cell" role="cell">
                      <button
                        type="button"
                        className={`test-retry test-retry-icon${row.testing ? ' is-spinning' : ''}`}
                        disabled={!window.youyu?.testConnectivity || !proxyReady || row.stopping || busyAll}
                        title={retryLabel}
                        aria-label={`${retryLabel} ${row.name}`}
                        aria-busy={row.testing || undefined}
                        onClick={(event) => {
                          event.stopPropagation();
                          void (row.testing ? stop(row.key) : test(row.key));
                        }}
                      >
                        <svg
                          className="test-retry-svg"
                          viewBox="0 0 16 16"
                          width="14"
                          height="14"
                          fill="none"
                          stroke="currentColor"
                          strokeWidth="1.55"
                          strokeLinecap="round"
                          strokeLinejoin="round"
                          aria-hidden="true"
                        >
                          {row.testing ? (
                            <>
                              <path className="test-progress-ring" d="M8 1.5a6.5 6.5 0 1 1-6.5 6.5" />
                              {!busyAll && (
                                <rect x="5" y="5" width="6" height="6" rx="1" fill="currentColor" stroke="none" />
                              )}
                            </>
                          ) : (
                            <path d="M13 8a5 5 0 1 1-1.2-3.2M11.8 2.3v2.5H9.3" />
                          )}
                        </svg>
                      </button>
                    </span>
                  </div>
                );
              })
            )}
          </div>
        </div>

        <div className="test-detail-strip" aria-label="测试详情">
          <div>
            <span>选中</span>
            <strong>{active.name}</strong>
          </div>
          <div>
            <span>地址</span>
            <strong title={active.finalUrl || active.url}>{active.finalUrl || active.url}</strong>
          </div>
          <div className={active.error ? 'test-detail-error' : undefined}>
            <span>{active.error ? '错误' : '规则'}</span>
            <strong title={[active.error, formatRule(active)].filter(Boolean).join('，')}>
              {active.error || formatRule(active)}
            </strong>
          </div>
          <div>
            <span>HTTP</span>
            <strong>{active.httpCode ?? '-'}</strong>
          </div>
        </div>
      </div>
    </section>
  );
}

function SummaryItem({ label, value, tone }: { label: string; value: number | string; tone?: 'available' | 'failed' }) {
  return (
    <div className={`test-summary-item ${tone ?? ''}`}>
      <span>{label}</span>
      <strong>{value}</strong>
    </div>
  );
}

function filterTestRows(rows: TestRow[], filter: TestCategoryFilter, batch: boolean): TestRow[] {
  if (filter === 'all') return rows;
  if (filter === 'issues') {
    return rows.filter(
      (row) =>
        (!batch && row.testing) || row.status === 'blocked' || row.status === 'timeout' || row.status === 'failed'
    );
  }
  return rows.filter((row) => (row.category ?? 'global') === filter);
}

function formatSummaryText(
  nodeName: string,
  rows: TestRow[],
  summary: { available: number; blocked: number; ipCount: number; averageMs?: number }
): string {
  const header = [
    `节点: ${nodeName}`,
    `可用 ${summary.available}/${rows.length}`,
    `受限 ${summary.blocked}`,
    `出口 ${summary.ipCount}`,
    summary.averageMs ? `平均 ${summary.averageMs} ms` : ''
  ]
    .filter(Boolean)
    .join(' | ');
  const lines = rows
    .filter((row) => row.status !== 'untested')
    .map((row) => {
      const ms = typeof row.timings.totalMs === 'number' && row.timings.totalMs > 0 ? `${row.timings.totalMs}ms` : '-';
      const ip = row.ip ? ` ${row.ip}${row.region ? `(${row.region})` : ''}` : '';
      return `${row.name}: ${row.statusText} ${ms}${ip}${row.error ? ` [${row.error}]` : ''}`;
    });
  return [header, ...lines].join('\n');
}

const rosterKeys = new WeakMap<AppSnapshot['nodes'], string>();

export function getConnectivityCacheKey(snapshot: AppSnapshot): string {
  let roster = rosterKeys.get(snapshot.nodes);
  if (roster === undefined) {
    roster = JSON.stringify(snapshot.nodes.map((node) => node.name).sort());
    rosterKeys.set(snapshot.nodes, roster);
  }
  return (
    JSON.stringify({
      status: snapshot.status,
      port: snapshot.network?.mixedPort,
      userRules: snapshot.userRules,
      subscription: snapshot.subscriptionUrl.trim(),
      activeSubscriptionId: snapshot.activeSubscriptionId?.trim() ?? '',
      subscriptionRevision: snapshot.subscriptionRevision ?? 0,
      node: snapshot.currentNode || '未连接',
      mode: snapshot.mode,
      strategy: snapshot.strategy,
      ruleProfile: snapshot.ruleProfile,
      routing: {
        systemProxy: snapshot.features.systemProxyEnabled,
        adBlock: snapshot.features.adBlockEnabled ?? true,
        dns: snapshot.features.dnsEnhanced,
        sniffer: snapshot.features.snifferEnabled,
        tun: snapshot.features.tunEnabled,
        strictRoute: snapshot.features.strictRouteEnabled,
        allowLan: snapshot.features.allowLan
      }
    }) + roster
  );
}

function getCachedActiveKey(cacheKey: string): ConnectivityServiceKey {
  return getCacheEntry(cacheKey).activeKey;
}

function getCachedResults(cacheKey: string): TestResults {
  return getCacheEntry(cacheKey).results;
}

function setCachedResults(cacheKey: string, results: TestResults): void {
  const current = getCacheEntry(cacheKey);
  setCacheEntry(cacheKey, { ...current, results });
}

function setCachedActiveKey(cacheKey: string, activeKey: ConnectivityServiceKey): void {
  const current = getCacheEntry(cacheKey);
  setCacheEntry(cacheKey, { ...current, activeKey });
}

function getCacheEntry(cacheKey: string): { results: TestResults; activeKey: ConnectivityServiceKey } {
  const cached = connectivityCache.get(cacheKey);
  if (cached) {
    setCacheEntry(cacheKey, cached);
    return cached;
  }
  const created = { results: initialResults, activeKey: 'steam' as ConnectivityServiceKey };
  setCacheEntry(cacheKey, created);
  return created;
}

function setCacheEntry(cacheKey: string, entry: { results: TestResults; activeKey: ConnectivityServiceKey }): void {
  connectivityCache.delete(cacheKey);
  connectivityCache.set(cacheKey, entry);
  while (connectivityCache.size > maxCacheEntries) {
    const oldest = connectivityCache.keys().next().value;
    if (oldest === undefined) return;
    connectivityCache.delete(oldest);
  }
}

export function resetConnectivityCacheForTests(): void {
  connectivityCache.clear();
}

export function getConnectivityTestServiceKeysForTests(): ConnectivityServiceKey[] {
  return services.map((service) => service.key);
}

export function getConnectivityCacheKeysForTests(): string[] {
  return [...connectivityCache.keys()];
}

export function touchConnectivityCacheForTests(cacheKey: string): void {
  getCacheEntry(cacheKey);
}

const initialResults = createInitialResults();

function createInitialResults(testing = false): TestResults {
  return Object.fromEntries(
    services.map((service) => [
      service.key,
      {
        testing,
        key: service.key,
        name: service.name,
        url: service.url,
        category: service.category,
        status: 'untested',
        statusText: '-',
        reachability: 'unknown',
        timings: {}
      }
    ])
  ) as TestResults;
}

function finishPending(current: TestResults, key: RunKey, error?: unknown): TestResults {
  const next = { ...current };
  for (const service of services) {
    const row = next[service.key];
    if ((key === 'all' || key === row.key) && row.testing) {
      next[row.key] =
        error === undefined ? { ...row, testing: false, stopping: false } : createFailedResult(row, error);
    }
  }
  return next;
}

function createFailedResult(row: TestRow, error: unknown): TestRow {
  return {
    ...row,
    status: 'failed',
    statusText: '失败',
    checkedAt: new Date().toISOString(),
    testing: false,
    error: error instanceof Error ? error.message : String(error)
  };
}

function getSummary(rows: TestRow[]) {
  const tested = rows.filter((row) => row.status !== 'untested');
  const totalMs = tested
    .map((row) => row.timings.totalMs)
    .filter((value): value is number => typeof value === 'number' && value > 0);
  const averageMs = totalMs.length
    ? Math.round(totalMs.reduce((sum, value) => sum + value, 0) / totalMs.length)
    : undefined;
  return {
    available: rows.filter((row) => row.status === 'available').length,
    blocked: rows.filter((row) => row.status === 'blocked' || row.status === 'timeout' || row.status === 'failed')
      .length,
    ipCount: new Set(rows.map((row) => row.ip).filter(Boolean)).size,
    averageMs
  };
}

function getStatusClass(status: ConnectivityStatus, testing?: boolean): string {
  if (testing) return 'testing';
  if (status === 'available') return 'available';
  if (status === 'blocked') return 'blocked';
  if (status === 'timeout' || status === 'failed') return 'failed';
  return 'untested';
}

function getCategoryText(category?: ConnectivityCategory): string {
  if (category === 'domestic') return '国内';
  if (category === 'ai') return 'AI';
  if (category === 'special') return '专项';
  return '国际';
}

function formatMs(value?: number): string {
  return typeof value === 'number' && value > 0 ? `${value} ms` : '-';
}

function formatRule(result: TestRow): string {
  if (!result.rule) return '-';
  return result.rulePayload ? `${result.rule} ${result.rulePayload}` : result.rule;
}
