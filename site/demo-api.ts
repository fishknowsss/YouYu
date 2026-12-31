import { demoProxyUsage, demoAppIcons } from './demo-usage';
import type {
  ActiveConnection,
  AppSnapshot,
  AppSnapshotPatch,
  ConnectivityResult,
  ConnectivityServiceKey,
  NodeBandwidthResult,
  TestTask,
  KernelLogEntry,
  KernelLogLevel,
  MihomoMode,
  PersistentTrafficStats,
  ProxyNode,
  RateSample,
  RuleMatchInput,
  RuleMatchResult,
  StrategyKey,
  SubscriptionProfile,
  SubscriptionUserinfo,
  UserRule,
  UserRuleInput,
  YouYuApi
} from '../src/shared/ipc';
import { measurementScope, nodeScope, routeScope } from '../src/renderer/nodeMeasurements';
import { connectivityServices } from '../src/shared/connectivity';
import { formatIp, ipBytes } from '../src/shared/ip';
import { matchRegion, type RegionGroupKey } from '../src/shared/regionCatalog';
import { isValidRuleDomain, validateUserRuleInput } from '../src/shared/ruleInput';
import { validLocalSubscriptionURL, validSubscriptionURL } from '../src/shared/subscription';
import { updateInstallingMessage } from '../src/shared/updateProgress';

declare const __YOUYU_APP_VERSION__: string;

const baseNodes: ProxyNode[] = [
  { name: '香港 01', delay: 118 },
  { name: '🇭🇰 香港 02 🎞', delay: 151 },
  { name: '日本 01', delay: 96 },
  { name: '日本 02', delay: 114 },
  { name: '🇹🇼 台湾 01 🎞', delay: 126 },
  { name: '新加坡 01', delay: 138 },
  { name: '美国 01', delay: 184 },
  { name: '英国 01', delay: 228 }
];

const githubExit = { service: 'GitHub 下载', node: '香港 01' };
const demoAIRestrictedCodes = new Set(['CN', 'HK', 'MO', 'RU']);

function demoHost(target: string) {
  const raw = target.trim().toLowerCase();
  if (!raw || ipBytes(raw)) return raw;
  try {
    return new URL(raw.includes('://') ? raw : 'https://' + raw).hostname.replace(/^\[|\]$|\.$/g, '');
  } catch {
    return raw;
  }
}

function matchesSubnet(ip: number[], cidr: string) {
  const [address, prefix] = cidr.split('/');
  const network = ipBytes(address);
  if (!network || ip.length !== network.length) return false;
  const bits = Number(prefix);
  for (let i = 0; i * 8 < bits; i++) {
    const shift = Math.max(0, (i + 1) * 8 - bits);
    if (ip[i] >> shift !== network[i] >> shift) return false;
  }
  return true;
}

function isDemoAIRestricted(nodeName: string): boolean {
  const matched = matchRegion(nodeName);
  return Boolean(matched && demoAIRestrictedCodes.has(matched.code));
}

const sampleTimings: Record<ConnectivityServiceKey, { totalMs: number; ip?: string; region?: string }> = {
  steam: { totalMs: 142, ip: '192.0.2.10', region: '演示区域' },
  steamNetwork: { totalMs: 166, ip: '192.0.2.10', region: '演示区域' },
  chatgpt: { totalMs: 286, ip: '198.51.100.24', region: '演示区域' },
  claude: { totalMs: 312, ip: '198.51.100.24', region: '演示区域' },
  gemini: { totalMs: 248, ip: '198.51.100.24', region: '演示区域' },
  googleAiApi: { totalMs: 194, ip: '198.51.100.24', region: '演示区域' },
  flow: { totalMs: 338, ip: '198.51.100.24', region: '演示区域' },
  github: { totalMs: 184, ip: '203.0.113.18', region: '演示区域' },
  youtube: { totalMs: 218, ip: '192.0.2.42', region: '演示区域' },
  discord: { totalMs: 266, ip: '203.0.113.18', region: '演示区域' },
  turnstile: { totalMs: 188, ip: '203.0.113.18', region: '演示区域' },
  googleSearch: { totalMs: 224, ip: '192.0.2.42', region: '演示区域' },
  google: { totalMs: 168, ip: '192.0.2.42', region: '演示区域' },
  cloudflare: { totalMs: 198, ip: '203.0.113.18', region: '演示区域' },
  tco: { totalMs: 428, ip: '198.51.100.24', region: '演示区域' }
};
const devConnectivity = connectivityServices.map((service) => ({ ...service, ...sampleTimings[service.key] }));

const demoBandwidthByNode: Record<string, number> = {
  '日本 01': 196.4,
  '日本 02': 174.8,
  '香港 01': 168.2,
  '🇹🇼 台湾 01 🎞': 154.1,
  '新加坡 01': 142.7,
  '🇭🇰 香港 02 🎞': 118.5,
  '美国 01': 129.3,
  '英国 01': 102.6
};

export function createDevYouYuApi(
  options: {
    preset?: 'readme';
    updateStatus?: 'installing' | 'rerouting' | 'resume';
    liveTraffic?: boolean;
    syncActions?: boolean;
  } = {}
): YouYuApi {
  const patchListeners = new Set<(patch: AppSnapshotPatch) => void>();
  let liveTimer: ReturnType<typeof setInterval> | undefined;
  let liveTick = 0;
  const demoNow = Date.now();
  let rates: RateSample[] =
    options.preset === 'readme'
      ? Array.from({ length: 60 }, (_, i) => {
          const seconds = 59 - i;
          return {
            at: demoNow - seconds * 1000,
            down:
              (8.6 + 1.1 * Math.sin(seconds / 2) + 2.6 * Math.sin(seconds / 5) + 0.5 * Math.sin(seconds * 2)) *
              1024 ** 2,
            up: (420 + 160 * Math.sin(seconds * 0.8)) * 1024
          };
        })
      : [];
  let connectionTick = 0;
  let profileSeq = 1;
  let ruleSeq = 1;
  let demoConnections: ActiveConnection[] = [];
  let demoLogLevel: KernelLogLevel = 'warning';
  let demoLogSeq = 3;
  const demoKernelLogs: KernelLogEntry[] = [
    {
      seq: 1,
      at: '13:26:08',
      level: 'warning',
      message: '[TCP] dial 香港 02 --> files.example.org:443 error: timeout'
    },
    { seq: 2, at: '13:26:11', level: 'debug', message: '[DNS] resolve chatgpt.com A' },
    {
      seq: 3,
      at: '13:26:12',
      level: 'info',
      message: '[TCP] 127.0.0.1 --> chatgpt.com:443 match RuleSet/OpenAI using AI[日本 01]'
    }
  ];

  let activeBatch: TestTask | undefined;
  let activeBandwidth: TestTask | undefined;
  const siteResults = new Map<ConnectivityServiceKey, ConnectivityResult>();
  const bandwidth = new Map<string, NodeBandwidthResult>();
  let snapshot: AppSnapshot = {
    status: 'stopped',
    currentNode: '自动节点',
    nodes: [],
    nodeHealth: createDevNodeHealth('自动节点'),
    strategies: createStrategies('auto'),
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
      autoFavoritesOnly: false,
      autoRegion: '',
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
  if (options.preset === 'readme') {
    snapshot = createReadmePreviewSnapshot(snapshot);
    demoConnections = createDemoConnections(snapshot.currentNode);
  }
  if (options.updateStatus === 'resume') {
    snapshot.update = {
      ...snapshot.update,
      status: 'available',
      availableVersion: __YOUYU_APP_VERSION__,
      canResume: true
    };
  } else if (options.updateStatus === 'installing') {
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

  function withNodes(currentNode = snapshot.currentNode, favoriteNodes = snapshot.favoriteNodes): ProxyNode[] {
    const favorites = new Set(favoriteNodes);
    return (snapshot.nodes.length ? snapshot.nodes : baseNodes).map((node) => ({
      ...node,
      active: node.name === currentNode,
      favorite: favorites.has(node.name)
    }));
  }

  const snapshots = new Set<(value: AppSnapshot) => void>();
  function demoAI(name: string, features: AppSnapshot['features'] = snapshot.features) {
    if (features.aiExit === 'fixed' && features.aiNode) return features.aiNode;
    if (features.aiExit === 'follow') return name;
    return isDemoAIRestricted(name) ? '日本 01' : name;
  }
  function publish(next: Partial<AppSnapshot>, sourceChanged = false): AppSnapshot {
    const previous = snapshot;
    snapshot = { ...snapshot, ...next };
    if (snapshot.activeSubscriptionId !== previous.activeSubscriptionId) {
      snapshot.subscriptionTraffic = demoSubscriptionUsage(snapshot.activeSubscriptionId);
      snapshot.subscriptionPace = snapshot.activeSubscriptionId === 'demo-main' ? demoSubscriptionPace() : undefined;
    }
    const newNetwork = sourceChanged || nodeScope(previous) !== nodeScope(snapshot);
    if (activeBatch && (newNetwork || measurementScope(previous) !== measurementScope(snapshot)))
      activeBatch = undefined;
    if (newNetwork || routeScope(previous) !== routeScope(snapshot)) {
      siteResults.clear();
      if (newNetwork) {
        bandwidth.clear();
        snapshot.testEpoch = (previous.testEpoch ?? 0) + 1;
      } else bandwidth.delete('');
      if (newNetwork || !activeBandwidth?.target) activeBandwidth = undefined;
      snapshot.routeEpoch = (previous.routeEpoch ?? 0) + 1;
    }
    const current = structuredClone(snapshot);
    if (options.syncActions) snapshots.forEach((listener) => listener(current));
    return current;
  }

  function hasSubscriptionSource(): boolean {
    if (snapshot.subscriptionUrl.trim()) return true;
    const active = snapshot.subscriptions.find((item) => item.id === snapshot.activeSubscriptionId);
    return Boolean(active?.url?.trim() || active?.nodeLinks?.trim() || active?.kind === 'yaml');
  }

  function requireSubscription() {
    if (!hasSubscriptionSource()) {
      throw new Error('missing subscription url');
    }
  }

  const demoNetworkByGroup: Partial<Record<RegionGroupKey, { publicIP: string; region: string; colo: string }>> = {
    sg: { publicIP: '198.51.100.18', region: '新加坡', colo: 'SIN' },
    us: { publicIP: '192.0.2.42', region: '美国', colo: 'SJC' },
    eu: { publicIP: '192.0.2.76', region: '英国', colo: 'LHR' },
    tw: { publicIP: '198.51.100.56', region: '中国台湾', colo: 'TPE' },
    kr: { publicIP: '203.0.113.64', region: '韩国', colo: 'ICN' },
    hk: { publicIP: '203.0.113.88', region: '中国香港', colo: 'HKG' }
  };

  function demoNetworkFor(
    nodeName: string,
    running: boolean,
    featuresOverride: AppSnapshot['features'] = snapshot.features
  ) {
    const dnsMode = featuresOverride.dnsEnhanced ? '增强 DNS' : '真实 IP';
    const mixedPort = running ? featuresOverride.customMixedPort || snapshot.network?.mixedPort || 7890 : undefined;
    const lanAddresses = running && featuresOverride.allowLan ? ['192.168.1.24'] : undefined;
    if (!running || nodeName === '直连') {
      return {
        dnsMode,
        dnsEndpoint: running ? '127.0.0.1:11053' : undefined,
        mixedPort,
        lanAddresses
      };
    }
    const matched = matchRegion(nodeName);
    const exit = (matched ? demoNetworkByGroup[matched.group] : undefined) ?? {
      publicIP: '203.0.113.24',
      region: '日本',
      colo: 'Tokyo'
    };
    return {
      checkingExit: false,
      exits: [{ service: 'AI', node: demoAI(nodeName, featuresOverride) }, githubExit].filter(
        (item) => item.node !== nodeName
      ),
      publicIP: exit.publicIP,
      region: exit.region,
      colo: exit.colo,
      dnsMode,
      dnsEndpoint: '127.0.0.1:11053',
      mixedPort,
      lanAddresses
    };
  }

  function stoppedState(): Partial<AppSnapshot> {
    rates = [];
    demoConnections = [];
    return {
      status: 'stopped',
      nodes: snapshot.nodes.map((node) => ({
        ...node,
        delayCheckedAt: node.delayCheckedAt ?? (node.delay ? new Date().toISOString() : undefined),
        bandwidthMbps: bandwidth.get(node.name)?.mbps ?? node.bandwidthMbps,
        bandwidthCheckedAt: bandwidth.has(node.name) ? new Date().toISOString() : node.bandwidthCheckedAt
      })),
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
    demoConnections = createDemoConnections(snapshot.currentNode);
    return {
      status: 'running',
      nodes: withNodes(),
      nodeHealth: createDevNodeHealth(
        snapshot.currentNode,
        snapshot.nodes.find((n) => n.name === snapshot.currentNode)?.delay
      ),
      runtime: {
        activeConnections: demoConnections.length,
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
    rates = [...rates.slice(-59), { at: Date.now(), down: downPerSecond, up: upPerSecond }];
    const patch: AppSnapshotPatch = { runtime: structuredClone(snapshot.runtime) };
    patchListeners.forEach((listener) => listener(patch));
  }

  function ensureLiveTraffic() {
    if (!options.liveTraffic || liveTimer || patchListeners.size === 0) return;
    liveTimer = setInterval(emitDemoTrafficTick, 1000);
  }

  return {
    async getSnapshot() {
      return structuredClone(snapshot);
    },
    onSnapshotUpdated(listener) {
      snapshots.add(listener);
      return () => {
        snapshots.delete(listener);
      };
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
    async getTestSession(kind) {
      const task = kind === 'bandwidth' ? activeBandwidth : kind === 'delays' ? activeBatch : undefined;
      return structuredClone({
        testEpoch: snapshot.testEpoch,
        routeEpoch: snapshot.routeEpoch,
        running: task ? [task] : undefined,
        sites: kind === 'sites' ? [...siteResults.values()] : undefined,
        bandwidth: kind === 'bandwidth' ? Object.fromEntries(bandwidth) : undefined
      });
    },
    async getRepairProgress() {
      return { stage: '检查本机配置', checks: [] };
    },
    async repair(request) {
      const repair = { requestId: request?.requestId, summary: '检查完成', checks: ['演示配置正常'] };
      return publish({ ...stoppedState(), diagnostics: { logs: [], repair } });
    },
    async selectNode(name) {
      if (snapshot.status === 'running') {
        const ai = demoAI(name);
        demoConnections = demoConnections.map((conn) => {
          if (conn.chains[0] === 'DIRECT') return conn;
          if (conn.rulePayload === 'OpenAI' || conn.host.includes('chatgpt.com')) {
            return {
              ...conn,
              chains: ai !== name ? [ai, 'AI'] : [name, '节点选择', 'AI']
            };
          }
          return { ...conn, chains: [name, '节点选择'] };
        });
      }
      return publish({
        strategy: 'manual',
        currentNode: name,
        nodes: withNodes(name),
        nodeHealth: createDevNodeHealth(name, snapshot.nodes.find((n) => n.name === name)?.delay),
        strategies: createStrategies('manual'),
        network: demoNetworkFor(name, snapshot.status === 'running')
      });
    },
    async selectBestAutoNode() {
      const bestNode = snapshot.nodes
        .filter((node) => typeof node.delay === 'number')
        .sort((left, right) => (left.delay ?? Number.MAX_SAFE_INTEGER) - (right.delay ?? Number.MAX_SAFE_INTEGER))[0];
      const currentNode = bestNode?.name ?? '自动节点';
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
    async testNodeBandwidth(target, duration = 4, request) {
      const task = { requestId: request?.requestId ?? 'demo-bw', target: target ?? '', startedAt: Date.now() };
      if (activeBandwidth) throw new Error('已有节点在测速');
      activeBandwidth = task;
      const nodeName = target ?? (snapshot.mode === 'direct' ? 'DIRECT' : snapshot.currentNode);
      await new Promise((resolve) => setTimeout(resolve, 480));
      if (activeBandwidth !== task) throw new Error('测速已取消');
      activeBandwidth = undefined;
      const mbps = demoBandwidthByNode[nodeName] ?? 134.6;
      const result = {
        nodeName,
        bytes: Math.min(10_000_000, Math.round(mbps * 125000 * duration)),
        durationMs: Math.min(duration * 1000, Math.round(80_000 / mbps)),
        bytesPerSecond: mbps * 125000,
        mbps
      };
      if (!target) bandwidth.set('', result);
      else if (bandwidth.get('')?.nodeName === nodeName) bandwidth.delete('');
      if (nodeName !== 'DIRECT') bandwidth.set(nodeName, result);
      return result;
    },
    async testNode(name) {
      const delay = Math.max(68, snapshot.nodes.find((node) => node.name === name)?.delay ?? 120);
      snapshot.nodes = snapshot.nodes.map((node) =>
        node.name === name ? { ...node, delay, testState: 'tested' } : node
      );
      if (snapshot.currentNode === name) snapshot.nodeHealth = createDevNodeHealth(name, delay);
      return { name, delay, testState: 'tested' };
    },
    async testAllNodes(request, onProgress, selected) {
      const included = selected && new Set(selected);
      const id = (activeBatch = {
        requestId: request?.requestId ?? 'demo',
        target: '',
        targets: selected,
        startedAt: Date.now()
      });
      const targets = snapshot.nodes.flatMap((node, index) =>
        node.name === '自动节点' || (included && !included.has(node.name))
          ? []
          : [{ index, name: node.name, delay: 78 + index * 17 }]
      );
      if (onProgress && options.liveTraffic) {
        onProgress(targets.map(({ index, name }) => ({ index, name, testState: 'testing' })));
        for (const target of targets) {
          await new Promise((resolve) => setTimeout(resolve, 65));
          if (id !== activeBatch) return structuredClone(snapshot);
          onProgress([{ ...target, testState: 'tested' }]);
        }
      }
      activeBatch = undefined;
      const delays = new Map(targets.map(({ name, delay }) => [name, delay]));
      return publish({
        nodes: snapshot.nodes.map((node) =>
          delays.has(node.name) ? { ...node, delay: delays.get(node.name), testState: 'tested' } : node
        ),
        nodeHealth: createDevNodeHealth(
          snapshot.currentNode,
          delays.get(snapshot.currentNode) ?? snapshot.nodeHealth.delay
        )
      });
    },
    async cancelNodeTests() {
      activeBatch = undefined;
      return structuredClone(snapshot);
    },
    async testConnectivity(key) {
      const result = createDevConnectivityResult(key, snapshot.currentNode);
      siteResults.set(key, result);
      return result;
    },
    async testAllConnectivity() {
      const results = devConnectivity.map((service) => createDevConnectivityResult(service.key, snapshot.currentNode));
      for (const result of results) siteResults.set(result.key, result);
      return results;
    },
    async getProxyUsage(query) {
      const current = query.scope === 'current';
      const { today, days } = demoDays(current ? snapshot.subscriptionTraffic : snapshot.traffic);
      return demoProxyUsage(query, today, days, current ? snapshot.activeSubscriptionId : undefined);
    },
    async getTrafficHistory(scope) {
      const current = scope === 'current';
      const stats = current ? snapshot.subscriptionTraffic : snapshot.traffic;
      const { today, days } = demoDays(stats);
      return { today, subscriptionId: current ? snapshot.activeSubscriptionId : undefined, days };
    },
    async getThroughput() {
      if (snapshot.status !== 'running') return [];
      const now = Date.now();
      if (!options.liveTraffic) {
        const { downloadPerSecond, uploadPerSecond } = snapshot.runtime;
        rates = [...rates.slice(-59), { at: now, down: downloadPerSecond ?? 0, up: uploadPerSecond ?? 0 }];
      } else if (rates.length === 0) {
        const { downloadPerSecond, uploadPerSecond } = snapshot.runtime;
        rates = [{ at: now, down: downloadPerSecond ?? 0, up: uploadPerSecond ?? 0 }];
      } else {
        const gap = now - rates[rates.length - 1].at;
        if (gap > 1500) {
          rates = rates.map((sample) => ({ ...sample, at: sample.at + gap }));
        }
      }
      return structuredClone(rates);
    },
    async getRuleDomain(host) {
      const name = host.trim().toLowerCase();
      if (!isValidRuleDomain(name)) return '';
      const { getDomain } = await import('tldts');
      return getDomain(name, { allowPrivateDomains: true, extractHostname: false }) ?? '';
    },
    async getConnections(view) {
      if (snapshot.status !== 'running') {
        return { uploadTotal: 0, downloadTotal: 0, connections: [] };
      }
      connectionTick += 1;
      demoConnections = demoConnections.map((conn, index) => {
        const activeFactor = (connectionTick + index) % 3 === 0 ? 0.35 : 1;
        const downDelta = Math.round((48 + index * 32) * 1024 * activeFactor);
        const upDelta = Math.round((6 + index * 4) * 1024 * activeFactor);
        return {
          ...conn,
          upload: conn.upload + upDelta,
          download: conn.download + downDelta
        };
      });
      const uploadTotal = demoConnections.reduce((sum, item) => sum + item.upload, 0);
      const downloadTotal = demoConnections.reduce((sum, item) => sum + item.download, 0);
      return structuredClone({
        uploadTotal,
        downloadTotal,
        appIcons: view === 'preview' ? undefined : demoAppIcons,
        totalCount: demoConnections.length,
        connections:
          view === 'preview'
            ? [...demoConnections].sort((a, b) => b.download + b.upload - a.download - a.upload).slice(0, 24)
            : demoConnections
      });
    },
    async closeConnection(id: string) {
      const before = demoConnections.length;
      demoConnections = demoConnections.filter((conn) => conn.id !== id);
      const removed = demoConnections.length !== before;
      if (removed) {
        snapshot = {
          ...snapshot,
          runtime: {
            ...snapshot.runtime,
            activeConnections: demoConnections.length
          }
        };
      }
      return removed;
    },
    async closeConnections() {
      demoConnections = [];
      return publish({
        runtime: {
          ...snapshot.runtime,
          activeConnections: 0
        }
      });
    },
    async toggleFavoriteNode(name: string) {
      const trimmed = name.trim();
      if (!trimmed) throw new Error('节点名称无效');
      const exists = snapshot.favoriteNodes.includes(trimmed);
      const favoriteNodes = exists
        ? snapshot.favoriteNodes.filter((item) => item !== trimmed)
        : [...snapshot.favoriteNodes, trimmed];
      return publish({
        favoriteNodes,
        nodes: snapshot.nodes.length ? withNodes(snapshot.currentNode, favoriteNodes) : snapshot.nodes
      });
    },
    async addUserRule(input: UserRuleInput) {
      const checked = validateUserRuleInput(input);
      if (!checked.ok) throw new Error(checked.error);
      const normalized = checked.input.value;
      const existing = snapshot.userRules.find(
        (rule) => rule.type === input.type && rule.value.toLowerCase() === normalized.toLowerCase()
      );
      const nextRule: UserRule = existing
        ? { ...existing, value: normalized, action: input.action }
        : {
            id: `demo-rule-${ruleSeq++}`,
            type: input.type,
            value: normalized,
            action: input.action,
            createdAt: new Date().toISOString()
          };
      const userRules = existing
        ? snapshot.userRules.map((rule) => (rule.id === existing.id ? nextRule : rule))
        : [nextRule, ...snapshot.userRules];
      return publish({ userRules });
    },
    async removeUserRule(id: string) {
      const userRules = snapshot.userRules.filter((rule) => rule.id !== id);
      return publish({ userRules });
    },
    async getKernelLogs(afterSeq = 0) {
      return structuredClone({
        level: demoLogLevel,
        entries: demoKernelLogs.filter((entry) => entry.seq > (afterSeq ?? 0))
      });
    },
    async setKernelLogLevel(level: KernelLogLevel) {
      demoLogLevel = level;
      demoLogSeq += 1;
      demoKernelLogs.push({
        seq: demoLogSeq,
        at: new Date().toTimeString().slice(0, 8),
        level,
        message:
          level === 'debug'
            ? '[DNS] cache hit example.org'
            : level === 'info'
              ? '[TCP] example.org:443 using 日本 01'
              : '[TCP] dial files.example.org:443 timeout'
      });
      return demoLogLevel;
    },
    async testRuleMatch(input: RuleMatchInput): Promise<RuleMatchResult> {
      const raw = demoHost(input.target);
      const ip = ipBytes(raw);
      const domain = ip ? '' : raw;
      const target = ip ? formatIp(ip) : raw || input.processPath || input.process || '';
      const process = input.process || input.processPath?.split(/[/\\]/).pop();
      const inferred = !raw || undefined;
      const mainNode = snapshot.currentNode || '日本 01';
      if (snapshot.mode === 'direct') {
        return {
          target,
          mode: snapshot.mode,
          ruleProfile: snapshot.ruleProfile,
          matched: true,
          ruleType: 'MODE',
          policy: 'DIRECT',
          resolvedNode: 'DIRECT',
          chain: ['DIRECT'],
          source: 'mode',
          note: '当前为直连模式，全部流量直接出站'
        };
      }
      if (snapshot.mode === 'global') {
        return {
          target,
          mode: snapshot.mode,
          ruleProfile: snapshot.ruleProfile,
          matched: true,
          ruleType: 'MODE',
          policy: 'GLOBAL',
          resolvedNode: mainNode,
          chain: ['GLOBAL', mainNode],
          source: 'mode',
          note: '当前为全局模式，全部流量走主出口'
        };
      }
      for (const rule of snapshot.userRules) {
        const hit =
          (rule.type === 'DOMAIN' && domain === rule.value.toLowerCase()) ||
          (rule.type === 'DOMAIN-SUFFIX' &&
            (domain === rule.value.toLowerCase() || domain.endsWith('.' + rule.value.toLowerCase()))) ||
          (rule.type === 'DOMAIN-KEYWORD' && domain.includes(rule.value.toLowerCase())) ||
          (rule.type === 'IP-CIDR' && ip && matchesSubnet(ip, rule.value)) ||
          (rule.type === 'PROCESS-NAME' && process?.toLowerCase() === rule.value.toLowerCase()) ||
          (rule.type === 'PROCESS-PATH' && input.processPath?.toLowerCase() === rule.value.toLowerCase());
        if (hit) {
          const policy = rule.action === 'PROXY' ? '节点选择' : rule.action;
          return {
            target,
            mode: snapshot.mode,
            ruleProfile: snapshot.ruleProfile,
            matched: true,
            ruleType: rule.type,
            rulePayload: rule.value,
            policy,
            resolvedNode: rule.action === 'PROXY' ? mainNode : rule.action,
            chain: rule.action === 'PROXY' ? ['节点选择', mainNode] : [rule.action],
            inferred,
            source: 'user'
          };
        }
      }
      if (
        snapshot.ruleProfile === 'ruleset' &&
        /(?:^|\.)(?:openai\.com|chatgpt\.com|claude\.ai|anthropic\.com|gemini\.google\.com)$/.test(raw)
      ) {
        const ai = demoAI(mainNode);
        return {
          target,
          mode: snapshot.mode,
          ruleProfile: snapshot.ruleProfile,
          matched: true,
          ruleType: 'RULE-SET',
          rulePayload:
            raw.includes('claude') || raw.includes('anthropic')
              ? 'Claude'
              : raw.includes('gemini')
                ? 'Gemini'
                : 'OpenAI',
          policy: 'AI',
          resolvedNode: ai,
          chain: ai !== mainNode ? ['AI', ai] : ['AI', '节点选择', mainNode],
          source: 'ruleset',
          note: ai === mainNode ? 'AI 服务跟随主线路' : 'AI 服务使用独立出口'
        };
      }
      if (
        snapshot.ruleProfile === 'ruleset' &&
        /(?:^|\.)(?:cn|baidu\.com|qq\.com|bilibili\.com|taobao\.com)$/.test(raw)
      ) {
        return {
          target,
          mode: snapshot.mode,
          ruleProfile: snapshot.ruleProfile,
          matched: true,
          ruleType: 'RULE-SET',
          rulePayload: 'China',
          policy: 'DIRECT',
          resolvedNode: 'DIRECT',
          chain: ['DIRECT'],
          source: 'ruleset'
        };
      }
      return {
        target,
        mode: snapshot.mode,
        ruleProfile: snapshot.ruleProfile,
        matched: true,
        ruleType: 'MATCH',
        policy: '节点选择',
        resolvedNode: mainNode,
        chain: ['节点选择', mainNode],
        inferred,
        source: 'builtin'
      };
    },
    async saveSubscriptionProfile(input) {
      const name = input.name.trim();
      if (!name) throw new Error('请填写订阅名称');
      if (input.kind === 'url') {
        const url = input.url?.trim() ?? '';
        if (!(input.allowLocal ? validLocalSubscriptionURL(url) : validSubscriptionURL(url))) {
          throw new Error(input.allowLocal ? '请填写有效的 HTTP 或 HTTPS 订阅地址' : '请填写有效的 HTTPS 订阅地址');
        }
      } else if (input.kind === 'manual') {
        const links = input.nodeLinks?.trim() ?? '';
        if (!links) throw new Error('请粘贴至少一条节点链接');
      } else if (input.kind === 'yaml') {
        const yamlText = input.yamlContent?.trim() ?? '';
        if (!yamlText && !input.id) throw new Error('请选择有效的本地 YAML 配置文件');
      }
      const id = input.id?.trim() || `demo-sub-${profileSeq++}`;
      const existing = snapshot.subscriptions.find((item) => item.id === id);
      const nodeCount =
        input.kind === 'manual'
          ? (input.nodeLinks ?? '')
              .split(/\r?\n/)
              .map((line) => line.trim())
              .filter(Boolean).length
          : (existing?.nodeCount ?? baseNodes.length);
      const profile: SubscriptionProfile = {
        id,
        name,
        kind: input.kind,
        url: input.kind === 'url' ? input.url?.trim() : undefined,
        allowLocal: input.kind === 'url' && Boolean(input.allowLocal) ? true : undefined,
        nodeLinks: input.kind === 'manual' ? input.nodeLinks?.trim() : undefined,
        contentHash: input.kind === 'yaml' ? existing?.contentHash || `demo-yaml-${profileSeq}` : undefined,
        nodeCount,
        userinfo: existing?.userinfo,
        updatedAt: new Date().toISOString()
      };
      const subscriptions = existing
        ? snapshot.subscriptions.map((item) => (item.id === id ? profile : item))
        : [...snapshot.subscriptions, profile];
      const shouldActivate = input.activate !== false || !snapshot.activeSubscriptionId;
      const activeId = shouldActivate ? id : snapshot.activeSubscriptionId;
      const activeProfile = subscriptions.find((item) => item.id === activeId);
      return publish(
        {
          subscriptions,
          activeSubscriptionId: activeId,
          subscriptionUrl: activeProfile?.kind === 'url' ? (activeProfile.url ?? '') : '',
          subscriptionUserinfo: activeProfile?.userinfo,
          subscriptionRevision: (snapshot.subscriptionRevision ?? 0) + 1
        },
        activeId === id && (profile.nodeLinks !== existing?.nodeLinks || !!input.yamlContent?.trim())
      );
    },
    async selectSubscriptionProfile(id: string) {
      const target = snapshot.subscriptions.find((item) => item.id === id);
      if (!target) throw new Error('订阅不存在');
      return publish({
        activeSubscriptionId: target.id,
        subscriptionUrl: target.kind === 'url' ? (target.url ?? '') : '',
        subscriptionUserinfo: target.userinfo,
        subscriptionRevision: (snapshot.subscriptionRevision ?? 0) + 1
      });
    },
    async deleteSubscriptionProfile(id: string) {
      const subscriptions = snapshot.subscriptions.filter((item) => item.id !== id);
      const activeDeleted = snapshot.activeSubscriptionId === id;
      const nextActive = activeDeleted
        ? subscriptions[0]
        : subscriptions.find((item) => item.id === snapshot.activeSubscriptionId);
      return publish({
        subscriptions,
        activeSubscriptionId: nextActive?.id,
        subscriptionUrl: nextActive?.kind === 'url' ? (nextActive.url ?? '') : '',
        subscriptionUserinfo: nextActive?.userinfo,
        subscriptionRevision: (snapshot.subscriptionRevision ?? 0) + 1
      });
    },
    async setOpenAtLogin(enabled: boolean) {
      return publish({ openAtLogin: enabled });
    },
    async updateSubscription(_request, intent) {
      requireSubscription();
      return publish({
        ...(intent === 'start' && snapshot.status !== 'running' ? runningState() : {}),
        subscriptionRevision: (snapshot.subscriptionRevision ?? 0) + 1
      });
    },
    async saveSettings(settings, intent) {
      if (settings.subscriptionUrl?.trim() && !validSubscriptionURL(settings.subscriptionUrl.trim()))
        throw new Error('请填写有效的 HTTPS 订阅地址');
      if (
        intent === 'easy-start' &&
        !(settings.subscriptionUrl ?? snapshot.subscriptionUrl).trim() &&
        !hasSubscriptionSource()
      )
        throw new Error('missing subscription url');
      if (
        settings.customMixedPort !== undefined &&
        settings.customMixedPort !== 0 &&
        (!Number.isSafeInteger(settings.customMixedPort) ||
          settings.customMixedPort < 1024 ||
          settings.customMixedPort > 65535)
      ) {
        throw new Error('端口范围为 1024–65535');
      }
      const nextFeatures: AppSnapshot['features'] = {
        ...snapshot.features,
        systemProxyEnabled: settings.systemProxyEnabled ?? snapshot.features.systemProxyEnabled,
        adBlockEnabled: settings.adBlockEnabled ?? snapshot.features.adBlockEnabled ?? true,
        dnsEnhanced: settings.dnsEnhanced ?? snapshot.features.dnsEnhanced,
        dnsSystemFallback: settings.dnsSystemFallback ?? snapshot.features.dnsSystemFallback,
        snifferEnabled: settings.snifferEnabled ?? snapshot.features.snifferEnabled,
        ipv6Enabled: settings.ipv6Enabled ?? snapshot.features.ipv6Enabled,
        tunEnabled: settings.tunEnabled ?? snapshot.features.tunEnabled,
        strictRouteEnabled: true,
        allowLan: settings.allowLan ?? snapshot.features.allowLan,
        customMixedPort: settings.customMixedPort ?? snapshot.features.customMixedPort,
        autoRegion: settings.autoRegion ?? snapshot.features.autoRegion,
        autoFavoritesOnly: settings.autoFavoritesOnly ?? snapshot.features.autoFavoritesOnly,
        autoFailover: settings.autoFailover ?? snapshot.features.autoFailover,
        aiExit: settings.aiExit ?? snapshot.features.aiExit,
        aiNode: settings.aiExit && settings.aiExit !== 'fixed' ? '' : (settings.aiNode ?? snapshot.features.aiNode),
        closeConnectionsOnNodeSwitch:
          settings.closeConnectionsOnNodeSwitch ?? snapshot.features.closeConnectionsOnNodeSwitch,
        updateProxyOnly: settings.updateProxyOnly ?? snapshot.features.updateProxyOnly,
        autoConnectOnLaunch: settings.autoConnectOnLaunch ?? snapshot.features.autoConnectOnLaunch,
        desktopPetEnabled: settings.desktopPetEnabled ?? snapshot.features.desktopPetEnabled,
        closeBehavior: settings.closeBehavior ?? snapshot.features.closeBehavior,
        menuBarDisplay: settings.menuBarDisplay ?? snapshot.features.menuBarDisplay,
        themePreference: settings.themePreference ?? snapshot.features.themePreference,
        subscriptionRefreshIntervalHours:
          settings.subscriptionRefreshIntervalHours ?? snapshot.features.subscriptionRefreshIntervalHours,
        delayTestTarget: settings.delayTestTarget ?? snapshot.features.delayTestTarget,
        delayTestTimeoutMs: settings.delayTestTimeoutMs ?? snapshot.features.delayTestTimeoutMs
      };
      const isRunningAfter = intent === 'easy-start' || snapshot.status === 'running';
      const nextRuleProfile = settings.ruleProfile ?? snapshot.ruleProfile;
      return publish({
        subscriptionUrl:
          typeof settings.subscriptionUrl === 'string' ? settings.subscriptionUrl.trim() : snapshot.subscriptionUrl,
        mode: settings.mode ?? snapshot.mode,
        strategy: settings.strategy ?? snapshot.strategy,
        ruleProfile: nextRuleProfile,
        features: nextFeatures,
        nodes: snapshot.status === 'running' ? withNodes() : snapshot.nodes,
        ...(intent === 'easy-start' ? runningState() : {}),
        network: demoNetworkFor(snapshot.currentNode, isRunningAfter, nextFeatures)
      });
    },
    async resetSettings() {
      const nextFeatures: AppSnapshot['features'] = {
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
        autoFavoritesOnly: false,
        autoRegion: '',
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
      };
      return publish({
        mode: 'rule',
        ruleProfile: 'ruleset',
        features: nextFeatures,
        network: demoNetworkFor(snapshot.currentNode, snapshot.status === 'running', nextFeatures)
      });
    },
    async restoreSubscription(id) {
      if (id !== snapshot.activeSubscriptionId) throw new Error('订阅已切换，请重新查看变更');
      return publish({ subscriptionDiff: undefined });
    },
    async getRuntimeLogs() {
      return snapshot.diagnostics.logs.map((message, index) => ({
        id: String(index),
        at: new Date().toISOString(),
        level: 'info',
        category: '网络',
        stage: '运行',
        message
      }));
    },
    async recordDiagnostics(enabled) {
      const recordingUntil = enabled ? Date.now() + 300000 : 0;
      const current = publish({ diagnostics: { ...snapshot.diagnostics, recordingUntil } });
      if (!options.syncActions) snapshots.forEach((listener) => listener(current));
      return recordingUntil;
    },
    async exportBackup() {
      throw new Error('请在桌面应用中备份配置');
    },
    async previewBackup() {
      throw new Error('请在桌面应用中选择真实备份');
    },
    async restoreBackup() {
      throw new Error('请在桌面应用中恢复备份');
    },
    async exportDiagnostics(detail) {
      if (detail && detail !== 'connections') throw new Error('未知诊断选项');
      if (snapshot.diagnostics.recordingUntil) {
        const current = publish({ diagnostics: { ...snapshot.diagnostics, recordingUntil: 0 } });
        if (!options.syncActions) snapshots.forEach((listener) => listener(current));
      }
      return {
        canceled: false,
        exportedCount: snapshot.diagnostics.logCount ?? snapshot.diagnostics.logs.length
      };
    },
    async cancelOperation(id) {
      if (activeBandwidth?.requestId === id) {
        activeBandwidth = undefined;
        return true;
      }
      if (activeBatch?.requestId !== id) return false;
      activeBatch = undefined;
      return true;
    },
    async checkForUpdates() {
      const blocked =
        snapshot.features.updateProxyOnly && (snapshot.status !== 'running' || snapshot.mode === 'direct');
      return publish({
        update: {
          currentVersion: snapshot.update.currentVersion,
          buildChannel: snapshot.update.buildChannel,
          updateChannel: snapshot.update.updateChannel,
          status: blocked ? 'failed' : 'not-available',
          message: blocked
            ? snapshot.status !== 'running'
              ? '仅代理更新需要先连接代理'
              : '仅代理更新需要先切换到规则或全局模式'
            : undefined,
          checkedAt: new Date().toISOString()
        }
      });
    },
    async installUpdate() {
      return structuredClone(snapshot);
    }
  };
}

function createDemoConnections(exitNode: string): ActiveConnection[] {
  const now = Date.now();
  const proxyNode = exitNode && exitNode !== 'DIRECT' ? exitNode : '日本 01';
  return [
    {
      id: 'demo-conn-1',
      host: 'api.github.com',
      destinationIP: '140.82.121.6',
      destinationPort: '443',
      network: 'tcp',
      process: 'Chrome',
      rule: 'DOMAIN-SUFFIX',
      rulePayload: 'github.com',
      chains: [proxyNode, '节点选择'],
      upload: 428 * 1024,
      download: 4.8 * 1024 * 1024,
      start: new Date(now - 225_000).toISOString()
    },
    {
      id: 'demo-conn-2',
      host: 'chatgpt.com',
      destinationIP: '172.64.155.209',
      destinationPort: '443',
      network: 'tcp',
      process: 'Codex',
      rule: 'RULE-SET',
      rulePayload: 'OpenAI',
      chains: isDemoAIRestricted(proxyNode) ? ['日本 01', 'AI 自动避坑', 'AI'] : [proxyNode, '节点选择', 'AI'],
      upload: 216 * 1024,
      download: 2.3 * 1024 * 1024,
      start: new Date(now - 94_000).toISOString()
    },
    {
      id: 'demo-conn-3',
      host: 'store.steampowered.com',
      destinationIP: '23.210.14.96',
      destinationPort: '443',
      network: 'tcp',
      process: 'Steam',
      rule: 'RULE-SET',
      rulePayload: 'Steam',
      chains: [proxyNode, '节点选择'],
      upload: 152 * 1024,
      download: 11.4 * 1024 * 1024,
      start: new Date(now - 640_000).toISOString()
    },
    {
      id: 'demo-conn-4',
      host: 'cloudcode-pa.googleapis.com',
      destinationIP: '142.250.196.106',
      destinationPort: '443',
      network: 'tcp',
      process: 'Antigravity',
      rule: 'DOMAIN-SUFFIX',
      rulePayload: 'googleapis.com',
      chains: [proxyNode, '节点选择'],
      upload: 18 * 1024,
      download: 42 * 1024,
      start: new Date(now - 48_000).toISOString()
    },
    {
      id: 'demo-conn-5',
      host: 'www.baidu.com',
      destinationIP: '110.242.68.66',
      destinationPort: '443',
      network: 'tcp',
      process: 'Safari',
      rule: 'RULE-SET',
      rulePayload: 'China',
      chains: ['DIRECT'],
      upload: 28 * 1024,
      download: 612 * 1024,
      start: new Date(now - 142_000).toISOString()
    },
    {
      id: 'demo-conn-6',
      host: 'fonts.gstatic.com',
      destinationIP: '142.250.196.99',
      destinationPort: '443',
      network: 'tcp',
      process: 'Chrome',
      rule: 'DOMAIN-SUFFIX',
      rulePayload: 'gstatic.com',
      chains: [proxyNode, '节点选择'],
      upload: 14 * 1024,
      download: 384 * 1024,
      start: new Date(now - 19_000).toISOString()
    }
  ];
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

function createDevConnectivityResult(key: ConnectivityServiceKey, node: string): ConnectivityResult {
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
    chains: [node, 'DEMO']
  };
}

function createStrategies(active: StrategyKey) {
  const strategies: Array<{ key: StrategyKey; label: string; target: string }> = [
    { key: 'auto', label: '自动节点', target: '自动节点' },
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
  return '自动节点';
}

function demoDays(stats?: PersistentTrafficStats) {
  const now = Date.now() + 8 * 3600000;
  const date = (ago: number) => new Date(now - ago * 86400000).toISOString().slice(0, 10);
  const days = [];
  if (stats && stats.totalDownload + stats.totalUpload > 0) {
    days.push({ date: date(0), upload: stats.todayUpload, download: stats.todayDownload });
    const prior = {
      upload: stats.totalUpload - stats.todayUpload,
      download: stats.totalDownload - stats.todayDownload
    };
    const weights = [6, 2, 7, 4, 9, 3, 5, 11, 4, 7, 5, 3, 8, 6, 4, 2, 5, 3, 4, 2];
    let total = weights.reduce((sum, value) => sum + value, 0);
    for (const weight of weights) {
      const upload = Math.round((prior.upload * weight) / total);
      const download = Math.round((prior.download * weight) / total);
      days.push({ date: date(days.length), upload, download });
      prior.upload -= upload;
      prior.download -= download;
      total -= weight;
    }
  }
  return { today: date(0), days };
}

function demoAverages(stats: PersistentTrafficStats) {
  const recent = demoDays(stats).days.slice(1, 8);
  if (!recent.length) return stats;
  return {
    ...stats,
    averageDays: recent.length,
    averageUpload: Math.floor(recent.reduce((n, d) => n + d.upload, 0) / recent.length),
    averageDownload: Math.floor(recent.reduce((n, d) => n + d.download, 0) / recent.length)
  };
}

function demoSubscriptionPace() {
  return { dailyBytes: 2 * 1024 ** 3, elapsedSeconds: 7 * 86400, observedAt: Math.floor(Date.now() / 1000) };
}

function demoSubscriptionUsage(id?: string) {
  if (!id) return undefined;
  const gib = 1024 ** 3;
  if (id !== 'demo-main') return { todayUpload: 0, todayDownload: 0, totalDownload: 0, totalUpload: 0, nodeUsage: {} };
  return demoAverages({
    todayUpload: Math.round(0.42 * gib),
    todayDownload: Math.round(2.3 * gib),
    totalUpload: 6 * gib,
    totalDownload: 22 * gib,
    nodeUsage: {
      mostUsed: {
        name: '日本 01',
        download: Math.round(13.4 * gib),
        upload: Math.round(3.8 * gib),
        durationMs: 24720000
      },
      longestUsed: {
        name: '香港 01',
        download: Math.round(5.2 * gib),
        upload: Math.round(1.1 * gib),
        durationMs: 66960000
      }
    }
  });
}

function createReadmePreviewSnapshot(base: AppSnapshot): AppSnapshot {
  const gib = 1024 ** 3;
  const checkedAt = '2026-08-02T09:26:12.000Z';
  const favorites = ['日本 01', '香港 01'];
  const demoUserinfo: SubscriptionUserinfo = {
    upload: 6 * gib,
    download: 22 * gib,
    total: 100 * gib,
    expire: Math.floor(Date.now() / 1000) + 18 * 86400
  };
  return {
    ...base,
    status: 'running',
    currentNode: '日本 01',
    favoriteNodes: favorites,
    userRules: [
      {
        id: 'demo-rule-seed-1',
        type: 'DOMAIN-SUFFIX',
        value: 'internal.corp',
        action: 'DIRECT',
        createdAt: checkedAt
      }
    ],
    nodes: baseNodes.map((node) => ({
      ...node,
      active: node.name === '日本 01',
      favorite: favorites.includes(node.name)
    })),
    nodeHealth: createDevNodeHealth('日本 01', 96),
    strategies: createStrategies('manual'),
    strategy: 'manual',
    runtime: {
      activeConnections: 6,
      uploadTotal: Math.round(1.2 * gib),
      downloadTotal: Math.round(8.6 * gib),
      uploadPerSecond: 420 * 1024,
      downloadPerSecond: 8.6 * 1024 * 1024
    },
    network: {
      exits: [githubExit],
      publicIP: '203.0.113.24',
      region: '日本',
      colo: 'Tokyo',
      dnsMode: '增强 DNS',
      dnsEndpoint: '127.0.0.1:11053',
      mixedPort: 7890
    },
    subscriptionTraffic: demoSubscriptionUsage('demo-main'),
    traffic: demoAverages({
      totalUpload: Math.round(12.4 * gib),
      totalDownload: Math.round(86.7 * gib),
      todayUpload: Math.round(1.2 * gib),
      todayDownload: Math.round(8.6 * gib),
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
      lastUpdatedAt: checkedAt
    }),
    subscriptionUrl: 'https://example.com/sub/demo-profile',
    subscriptionRevision: 1,
    testEpoch: 0,
    activeSubscriptionId: 'demo-main',
    subscriptionUserinfo: demoUserinfo,
    subscriptionPace: demoSubscriptionPace(),
    subscriptions: [
      {
        id: 'demo-main',
        name: '主线路订阅',
        kind: 'url',
        url: 'https://example.com/sub/demo-profile',
        nodeCount: baseNodes.length,
        userinfo: demoUserinfo,
        updatedAt: checkedAt
      },
      {
        id: 'demo-manual',
        name: '自建备用节点',
        kind: 'manual',
        nodeLinks: 'vless://demo@example.com:443#日本自建\nhysteria2://demo@example.com:8443#香港备用',
        nodeCount: 2,
        updatedAt: checkedAt
      }
    ],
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
