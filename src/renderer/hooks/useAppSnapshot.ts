import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import type { Dispatch, SetStateAction } from 'react';
import type { AppSnapshot, ThemePreference } from '../../shared/ipc';
import { emptyActionMessage, type ActionMessage } from '../actionMessages';
import { withTimeout } from '../appActions';
import { createAppSnapshotStore } from '../appSnapshotStore';
import { setThemePreference } from '../desktop/appearance';

export const emptySnapshot: AppSnapshot = {
  status: 'stopped',
  currentNode: '自动节点',
  nodes: [],
  nodeHealth: {
    nodeName: '自动节点',
    delayStatus: 'untested',
    availability: {
      status: 'untested',
      totalCount: 15
    }
  },
  strategies: [
    { key: 'auto', label: '自动节点', target: '自动节点', active: true },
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
    dnsSystemFallback: false,
    snifferEnabled: true,
    ipv6Enabled: false,
    tunEnabled: false,
    strictRouteEnabled: true,
    allowLan: false,
    customMixedPort: 0,
    closeConnectionsOnNodeSwitch: false,
    autoFailover: true,
    aiExit: 'auto',
    updateProxyOnly: false,
    autoConnectOnLaunch: false,
    desktopPetEnabled: true,
    closeBehavior: 'tray',
    menuBarDisplay: 'icon',
    themePreference: 'system',
    subscriptionRefreshIntervalHours: 12,
    delayTestTarget: 'auto',
    delayTestTimeoutMs: 2000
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
    nodeUsage: {}
  },
  subscriptionUrl: '',
  subscriptionRevision: 0,
  subscriptions: [],
  favoriteNodes: [],
  userRules: [],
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

export function useAppSnapshotStore(usage: 'all' | 'count' | 'none') {
  const [snapshotState, setSnapshotState] = useState<'loading' | 'ready' | 'error'>('loading');
  const { snapshotStore, listeners } = useMemo(() => {
    const listeners = new Set<(patch?: Partial<AppSnapshot>) => void>();
    const snapshotStore = createAppSnapshotStore(
      emptySnapshot,
      () => {
        setSnapshotState('ready');
        listeners.forEach((notify) => notify());
      },
      (_, patch) => listeners.forEach((notify) => notify(patch)),
      (current, next) =>
        (current.update.revision ?? 0) > (next.update.revision ?? 0) ? { ...next, update: current.update } : next
    );
    return { snapshotStore, listeners };
  }, []);
  // Always retain live counters. Only wake a view that actually displays them.
  const subscribe = useCallback(
    (notify: () => void) => {
      let count = snapshotStore.getSnapshot().runtime.activeConnections;
      const listener = (patch?: Partial<AppSnapshot>) => {
        const next = snapshotStore.getSnapshot().runtime.activeConnections;
        const changed = next !== count;
        count = next;
        if (
          !patch ||
          usage === 'all' ||
          (usage === 'count' && changed) ||
          Object.keys(patch).some((key) => key !== 'runtime' && key !== 'traffic' && key !== 'subscriptionTraffic')
        )
          notify();
      };
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
    [listeners, snapshotStore, usage]
  );
  const snapshot = useSyncExternalStore(subscribe, snapshotStore.getSnapshot, snapshotStore.getSnapshot);
  const commitSnapshot = useCallback(
    (next: AppSnapshot, expectedGeneration?: number): boolean => snapshotStore.commit(next, expectedGeneration),
    [snapshotStore]
  );

  useEffect(() => {
    snapshotStore.mount();
    return () => snapshotStore.unmount();
  }, [snapshotStore]);

  return { snapshot, snapshotState, setSnapshotState, snapshotStore, commitSnapshot };
}

export function useAppSnapshotSync({
  demo,
  pendingTheme,
  timeoutMs,
  snapshot,
  snapshotState,
  setSnapshotState,
  snapshotStore,
  commitSnapshot,
  beginTask,
  setSettingsMessage
}: {
  demo: boolean;
  pendingTheme?: ThemePreference;
  timeoutMs: number;
  snapshot: AppSnapshot;
  snapshotState: 'loading' | 'ready' | 'error';
  setSnapshotState: Dispatch<SetStateAction<'loading' | 'ready' | 'error'>>;
  snapshotStore: ReturnType<typeof useAppSnapshotStore>['snapshotStore'];
  commitSnapshot: (next: AppSnapshot, expectedGeneration?: number) => boolean;
  beginTask: () => { signal: AbortSignal; isCurrent: () => boolean; finish: () => void };
  setSettingsMessage: Dispatch<SetStateAction<ActionMessage>>;
}) {
  const lastThemePreferenceRef = useRef<ThemePreference | undefined>(undefined);
  const initialSnapshotPromiseRef = useRef<Promise<AppSnapshot> | undefined>(undefined);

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
      const task = beginTask();
      let read: Promise<AppSnapshot> | undefined;
      try {
        read = initialSnapshotPromiseRef.current ??= api.getSnapshot();
        const next = await withTimeout(read, timeoutMs, '读取状态', undefined, task.signal);
        if (task.isCurrent() && initialSnapshotPromiseRef.current === read) commitSnapshot(next, generation);
      } catch {
        if (
          task.isCurrent() &&
          initialSnapshotPromiseRef.current === read &&
          snapshotStore.getGeneration() === generation
        )
          setSnapshotState('error');
      } finally {
        if (!task.signal.aborted && initialSnapshotPromiseRef.current === read)
          initialSnapshotPromiseRef.current = undefined;
        task.finish();
      }
    },
    [beginTask, commitSnapshot, setSettingsMessage, setSnapshotState, snapshotStore, timeoutMs]
  );

  useEffect(() => {
    void loadInitialSnapshot();
  }, [loadInitialSnapshot]);

  const retrySnapshot = useCallback(() => void loadInitialSnapshot(true), [loadInitialSnapshot]);

  useEffect(() => {
    const dispose = window.youyu?.onSnapshotUpdated((next) => commitSnapshot(next));
    const disposePatch = window.youyu?.onSnapshotPatch?.(({ activeSubscriptionId, ...patch }) => {
      const current = snapshotStore.getSnapshot();
      if (
        activeSubscriptionId !== undefined &&
        ((current.activeSubscriptionId ?? '') !== activeSubscriptionId || current.status !== 'running')
      )
        return;
      snapshotStore.patch(patch);
    });
    return () => {
      dispose?.();
      disposePatch?.();
    };
  }, [commitSnapshot, snapshotStore]);

  useLayoutEffect(() => {
    if (snapshotState !== 'ready') return;
    const nextPref = pendingTheme ?? snapshot.features.themePreference ?? 'system';
    if (lastThemePreferenceRef.current === undefined) {
      lastThemePreferenceRef.current = nextPref;
      if (!demo) setThemePreference(nextPref);
      return;
    }
    if (lastThemePreferenceRef.current !== nextPref) {
      lastThemePreferenceRef.current = nextPref;
      setThemePreference(nextPref);
    }
  }, [demo, pendingTheme, snapshot.features.themePreference, snapshotState]);

  return { retrySnapshot };
}
