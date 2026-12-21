import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { Dispatch, SetStateAction } from 'react';
import type {
  AppSettingsInput,
  AppSnapshot,
  CloudConfigInput,
  MihomoMode,
  OperationRequest,
  StrategyKey,
  SubscriptionProfileInput,
  ThemePreference,
  TrafficRegistrationInput
} from '../../shared/ipc';
import { ActionTimeoutError, getActionErrorMessage, withTimeout } from '../appActions';
import { createOperationRunner } from '../appOperationRunner';
import { createPageActions } from '../appPageActions';
import { createAppSnapshotStore } from '../appSnapshotStore';
import { createUpdateActions } from '../appUpdateActions';
import type { PageKey, UsageMode } from '../components/AppShell';
import { setThemePreference } from '../desktop/appearance';
import { createOperationRequest } from '../operationRequest';
import type { SettingsTabKey } from '../pages/Settings';
import { useAppShortcuts } from './useAppShortcuts';

const emptySnapshot: AppSnapshot = {
  status: 'stopped',
  currentNode: '自动选择',
  nodes: [],
  nodeHealth: {
    nodeName: '自动选择',
    delayStatus: 'untested',
    availability: {
      status: 'untested',
      totalCount: 15
    }
  },
  strategies: [
    { key: 'auto', label: '自动', target: '自动选择', active: true },
    { key: 'fallback', label: '故障转移', target: '故障转移', active: false },
    { key: 'load-balance', label: '均衡', target: '负载均衡', active: false },
    { key: 'direct', label: '直连', target: 'DIRECT', active: false }
  ],
  mode: 'rule',
  strategy: 'auto',
  ruleProfile: 'ruleset',
  features: {
    systemProxyEnabled: true,
    dnsEnhanced: true,
    snifferEnabled: true,
    tunEnabled: false,
    strictRouteEnabled: true,
    allowLan: false,
    customMixedPort: 0,
    closeConnectionsOnNodeSwitch: true,
    autoConnectOnLaunch: false,
    closeBehavior: 'tray',
    menuBarDisplay: 'icon',
    themePreference: 'system',
    subscriptionRefreshIntervalHours: 12
  },
  runtime: {
    activeConnections: 0,
    uploadTotal: 0,
    downloadTotal: 0,
    uploadPerSecond: 0,
    downloadPerSecond: 0
  },
  traffic: {
    totalUpload: 0,
    totalDownload: 0,
    todayUpload: 0,
    todayDownload: 0,
    pendingUpload: 0,
    pendingDownload: 0,
    nodeUsage: {},
    reportStatus: 'idle'
  },
  subscriptionUrl: '',
  subscriptionRevision: 0,
  subscriptions: [],
  favoriteNodes: [],
  openAtLogin: false,
  update: {
    currentVersion: '0.0.0',
    buildChannel: 'standard',
    updateChannel: 'latest',
    status: 'idle'
  },
  diagnostics: {
    logs: []
  }
};

const actionTimeoutMs = 120000;
const nodeTestActionTimeoutMs = 10 * 60 * 1000;

type AppApi = NonNullable<Window['youyu']>;

export type AppController = ReturnType<typeof useAppController>;

function hasActiveSubscriptionSource(snapshot: AppSnapshot): boolean {
  if (snapshot.subscriptionUrl.trim() || snapshot.remoteSubscriptionUrl?.trim()) return true;
  const active = snapshot.subscriptions?.find((item) => item.id === snapshot.activeSubscriptionId);
  if (active) return Boolean(active.url?.trim() || active.nodeLinks?.trim());
  return Boolean(snapshot.subscriptions?.some((item) => item.url?.trim() || item.nodeLinks?.trim()));
}

export function useAppController({ demo = false }: { demo?: boolean } = {}) {
  const [page, setPageState] = useState<PageKey>(readInitialPage);
  const [usageMode, setUsageMode] = useState<UsageMode>(readUsageMode);
  const [settingsTab, setSettingsTab] = useState<SettingsTabKey>(readInitialSettingsTab);
  const [cloudTabRevealed, setCloudTabRevealed] = useState(false);
  const [subscriptionFocusNonce, setSubscriptionFocusNonce] = useState(0);
  const [snapshot, setSnapshot] = useState<AppSnapshot>(emptySnapshot);
  const [busy, setBusy] = useState(false);
  const [busyLabel, setBusyLabel] = useState('');
  const [message, setMessage] = useState('');
  const [settingsMessage, setSettingsMessage] = useState('');
  const [testingAllNodes, setTestingAllNodes] = useState(false);
  const [switchingNode, setSwitchingNode] = useState('');
  const [snapshotState, setSnapshotState] = useState<'loading' | 'ready' | 'error'>('loading');
  const [cloudMessage, setCloudMessage] = useState('');
  const registerPending = useRef(false);
  const lastThemePreferenceRef = useRef<ThemePreference | undefined>(undefined);
  const snapshotStore = useMemo(
    () =>
      createAppSnapshotStore(emptySnapshot, (next) => {
        setSnapshot(next);
        setSnapshotState('ready');
      }),
    []
  );
  const initialSnapshotPromiseRef = useRef<Promise<AppSnapshot> | undefined>(undefined);
  const nodeSelectionGenerationRef = useRef(0);
  const switchingNodeRef = useRef('');
  const operationRunner = useMemo(
    () =>
      createOperationRunner<AppSnapshot, AppApi>({
        getApi: () => window.youyu,
        snapshotStore,
        setBusy,
        setBusyLabel,
        setMessage,
        defaultTimeoutMs: actionTimeoutMs
      }),
    [snapshotStore]
  );
  const commitSnapshot = useCallback(
    (next: AppSnapshot, expectedGeneration?: number): boolean => snapshotStore.commit(next, expectedGeneration),
    [snapshotStore]
  );

  const setPage = useCallback(
    (nextPage: PageKey) => {
      setPageState(nextPage);
      if (nextPage !== 'settings') {
        setSubscriptionFocusNonce(0);
        if (!snapshotStore.getSnapshot().cloudEnabled) {
          setCloudTabRevealed(false);
        }
      }
    },
    [snapshotStore]
  );

  useEffect(() => {
    snapshotStore.mount();
    return () => snapshotStore.unmount();
  }, [snapshotStore]);

  const runAction = operationRunner.run;
  const updateActions = useMemo(
    () => createUpdateActions<AppApi, AppSnapshot>({ run: runAction, setSettingsMessage }),
    [runAction]
  );
  const pageActions = useMemo(
    () =>
      createPageActions<PageKey, UsageMode>({
        homePage: 'home',
        nodesPage: 'nodes',
        easyMode: 'easy',
        advancedMode: 'advanced',
        setPage,
        setUsageMode,
        setMessage,
        setCloudPanelOpen: setCloudTabRevealed
      }),
    [setPage]
  );

  const registerTrafficIdentity = useCallback(
    async (input: TrafficRegistrationInput) => {
      if (registerPending.current) return false;
      registerPending.current = true;
      try {
        return await runAction((api) => api.registerTrafficIdentity(input), '已登记', {
          workingMessage: '登记中',
          timeoutLabel: '登记',
          messageSink: setCloudMessage
        });
      } finally {
        registerPending.current = false;
      }
    },
    [runAction]
  );

  const setCloudEnabled = useCallback(
    async (enabled: boolean) => {
      const ok = await runAction((api) => api.setCloudEnabled(enabled), '', {
        workingMessage: enabled ? '启用中' : '停用中',
        messageSink: setCloudMessage
      });
      if (ok && !enabled && snapshotStore.isMounted()) {
        setCloudTabRevealed(false);
        setSettingsTab('general');
      }
      return ok;
    },
    [runAction, snapshotStore]
  );

  const loadInitialSnapshot = useCallback(
    async (retry = false) => {
      const api = window.youyu;
      if (!api) {
        if (snapshotStore.isMounted()) setSnapshotState('error');
        return;
      }
      if (retry) {
        setSettingsMessage('');
        initialSnapshotPromiseRef.current = undefined;
      }
      if (snapshotStore.isMounted()) setSnapshotState('loading');
      const generation = snapshotStore.getGeneration();
      try {
        const next = await (initialSnapshotPromiseRef.current ??= api.getSnapshot());
        commitSnapshot(next, generation);
      } catch {
        if (snapshotStore.isMounted() && snapshotStore.getGeneration() === generation) setSnapshotState('error');
      } finally {
        // Share the initial read during mount, then release the old node list and identity.
        initialSnapshotPromiseRef.current = undefined;
      }
    },
    [commitSnapshot, snapshotStore]
  );

  useEffect(() => {
    void loadInitialSnapshot();
  }, [loadInitialSnapshot]);

  const retrySnapshot = useCallback(() => void loadInitialSnapshot(true), [loadInitialSnapshot]);

  useEffect(() => {
    const dispose = window.youyu?.onSnapshotUpdated((next) => commitSnapshot(next));
    const disposePatch = window.youyu?.onSnapshotPatch?.(snapshotStore.patch);
    return () => {
      dispose?.();
      disposePatch?.();
    };
  }, [commitSnapshot, snapshotStore]);

  useEffect(() => {
    if (snapshotState !== 'ready') return;
    const nextPref = snapshot.features.themePreference ?? 'system';
    if (lastThemePreferenceRef.current === undefined) {
      lastThemePreferenceRef.current = nextPref;
      if (!demo) setThemePreference(nextPref);
      return;
    }
    if (lastThemePreferenceRef.current !== nextPref) {
      lastThemePreferenceRef.current = nextPref;
      setThemePreference(nextPref);
    }
  }, [demo, snapshot.features.themePreference, snapshotState]);

  useEffect(() => () => operationRunner.dispose(), [operationRunner]);

  useEffect(() => scheduleTransientMessageClear(message, setMessage), [message]);
  useEffect(() => scheduleTransientMessageClear(cloudMessage, setCloudMessage), [cloudMessage]);
  useEffect(() => scheduleTransientMessageClear(settingsMessage, setSettingsMessage), [settingsMessage]);

  const openSubscription = useCallback(() => {
    setSettingsTab('subscription');
    setSubscriptionFocusNonce((count) => count + 1);
    pageActions.changeUsageMode('advanced', 'settings');
  }, [pageActions]);

  const quickStart = useCallback(
    async (subscriptionUrl: string) => {
      if (!snapshotStore.isMounted()) return;
      const snap = snapshotStore.getSnapshot();
      const current = snap.subscriptionUrl.trim();
      const next = subscriptionUrl.trim() || current;
      if (!next && !hasActiveSubscriptionSource(snap)) {
        openSubscription();
        return;
      }
      // The Go easy-start transaction already starts the core and returns
      // the live snapshot. Preserve the user's TUN and refresh preferences.
      await runAction(
        (api, request) =>
          api.saveSettings(
            {
              mode: 'rule',
              strategy: 'auto',
              selectedNode: null,
              ...(next === current || !next ? {} : { subscriptionUrl: next })
            },
            'easy-start',
            request
          ),
        '已启动',
        {
          workingMessage: '启动中',
          timeoutLabel: '启动',
          cancellable: true,
          cancelNodeTestsOnDispose: true
        }
      );
    },
    [runAction, openSubscription, snapshotStore]
  );

  const testAllNodes = useCallback(async () => {
    if (!snapshotStore.isMounted()) return;
    setTestingAllNodes(true);
    try {
      const { subscriptionUrl, subscriptionRevision } = snapshotStore.getSnapshot();
      await runAction(
        (api) =>
          api.testAllNodes(createOperationRequest(), (changes) => {
            const current = snapshotStore.getSnapshot();
            if (
              current.status !== 'running' ||
              current.subscriptionUrl !== subscriptionUrl ||
              current.subscriptionRevision !== subscriptionRevision
            )
              return;
            let nodes: AppSnapshot['nodes'] | undefined;
            for (const { index, name, delay, testState } of changes) {
              const node = current.nodes[index];
              if (node?.name !== name) continue;
              nodes ??= current.nodes.slice();
              nodes[index] = { ...node, testState, delay: testState === 'testing' ? node.delay : delay };
            }
            if (nodes) snapshotStore.patch({ nodes });
          }),
        '测速完成',
        {
          workingMessage: '测速中',
          timeoutMs: nodeTestActionTimeoutMs,
          timeoutLabel: '测速',
          cancelNodeTestsOnDispose: true,
          onTimeout: (api) => void api.cancelNodeTests().catch(() => undefined)
        }
      );
    } finally {
      if (snapshotStore.isMounted()) setTestingAllNodes(false);
    }
  }, [runAction, snapshotStore]);

  const cancelNodeTests = useCallback(async () => {
    setMessage('停止中');
    await runAction((api) => api.cancelNodeTests(), '已停止', {
      timeoutLabel: '停止测速',
      clearMessage: false
    });
    if (snapshotStore.isMounted()) setTestingAllNodes(false);
  }, [runAction, snapshotStore]);

  const selectNode = useCallback(
    async (name: string) => {
      const api = window.youyu;
      if (!api) {
        setMessage('核心接口未加载');
        return;
      }
      if (switchingNodeRef.current) return;

      const selectionGeneration = ++nodeSelectionGenerationRef.current;
      const taskController = new AbortController();
      operationRunner.trackTask(taskController);
      switchingNodeRef.current = name;
      setSwitchingNode(name);
      setMessage('');
      try {
        const next = await withTimeout(
          api.selectNode(name),
          actionTimeoutMs,
          '切换节点',
          undefined,
          taskController.signal
        );
        if (!snapshotStore.isMounted() || selectionGeneration !== nodeSelectionGenerationRef.current) return;
        commitSnapshot(next);
        const activeNode = next.nodes.find((node) => node.active)?.name || next.currentNode;
        const selected = activeNode === name || next.currentNode === name;
        setMessage(selected ? '已切换' : activeNode ? `已切至${activeNode}` : '切换失败');
      } catch (error) {
        if (
          !snapshotStore.isMounted() ||
          taskController.signal.aborted ||
          selectionGeneration !== nodeSelectionGenerationRef.current
        )
          return;
        const next = await api.getSnapshot().catch(() => snapshotStore.getSnapshot());
        if (!snapshotStore.isMounted() || selectionGeneration !== nodeSelectionGenerationRef.current) return;
        commitSnapshot(next);
        setMessage(getActionErrorMessage(error));
      } finally {
        operationRunner.untrackTask(taskController);
        if (selectionGeneration === nodeSelectionGenerationRef.current) {
          switchingNodeRef.current = '';
          if (snapshotStore.isMounted()) setSwitchingNode('');
        }
      }
    },
    [commitSnapshot, operationRunner, snapshotStore]
  );

  const toggleFavoriteNode = useCallback(
    async (name: string) => {
      const api = window.youyu;
      if (!api?.toggleFavoriteNode) return;
      try {
        const next = await api.toggleFavoriteNode(name);
        if (snapshotStore.isMounted()) commitSnapshot(next);
      } catch (error) {
        if (snapshotStore.isMounted()) setMessage(getActionErrorMessage(error));
      }
    },
    [commitSnapshot, snapshotStore]
  );

  const exportDiagnostics = useCallback(async () => {
    const api = window.youyu;
    if (!api) {
      setSettingsMessage('核心接口未加载');
      return;
    }

    const taskController = new AbortController();
    operationRunner.trackTask(taskController);
    setBusy(true);
    setBusyLabel('导出中');
    setSettingsMessage('');
    try {
      const result = await withTimeout(
        api.exportDiagnostics(),
        actionTimeoutMs,
        '导出',
        undefined,
        taskController.signal
      );
      if (snapshotStore.isMounted() && !result.canceled) setSettingsMessage('已导出');
    } catch (error) {
      if (snapshotStore.isMounted() && !taskController.signal.aborted) {
        setSettingsMessage(error instanceof ActionTimeoutError ? getActionErrorMessage(error) : '导出失败');
      }
    } finally {
      operationRunner.untrackTask(taskController);
      if (snapshotStore.isMounted()) {
        setBusy(false);
        setBusyLabel('');
      }
    }
  }, [operationRunner, snapshotStore]);

  const openCloud = useCallback(() => {
    setCloudMessage('');
    setCloudTabRevealed(true);
    setSettingsTab('cloud');
    setPageState('settings');
  }, []);

  const cancelCloud = useCallback(() => {
    setCloudMessage('');
    setCloudTabRevealed(false);
    setSettingsTab('general');
  }, []);

  const start = useCallback(() => {
    if (!hasActiveSubscriptionSource(snapshotStore.getSnapshot())) return openSubscription();
    void runAction((api, request) => api.start(request), '已启动', {
      workingMessage: '启动中',
      timeoutLabel: '启动',
      cancellable: true
    });
  }, [openSubscription, runAction, snapshotStore]);

  const connectLocally = useCallback(async () => {
    // The user explicitly opts out here. Never start from a stale snapshot
    // if disabling the account or persisting the preference failed.
    if (!(await setCloudEnabled(false)) || !snapshotStore.isMounted()) return;
    setPage('home');
    start();
  }, [setCloudEnabled, setPage, snapshotStore, start]);

  const stop = useCallback(
    () =>
      void runAction((api) => api.stop(), '已停止', {
        workingMessage: '停止中',
        timeoutLabel: '停止'
      }),
    [runAction]
  );

  const repair = useCallback(
    () =>
      void runAction((api, request) => api.repair(request), '已修复', {
        workingMessage: '修复中',
        timeoutLabel: '修复',
        cancellable: true
      }),
    [runAction]
  );

  const setMode = useCallback(
    (mode: MihomoMode) => void runAction((api) => api.setMode(mode), '模式已切换'),
    [runAction]
  );

  const selectStrategy = useCallback(
    (strategy: StrategyKey) =>
      void (strategy === 'auto'
        ? runAction(
            (api, request) => api.selectBestAutoNode(request),
            (next) => next.nodeSelectionNotice?.message || '已切换',
            {
              workingMessage: '选择中',
              timeoutLabel: '切换',
              cancellable: true
            }
          )
        : runAction((api) => api.selectStrategy(strategy), '已切换')),
    [runAction]
  );

  const testNode = useCallback((name: string) => void runAction((api) => api.testNode(name), '测速完成'), [runAction]);
  const subscriptionRequest = useRef<OperationRequest | undefined>(undefined);
  const trackSubscription = useCallback((request: OperationRequest | undefined, work: Promise<AppSnapshot>) => {
    subscriptionRequest.current = request;
    return work.finally(() => {
      if (subscriptionRequest.current === request) subscriptionRequest.current = undefined;
    });
  }, []);

  const updateSubscription = useCallback(() => {
    const current = snapshotStore.getSnapshot();
    if (!hasActiveSubscriptionSource(current)) return openSubscription();
    const connect = current.status !== 'running';
    void runAction(
      (api, request) =>
        connect
          ? api.updateSubscription(request, 'start')
          : trackSubscription(request, api.updateSubscription(request)),
      '已更新',
      {
        workingMessage: connect ? '启动中' : '更新中',
        timeoutLabel: '更新',
        cancellable: true
      }
    );
  }, [runAction, snapshotStore, openSubscription, trackSubscription]);

  const cancelSubscription = useCallback(() => {
    if (window.youyu && subscriptionRequest.current) {
      setBusyLabel('取消中');
      void operationRunner.cancelOperationOnce(window.youyu, subscriptionRequest.current);
    }
  }, [operationRunner]);

  const settingsRepair = useCallback(
    () =>
      void runAction((api, request) => api.repair(request), '已修复', {
        workingMessage: '修复中',
        timeoutLabel: '修复',
        messageSink: setSettingsMessage,
        cancellable: true
      }),
    [runAction]
  );

  const saveSettings = useCallback(
    (settings: AppSettingsInput) => {
      const replace = !!settings.subscriptionUrl && snapshotStore.getSnapshot().status === 'running';
      void runAction(
        (api, request) => {
          const save = api.saveSettings(settings, 'advanced-save', request);
          return replace ? trackSubscription(request, save) : save;
        },
        '已保存',
        {
          workingMessage: replace ? '保存订阅中' : '保存中',
          timeoutLabel: '保存',
          messageSink: setSettingsMessage,
          cancellable: true
        }
      );
    },
    [runAction, snapshotStore, trackSubscription]
  );

  const setOpenAtLogin = useCallback(
    (enabled: boolean) =>
      void runAction((api) => api.setOpenAtLogin(enabled), '已保存', {
        workingMessage: '保存中',
        timeoutLabel: '开机自启',
        messageSink: setSettingsMessage
      }),
    [runAction]
  );

  const saveSubscriptionProfile = useCallback(
    (input: SubscriptionProfileInput) => {
      const replace = input.kind === 'url' && snapshotStore.getSnapshot().status === 'running';
      return runAction(
        (api, request) => trackSubscription(request, api.saveSubscriptionProfile(input, request)),
        '已保存',
        {
          workingMessage: replace ? '保存订阅中' : '保存中',
          timeoutLabel: '保存订阅',
          messageSink: setSettingsMessage,
          cancellable: true
        }
      );
    },
    [runAction, snapshotStore, trackSubscription]
  );

  const selectSubscriptionProfile = useCallback(
    (id: string) =>
      void runAction(
        (api, request) => trackSubscription(request, api.selectSubscriptionProfile(id, request)),
        '已切换',
        {
          workingMessage: '切换中',
          timeoutLabel: '切换订阅',
          messageSink: setSettingsMessage,
          cancellable: true
        }
      ),
    [runAction, trackSubscription]
  );

  const deleteSubscriptionProfile = useCallback(
    (id: string) =>
      void runAction((api) => api.deleteSubscriptionProfile(id), '已删除', {
        workingMessage: '删除中',
        timeoutLabel: '删除订阅',
        messageSink: setSettingsMessage
      }),
    [runAction]
  );

  const saveCloudConfig = useCallback(
    (settings: CloudConfigInput) =>
      runAction((api, request) => api.saveCloudConfig(settings, request), '已保存', {
        workingMessage: '保存中',
        timeoutLabel: '保存',
        messageSink: setCloudMessage,
        cancellable: true
      }),
    [runAction]
  );

  const syncRemoteConfig = useCallback(
    () =>
      runAction((api, request) => api.syncRemoteConfig(request), '已同步', {
        workingMessage: '同步中',
        timeoutLabel: '同步',
        messageSink: setCloudMessage,
        cancellable: true
      }),
    [runAction]
  );

  const acknowledgeUserNotice = useCallback(
    (revision: number) =>
      runAction((api) => api.acknowledgeUserNotice(revision), '', {
        timeoutLabel: '确认信息',
        clearMessage: false
      }),
    [runAction]
  );

  useAppShortcuts({
    usageMode,
    busy,
    canRefreshSubscription: hasActiveSubscriptionSource(snapshot),
    onPageChange: setPage,
    onUsageModeChange: pageActions.changeUsageMode,
    onRefreshSubscription: updateSubscription
  });

  return {
    page,
    setPage,
    usageMode,
    settingsTab,
    setSettingsTab,
    showCloudTab: Boolean(snapshot.cloudEnabled || cloudTabRevealed),
    subscriptionFocusNonce,
    snapshot,
    busy,
    busyLabel,
    message,
    settingsMessage,
    testingAllNodes,
    switchingNode,
    snapshotLoaded: snapshotState === 'ready',
    snapshotState,
    retrySnapshot,
    cloudMessage,
    setCloudEnabled,
    connectLocally,
    saveCloudConfig,
    changeUsageMode: pageActions.changeUsageMode,
    handleAdvancedUnlockClick: pageActions.handleAdvancedUnlockClick,
    openCloud,
    cancelCloud,
    registerTrafficIdentity,
    acknowledgeUserNotice,
    quickStart,
    start,
    stop,
    repair,
    setMode,
    selectStrategy,
    openNodes: pageActions.openNodes,
    selectNode,
    toggleFavoriteNode,
    testNode,
    testAllNodes,
    cancelNodeTests,
    updateSubscription,
    cancelRefresh: busyLabel === '启动中' ? stop : busyLabel === '更新中' ? cancelSubscription : undefined,
    cancelSave: busyLabel === '保存订阅中' ? cancelSubscription : undefined,
    settingsRepair,
    saveSettings,
    setOpenAtLogin,
    saveSubscriptionProfile,
    selectSubscriptionProfile,
    deleteSubscriptionProfile,
    syncRemoteConfig,
    checkForUpdates: updateActions.checkForUpdates,
    installUpdate: updateActions.installUpdate,
    installSettingsUpdate: updateActions.installSettingsUpdate,
    exportDiagnostics
  };
}

const transientMessages = new Set([
  '已启动',
  '已停止',
  '已修复',
  '已切换',
  '已更新',
  '已取消',
  '已保存',
  '已删除',
  '已同步',
  '已导出',
  '测速完成',
  '模式已切换',
  '已登记'
]);

function scheduleTransientMessageClear(
  message: string,
  setMessage: Dispatch<SetStateAction<string>>
): (() => void) | undefined {
  if (!transientMessages.has(message)) return undefined;
  const timer = window.setTimeout(() => {
    setMessage((current) => (current === message ? '' : current));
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
  if (tab === 'subscription' || tab === 'network' || tab === 'cloud') return tab;
  return 'general';
}
