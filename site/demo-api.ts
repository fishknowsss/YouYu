import type {
  AppSnapshot,
  AppSnapshotPatch,
  ConnectivityResult,
  ConnectivityServiceKey,
  MihomoMode,
  ProxyNode,
  StrategyKey,
  YouYuApi
} from '../src/shared/ipc';
import { updateInstallingMessage } from '../src/shared/updateProgress';
import { connectivityServices } from '../src/shared/connectivity';

declare const __YOUYU_APP_VERSION__: string;

const baseNodes: ProxyNode[] = [
  { name: '自动选择', delay: 92 },
  { name: '香港 01', delay: 118 },
  { name: '香港 02', delay: 151 },
  { name: '日本 01', delay: 96 },
  { name: '日本 02', delay: 114 },
  { name: '台湾 01', delay: 126 },
  { name: '新加坡 01', delay: 138 },
  { name: '美国 01', delay: 184 },
  { name: '英国 01', delay: 228 }
];

const sampleTimings: Record<ConnectivityServiceKey, { totalMs: number; ip?: string; region?: string }> = {
  steam: { totalMs: 142, ip: '192.0.2.10', region: '演示区域' },
  steamNetwork: { totalMs: 166, ip: '192.0.2.10', region: '演示区域' },
  steamCloud: { totalMs: 184, ip: '192.0.2.10', region: '演示区域' },
  chatgpt: { totalMs: 286, ip: '198.51.100.24', region: '演示区域' },
  claude: { totalMs: 312, ip: '198.51.100.24', region: '演示区域' },
  gemini: { totalMs: 248, ip: '198.51.100.24', region: '演示区域' },
  flow: { totalMs: 338, ip: '198.51.100.24', region: '演示区域' },
  tco: { totalMs: 428, ip: '198.51.100.24', region: '演示区域' },
  microsoftStore: { totalMs: 232, ip: '203.0.113.18', region: '演示区域' },
  discord: { totalMs: 266, ip: '203.0.113.18', region: '演示区域' },
  turnstile: { totalMs: 188, ip: '203.0.113.18', region: '演示区域' },
  recaptcha: { totalMs: 246, ip: '192.0.2.42', region: '演示区域' },
  hcaptcha: { totalMs: 221, ip: '192.0.2.42', region: '演示区域' },
  google: { totalMs: 168, ip: '192.0.2.42', region: '演示区域' },
  cloudflare: { totalMs: 198, ip: '203.0.113.18', region: '演示区域' }
};
const devConnectivity = connectivityServices.map((service) => ({ ...service, ...sampleTimings[service.key] }));

const demoBandwidthByNode: Record<string, number> = {
  '日本 01': 196.4,
  '日本 02': 174.8,
  '香港 01': 168.2,
  '台湾 01': 154.1,
  '新加坡 01': 142.7,
  '香港 02': 118.5,
  '美国 01': 129.3,
  '英国 01': 102.6
};

export function createDevYouYuApi(
  options: {
    preset?: 'readme';
    updateStatus?: 'installing' | 'rerouting';
    noticeTone?: 'info' | 'warning';
    liveTraffic?: boolean;
  } = {}
): YouYuApi {
  const patchListeners = new Set<(patch: AppSnapshotPatch) => void>();
  let liveTimer: ReturnType<typeof setInterval> | undefined;
  let liveTick = 0;
  let snapshot: AppSnapshot = {
    status: 'stopped',
    currentNode: '自动选择',
    nodes: [],
    nodeHealth: createDevNodeHealth('自动选择'),
    strategies: createStrategies('auto'),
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
    cloudEnabled: false,
    update: {
      currentVersion: __YOUYU_APP_VERSION__,
      buildChannel: 'standard',
      updateChannel: 'latest',
      status: 'idle'
    },
    diagnostics: {
      logs: [],
      logCount: 0,
      errorCount: 0
    }
  };
  if (options.preset === 'readme') snapshot = createReadmePreviewSnapshot(snapshot);
  if (options.updateStatus === 'installing') {
    snapshot.update = {
      ...snapshot.update,
      status: 'installing',
      message: updateInstallingMessage
    };
  } else if (options.updateStatus === 'rerouting') {
    snapshot.update = {
      ...snapshot.update,
      status: 'downloading',
      availableVersion: __YOUYU_APP_VERSION__,
      percent: 18,
      downloadPhase: 'downloading',
      transferredBytes: 18 * 1024 * 1024,
      totalBytes: 100 * 1024 * 1024,
      bytesPerSecond: 2.9 * 1024 * 1024,
      message: '线路不稳定，已自动切换重试'
    };
  }
  if (options.noticeTone) {
    snapshot.userNotice = {
      revision: 1,
      tone: options.noticeTone,
      message:
        options.noticeTone === 'warning'
          ? '演示警告：请在维护完成后重新检查网络状态。'
          : '演示通知：后台可向指定用户发送一条纯文本提醒。',
      expiresAt: new Date(Date.now() + 30 * 60 * 1000).toISOString(),
      updatedAt: new Date().toISOString()
    };
  }

  function withNodes(currentNode = snapshot.currentNode): ProxyNode[] {
    return baseNodes.map((node) => ({
      ...node,
      active: node.name === currentNode
    }));
  }

  function publish(next: Partial<AppSnapshot>): AppSnapshot {
    snapshot = {
      ...snapshot,
      ...next
    };
    return structuredClone(snapshot);
  }

  function requireSubscription() {
    if (!snapshot.subscriptionUrl.trim()) {
      throw new Error('missing subscription url');
    }
  }

  function cloudUnavailable(): Promise<never> {
    return Promise.reject(new Error('演示环境不提供云服务'));
  }

  const demoNetworkNodes = [
    { match: ['新加坡', 'sg'], publicIP: '198.51.100.18', region: '新加坡', colo: 'SIN' },
    { match: ['美国', 'us'], publicIP: '192.0.2.42', region: '美国', colo: 'SJC' },
    { match: ['英国', '德国', '法国', '欧洲', 'uk', 'eu'], publicIP: '192.0.2.76', region: '英国', colo: 'LHR' },
    { match: ['台湾', 'tw'], publicIP: '198.51.100.56', region: '中国台湾', colo: 'TPE' },
    { match: ['韩国', 'kr'], publicIP: '203.0.113.64', region: '韩国', colo: 'ICN' },
    { match: ['香港', 'hk'], publicIP: '203.0.113.88', region: '中国香港', colo: 'HKG' }
  ];

  function demoNetworkFor(nodeName: string, running: boolean) {
    const dnsMode = snapshot.features.dnsEnhanced ? '增强 DNS' : '系统 DNS';
    if (!running || nodeName === '直连') {
      return { dnsMode, dnsEndpoint: running ? '127.0.0.1:11053' : undefined };
    }
    const lower = nodeName.toLowerCase();
    const exit = demoNetworkNodes.find(({ match }) => match.some((token) => lower.includes(token))) ?? {
      publicIP: '203.0.113.24',
      region: '日本',
      colo: 'Tokyo'
    };
    return {
      publicIP: exit.publicIP,
      region: exit.region,
      colo: exit.colo,
      dnsMode,
      dnsEndpoint: '127.0.0.1:11053'
    };
  }

  function stoppedState(): Partial<AppSnapshot> {
    return {
      status: 'stopped',
      nodes: [],
      nodeHealth: createDevNodeHealth(snapshot.currentNode),
      runtime: {
        activeConnections: 0,
        uploadTotal: 0,
        downloadTotal: 0,
        uploadPerSecond: 0,
        downloadPerSecond: 0
      },
      network: demoNetworkFor(snapshot.currentNode, false)
    };
  }

  function runningState(): Partial<AppSnapshot> {
    return {
      status: 'running',
      nodes: withNodes(),
      nodeHealth: createDevNodeHealth(snapshot.currentNode, 92),
      runtime: {
        activeConnections: 4,
        uploadTotal: 728493,
        downloadTotal: 5829342,
        uploadPerSecond: 128 * 1024,
        downloadPerSecond: 2.8 * 1024 * 1024
      },
      network: demoNetworkFor(snapshot.currentNode, true)
    };
  }

  function emitDemoTrafficTick() {
    if (snapshot.status !== 'running' || patchListeners.size === 0) return;
    if (typeof document !== 'undefined' && document.hidden) return;
    liveTick += 1;
    const wave = [0.84, 0.96, 1.08, 0.92, 1.14, 1.02, 0.88, 1.06][liveTick % 8];
    const upWave = [0.78, 0.92, 1.05, 0.86, 1.12, 0.94, 0.82, 1.0][liveTick % 8];
    const downPerSecond = Math.round(8.6 * 1024 * 1024 * wave);
    const upPerSecond = Math.round(420 * 1024 * upWave);
    snapshot = {
      ...snapshot,
      runtime: {
        ...snapshot.runtime,
        uploadPerSecond: upPerSecond,
        downloadPerSecond: downPerSecond,
        uploadTotal: snapshot.runtime.uploadTotal + upPerSecond,
        downloadTotal: snapshot.runtime.downloadTotal + downPerSecond
      }
    };
    const patch: AppSnapshotPatch = { runtime: structuredClone(snapshot.runtime) };
    patchListeners.forEach((listener) => listener(patch));
  }

  function ensureLiveTraffic() {
    if (!options.liveTraffic || liveTimer || patchListeners.size === 0) return;
    liveTimer = setInterval(emitDemoTrafficTick, 1800);
  }

  return {
    async getSnapshot() {
      return structuredClone(snapshot);
    },
    onSnapshotUpdated() {
      return () => undefined;
    },
    onSnapshotPatch(listener) {
      patchListeners.add(listener);
      ensureLiveTraffic();
      return () => {
        patchListeners.delete(listener);
        if (patchListeners.size === 0 && liveTimer) {
          clearInterval(liveTimer);
          liveTimer = undefined;
        }
      };
    },
    async start() {
      requireSubscription();
      return publish(runningState());
    },
    async stop() {
      return publish(stoppedState());
    },
    async repair() {
      return publish(stoppedState());
    },
    async selectNode(name) {
      return publish({
        strategy: 'manual',
        currentNode: name,
        nodes: withNodes(name),
        nodeHealth: createDevNodeHealth(name, 96),
        strategies: createStrategies('manual'),
        network: demoNetworkFor(name, snapshot.status === 'running')
      });
    },
    async selectBestAutoNode() {
      const bestNode = snapshot.nodes
        .filter((node) => typeof node.delay === 'number')
        .sort((left, right) => (left.delay ?? Number.MAX_SAFE_INTEGER) - (right.delay ?? Number.MAX_SAFE_INTEGER))[0];
      const currentNode = bestNode?.name ?? '自动选择';
      return publish({
        strategy: 'auto',
        currentNode,
        nodes: withNodes(currentNode),
        nodeHealth: createDevNodeHealth(currentNode, bestNode?.delay ?? 92),
        strategies: createStrategies('auto'),
        network: demoNetworkFor(currentNode, snapshot.status === 'running')
      });
    },
    async selectStrategy(strategy) {
      const nextNode = strategyLabel(strategy);
      return publish({
        strategy,
        currentNode: nextNode,
        strategies: createStrategies(strategy),
        nodeHealth: createDevNodeHealth(nextNode, strategy === 'direct' ? undefined : 92),
        nodes: withNodes(),
        network: demoNetworkFor(nextNode, snapshot.status === 'running')
      });
    },
    async setMode(mode: MihomoMode) {
      return publish({ mode });
    },
    async testNodeBandwidth(nodeName: string) {
      await new Promise((resolve) => setTimeout(resolve, 480));
      const mbps = demoBandwidthByNode[nodeName] ?? 134.6;
      return {
        nodeName,
        bytes: Math.round(mbps * 125000 * 4),
        durationMs: 4000,
        bytesPerSecond: mbps * 125000,
        mbps
      };
    },
    async testNode(name) {
      return publish({
        nodes: snapshot.nodes.map((node) =>
          node.name === name ? { ...node, delay: Math.max(68, node.delay ?? 120) } : node
        ),
        nodeHealth:
          snapshot.currentNode === name
            ? createDevNodeHealth(name, Math.max(68, snapshot.nodes.find((node) => node.name === name)?.delay ?? 120))
            : snapshot.nodeHealth
      });
    },
    async testAllNodes(_request, onProgress) {
      const nextNodes = withNodes(snapshot.currentNode).map((node, index) => ({
        ...node,
        delay: 78 + index * 17,
        testState: 'tested' as const
      }));
      if (onProgress && options.liveTraffic) {
        onProgress(nextNodes.map((node, index) => ({ index, name: node.name, testState: 'testing' as const })));
        for (let index = 0; index < nextNodes.length; index += 1) {
          await new Promise((resolve) => setTimeout(resolve, 65));
          const node = nextNodes[index];
          onProgress([{ index, name: node.name, delay: node.delay, testState: 'tested' }]);
        }
      }
      return publish({
        nodes: nextNodes,
        nodeHealth: createDevNodeHealth(snapshot.currentNode, 78)
      });
    },
    async cancelNodeTests() {
      return structuredClone(snapshot);
    },
    async testConnectivity(key) {
      return createDevConnectivityResult(key);
    },
    async testAllConnectivity() {
      return devConnectivity.map((service) => createDevConnectivityResult(service.key));
    },
    async closeConnections() {
      return publish({
        runtime: {
          ...snapshot.runtime,
          activeConnections: 0
        }
      });
    },
    async updateSubscription(_request, intent) {
      requireSubscription();
      return publish({
        ...(intent === 'start' && snapshot.status !== 'running' ? runningState() : {}),
        subscriptionRevision: (snapshot.subscriptionRevision ?? 0) + 1
      });
    },
    async saveSettings(settings, intent) {
      if (intent === 'easy-start' && !(settings.subscriptionUrl ?? snapshot.subscriptionUrl).trim())
        throw new Error('missing subscription url');
      return publish({
        subscriptionUrl:
          typeof settings.subscriptionUrl === 'string' ? settings.subscriptionUrl.trim() : snapshot.subscriptionUrl,
        mode: settings.mode ?? snapshot.mode,
        strategy: settings.strategy ?? snapshot.strategy,
        ruleProfile: settings.ruleProfile ?? snapshot.ruleProfile,
        features: {
          ...snapshot.features,
          systemProxyEnabled: true,
          dnsEnhanced: true,
          snifferEnabled: true,
          tunEnabled: settings.tunEnabled ?? snapshot.features.tunEnabled,
          strictRouteEnabled: true,
          allowLan: settings.allowLan ?? snapshot.features.allowLan,
          subscriptionRefreshIntervalHours:
            settings.subscriptionRefreshIntervalHours ?? snapshot.features.subscriptionRefreshIntervalHours
        },
        nodes: snapshot.status === 'running' ? withNodes() : snapshot.nodes,
        ...(intent === 'easy-start' ? runningState() : {})
      });
    },
    saveCloudConfig: cloudUnavailable,
    setCloudEnabled: cloudUnavailable,
    registerTrafficIdentity: cloudUnavailable,
    async acknowledgeUserNotice(revision) {
      if (!Number.isSafeInteger(revision) || revision <= 0) throw new Error('invalid user notice revision');
      if (snapshot.userNotice?.revision !== revision) return snapshot;
      return publish({ userNotice: undefined });
    },
    async wakeRemoteConfig() {
      return undefined;
    },
    syncRemoteConfig: cloudUnavailable,
    async exportDiagnostics() {
      return {
        canceled: false,
        exportedCount: snapshot.diagnostics.logCount ?? snapshot.diagnostics.logs.length
      };
    },
    async cancelOperation() {
      return false;
    },
    async checkForUpdates() {
      return publish({
        update: {
          currentVersion: snapshot.update.currentVersion,
          buildChannel: snapshot.update.buildChannel,
          updateChannel: snapshot.update.updateChannel,
          status: 'not-available',
          checkedAt: new Date().toISOString()
        }
      });
    },
    async installUpdate() {
      return structuredClone(snapshot);
    }
  };
}

function createDevNodeHealth(nodeName: string, delay?: number): AppSnapshot['nodeHealth'] {
  const checkedAt = new Date().toISOString();
  const totalCount = devConnectivity.length;
  const availableCount = Math.min(totalCount, Math.max(0, Math.ceil(totalCount * 0.88)));
  const percent = totalCount > 0 ? Math.round((availableCount / totalCount) * 100) : 0;
  return {
    nodeName,
    delayStatus: typeof delay === 'number' ? 'measured' : 'untested',
    delay,
    delayCheckedAt: typeof delay === 'number' ? checkedAt : undefined,
    availability:
      typeof delay === 'number'
        ? {
            status: 'measured',
            totalCount,
            availableCount,
            percent,
            tone: getDevAvailabilityTone(percent),
            checkedAt
          }
        : {
            status: 'untested',
            totalCount
          }
  };
}

function getDevAvailabilityTone(percent: number): AppSnapshot['nodeHealth']['availability']['tone'] {
  if (percent < 60) return 'danger';
  if (percent < 85) return 'warning';
  return 'success';
}

function createDevConnectivityResult(key: ConnectivityServiceKey): ConnectivityResult {
  const service = devConnectivity.find((item) => item.key === key) ?? devConnectivity[0];
  return {
    key: service.key,
    name: service.name,
    url: service.url,
    category: service.category,
    status: 'available',
    statusText: '可用',
    reachability: 'ok',
    checkedAt: new Date().toISOString(),
    httpCode: 200,
    finalUrl: service.url,
    region: service.region,
    ip: service.ip,
    colo: service.ip ? 'TPE' : undefined,
    timings: {
      connectMs: Math.max(18, service.totalMs - 210),
      tlsMs: Math.max(42, service.totalMs - 160),
      firstByteMs: Math.max(66, service.totalMs - 80),
      totalMs: service.totalMs
    },
    rule: 'DOMAIN-SUFFIX',
    rulePayload: service.key,
    chains: ['DEMO', '日本 01']
  };
}

function createStrategies(active: StrategyKey) {
  const strategies: Array<{ key: StrategyKey; label: string; target: string }> = [
    { key: 'auto', label: '自动', target: '自动选择' },
    { key: 'fallback', label: '故障转移', target: '故障转移' },
    { key: 'load-balance', label: '均衡', target: '负载均衡' },
    { key: 'direct', label: '直连', target: 'DIRECT' }
  ];

  return strategies.map((strategy) => ({
    ...strategy,
    active: strategy.key === active,
    now: strategy.key === 'auto' ? '香港 01' : undefined,
    delay: strategy.key === 'auto' ? 92 : undefined
  }));
}

function strategyLabel(strategy: StrategyKey): string {
  if (strategy === 'fallback') return '故障转移';
  if (strategy === 'load-balance') return '负载均衡';
  if (strategy === 'direct') return 'DIRECT';
  return '自动选择';
}

function createReadmePreviewSnapshot(base: AppSnapshot): AppSnapshot {
  const gib = 1024 ** 3;
  const checkedAt = '2026-08-02T09:26:12.000Z';
  return {
    ...base,
    status: 'running',
    currentNode: '日本 01',
    nodes: baseNodes.map((node) => ({ ...node, active: node.name === '日本 01' })),
    nodeHealth: createDevNodeHealth('日本 01', 96),
    strategies: createStrategies('manual'),
    strategy: 'manual',
    runtime: {
      activeConnections: 4,
      uploadTotal: Math.round(1.2 * gib),
      downloadTotal: Math.round(8.6 * gib),
      uploadPerSecond: 420 * 1024,
      downloadPerSecond: 8.6 * 1024 * 1024
    },
    network: {
      publicIP: '203.0.113.24',
      region: '日本',
      colo: 'Tokyo',
      dnsMode: '增强 DNS',
      dnsEndpoint: '127.0.0.1:11053'
    },
    traffic: {
      totalUpload: Math.round(12.4 * gib),
      totalDownload: Math.round(86.7 * gib),
      todayUpload: Math.round(1.2 * gib),
      todayDownload: Math.round(8.6 * gib),
      pendingUpload: 0,
      pendingDownload: 0,
      totalSource: 'local',
      nodeUsage: {
        mostUsed: {
          name: '日本 01',
          upload: Math.round(4.2 * gib),
          download: Math.round(38.6 * gib),
          durationMs: 12 * 60 * 60 * 1000,
          lastUsedAt: checkedAt
        },
        longestUsed: {
          name: '香港 01',
          upload: Math.round(2.1 * gib),
          download: Math.round(21.4 * gib),
          durationMs: (18 * 60 + 36) * 60 * 1000,
          lastUsedAt: checkedAt
        }
      },
      lastUpdatedAt: checkedAt,
      reportStatus: 'idle'
    },
    subscriptionUrl: 'https://example.com/sub/demo-profile',
    subscriptionRevision: 1,
    diagnostics: {
      logs: [
        '13:26:08 mihomo runtime ready',
        '13:26:11 node health refreshed: 日本 01, 96 ms',
        '13:26:12 proxy mode: rule'
      ],
      logCount: 3,
      errorCount: 0
    }
  };
}
