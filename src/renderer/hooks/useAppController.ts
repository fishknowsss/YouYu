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
  TrafficRegistrationInput,
  UserRuleInput
} from '../../shared/ipc';
import { getEffectiveSubscriptionSourceKey, hasActiveSubscriptionSource } from '../../shared/subscription';
import {
  createActionMessage,
  createErrorMessage,
  createNoticeMessage,
  createSuccessMessage,
  emptyActionMessage,
  toActionMessageFromError,
  type ActionMessage,
  type OperationKind
} from '../actionMessages';
import { ActionTimeoutError, withTimeout } from '../appActions';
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
    adBlockEnabled: true,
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
  userRules: [],
  policyGroups: [],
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

export function useAppController({ demo = false }: { demo?: boolean } = {}) {
  const [page, setPageState] = useState<PageKey>(readInitialPage);
  const [usageMode, setUsageMode] = useState<UsageMode>(readUsageMode);
  const [settingsTab, setSettingsTab] = useState<SettingsTabKey>(readInitialSettingsTab);
  const [cloudTabRevealed, setCloudTabRevealed] = useState(false);
  const [subscriptionFocusNonce, setSubscriptionFocusNonce] = useState(0);
  const [subscriptionFocusKind, setSubscriptionFocusKind] = useState<'url' | 'manual'>('url');
  const [snapshot, setSnapshot] = useState<AppSnapshot>(emptySnapshot);
  const [busy, setBusy] = useState(false);
  const [operationKind, setOperationKind] = useState<OperationKind | undefined>(undefined);
  const [busyLabel, setBusyLabel] = useState('');
  const [message, setMessage] = useState<ActionMessage>(emptyActionMessage);
  const [settingsMessage, setSettingsMessage] = useState<ActionMessage>(emptyActionMessage);
  const [testingAllNodes, setTestingAllNodes] = useState(false);
  const [switchingNode, setSwitchingNode] = useState('');
  const [snapshotState, setSnapshotState] = useState<'loading' | 'ready' | 'error'>('loading');
  const [cloudMessage, setCloudMessage] = useState<ActionMessage>(emptyActionMessage);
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
        setOperationKind,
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
          kind: 'register-cloud',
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
        kind: 'toggle-cloud',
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
        setSettingsMessage(emptyActionMessage);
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

  const openConnections = useCallback(() => {
    setPage('connections');
  }, [setPage]);

  const openSubscription = useCallback(
    (kind: 'url' | 'manual' = 'url') => {
      setSettingsTab('subscription');
      setSubscriptionFocusKind(kind);
      setSubscriptionFocusNonce((count) => count + 1);
      pageActions.changeUsageMode('advanced', 'settings');
    },
    [pageActions]
  );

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
          kind: 'start',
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
      const initial = snapshotStore.getSnapshot();
      const sourceKey = getEffectiveSubscriptionSourceKey(initial);
      const { subscriptionRevision } = initial;
      await runAction(
        (api) =>
          api.testAllNodes(createOperationRequest(), (changes) => {
            const current = snapshotStore.getSnapshot();
            if (
              current.status !== 'running' ||
              getEffectiveSubscriptionSourceKey(current) !== sourceKey ||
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
          kind: 'test-nodes',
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
    setMessage(createActionMessage('停止中', 'neutral'));
    await runAction((api) => api.cancelNodeTests(), '已停止', {
      kind: 'cancel-node-tests',
      timeoutLabel: '停止测速',
      clearMessage: false
    });
    if (snapshotStore.isMounted()) setTestingAllNodes(false);
  }, [runAction, snapshotStore]);

  const selectNode = useCallback(
    async (name: string) => {
      const api = window.youyu;
      if (!api) {
        setMessage(createErrorMessage('核心接口未加载'));
        return;
      }
      if (switchingNodeRef.current) return;

      const selectionGeneration = ++nodeSelectionGenerationRef.current;
      const taskController = new AbortController();
      operationRunner.trackTask(taskController);
      switchingNodeRef.current = name;
      setSwitchingNode(name);
      setMessage(emptyActionMessage);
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
        setMessage(
          selected
            ? createSuccessMessage('已切换')
            : activeNode
              ? createSuccessMessage(`已切至${activeNode}`)
              : createErrorMessage('切换失败')
        );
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
        setMessage(toActionMessageFromError(error));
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
        if (snapshotStore.isMounted()) setMessage(toActionMessageFromError(error));
      }
    },
    [commitSnapshot, snapshotStore]
  );

  const selectGroupNode = useCallback(
    async (group: string, node: string) => {
      const api = window.youyu;
      if (!api?.selectGroupNode) {
        setMessage(createErrorMessage('核心接口未加载'));
        return;
      }
      if (switchingNodeRef.current) return;

      const selectionGeneration = ++nodeSelectionGenerationRef.current;
      const taskController = new AbortController();
      operationRunner.trackTask(taskController);
      switchingNodeRef.current = `${group}:${node || 'default'}`;
      setSwitchingNode(node || group);
      setMessage(emptyActionMessage);
      try {
        const next = await withTimeout(
          api.selectGroupNode(group, node),
          actionTimeoutMs,
          '切换策略组',
          undefined,
          taskController.signal
        );
        if (!snapshotStore.isMounted() || selectionGeneration !== nodeSelectionGenerationRef.current) return;
        commitSnapshot(next);
        setMessage(createSuccessMessage(node ? `${group} 已切至 ${node}` : `${group} 已恢复跟随主组`));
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
        setMessage(toActionMessageFromError(error));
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

  const addUserRule = useCallback(
    async (input: UserRuleInput): Promise<boolean> => {
      const api = window.youyu;
      if (!api?.addUserRule) return false;
      const next = await api.addUserRule(input);
      if (snapshotStore.isMounted()) commitSnapshot(next);
      return true;
    },
    [commitSnapshot, snapshotStore]
  );

  const removeUserRule = useCallback(
    async (id: string): Promise<boolean> => {
      const api = window.youyu;
      if (!api?.removeUserRule) return false;
      const next = await api.removeUserRule(id);
      if (snapshotStore.isMounted()) commitSnapshot(next);
      return true;
    },
    [commitSnapshot, snapshotStore]
  );

  const removeSettingsUserRule = useCallback(
    async (id: string): Promise<boolean> => {
      const api = window.youyu;
      if (!api?.removeUserRule) {
        setSettingsMessage(createErrorMessage('核心接口未加载'));
        return false;
      }
      try {
        const next = await api.removeUserRule(id);
        if (snapshotStore.isMounted()) {
          commitSnapshot(next);
          setSettingsMessage(createSuccessMessage('已删除规则'));
        }
        return true;
      } catch (error) {
        if (snapshotStore.isMounted()) setSettingsMessage(toActionMessageFromError(error));
        return false;
      }
    },
    [commitSnapshot, snapshotStore]
  );

  const exportDiagnostics = useCallback(async () => {
    const api = window.youyu;
    if (!api) {
      setSettingsMessage(createErrorMessage('核心接口未加载'));
      return;
    }

    const taskController = new AbortController();
    operationRunner.trackTask(taskController);
    setBusy(true);
    setOperationKind('export-diagnostics');
    setBusyLabel('导出中');
    setSettingsMessage(emptyActionMessage);
    try {
      const result = await withTimeout(
        api.exportDiagnostics(),
        actionTimeoutMs,
        '导出',
        undefined,
        taskController.signal
      );
      if (snapshotStore.isMounted() && !result.canceled) setSettingsMessage(createSuccessMessage('已导出'));
    } catch (error) {
      if (snapshotStore.isMounted() && !taskController.signal.aborted) {
        setSettingsMessage(
          error instanceof ActionTimeoutError ? toActionMessageFromError(error) : createErrorMessage('导出失败')
        );
      }
    } finally {
      operationRunner.untrackTask(taskController);
      if (snapshotStore.isMounted()) {
        setBusy(false);
        setOperationKind(undefined);
        setBusyLabel('');
      }
    }
  }, [operationRunner, snapshotStore]);

  const openCloud = useCallback(() => {
    setCloudMessage(emptyActionMessage);
    setCloudTabRevealed(true);
    setSettingsTab('cloud');
    setPageState('settings');
  }, []);

  const cancelCloud = useCallback(() => {
    setCloudMessage(emptyActionMessage);
    setCloudTabRevealed(false);
    setSettingsTab('general');
  }, []);

  const start = useCallback(() => {
    if (!hasActiveSubscriptionSource(snapshotStore.getSnapshot())) return openSubscription();
    void runAction((api, request) => api.start(request), '已启动', {
      kind: 'start',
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
        kind: 'stop',
        workingMessage: '停止中',
        timeoutLabel: '停止'
      }),
    [runAction]
  );

  const repair = useCallback(
    () =>
      void runAction((api, request) => api.repair(request), '已修复', {
        kind: 'repair',
        workingMessage: '修复中',
        timeoutLabel: '修复',
        cancellable: true
      }),
    [runAction]
  );

  const setMode = useCallback(
    (mode: MihomoMode) => void runAction((api) => api.setMode(mode), '模式已切换', { kind: 'switch-mode' }),
    [runAction]
  );

  const selectStrategy = useCallback(
    (strategy: StrategyKey) =>
      void (strategy === 'auto'
        ? runAction(
            (api, request) => api.selectBestAutoNode(request),
            (next) =>
              next.nodeSelectionNotice?.message
                ? createNoticeMessage(next.nodeSelectionNotice.message)
                : createSuccessMessage('已切换'),
            {
              kind: 'switch-strategy',
              workingMessage: '选择中',
              timeoutLabel: '切换',
              cancellable: true
            }
          )
        : runAction((api) => api.selectStrategy(strategy), '已切换', { kind: 'switch-strategy' })),
    [runAction]
  );

  const testNode = useCallback(
    (name: string) => void runAction((api) => api.testNode(name), '测速完成', { kind: 'test-node' }),
    [runAction]
  );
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
        kind: connect ? 'start' : 'update-subscription',
        workingMessage: connect ? '启动中' : '更新中',
        timeoutLabel: '更新',
        cancellable: true
      }
    );
  }, [runAction, snapshotStore, openSubscription, trackSubscription]);

  const cancelSubscription = useCallback(() => {
    if (window.youyu && subscriptionRequest.current) {
      setOperationKind('cancel-operation');
      setBusyLabel('取消中');
      void operationRunner.cancelOperationOnce(window.youyu, subscriptionRequest.current);
    }
  }, [operationRunner]);

  const settingsRepair = useCallback(
    () =>
      void runAction((api, request) => api.repair(request), '已修复', {
        kind: 'repair',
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
          kind: replace ? 'save-subscription' : 'save-settings',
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
        kind: 'save-settings',
        workingMessage: '保存中',
        timeoutLabel: '开机自启',
        messageSink: setSettingsMessage
      }),
    [runAction]
  );

  const saveSubscriptionProfile = useCallback(
    (input: SubscriptionProfileInput) => {
      const replace = input.kind === 'url' && snapshotStore.getSnapshot().status === 'running';
      const urlSave = input.kind === 'url';
      return runAction(
        (api, request) => trackSubscription(request, api.saveSubscriptionProfile(input, request)),
        '已保存',
        {
          kind: urlSave ? 'save-subscription' : 'save-settings',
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
          kind: 'switch-subscription',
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
        kind: 'delete-subscription',
        workingMessage: '删除中',
        timeoutLabel: '删除订阅',
        messageSink: setSettingsMessage
      }),
    [runAction]
  );

  const saveCloudConfig = useCallback(
    (settings: CloudConfigInput) =>
      runAction((api, request) => api.saveCloudConfig(settings, request), '已保存', {
        kind: 'save-cloud-config',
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
        kind: 'sync-cloud',
        workingMessage: '同步中',
        timeoutLabel: '同步',
        messageSink: setCloudMessage,
        cancellable: true
      }),
    [runAction]
  );

  // Kept outside single-slot operationRunner so acknowledging the z-index:30
  // notice never preempts an active start/repair operation or drops its result.
  const acknowledgeUserNotice = useCallback(
    async (revision: number): Promise<boolean> => {
      const api = window.youyu;
      if (!api) return false;
      const taskController = new AbortController();
      operationRunner.trackTask(taskController);
      try {
        const next = await withTimeout(
          api.acknowledgeUserNotice(revision),
          actionTimeoutMs,
          '确认信息',
          undefined,
          taskController.signal
        );
        if (!snapshotStore.isMounted() || taskController.signal.aborted) return false;
        const currentNotice = snapshotStore.getSnapshot().userNotice;
        if (currentNotice && currentNotice.revision > revision) {
          if (!next.userNotice || next.userNotice.revision <= currentNotice.revision) return true;
        }
        snapshotStore.patch({ userNotice: next.userNotice });
        return true;
      } catch {
        return false;
      } finally {
        operationRunner.untrackTask(taskController);
      }
    },
    [operationRunner, snapshotStore]
  );

  const blockingOverlay = busy && operationKind === 'repair';

  useAppShortcuts({
    usageMode,
    busy,
    disabled: blockingOverlay,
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
    subscriptionFocusKind,
    snapshot,
    busy,
    operationKind,
    blockingOverlay,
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
    openSubscription,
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
    openConnections,
    selectNode,
    selectGroupNode,
    toggleFavoriteNode,
    addUserRule,
    removeUserRule,
    removeSettingsUserRule,
    testNode,
    testAllNodes,
    cancelNodeTests,
    updateSubscription,
    cancelRefresh:
      operationKind === 'start' ? stop : operationKind === 'update-subscription' ? cancelSubscription : undefined,
    cancelSave: operationKind === 'save-subscription' ? cancelSubscription : undefined,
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
  if (tab === 'subscription' || tab === 'network' || tab === 'cloud') return tab;
  return 'general';
}
