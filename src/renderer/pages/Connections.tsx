import { memo, useCallback, useDeferredValue, useEffect, useId, useMemo, useRef, useState } from 'react';
import type { AppSnapshot, UserRule, UserRuleInput } from '../../shared/ipc';
import { getEffectiveSubscriptionSourceKey } from '../../shared/subscription';
import { getActionErrorMessage } from '../appActions';
import { WorkspaceHeader } from '../components/WorkspaceHeader';
import { ActiveConnectionsView, CONNECTIONS_WINDOW_THRESHOLD } from '../components/connections/ActiveConnectionsView';
import { CustomRulesView } from '../components/connections/CustomRulesView';
import { KernelToolsDialog } from '../components/settings/KernelToolsDialog';
import {
  deriveRuleInputForConnection,
  filterConnections,
  filterOptions,
  formatConnectionDuration,
  formatUserRuleAction,
  formatUserRuleType,
  ruleMatchKey,
  subTabOptions,
  validateUserRuleInput,
  type ConnectionFilter,
  type ConnectionsSubTab
} from '../components/connections/connectionRules';
import { formatTransferRate } from '../desktop/updatePresentation';
import { useConnections } from '../hooks/useConnections';

export {
  CONNECTIONS_WINDOW_THRESHOLD,
  deriveRuleInputForConnection,
  filterConnections,
  formatConnectionDuration,
  formatUserRuleAction,
  formatUserRuleType,
  validateUserRuleInput,
  type ConnectionFilter,
  type ConnectionsSubTab
};

type ConnectionsProps = {
  snapshot: AppSnapshot;
  onAddUserRule?: (input: UserRuleInput) => Promise<boolean>;
  onRemoveUserRule?: (id: string) => Promise<boolean>;
};

export const Connections = memo(ConnectionsView, (prev, next) => {
  const a = prev.snapshot,
    b = next.snapshot;
  return (
    a.status === b.status &&
    a.runtime.activeConnections === b.runtime.activeConnections &&
    a.userRules === b.userRules &&
    a.subscriptionRevision === b.subscriptionRevision &&
    a.activeSubscriptionId === b.activeSubscriptionId &&
    a.network?.mixedPort === b.network?.mixedPort &&
    getEffectiveSubscriptionSourceKey(a) === getEffectiveSubscriptionSourceKey(b) &&
    prev.onAddUserRule === next.onAddUserRule &&
    prev.onRemoveUserRule === next.onRemoveUserRule
  );
});

function ConnectionsView({ snapshot, onAddUserRule, onRemoveUserRule }: ConnectionsProps) {
  const running = snapshot.status === 'running';
  const tabIdPrefix = useId();
  const [activeSubTab, setActiveSubTab] = useState<ConnectionsSubTab>('active');
  const {
    frame,
    error: pollError,
    notice: pollNotice,
    closingAll,
    close
  } = useConnections(snapshot, activeSubTab === 'active');
  const connections = frame.rows;
  const [search, setSearch] = useState('');
  const [ruleSearch, setRuleSearch] = useState('');
  const [filter, setFilter] = useState<ConnectionFilter>('all');
  const [ruleBusyKeys, setRuleBusyKeys] = useState<Set<string>>(() => new Set());
  const [removingRuleIds, setRemovingRuleIds] = useState<Set<string>>(() => new Set());
  const [localRules, setLocalRules] = useState<UserRule[] | null>(null);
  const [statusMessage, setStatusMessage] = useState('');
  const [statusTone, setStatusTone] = useState<'info' | 'error'>('error');
  const [ruleTesterOpen, setRuleTesterOpen] = useState(false);
  const deferredQuery = useDeferredValue(search);
  const deferredRuleQuery = useDeferredValue(ruleSearch);
  const pendingRules = useRef(new Set<string>());
  const statusTimerRef = useRef<number | undefined>(undefined);

  const userRules = useMemo(() => localRules ?? snapshot.userRules ?? [], [localRules, snapshot.userRules]);
  const activeTabIndex = activeSubTab === 'rules' ? 1 : 0;
  const matchedRules = useMemo(() => {
    const matches = new Map<string, UserRule>();
    for (const rule of userRules) {
      const key = ruleMatchKey(rule);
      if (!matches.has(key)) matches.set(key, rule);
    }
    return matches;
  }, [userRules]);

  useEffect(() => {
    setLocalRules(null);
  }, [snapshot.userRules]);

  useEffect(() => () => window.clearTimeout(statusTimerRef.current), []);

  const flashStatus = useCallback((text: string, tone: 'info' | 'error') => {
    window.clearTimeout(statusTimerRef.current);
    setStatusTone(tone);
    setStatusMessage(text);
    if (tone === 'info' && text) {
      statusTimerRef.current = window.setTimeout(() => setStatusMessage(''), 2600);
    }
  }, []);

  useEffect(() => {
    if (!running) setStatusMessage('');
  }, [running]);

  const visibleConnections = useMemo(
    () => filterConnections(connections, filter, deferredQuery),
    [connections, filter, deferredQuery]
  );

  const visibleRules = useMemo(() => {
    const q = deferredRuleQuery.trim().toLocaleLowerCase();
    if (!q) return userRules;
    return userRules.filter((rule) =>
      [rule.value, rule.type, formatUserRuleType(rule.type), formatUserRuleAction(rule.action)]
        .join(' ')
        .toLocaleLowerCase()
        .includes(q)
    );
  }, [userRules, deferredRuleQuery]);

  function handleSubTabKeyDown(event: React.KeyboardEvent<HTMLDivElement>) {
    const tabButtons = event.currentTarget.querySelectorAll<HTMLButtonElement>('button[role="tab"]');
    if (!tabButtons.length) return;
    const last = tabButtons.length - 1;
    const keyMap: Record<string, number> = {
      ArrowLeft: activeTabIndex === 0 ? last : activeTabIndex - 1,
      ArrowRight: activeTabIndex === last ? 0 : activeTabIndex + 1,
      Home: 0,
      End: last
    };
    const nextIndex = keyMap[event.key];
    if (typeof nextIndex !== 'number') return;
    event.preventDefault();
    tabButtons[nextIndex].focus();
    const target = subTabOptions[nextIndex];
    if (target && target.key !== activeSubTab) setActiveSubTab(target.key);
  }

  async function handleClose(id?: string) {
    setStatusMessage('');
    try {
      await close(id);
    } catch (error) {
      flashStatus(getActionErrorMessage(error), 'error');
    }
  }

  const saveRule = useCallback(
    async (input: UserRuleInput) => {
      if (onAddUserRule) return onAddUserRule(input);
      const next = await window.youyu?.addUserRule(input);
      if (next?.userRules) setLocalRules(next.userRules);
      return Boolean(next);
    },
    [onAddUserRule]
  );

  async function handleQuickRule(input: UserRuleInput) {
    const key = ruleMatchKey(input);
    if (pendingRules.current.has(key)) return;
    pendingRules.current.add(key);
    setRuleBusyKeys(new Set(pendingRules.current));
    try {
      if (await saveRule(input)) flashStatus(`已设${formatUserRuleAction(input.action)} ${input.value}`, 'info');
      else flashStatus('保存规则失败，请稍后重试', 'error');
    } catch (error) {
      flashStatus(getActionErrorMessage(error), 'error');
    } finally {
      pendingRules.current.delete(key);
      setRuleBusyKeys(new Set(pendingRules.current));
    }
  }

  async function handleRemoveRule(rule: UserRule) {
    if (removingRuleIds.has(rule.id)) return;
    setRemovingRuleIds((prev) => new Set(prev).add(rule.id));
    try {
      if (onRemoveUserRule) {
        if (!(await onRemoveUserRule(rule.id))) throw new Error('删除规则失败，请稍后重试');
      } else {
        const next = await window.youyu?.removeUserRule(rule.id);
        if (!next?.userRules) throw new Error('删除规则失败，请稍后重试');
        setLocalRules(next.userRules);
      }
      flashStatus(`已删除规则 ${rule.value}`, 'info');
    } catch (error) {
      flashStatus(getActionErrorMessage(error), 'error');
    } finally {
      setRemovingRuleIds((prev) => {
        const next = new Set(prev);
        next.delete(rule.id);
        return next;
      });
    }
  }

  const hasFilters = Boolean(search.trim()) || filter !== 'all';
  const activeCountCopy = !running ? (
    '代理未启动'
  ) : (
    <span className="connections-summary">
      <span>
        {hasFilters ? `显示 ${visibleConnections.length}/${connections.length} 条` : `活动 ${connections.length} 条`}
      </span>
      <span className="conn-traffic-down">↓ {frame.rates ? formatTransferRate(frame.rates.download) : '—'}</span>
      <span className="conn-traffic-up">↑ {frame.rates ? formatTransferRate(frame.rates.upload) : '—'}</span>
    </span>
  );
  const rulesCountCopy =
    userRules.length > 0
      ? ruleSearch.trim()
        ? `显示 ${visibleRules.length} / ${userRules.length} 条自定义规则`
        : `共 ${userRules.length} 条自定义规则，优先生效`
      : '按域名或进程定向分流，优先级高于默认规则';
  const topStatusText = pollError || pollNotice || statusMessage;
  const topStatusIsError = Boolean(pollError || (!pollNotice && statusMessage && statusTone === 'error'));

  return (
    <section className="workspace connections-workspace" aria-label="连接">
      <WorkspaceHeader
        title="连接"
        description={activeSubTab === 'active' ? activeCountCopy : rulesCountCopy}
        actions={
          activeSubTab === 'active' ? (
            <>
              <input
                type="search"
                className="connections-search"
                aria-label="筛选连接"
                placeholder="域名/规则/节点/进程"
                value={search}
                onChange={(event) => setSearch(event.target.value)}
              />
              <div className="connections-filter-tabs" role="group" aria-label="连接去向筛选">
                {filterOptions.map((item) => (
                  <button
                    key={item.key}
                    type="button"
                    className={filter === item.key ? 'active' : undefined}
                    aria-pressed={filter === item.key}
                    onClick={() => setFilter(item.key)}
                  >
                    {item.label}
                  </button>
                ))}
              </div>
              <button
                type="button"
                className="secondary-button connections-close-all"
                disabled={!running || closingAll || connections.length === 0}
                onClick={() => void handleClose()}
              >
                {closingAll ? '断开中' : '全部断开'}
              </button>
            </>
          ) : (
            <>
              {userRules.length > 0 && (
                <input
                  type="search"
                  className="connections-search"
                  aria-label="筛选规则"
                  placeholder="搜索域名、网段或进程"
                  value={ruleSearch}
                  onChange={(event) => setRuleSearch(event.target.value)}
                />
              )}
              <button
                type="button"
                className="secondary-button connections-rule-test-btn"
                onClick={() => setRuleTesterOpen(true)}
              >
                规则测试
              </button>
            </>
          )
        }
      />

      <section className="panel list-panel connections-panel">
        <div className="connections-top-bar">
          <div
            className="connections-subtabs"
            role="tablist"
            aria-label="连接视图"
            style={
              {
                '--tab-count': subTabOptions.length,
                '--tab-index': activeTabIndex
              } as React.CSSProperties
            }
            onKeyDown={handleSubTabKeyDown}
          >
            <span className="connections-subtabs-thumb" aria-hidden="true" />
            {subTabOptions.map((tab) => {
              const selected = activeSubTab === tab.key;
              const badgeCount =
                tab.key === 'active'
                  ? running
                    ? activeSubTab === 'active'
                      ? connections.length
                      : snapshot.runtime.activeConnections
                    : 0
                  : userRules.length;
              return (
                <button
                  key={tab.key}
                  id={`${tabIdPrefix}-tab-${tab.key}`}
                  type="button"
                  role="tab"
                  aria-selected={selected}
                  aria-controls={`${tabIdPrefix}-panel-${tab.key}`}
                  tabIndex={selected ? 0 : -1}
                  className="connections-subtab-btn"
                  onClick={() => setActiveSubTab(tab.key)}
                >
                  <span>{tab.label}</span>
                  <span className="connections-subtab-count">{badgeCount}</span>
                </button>
              );
            })}
          </div>
          {topStatusText && (
            <span
              className={`connections-top-status${topStatusIsError ? ' is-error' : ''}`}
              role="status"
              aria-live="polite"
              aria-atomic="true"
            >
              {topStatusText}
            </span>
          )}
        </div>

        <div
          id={`${tabIdPrefix}-panel-${activeSubTab}`}
          className="connections-tabpanel"
          role="tabpanel"
          aria-labelledby={`${tabIdPrefix}-tab-${activeSubTab}`}
        >
          {activeSubTab === 'active' ? (
            <ActiveConnectionsView
              running={running}
              frame={frame}
              visibleConnections={visibleConnections}
              pollError={pollError}
              closingAll={closingAll}
              filter={filter}
              deferredQuery={deferredQuery}
              matchedRules={matchedRules}
              ruleBusyKeys={ruleBusyKeys}
              onClearFilters={() => {
                setSearch('');
                setFilter('all');
              }}
              onQuickRule={(input) => void handleQuickRule(input)}
              onCloseConnection={(id) => void handleClose(id)}
            />
          ) : (
            <CustomRulesView
              userRules={userRules}
              visibleRules={visibleRules}
              onSaveRule={saveRule}
              onRemoveRule={handleRemoveRule}
              removingRuleIds={removingRuleIds}
              onFlashStatus={flashStatus}
              onClearRuleSearch={() => setRuleSearch('')}
              onShowActiveTab={() => setActiveSubTab('active')}
            />
          )}
        </div>
      </section>
      <KernelToolsDialog
        open={ruleTesterOpen}
        initialTab="rules"
        snapshot={snapshot}
        onClose={() => setRuleTesterOpen(false)}
      />
    </section>
  );
}
