import { useCallback, useEffect, useMemo, useState, useRef } from 'react';
import type { Dispatch, SetStateAction } from 'react';
import type { AppSnapshot, RepairProgress } from '../../shared/ipc';
import { hasActiveSubscriptionSource } from '../../shared/subscription';
import {
  emptyActionMessage,
  toDiagnosticActionMessage,
  type ActionMessage,
  type OperationKind
} from '../actionMessages';
import { createOperationRunner } from '../appOperationRunner';
import { createPageActions } from '../appPageActions';
import { createUpdateActions } from '../appUpdateActions';
import type { PageKey, UsageMode } from '../components/AppShell';
import type { SettingsTabKey } from '../pages/Settings';
import { useAppShortcuts } from './useAppShortcuts';
import { useAppSnapshotStore, useAppSnapshotSync } from './useAppSnapshot';
import { usePreferenceChanges } from './usePreferenceChanges';
import { useProxyActions } from './useProxyActions';
import { useSettingsActions } from './useSettingsActions';

const actionTimeoutMs = 120000;

type AppApi = NonNullable<Window['youyu']>;

export type AppController = ReturnType<typeof useAppController>;

export function useAppController({ demo = false }: { demo?: boolean } = {}) {
  const [page, setPageState] = useState<PageKey>(readInitialPage);
  const [usageMode, setUsageMode] = useState<UsageMode>(readUsageMode);
  const [settingsTab, setSettingsTab] = useState<SettingsTabKey>(readInitialSettingsTab);
  const [subscriptionFocusNonce, setSubscriptionFocusNonce] = useState(0);
  const [subscriptionFocusKind, setSubscriptionFocusKind] = useState<'url' | 'manual'>('url');
  const [busy, setBusy] = useState(false);
  const [operationKind, setOperationKind] = useState<OperationKind | undefined>(undefined);
  const [busyLabel, setBusyLabel] = useState('');
  const [message, setMessage] = useState<ActionMessage>(emptyActionMessage);
  const [settingsMessage, setSettingsMessage] = useState<ActionMessage>(emptyActionMessage);

  const { snapshot, snapshotState, setSnapshotState, snapshotStore, commitSnapshot } = useAppSnapshotStore(
    page === 'home' && usageMode === 'advanced' ? 'all' : page === 'connections' ? 'count' : 'none'
  );
  const operationRunner = useMemo(
    () =>
      createOperationRunner<AppSnapshot, AppApi>({
        getApi: () => window.youyu,
        snapshotStore,
        setBusy,
        setOperationKind,
        setBusyLabel,
        setMessage,
        defaultTimeoutMs: actionTimeoutMs
      }),
    [snapshotStore]
  );

  const setPage = useCallback((nextPage: PageKey) => {
    setPageState(nextPage);
    if (nextPage !== 'settings') {
      setSubscriptionFocusNonce(0);
    }
  }, []);

  const updateActions = useMemo(
    () => createUpdateActions<AppApi, AppSnapshot>({ run: operationRunner.run, setSettingsMessage }),
    [operationRunner.run]
  );
  const pageActions = useMemo(
    () =>
      createPageActions<PageKey, UsageMode>({
        homePage: 'home',
        nodesPage: 'nodes',
        easyMode: 'easy',
        advancedMode: 'advanced',
        setPage,
        setUsageMode
      }),
    [setPage]
  );

  const preferences = usePreferenceChanges(operationRunner, snapshotStore, setSettingsMessage, setMessage);
  const { retrySnapshot } = useAppSnapshotSync({
    pendingTheme: preferences.pending?.themePreference,
    demo,
    timeoutMs: actionTimeoutMs,
    snapshot,
    snapshotState,
    setSnapshotState,
    snapshotStore,
    commitSnapshot,
    beginTask: operationRunner.beginTask,
    setSettingsMessage
  });

  useEffect(() => () => operationRunner.dispose(), [operationRunner]);
  useEffect(() => scheduleTransientMessageClear(message, setMessage), [message]);
  useEffect(() => scheduleTransientMessageClear(settingsMessage, setSettingsMessage), [settingsMessage]);

  const openConnections = useCallback(() => {
    setPage('connections');
  }, [setPage]);

  const nodeDraft = useRef('');
  const takeNodeDraft = useCallback(() => {
    const links = nodeDraft.current;
    nodeDraft.current = '';
    setSubscriptionFocusNonce(0);
    return links;
  }, []);
  const openSubscription = useCallback(
    (kind: 'url' | 'manual' = 'url', links = '') => {
      nodeDraft.current = links;
      setSettingsTab('subscription');
      setSubscriptionFocusKind(kind);
      setSubscriptionFocusNonce((count) => count + 1);
      pageActions.changeUsageMode('advanced', 'settings');
    },
    [pageActions]
  );

  const proxyActions = useProxyActions({
    snapshot,
    snapshotStore,
    commitSnapshot,
    operationRunner,
    timeoutMs: actionTimeoutMs,
    setMessage,
    openSubscription
  });

  const settingsActions = useSettingsActions({
    snapshotStore,
    commitSnapshot,
    operationRunner,
    operationKind,
    setOperationKind,
    setBusyLabel,
    setSettingsMessage,
    openSubscription
  });

  const [report, setReport] = useState<RepairProgress>();
  const [canceling, setCanceling] = useState(false);
  const repairing = busy && operationKind === 'repair';
  const blockingOverlay = repairing || !!report?.summary;
  const repair = useCallback(() => {
    if (operationRunner.isBusy()) return;
    setCanceling(false);
    let id: string | undefined;
    const sink = page === 'settings' ? setSettingsMessage : setMessage;
    void operationRunner.run(
      (api, request) => {
        id = request?.requestId;
        setReport({ requestId: id, stage: '检查代理状态', checks: [] });
        return api.repair(request);
      },
      (next) => {
        const result = next.diagnostics.repair;
        const error = next.diagnostics.lastError;
        setReport(result);
        return error ? (toDiagnosticActionMessage(error) ?? '仍有问题待处理') : result?.summary || '已修复';
      },
      {
        kind: 'repair',
        workingMessage: '修复中',
        timeoutLabel: '修复',
        cancellable: true,
        messageSink: (msg) => {
          sink(msg);
          if (msg.text && msg.tone === 'error') {
            const summary = msg.text;
            setReport((prev) =>
              prev?.requestId === id ? { ...prev, requestId: id, checks: prev?.checks ?? [], summary } : prev
            );
            void window.youyu
              ?.getRepairProgress?.()
              .then((latest) => {
                if (latest.requestId === id)
                  setReport((prev) => (prev?.requestId === id ? { ...latest, summary } : prev));
              })
              .catch(() => {});
          }
        }
      }
    );
  }, [operationRunner, page]);
  const requestId = report?.requestId;
  useEffect(() => {
    if (!requestId || !repairing || !window.youyu?.getRepairProgress) return;
    let live = true;
    let timer: number;
    const poll = async () => {
      try {
        const next = await window.youyu?.getRepairProgress();
        if (live && next?.requestId === requestId)
          setReport((prev) => (prev?.requestId === requestId && !prev.summary ? next : prev));
      } catch {
        /* The final operation response is authoritative. */
      }
      if (live) timer = window.setTimeout(poll, 250);
    };
    timer = window.setTimeout(poll, 150);
    return () => {
      live = false;
      window.clearTimeout(timer);
    };
  }, [requestId, repairing]);
  const dismissRepair = () => {
    if (!repairing) setReport(undefined);
    else if (operationRunner.cancelCurrent('repair')) setCanceling(true);
  };

  useAppShortcuts({
    usageMode,
    busy,
    disabled: blockingOverlay,
    canRefreshSubscription: hasActiveSubscriptionSource(snapshot),
    onPageChange: setPage,
    onUsageModeChange: pageActions.changeUsageMode,
    onRefreshSubscription: settingsActions.updateSubscription
  });

  return {
    page,
    setPage,
    usageMode,
    settingsTab,
    setSettingsTab,
    takeNodeDraft,
    subscriptionFocusNonce,
    subscriptionFocusKind,
    snapshot: proxyActions.nodes === snapshot.nodes ? snapshot : { ...snapshot, nodes: proxyActions.nodes },
    busy,
    operationKind,
    blockingOverlay,
    busyLabel,
    message,
    settingsMessage,
    testingAllNodes: proxyActions.testingAllNodes,
    switchingNode: proxyActions.switchingNode,
    snapshotLoaded: snapshotState === 'ready',
    snapshotState,
    retrySnapshot,
    changeUsageMode: pageActions.changeUsageMode,
    handleAdvancedUnlockClick: pageActions.handleAdvancedUnlockClick,
    openSubscription,
    quickStart: proxyActions.quickStart,
    start: proxyActions.start,
    stop: proxyActions.stop,
    repair,
    report,
    repairing,
    canceling,
    dismissRepair,
    setMode: preferences.setMode,
    pendingPreferences: preferences.pending,
    selectStrategy: proxyActions.selectStrategy,
    openNodes: pageActions.openNodes,
    openConnections,
    selectNode: proxyActions.selectNode,
    toggleFavoriteNode: proxyActions.toggleFavoriteNode,
    addUserRule: proxyActions.addUserRule,
    removeUserRule: proxyActions.removeUserRule,
    removeSettingsUserRule: settingsActions.removeSettingsUserRule,
    testNode: proxyActions.testNode,
    testAllNodes: proxyActions.testAllNodes,
    cancelNodeTests: proxyActions.cancelNodeTests,
    updateSubscription: settingsActions.updateSubscription,
    cancelRefresh:
      operationKind === 'start'
        ? proxyActions.stop
        : operationKind === 'update-subscription'
          ? settingsActions.cancelSubscription
          : undefined,
    cancelSave: operationKind === 'save-subscription' ? settingsActions.cancelSubscription : undefined,
    saveSettings: preferences.saveSettings,
    resetSettings: settingsActions.resetSettings,
    setOpenAtLogin: preferences.setOpenAtLogin,
    saveSubscriptionProfile: settingsActions.saveSubscriptionProfile,
    restoreSubscription: settingsActions.restoreSubscription,
    selectSubscriptionProfile: settingsActions.selectSubscriptionProfile,
    deleteSubscriptionProfile: settingsActions.deleteSubscriptionProfile,
    checkForUpdates: updateActions.checkForUpdates,
    installUpdate: updateActions.installUpdate,
    installSettingsUpdate: updateActions.installSettingsUpdate,
    exportDiagnostics: settingsActions.exportDiagnostics
  };
}

function scheduleTransientMessageClear(
  message: ActionMessage,
  setMessage: Dispatch<SetStateAction<ActionMessage>>
): (() => void) | undefined {
  if (!message.text || !message.transient) return undefined;
  const timer = window.setTimeout(() => {
    setMessage((current) => (current === message ? emptyActionMessage : current));
  }, 3000);
  return () => window.clearTimeout(timer);
}

function readUsageMode(): UsageMode {
  return (document.documentElement.dataset.youyuMode ?? new URLSearchParams(window.location.search).get('mode')) ===
    'advanced'
    ? 'advanced'
    : 'easy';
}

function readInitialPage(): PageKey {
  const page = new URLSearchParams(window.location.search).get('page');
  if (page === 'nodes' || page === 'connections' || page === 'test' || page === 'petPreview' || page === 'settings')
    return page;
  return 'home';
}

function readInitialSettingsTab(): SettingsTabKey {
  const tab = new URLSearchParams(window.location.search).get('tab');
  if (tab === 'subscription' || tab === 'network' || tab === 'advanced') return tab;
  return 'general';
}
