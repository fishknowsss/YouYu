import { memo, useCallback, useDeferredValue, useEffect, useId, useMemo, useRef, useState } from 'react';
import type { AppSnapshot, UserRule, UserRuleInput } from '../../shared/ipc';
import { getActionErrorMessage } from '../appActions';
import { ActiveConnectionsView, CONNECTIONS_WINDOW_THRESHOLD } from '../components/connections/ActiveConnectionsView';
import { CustomRulesView } from '../components/connections/CustomRulesView';
import { KernelToolsDialog, ruleTestScope } from '../components/settings/KernelToolsDialog';
import {
  deriveRuleInputForConnection,
  filterConnections,
  filterOptions,
  formatConnectionDuration,
  formatUserRuleAction,
  formatUserRuleType,
  ruleMatchKey,
  ruleScope,
  subTabOptions,
  validateUserRuleInput,
  type ConnectionFilter,
  type ConnectionsSubTab
} from '../components/connections/connectionRules';
import { SegmentedControl } from '../desktop/SettingsControls';
import { useModalDialog } from '../utils/dialogLightDismiss';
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
    a.runtime.activeConnections === b.runtime.activeConnections &&
    a.userRules === b.userRules &&
    (a === b || ruleTestScope(a) === ruleTestScope(b)) &&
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
  const [ruleChanges, setRuleChanges] = useState(new Map<string, UserRuleInput['action']>());
  const [removingRuleIds, setRemovingRuleIds] = useState<Set<string>>(() => new Set());
  const [localRules, setLocalRules] = useState<UserRule[] | null>(null);
  const [undo, setUndo] = useState<{ key: string; old?: UserRule; action: UserRuleInput['action'] }>();
  const [statusMessage, setStatusMessage] = useState('');
  const [statusTone, setStatusTone] = useState<'info' | 'error'>('error');
  const [ruleTesterOpen, setRuleTesterOpen] = useState(false);
  const deferredQuery = useDeferredValue(search);
  const deferredRuleQuery = useDeferredValue(ruleSearch);
  const pendingRules = useRef(new Map<string, UserRuleInput['action']>());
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
    setUndo(undefined);
    setStatusTone(tone);
    setStatusMessage(text);
    if (tone === 'info' && text) {
      statusTimerRef.current = window.setTimeout(() => setStatusMessage(''), 5000);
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
    const old = matchedRules.get(key);
    if (pendingRules.current.has(key) || old?.action === input.action) return;
    pendingRules.current.set(key, input.action);
    setRuleChanges(new Map(pendingRules.current));
    try {
      setStatusMessage('');
      if (!(await saveRule(input))) flashStatus('保存规则失败，请稍后重试', 'error');
      else {
        flashStatus(`${ruleScope(input)} 已设为${formatUserRuleAction(input.action)}`, 'info');
        setUndo({ key, old, action: input.action });
      }
    } catch (error) {
      flashStatus(getActionErrorMessage(error), 'error');
    } finally {
      pendingRules.current.delete(key);
      setRuleChanges(new Map(pendingRules.current));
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

  async function undoLast() {
    if (!undo) return;
    const current = matchedRules.get(undo.key);
    if (!current || current.action !== undo.action) return;
    setUndo(undefined);
    if (!undo.old) return handleRemoveRule(current);
    const { type, value, action } = undo.old;
    try {
      if (!(await saveRule({ type, value, action }))) throw new Error('撤销失败');
      flashStatus('已恢复原规则', 'info');
    } catch (error) {
      flashStatus(getActionErrorMessage(error), 'error');
    }
  }

  const activeCount = !running ? 0 : frame.at ? connections.length : snapshot.runtime.activeConnections;
  const hasFilters = Boolean(deferredQuery.trim()) || filter !== 'all';
  const statusText = pollError || pollNotice || statusMessage;
  const statusIsError = Boolean(pollError || (!pollNotice && statusMessage && statusTone === 'error'));

  const status = statusText && (
    <span
      className={`connections-status${statusIsError ? ' is-error' : ''}`}
      role="status"
      title={statusText}
      aria-live="polite"
      aria-atomic="true"
    >
      <span>{statusText}</span>
      {undo && !statusIsError && statusText === statusMessage && matchedRules.get(undo.key)?.action === undo.action && (
        <button type="button" className="settings-inline-copy" onClick={() => void undoLast()}>
          撤销
        </button>
      )}
    </span>
  );

  return (
    <section className="workspace connections-workspace" aria-label="连接">
      <section className="panel list-panel connections-panel">
        <header className="workspace-header connections-top-bar">
          <h1 className="visually-hidden">连接</h1>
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
              const active = tab.key === 'active';
              const total = active ? activeCount : userRules.length;
              const filtered = active ? hasFilters && frame.at > 0 : Boolean(deferredRuleQuery.trim());
              const matches = active ? visibleConnections.length : visibleRules.length;
              const count = filtered ? `${matches}/${total}` : String(total);
              const description = filtered ? `显示 ${matches} 条，共 ${total} 条` : `共 ${total} 条`;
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
                  title={active ? undefined : '自定义规则优先于默认规则'}
                  onClick={() => setActiveSubTab(tab.key)}
                >
                  <span>{tab.label}</span>
                  <span className="connections-subtab-count" title={description} aria-label={description}>
                    {filtered && count.length > 6 ? matches : count}
                  </span>
                </button>
              );
            })}
          </div>
          <div className="connections-tools">
            {activeSubTab === 'active' ? (
              <>
                <input
                  type="search"
                  className="connections-search"
                  aria-label="筛选连接"
                  placeholder="域名、规则、节点或进程"
                  value={search}
                  onChange={(event) => setSearch(event.target.value)}
                />
                <SegmentedControl
                  className="connections-filter-tabs"
                  label="连接去向筛选"
                  options={filterOptions}
                  value={filter}
                  onChange={setFilter}
                />
                <CloseAll
                  count={running ? connections.length : 0}
                  filtered={hasFilters}
                  closing={closingAll}
                  onConfirm={() => void handleClose()}
                />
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
            )}
          </div>
          {activeSubTab === 'rules' && status}
        </header>

        <div
          id={`${tabIdPrefix}-panel-${activeSubTab}`}
          className="connections-tabpanel"
          role="tabpanel"
          aria-labelledby={`${tabIdPrefix}-tab-${activeSubTab}`}
        >
          {activeSubTab === 'active' ? (
            <ActiveConnectionsView
              key={JSON.stringify([
                snapshot.activeSubscriptionId,
                snapshot.subscriptionRevision,
                snapshot.network?.mixedPort,
                snapshot.status
              ])}
              running={running}
              frame={frame}
              visibleConnections={visibleConnections}
              pollError={pollError}
              closingAll={closingAll || !!pollNotice}
              filter={filter}
              deferredQuery={deferredQuery}
              matchedRules={matchedRules}
              ruleChanges={ruleChanges}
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
        {activeSubTab === 'active' && status}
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

function CloseAll({
  count,
  filtered,
  closing,
  onConfirm
}: {
  count: number;
  filtered: boolean;
  closing: boolean;
  onConfirm: () => void;
}) {
  const [open, setOpen] = useState(false);
  const dialog = useRef<HTMLDialogElement>(null);
  const title = useId();
  const description = useId();
  const disabled = closing || !count;
  useModalDialog(dialog, open && !disabled, () => setOpen(false));

  return (
    <>
      <button
        type="button"
        className="secondary-button connections-close-all"
        disabled={disabled}
        aria-haspopup="dialog"
        onClick={() => setOpen(true)}
      >
        {closing ? '断开中' : '全部断开'}
      </button>
      <dialog
        ref={dialog}
        className="settings-confirm-dialog"
        aria-labelledby={title}
        aria-describedby={description}
        closedby="any"
      >
        <h1 className="settings-confirm-title" id={title}>
          断开全部连接？
        </h1>
        <p className="settings-confirm-body" id={description}>
          当前有 {count} 条连接。{filtered && '筛选之外的连接也会断开。'}正在进行的下载或通话可能中断，代理会继续运行。
        </p>
        <div className="settings-confirm-actions">
          <button type="button" className="secondary-button" onClick={() => setOpen(false)}>
            取消
          </button>
          <button
            type="button"
            className="secondary-button settings-confirm-danger"
            disabled={disabled}
            onClick={() => {
              setOpen(false);
              onConfirm();
            }}
          >
            全部断开
          </button>
        </div>
      </dialog>
    </>
  );
}
