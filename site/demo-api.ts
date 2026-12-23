import type {
  ActiveConnection,
  AppSnapshot,
  AppSnapshotPatch,
  ConnectivityResult,
  ConnectivityServiceKey,
  MihomoMode,
  PolicyGroupView,
  ProxyNode,
  RuleMatchResult,
  StrategyKey,
  SubscriptionProfile,
  SubscriptionUserinfo,
  UserRule,
  UserRuleInput,
  YouYuApi
} from '../src/shared/ipc';
import { connectivityServices } from '../src/shared/connectivity';
import { updateInstallingMessage } from '../src/shared/updateProgress';

declare const __YOUYU_APP_VERSION__: string;

const baseNodes: ProxyNode[] = [
  { name: '自动选择', delay: 92 },
  { name: '香港 01', delay: 118 },
  { name: '🇭🇰 香港 02 🎞', delay: 151 },
  { name: '日本 01', delay: 96 },
  { name: '日本 02', delay: 114 },
  { name: '🇹🇼 台湾 01 🎞', delay: 126 },
  { name: '新加坡 01', delay: 138 },
  { name: '美国 01', delay: 184 },
  { name: '英国 01', delay: 228 }
];

const demoPolicyGroupNames = ['AI', '开发平台', 'Telegram', 'Discord', '国际媒体'] as const;
const defaultPolicyTarget = '节点选择';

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
  '🇹🇼 台湾 01 🎞': 154.1,
  '新加坡 01': 142.7,
  '🇭🇰 香港 02 🎞': 118.5,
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
  let connectionTick = 0;
  let profileSeq = 1;
  let ruleSeq = 1;
  let demoConnections: ActiveConnection[] = [];
  const policyGroupSelections = new Map<string, string>();

  function buildDemoPolicyGroups(ruleProfile: AppSnapshot['ruleProfile'], currentNode: string): PolicyGroupView[] {
    if (ruleProfile !== 'ruleset') return [];
    return demoPolicyGroupNames.map((name) => {
      const selected = policyGroupSelections.get(name)?.trim() ?? '';
      const isCustom = Boolean(selected && selected !== defaultPolicyTarget);
      const current = isCustom ? selected : defaultPolicyTarget;
      const resolvedNode = current === 'DIRECT' ? 'DIRECT' : isCustom ? current : currentNode;
      return {
        name,
        current,
        defaultTarget: defaultPolicyTarget,
        isCustom,
        resolvedNode,
        options: [defaultPolicyTarget, 'DIRECT']
      };
    });
  }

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
    policyGroups: buildDemoPolicyGroups('ruleset', '自动选择'),
    openAtLogin: false,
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
  if (options.preset === 'readme') {
    policyGroupSelections.set('AI', '美国 01');
    policyGroupSelections.set('国际媒体', '🇹🇼 台湾 01 🎞');
    snapshot = createReadmePreviewSnapshot(snapshot, buildDemoPolicyGroups('ruleset', '日本 01'));
    demoConnections = createDemoConnections(snapshot.currentNode);
  }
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

  function withNodes(currentNode = snapshot.currentNode, favoriteNodes = snapshot.favoriteNodes): ProxyNode[] {
    const favorites = new Set(favoriteNodes);
    return baseNodes.map((node) => ({
      ...node,
      active: node.name === currentNode,
      favorite: favorites.has(node.name)
    }));
  }

  function publish(next: Partial<AppSnapshot>): AppSnapshot {
    snapshot = {
      ...snapshot,
      ...next
    };
    return structuredClone(snapshot);
  }

  function hasSubscriptionSource(): boolean {
    if (snapshot.subscriptionUrl.trim()) return true;
    const active = snapshot.subscriptions.find((item) => item.id === snapshot.activeSubscriptionId);
    return Boolean(active?.url?.trim() || active?.nodeLinks?.trim());
  }

  function requireSubscription() {
    if (!hasSubscriptionSource()) {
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

  function demoNetworkFor(
    nodeName: string,
    running: boolean,
    featuresOverride: AppSnapshot['features'] = snapshot.features
  ) {
    const dnsMode = featuresOverride.dnsEnhanced ? '增强 DNS' : '系统 DNS';
    const mixedPort = running ? featuresOverride.customMixedPort || 7890 : undefined;
    const lanAddresses = running && featuresOverride.allowLan ? ['192.168.1.24'] : undefined;
    if (!running || nodeName === '直连') {
      return {
        dnsMode,
        dnsEndpoint: running ? '127.0.0.1:11053' : undefined,
        mixedPort,
        lanAddresses
      };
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
      dnsEndpoint: '127.0.0.1:11053',
      mixedPort,
      lanAddresses
    };
  }

  function stoppedState(): Partial<AppSnapshot> {
    demoConnections = [];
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
    demoConnections = createDemoConnections(snapshot.currentNode);
    return {
      status: 'running',
      nodes: withNodes(),
      nodeHealth: createDevNodeHealth(snapshot.currentNode, 92),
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
      if (snapshot.status === 'running') {
        demoConnections = demoConnections.map((conn) =>
          conn.chains[0] === 'DIRECT' ? conn : { ...conn, chains: [name, '节点选择'] }
        );
      }
      return publish({
        strategy: 'manual',
        currentNode: name,
        nodes: withNodes(name),
        policyGroups: buildDemoPolicyGroups(snapshot.ruleProfile, name),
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
        policyGroups: buildDemoPolicyGroups(snapshot.ruleProfile, currentNode),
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
        policyGroups: buildDemoPolicyGroups(snapshot.ruleProfile, nextNode),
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
    async getConnections() {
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
        connections: demoConnections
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
      const value = input.value.trim();
      if (!value) throw new Error('规则内容不能为空');
      const normalized = input.type === 'PROCESS-NAME' ? value : value.toLowerCase();
      const existing = snapshot.userRules.find(
        (rule) =>
          rule.type === input.type &&
          (rule.type === 'PROCESS-NAME' ? rule.value === normalized : rule.value.toLowerCase() === normalized)
      );
      const nextRule: UserRule = existing
        ? { ...existing, action: input.action }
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
    async matchRule(rawQuery: string): Promise<RuleMatchResult> {
      const query = normalizeRuleQuery(rawQuery);
      if (!query) throw new Error('请输入域名或 IP');
      const mode = snapshot.mode;
      if (mode === 'direct') {
        return { query, matched: true, ruleType: 'MODE', target: 'DIRECT', exitNode: 'DIRECT', source: 'mode', mode };
      }
      if (mode === 'global') {
        return {
          query,
          matched: true,
          ruleType: 'MODE',
          target: 'GLOBAL',
          exitNode: snapshot.currentNode,
          source: 'mode',
          mode
        };
      }
      const lower = query.toLowerCase();
      for (const rule of snapshot.userRules) {
        const val = rule.value.toLowerCase();
        const hit =
          (rule.type === 'DOMAIN' && lower === val) ||
          (rule.type === 'DOMAIN-SUFFIX' && (lower === val || lower.endsWith(`.${val}`)));
        if (hit) {
          const target = rule.action === 'PROXY' ? defaultPolicyTarget : rule.action;
          const exitNode = rule.action === 'PROXY' ? snapshot.currentNode : rule.action;
          return {
            query,
            matched: true,
            ruleType: rule.type,
            rulePayload: rule.value,
            target,
            exitNode,
            source: 'user',
            mode
          };
        }
      }
      const resolveGroupExit = (groupName: string) => {
        const group = snapshot.policyGroups.find((g) => g.name === groupName);
        if (!group) return snapshot.currentNode;
        return group.resolvedNode || (group.isCustom ? group.current : snapshot.currentNode);
      };
      if (/(?:^|\.)(?:openai\.com|chatgpt\.com|claude\.ai|anthropic\.com|gemini\.google\.com)$/.test(lower)) {
        return {
          query,
          matched: true,
          ruleType: 'RULE-SET',
          rulePayload: 'AI',
          target: 'AI',
          exitNode: resolveGroupExit('AI'),
          source: 'ruleset',
          mode
        };
      }
      if (/(?:^|\.)(?:github\.com|githubusercontent\.com|npmjs\.org)$/.test(lower)) {
        return {
          query,
          matched: true,
          ruleType: 'RULE-SET',
          rulePayload: '开发平台',
          target: '开发平台',
          exitNode: resolveGroupExit('开发平台'),
          source: 'ruleset',
          mode
        };
      }
      if (/(?:^|\.)(?:t\.me|telegram\.org)$/.test(lower)) {
        return {
          query,
          matched: true,
          ruleType: 'RULE-SET',
          rulePayload: 'Telegram',
          target: 'Telegram',
          exitNode: resolveGroupExit('Telegram'),
          source: 'ruleset',
          mode
        };
      }
      if (/(?:^|\.)(?:discord\.com|discord\.gg)$/.test(lower)) {
        return {
          query,
          matched: true,
          ruleType: 'RULE-SET',
          rulePayload: 'Discord',
          target: 'Discord',
          exitNode: resolveGroupExit('Discord'),
          source: 'ruleset',
          mode
        };
      }
      if (/(?:^|\.)(?:netflix\.com|youtube\.com|spotify\.com)$/.test(lower)) {
        return {
          query,
          matched: true,
          ruleType: 'RULE-SET',
          rulePayload: '国际媒体',
          target: '国际媒体',
          exitNode: resolveGroupExit('国际媒体'),
          source: 'ruleset',
          mode
        };
      }
      if (
        /(?:^|\.)(?:baidu\.com|qq\.com|taobao\.com|bilibili\.com|cn)$/.test(lower) ||
        /^192\.168\.|^10\.|^127\./.test(lower)
      ) {
        return {
          query,
          matched: true,
          ruleType: 'RULE-SET',
          rulePayload: 'China',
          target: 'DIRECT',
          exitNode: 'DIRECT',
          source: 'ruleset',
          mode
        };
      }
      return {
        query,
        matched: false,
        ruleType: 'MATCH',
        target: defaultPolicyTarget,
        exitNode: snapshot.currentNode,
        source: 'fallback',
        mode
      };
    },
    async selectGroupNode(group: string, node: string) {
      if (!demoPolicyGroupNames.includes(group as (typeof demoPolicyGroupNames)[number])) {
        throw new Error(`策略组不存在: ${group}`);
      }
      const next = node.trim();
      if (!next || next === defaultPolicyTarget) {
        policyGroupSelections.delete(group);
      } else {
        policyGroupSelections.set(group, next);
      }
      return publish({
        policyGroups: buildDemoPolicyGroups(snapshot.ruleProfile, snapshot.currentNode)
      });
    },
    async saveSubscriptionProfile(input) {
      const name = input.name.trim();
      if (!name) throw new Error('请填写订阅名称');
      if (input.kind === 'url') {
        const url = input.url?.trim() ?? '';
        if (!/^https?:\/\/\S+$/i.test(url)) throw new Error('请填写有效的 HTTPS 订阅地址');
      } else {
        const links = input.nodeLinks?.trim() ?? '';
        if (!links) throw new Error('请粘贴至少一条节点链接');
      }
      const id = input.id?.trim() || `demo-sub-${profileSeq++}`;
      const existing = snapshot.subscriptions.find((item) => item.id === id);
      const nodeCount =
        input.kind === 'manual'
          ? (input.nodeLinks ?? '')
              .split(/\r?\n/)
              .map((line) => line.trim())
              .filter(Boolean).length
          : (existing?.nodeCount ?? baseNodes.length - 1);
      const profile: SubscriptionProfile = {
        id,
        name,
        kind: input.kind,
        url: input.kind === 'url' ? input.url?.trim() : undefined,
        nodeLinks: input.kind === 'manual' ? input.nodeLinks?.trim() : undefined,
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
      return publish({
        subscriptions,
        activeSubscriptionId: activeId,
        subscriptionUrl: activeProfile?.kind === 'url' ? (activeProfile.url ?? '') : '',
        subscriptionUserinfo: activeProfile?.userinfo,
        subscriptionRevision: (snapshot.subscriptionRevision ?? 0) + 1
      });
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
        dnsEnhanced: true,
        snifferEnabled: true,
        tunEnabled: settings.tunEnabled ?? snapshot.features.tunEnabled,
        strictRouteEnabled: true,
        allowLan: settings.allowLan ?? snapshot.features.allowLan,
        customMixedPort: settings.customMixedPort ?? snapshot.features.customMixedPort,
        closeConnectionsOnNodeSwitch:
          settings.closeConnectionsOnNodeSwitch ?? snapshot.features.closeConnectionsOnNodeSwitch,
        autoConnectOnLaunch: settings.autoConnectOnLaunch ?? snapshot.features.autoConnectOnLaunch,
        closeBehavior: settings.closeBehavior ?? snapshot.features.closeBehavior,
        menuBarDisplay: settings.menuBarDisplay ?? snapshot.features.menuBarDisplay,
        themePreference: settings.themePreference ?? snapshot.features.themePreference,
        subscriptionRefreshIntervalHours:
          settings.subscriptionRefreshIntervalHours ?? snapshot.features.subscriptionRefreshIntervalHours
      };
      const isRunningAfter = intent === 'easy-start' || snapshot.status === 'running';
      const nextRuleProfile = settings.ruleProfile ?? snapshot.ruleProfile;
      return publish({
        subscriptionUrl:
          typeof settings.subscriptionUrl === 'string' ? settings.subscriptionUrl.trim() : snapshot.subscriptionUrl,
        mode: settings.mode ?? snapshot.mode,
        strategy: settings.strategy ?? snapshot.strategy,
        ruleProfile: nextRuleProfile,
        policyGroups: buildDemoPolicyGroups(nextRuleProfile, snapshot.currentNode),
        features: nextFeatures,
        nodes: snapshot.status === 'running' ? withNodes() : snapshot.nodes,
        ...(intent === 'easy-start' ? runningState() : {}),
        network: demoNetworkFor(snapshot.currentNode, isRunningAfter, nextFeatures)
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
      process: 'Chrome',
      rule: 'DOMAIN-SUFFIX',
      rulePayload: 'chatgpt.com',
      chains: [proxyNode, '节点选择'],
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
      rule: 'DOMAIN-SUFFIX',
      rulePayload: 'steampowered.com',
      chains: ['🇹🇼 台湾 01 🎞', '国际媒体'],
      upload: 152 * 1024,
      download: 11.4 * 1024 * 1024,
      start: new Date(now - 640_000).toISOString()
    },
    {
      id: 'demo-conn-4',
      host: 'dns.google',
      destinationIP: '8.8.8.8',
      destinationPort: '443',
      network: 'udp',
      process: 'mihomo',
      rule: 'IP-CIDR',
      rulePayload: '8.8.8.8/32',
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

function createReadmePreviewSnapshot(base: AppSnapshot, policyGroups: PolicyGroupView[]): AppSnapshot {
  const gib = 1024 ** 3;
  const checkedAt = '2026-08-02T09:26:12.000Z';
  const favorites = ['日本 01', '香港 01'];
  const demoUserinfo: SubscriptionUserinfo = {
    upload: Math.round(6.4 * gib),
    download: Math.round(36.1 * gib),
    total: 100 * gib,
    expire: Math.floor(Date.now() / 1000) + 24 * 24 * 60 * 60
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
    policyGroups,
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
      publicIP: '203.0.113.24',
      region: '日本',
      colo: 'Tokyo',
      dnsMode: '增强 DNS',
      dnsEndpoint: '127.0.0.1:11053',
      mixedPort: 7890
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
    activeSubscriptionId: 'demo-main',
    subscriptionUserinfo: demoUserinfo,
    subscriptions: [
      {
        id: 'demo-main',
        name: '主线路订阅',
        kind: 'url',
        url: 'https://example.com/sub/demo-profile',
        nodeCount: baseNodes.length - 1,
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

function normalizeRuleQuery(raw: string): string {
  let value = raw.trim();
  if (!value) return '';
  if (/^[a-z][a-z0-9+.-]*:\/\//i.test(value)) {
    try {
      value = new URL(value).hostname;
    } catch {
      // Keep raw input for fallback parsing below.
    }
  } else {
    value = value.split('/')[0] ?? value;
  }
  value = value.replace(/^\[|\]$/g, '').replace(/\.+$/, '');
  if (!value.includes('::') && /^[^:]+:\d+$/.test(value)) {
    value = value.slice(0, value.lastIndexOf(':'));
  }
  return value.trim();
}
