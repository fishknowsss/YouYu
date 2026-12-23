import { Fragment, memo, useEffect, useMemo, useRef, useState } from 'react';
import type {
  AppSnapshot,
  ConnectivityCategory,
  ConnectivityResult,
  ConnectivityServiceKey,
  ConnectivityStatus,
  MihomoMode,
  RuleMatchResult
} from '../../shared/ipc';
import { connectivityServices as services } from '../../shared/connectivity';
import { getActionErrorMessage } from '../appActions';
import { NodeNameWithFlag } from '../components/FlagIcon';
import { WorkspaceHeader } from '../components/WorkspaceHeader';
import { createOperationRequest } from '../operationRequest';

type TestPageProps = {
  snapshot: AppSnapshot;
};

type TestRow = ConnectivityResult & {
  testing?: boolean;
};

type TestResults = Record<ConnectivityServiceKey, TestRow>;
type ConnectivityApi = NonNullable<Window['youyu']>;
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

export const TestPage = memo(TestPageView, areTestPagePropsEqual);

function TestPageView({ snapshot }: TestPageProps) {
  const cacheKey = getConnectivityCacheKey(snapshot);
  return <TestPageContent key={cacheKey} snapshot={snapshot} cacheKey={cacheKey} />;
}

function areTestPagePropsEqual(previous: TestPageProps, next: TestPageProps): boolean {
  return (
    previous.snapshot.status === next.snapshot.status &&
    getConnectivityCacheKey(previous.snapshot) === getConnectivityCacheKey(next.snapshot)
  );
}

function TestPageContent({ snapshot, cacheKey }: TestPageProps & { cacheKey: string }) {
  const [results, setResults] = useState<TestResults>(() => getCachedResults(cacheKey));
  const [activeKey, setActiveKey] = useState<ConnectivityServiceKey>(() => getCachedActiveKey(cacheKey));
  const [categoryFilter, setCategoryFilter] = useState<TestCategoryFilter>('all');
  const [copied, setCopied] = useState(false);
  const [busyAll, setBusyAll] = useState(false);
  const [stoppingAll, setStoppingAll] = useState(false);
  const [ruleQuery, setRuleQuery] = useState('');
  const [queryingRule, setQueryingRule] = useState(false);
  const [ruleResult, setRuleResult] = useState<RuleMatchResult | null>(null);
  const [ruleError, setRuleError] = useState('');
  const activeRef = useRef(true);
  const copyTimerRef = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const runGenerationRef = useRef(0);
  const ruleQuerySeqRef = useRef(0);
  const individualRunsRef = useRef(new Map<ConnectivityServiceKey, symbol>());
  const activeRequestIdsRef = useRef(new Set<string>());
  const apiReady = Boolean(window.youyu);
  const proxyReady = snapshot.status === 'running';
  const allRows = useMemo(() => services.map((service) => results[service.key]), [results]);
  const rows = useMemo(() => filterTestRows(allRows, categoryFilter), [allRows, categoryFilter]);
  const active = results[activeKey];
  const summary = useMemo(() => getSummary(allRows), [allRows]);
  const testedCount = allRows.filter((row) => !row.testing && row.status !== 'untested').length;

  useEffect(() => {
    const activeRequestIds = activeRequestIdsRef.current;
    const individualRuns = individualRunsRef.current;
    activeRef.current = true;
    return () => {
      activeRef.current = false;
      clearTimeout(copyTimerRef.current);
      runGenerationRef.current += 1;
      ruleQuerySeqRef.current += 1;
      individualRuns.clear();
      const api = window.youyu;
      for (const requestId of activeRequestIds) {
        void api?.cancelOperation(requestId).catch(() => false);
      }
      activeRequestIds.clear();
      setCachedResults(cacheKey, markAllTesting(getCachedResults(cacheKey), false));
    };
  }, [cacheKey]);

  async function testOne(key: ConnectivityServiceKey) {
    const api = window.youyu;
    if (!api || !proxyReady || busyAll || stoppingAll || individualRunsRef.current.has(key)) return;

    const runToken = Symbol(key);
    individualRunsRef.current.set(key, runToken);
    selectActiveKey(key);
    commitIndividualResult(key, runToken, (current) => ({
      ...current,
      testing: true
    }));
    try {
      const result = await requestConnectivityTest(api, key);
      commitIndividualResult(key, runToken, () => result);
    } catch (error) {
      commitIndividualResult(key, runToken, (current) => createFailedResult(current, error));
    } finally {
      if (individualRunsRef.current.get(key) === runToken) individualRunsRef.current.delete(key);
    }
  }

  async function testAll() {
    const api = window.youyu;
    if (!api || !proxyReady || busyAll || stoppingAll || individualRunsRef.current.size > 0) return;

    const runGeneration = ++runGenerationRef.current;
    setBusyAll(true);
    commitResults((current) => markAllTesting(current, true), runGeneration);
    selectActiveKey('steam');
    const request = createOperationRequest();
    activeRequestIdsRef.current.add(request.requestId);
    try {
      const results = await api.testAllConnectivity(request, (result) => {
        commitResults((current) => ({ ...current, [result.key]: result }), runGeneration);
      });
      commitResults((current) => {
        const next = { ...current };
        for (const result of results) next[result.key] = result;
        return next;
      }, runGeneration);
    } catch (error) {
      commitResults((current) => {
        const next = { ...current };
        for (const { key } of services) if (next[key].testing) next[key] = createFailedResult(next[key], error);
        return next;
      }, runGeneration);
    } finally {
      activeRequestIdsRef.current.delete(request.requestId);
      if (activeRef.current && runGenerationRef.current === runGeneration) setBusyAll(false);
      commitResults((current) => markAllTesting(current, false), runGeneration);
    }
  }

  async function stopAll() {
    const api = window.youyu;
    if (!api || !busyAll || stoppingAll) return;

    runGenerationRef.current += 1;
    setBusyAll(false);
    setStoppingAll(true);
    commitResults((current) => markAllTesting(current, false));
    const requestIds = [...activeRequestIdsRef.current];
    try {
      await Promise.allSettled(requestIds.map((requestId) => api.cancelOperation(requestId)));
    } finally {
      if (activeRef.current) setStoppingAll(false);
    }
  }

  async function copySummary() {
    if (testedCount === 0 || !navigator.clipboard?.writeText) return;
    try {
      await navigator.clipboard.writeText(formatSummaryText(snapshot.currentNode, allRows, summary));
      if (!activeRef.current) return;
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

  function commitResults(updater: (current: TestResults) => TestResults, runGeneration?: number) {
    if (!activeRef.current || (runGeneration !== undefined && runGenerationRef.current !== runGeneration)) return;
    const next = updater(getCachedResults(cacheKey));
    setCachedResults(cacheKey, next);
    setResults(next);
  }

  function commitIndividualResult(
    key: ConnectivityServiceKey,
    runToken: symbol,
    updater: (current: TestRow) => TestRow
  ) {
    if (!activeRef.current || individualRunsRef.current.get(key) !== runToken) return;
    commitResults((current) => ({ ...current, [key]: updater(current[key]) }));
  }

  async function requestConnectivityTest(api: ConnectivityApi, key: ConnectivityServiceKey) {
    const request = createOperationRequest();
    activeRequestIdsRef.current.add(request.requestId);
    try {
      return await api.testConnectivity(key, request);
    } finally {
      activeRequestIdsRef.current.delete(request.requestId);
    }
  }

  async function submitRuleQuery(event: React.FormEvent) {
    event.preventDefault();
    const api = window.youyu;
    const trimmed = ruleQuery.trim();
    if (!api?.matchRule || !trimmed) return;
    const seq = ++ruleQuerySeqRef.current;
    setQueryingRule(true);
    setRuleError('');
    try {
      const matched = await api.matchRule(trimmed);
      if (!activeRef.current || ruleQuerySeqRef.current !== seq) return;
      setRuleResult(matched);
    } catch (error) {
      if (!activeRef.current || ruleQuerySeqRef.current !== seq) return;
      setRuleResult(null);
      setRuleError(getActionErrorMessage(error));
    } finally {
      if (activeRef.current && ruleQuerySeqRef.current === seq) setQueryingRule(false);
    }
  }

  const headerDescription = !proxyReady ? (
    '开启代理后可测各站点连通状态'
  ) : (
    <span className="test-header-node">
      <span>当前节点：</span>
      <NodeNameWithFlag name={snapshot.currentNode} size="sm" />
      {busyAll && <span>{` · 已测 ${testedCount}/${services.length}`}</span>}
    </span>
  );

  return (
    <section className="workspace advanced-workspace test-workspace" aria-label="测试">
      <WorkspaceHeader
        title="测试"
        description={headerDescription}
        actions={
          <>
            <button
              type="button"
              className="secondary-button test-copy-button"
              disabled={testedCount === 0}
              onClick={() => void copySummary()}
            >
              {copied ? '已复制' : '复制摘要'}
            </button>
            <button
              className="wide-button"
              disabled={!apiReady || !proxyReady || stoppingAll || (!busyAll && individualRunsRef.current.size > 0)}
              onClick={() => void (busyAll ? stopAll() : testAll())}
              aria-pressed={busyAll}
            >
              {stoppingAll ? '停止中' : busyAll ? '停止' : '测全部'}
            </button>
          </>
        }
      />

      <div className="test-panel">
        <form className="test-rule-query" onSubmit={(event) => void submitRuleQuery(event)}>
          <div className="test-rule-input-group">
            <input
              type="text"
              className="test-rule-input"
              aria-label="规则查询"
              placeholder="输入域名或 IP 查分流（如 openai.com）"
              value={ruleQuery}
              onChange={(event) => {
                setRuleQuery(event.target.value);
                if (ruleError) setRuleError('');
              }}
            />
            <button
              type="submit"
              className="secondary-button test-rule-submit"
              disabled={!apiReady || queryingRule || !ruleQuery.trim()}
            >
              {queryingRule ? '查询中' : '查询'}
            </button>
          </div>
          <div className="test-rule-result" role="status" aria-live="polite" aria-atomic="true">
            {ruleError ? (
              <span className="test-rule-error">{ruleError}</span>
            ) : ruleResult ? (
              <>
                {ruleResult.source && (
                  <span className={`test-rule-source is-${ruleResult.source}`}>
                    {formatRuleSource(ruleResult.source)}
                  </span>
                )}
                <span
                  className="test-rule-match"
                  title={
                    ruleResult.rulePayload ? `${ruleResult.ruleType} · ${ruleResult.rulePayload}` : ruleResult.ruleType
                  }
                >
                  {ruleResult.rulePayload ? `${ruleResult.ruleType} · ${ruleResult.rulePayload}` : ruleResult.ruleType}
                </span>
                <span className="test-rule-arrow" aria-hidden="true">
                  →
                </span>
                <span
                  className={`test-rule-exit${(ruleResult.exitNode || ruleResult.target) === 'DIRECT' ? ' is-direct' : ruleResult.target === 'REJECT' ? ' is-reject' : ''}`}
                >
                  {ruleResult.exitNode && ruleResult.exitNode !== ruleResult.target ? (
                    <>
                      <span className="test-rule-target">{ruleResult.target}</span>
                      <span className="test-rule-sep" aria-hidden="true">
                        ·
                      </span>
                      <NodeNameWithFlag name={ruleResult.exitNode} size="sm" />
                    </>
                  ) : (
                    <NodeNameWithFlag name={ruleResult.exitNode || ruleResult.target} size="sm" />
                  )}
                </span>
              </>
            ) : (
              <span className="test-rule-hint">当前{formatModeLabel(snapshot.mode)}模式 · 回车即查命中规则与出口</span>
            )}
          </div>
        </form>

        <div className="test-overview-bar">
          <div className="test-summary" aria-label="测试概览">
            <SummaryItem label="可用" value={summary.available} tone="available" />
            <SummaryItem label="受限" value={summary.blocked} tone="failed" />
            <SummaryItem label="出口" value={summary.ipCount} />
            <SummaryItem label="平均" value={summary.averageMs ? `${summary.averageMs} ms` : '—'} />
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
                {item.key === 'issues' && summary.blocked > 0 && <small>{summary.blocked}</small>}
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
              rows.map((row) => (
                <div
                  key={row.key}
                  className={`route-test-row ${activeKey === row.key ? 'active' : ''}`}
                  role="row"
                  tabIndex={0}
                  aria-selected={activeKey === row.key}
                  onClick={() => selectActiveKey(row.key)}
                  onKeyDown={(event) => {
                    if (event.key === 'Enter' || event.key === ' ') {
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
                  <span className={`test-status ${getStatusClass(row.status, row.testing)}`} role="cell">
                    {row.testing ? '测试中' : row.statusText}
                  </span>
                  <span className={`test-ip${row.ip ? '' : ' is-empty'}`} role="cell">
                    {row.ip || '—'}
                  </span>
                  <span className={`test-region${row.region ? '' : ' is-empty'}`} role="cell">
                    {row.region || '—'}
                  </span>
                  <span
                    className={`test-number${typeof row.timings.totalMs === 'number' && row.timings.totalMs > 0 ? '' : ' is-empty'}`}
                    role="cell"
                  >
                    {formatMs(row.timings.totalMs)}
                  </span>
                  <span className={`test-chain${row.chains?.length ? '' : ' is-empty'}`} role="cell">
                    {row.chains?.length
                      ? row.chains.map((item, idx) => (
                          <Fragment key={`${row.key}-chain-${idx}`}>
                            {idx > 0 && <span className="test-chain-sep"> / </span>}
                            <NodeNameWithFlag name={item} size="sm" />
                          </Fragment>
                        ))
                      : '—'}
                  </span>
                  <span className="test-retry-cell" role="cell">
                    <button
                      className="test-retry"
                      disabled={!apiReady || !proxyReady || row.testing || busyAll}
                      onClick={(event) => {
                        event.stopPropagation();
                        void testOne(row.key);
                      }}
                    >
                      重测
                    </button>
                  </span>
                </div>
              ))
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
            <strong>{active.finalUrl || active.url}</strong>
          </div>
          <div>
            <span>规则</span>
            <strong>{formatRule(active)}</strong>
          </div>
          <div>
            <span>HTTP</span>
            <strong>{active.httpCode ?? '—'}</strong>
          </div>
          {active.error && (
            <div className="test-detail-error">
              <span>错误</span>
              <strong>{active.error}</strong>
            </div>
          )}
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

function filterTestRows(rows: TestRow[], filter: TestCategoryFilter): TestRow[] {
  if (filter === 'all') return rows;
  if (filter === 'issues') {
    return rows.filter((row) => row.status === 'blocked' || row.status === 'timeout' || row.status === 'failed');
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
      subscription: snapshot.subscriptionUrl.trim(),
      activeSubscriptionId: snapshot.activeSubscriptionId?.trim() ?? '',
      subscriptionRevision: snapshot.subscriptionRevision ?? 0,
      remoteSubscription: snapshot.remoteSubscriptionUrl?.trim() ?? '',
      identity: snapshot.trafficIdentity
        ? [snapshot.trafficIdentity.userId, snapshot.trafficIdentity.deviceId, snapshot.trafficIdentity.registeredAt]
        : [],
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
  const created = { results: createInitialResults(), activeKey: 'steam' as ConnectivityServiceKey };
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

function createInitialResults(): TestResults {
  return Object.fromEntries(
    services.map((service) => [
      service.key,
      {
        key: service.key,
        name: service.name,
        url: service.url,
        category: service.category,
        status: 'untested',
        statusText: '未测',
        reachability: 'unknown',
        timings: {}
      }
    ])
  ) as TestResults;
}

function markAllTesting(current: TestResults, testing: boolean): TestResults {
  const next = { ...current };
  for (const key of Object.keys(next) as ConnectivityServiceKey[]) {
    next[key] = { ...next[key], testing };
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
  return typeof value === 'number' && value > 0 ? `${value} ms` : '—';
}

function formatRule(result: TestRow): string {
  if (!result.rule) return '—';
  return result.rulePayload ? `${result.rule} ${result.rulePayload}` : result.rule;
}

function formatRuleSource(source: NonNullable<RuleMatchResult['source']>): string {
  switch (source) {
    case 'user':
      return '自定义';
    case 'ruleset':
      return '智能规则';
    case 'subscription':
      return '机场规则';
    case 'mode':
      return '模式';
    default:
      return '兜底';
  }
}

function formatModeLabel(mode: MihomoMode): string {
  if (mode === 'global') return '全局';
  if (mode === 'direct') return '直连';
  return '规则';
}
