import type { ActiveRemoteConfigSnapshot } from './remoteConfig';
import type { MihomoApiClient } from './mihomo/api';
import { strategyLabels, strategyTargets } from './mihomo/config';
import type { AppSettings } from './storage/settings';
import type {
  AppSnapshot,
  AppStatus,
  AppUpdateSnapshot,
  CurrentNodeHealth,
  DiagnosticIssueKind,
  PersistentTrafficStats,
  StrategyGroup,
  UserNotice
} from '../shared/ipc';

type SnapshotMihomoApi = Pick<MihomoApiClient, 'listNodes' | 'listStrategies' | 'getRuntimeStats' | 'getCurrentNode'>;

type AppSnapshotDynamicState = {
  nodeSelectionNotice: AppSnapshot['nodeSelectionNotice'];
  update: AppUpdateSnapshot;
  lastError?: string;
  logs: string[];
  logCount: number;
  errorCount: number;
  logCapacity: number;
  droppedLogCount: number;
};

type AppSnapshotReaderDependencies = {
  readSettings: () => Promise<AppSettings>;
  getRuntimeStatus: () => AppStatus;
  getControllerPort: () => number;
  getSubscriptionRevision: () => number;
  createMihomoApi: (options: { secret: string; controllerPort: number; shareProxyRead: true }) => SnapshotMihomoApi;
  readTrafficSnapshot: () => Promise<{
    identity?: AppSnapshot['trafficIdentity'];
    stats: PersistentTrafficStats;
  }>;
  readUserNotice: () => Promise<UserNotice | undefined>;
  readRemoteConfigSnapshot: () => Promise<ActiveRemoteConfigSnapshot>;
  readNodeHealth: (nodeName: string, running: boolean, settings: AppSettings) => Promise<CurrentNodeHealth>;
  readDynamicState: () => AppSnapshotDynamicState;
  classifyDiagnosticIssue: (error: string | undefined) => DiagnosticIssueKind | undefined;
};

export function createDefaultStrategies(active: string): StrategyGroup[] {
  return (Object.entries(strategyTargets) as Array<[Exclude<keyof typeof strategyTargets, 'manual'>, string]>).map(
    ([key, target]) => ({
      key,
      label: strategyLabels[key],
      target,
      active: active === key,
      now: undefined,
      delay: undefined
    })
  );
}

export function createAppSnapshotReader(dependencies: AppSnapshotReaderDependencies) {
  let previousNodes: { key: string; nodes: AppSnapshot['nodes'] } | undefined;
  let nodeListUnavailable = false;

  return {
    needsNodeListRetry: () => nodeListUnavailable,
    async read(): Promise<AppSnapshot> {
      const subscriptionRevision = dependencies.getSubscriptionRevision();
      const controllerPort = dependencies.getControllerPort();
      const settings = await dependencies.readSettings();
      const mihomoApi = dependencies.createMihomoApi({
        secret: settings.controllerSecret,
        controllerPort,
        shareProxyRead: true
      });
      const running = dependencies.getRuntimeStatus() === 'running';
      const nodeKey = JSON.stringify([controllerPort, settings.subscriptionUrl, subscriptionRevision]);
      const [loadedNodes, loadedStrategies, loadedRuntime, loadedCurrentNode] = running
        ? await Promise.all([
            mihomoApi.listNodes().catch(() => undefined),
            mihomoApi.listStrategies().catch(() => createDefaultStrategies(settings.strategy)),
            mihomoApi.getRuntimeStats().catch(() => ({ activeConnections: 0, uploadTotal: 0, downloadTotal: 0 })),
            mihomoApi.getCurrentNode().catch(() => strategyTargets.auto)
          ])
        : [
            [],
            createDefaultStrategies(settings.strategy),
            { activeConnections: 0, uploadTotal: 0, downloadTotal: 0 },
            strategyTargets[settings.strategy === 'manual' ? 'auto' : settings.strategy]
          ];
      const [trafficSnapshot, userNotice, remoteConfigSnapshot] = await Promise.all([
        dependencies.readTrafficSnapshot(),
        dependencies.readUserNotice(),
        dependencies.readRemoteConfigSnapshot()
      ]);
      const nodeHealth = await dependencies.readNodeHealth(loadedCurrentNode, running, settings);
      const state = dependencies.readDynamicState();
      const currentSubscriptionRevision = dependencies.getSubscriptionRevision();
      const status = dependencies.getRuntimeStatus();
      const sameRuntime =
        status === 'running' &&
        running &&
        controllerPort === dependencies.getControllerPort() &&
        subscriptionRevision === currentSubscriptionRevision;
      if (sameRuntime && loadedNodes) previousNodes = { key: nodeKey, nodes: loadedNodes };
      if (status !== 'running') previousNodes = undefined;
      nodeListUnavailable = status === 'running' && (!sameRuntime || !loadedNodes);
      const nodes = sameRuntime ? (loadedNodes ?? (previousNodes?.key === nodeKey ? previousNodes.nodes : [])) : [];
      const strategies = sameRuntime ? loadedStrategies : createDefaultStrategies(settings.strategy);
      const runtime = sameRuntime ? loadedRuntime : { activeConnections: 0, uploadTotal: 0, downloadTotal: 0 };
      const activeStrategy = strategies.find((strategy) => strategy.active)?.key ?? settings.strategy;

      return {
        status,
        currentNode:
          running && !sameRuntime
            ? ''
            : nodeListUnavailable
              ? (nodes.find((node) => node.active)?.name ?? loadedCurrentNode)
              : loadedCurrentNode,
        nodes,
        nodeListUnavailable,
        nodeHealth:
          sameRuntime || !running
            ? nodeHealth
            : {
                nodeName: '',
                delayStatus: 'untested',
                availability: { status: 'untested', totalCount: nodeHealth.availability.totalCount }
              },
        strategies,
        mode: settings.mode,
        strategy: activeStrategy,
        ruleProfile: remoteConfigSnapshot.config?.ruleProfile ?? settings.ruleProfile,
        configSource: remoteConfigSnapshot.config?.configSource ?? 'local',
        canEditManagedConfig: remoteConfigSnapshot.canEditManagedConfig,
        remoteConfigReady: remoteConfigSnapshot.ready,
        configUpdatedAt: remoteConfigSnapshot.config?.updatedAt,
        features: {
          systemProxyEnabled: settings.systemProxyEnabled,
          dnsEnhanced: settings.dnsEnhanced,
          snifferEnabled: settings.snifferEnabled,
          tunEnabled: settings.tunEnabled,
          strictRouteEnabled: settings.strictRouteEnabled,
          allowLan: settings.allowLan,
          subscriptionRefreshIntervalHours: settings.subscriptionRefreshIntervalHours
        },
        runtime,
        traffic: trafficSnapshot.stats,
        trafficIdentity: trafficSnapshot.identity,
        userNotice,
        nodeSelectionNotice: state.nodeSelectionNotice,
        subscriptionUrl: settings.subscriptionUrl,
        bundledSubscription: settings.bundledSubscription,
        remoteSubscriptionUrl: settings.remoteSubscriptionUrl,
        subscriptionRevision: currentSubscriptionRevision,
        update: state.update,
        diagnostics: {
          lastError: state.lastError,
          logs: state.logs,
          logCount: state.logCount,
          errorCount: state.errorCount,
          logCapacity: state.logCapacity,
          droppedLogCount: state.droppedLogCount,
          issueKind: dependencies.classifyDiagnosticIssue(state.lastError)
        }
      };
    }
  };
}
