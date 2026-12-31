export type AppStatus = 'stopped' | 'running' | 'failed';
export type AppBuildChannel = 'standard';
export type MihomoMode = 'rule' | 'global' | 'direct';
export type StrategyKey = 'manual' | 'auto' | 'fallback' | 'load-balance' | 'direct';
export type RuleProfile = 'ruleset' | 'subscription';
export type SettingsSaveIntent = 'easy-start' | 'advanced-save';
export type ThemePreference = 'system' | 'light' | 'dark';
export type CloseBehavior = 'tray' | 'quit';
export type MenuBarDisplay = 'icon' | 'speed' | 'region';
export type DelayTestTarget = 'auto' | 'gstatic' | 'cloudflare';
export type DelayTestTimeoutMs = 1500 | 2000 | 3000 | 5000;
export type KernelLogLevel = 'warning' | 'info' | 'debug';
export type UserRuleType = 'DOMAIN' | 'DOMAIN-SUFFIX' | 'DOMAIN-KEYWORD' | 'IP-CIDR' | 'PROCESS-NAME' | 'PROCESS-PATH';
export type UserRuleAction = 'DIRECT' | 'PROXY' | 'REJECT';

export type UserRule = {
  id: string;
  type: UserRuleType;
  value: string;
  action: UserRuleAction;
  createdAt?: string;
};

export type UserRuleInput = {
  type: UserRuleType;
  value: string;
  action: UserRuleAction;
};

export type SubscriptionPace = {
  dailyBytes: number;
  elapsedSeconds: number;
  observedAt: number;
};

export type SubscriptionUserinfo = {
  upload?: number;
  download?: number;
  total?: number;
  expire?: number;
};

export type SubscriptionProfile = {
  id: string;
  name: string;
  kind: 'url' | 'manual' | 'yaml';
  url?: string;
  allowLocal?: boolean;
  nodeLinks?: string;
  contentHash?: string;
  userinfo?: SubscriptionUserinfo;
  updatedAt?: string;
  nodeCount?: number;
};

export type SubscriptionProfileInput = {
  id?: string;
  name: string;
  kind: 'url' | 'manual' | 'yaml';
  url?: string;
  allowLocal?: boolean;
  nodeLinks?: string;
  yamlContent?: string;
  activate?: boolean;
};

export type ActiveConnection = {
  id: string;
  host: string;
  destinationIP?: string;
  destinationPort: string;
  sourceIP?: string;
  network: string;
  type?: string;
  process?: string;
  rule: string;
  rulePayload?: string;
  chains: string[];
  upload: number;
  download: number;
  start: string;
};

export type ConnectionCounters = { id: string; up: number; down: number };
export type ConnectionsSnapshot = {
  appIcons?: Record<string, string>;
  cursor?: `conn-${string}`;
  basedOn?: string;
  counters?: ConnectionCounters[];
  totalCount?: number;
  uploadTotal: number;
  downloadTotal: number;
  connections: ActiveConnection[];
};

export type DesktopPetState =
  | 'idle'
  | 'walkRight'
  | 'walkLeft'
  | 'wave'
  | 'jump'
  | 'liftHold'
  | 'drag'
  | 'sleepWake'
  | 'focusWait'
  | 'happy'
  | 'edgeLeft'
  | 'edgeRight'
  | 'edgeLeftBlink'
  | 'edgeRightBlink'
  | 'edgeLeftSleep'
  | 'edgeRightSleep'
  | 'topSleep'
  | 'bottomSleep'
  | 'bottomDizzy'
  | 'bottomAngry'
  | 'fallRecover'
  | 'annoyed'
  | 'comfortSad'
  | 'rewardObserve';

export type ProxyNode = {
  delayCheckedAt?: string;
  bandwidthMbps?: number;
  bandwidthCheckedAt?: string;
  name: string;
  delay?: number;
  active?: boolean;
  favorite?: boolean;
  unstable?: boolean;
  testState?: 'testing' | 'tested' | 'failed';
};

export type NodeMetricStatus = 'untested' | 'testing' | 'measured' | 'failed';
export type NodeAvailabilityTone = 'danger' | 'warning' | 'success';

export type NodeAvailabilitySnapshot = {
  status: NodeMetricStatus;
  totalCount: number;
  availableCount?: number;
  percent?: number;
  tone?: NodeAvailabilityTone;
  checkedAt?: string;
};

export type CurrentNodeHealth = {
  nodeName: string;
  delayStatus: NodeMetricStatus;
  delay?: number;
  delayUnstable?: boolean;
  delayCheckedAt?: string;
  routeWarning?: string;
  availability: NodeAvailabilitySnapshot;
};

export type StrategyGroup = {
  key: StrategyKey;
  label: string;
  target: string;
  active: boolean;
  now?: string;
  delay?: number;
};

export type RateSample = { at: number; down: number; up: number };

export type RuntimeStats = {
  sampledAt?: number;
  activeConnections: number;
  uploadTotal: number;
  downloadTotal: number;
  uploadPerSecond?: number;
  downloadPerSecond?: number;
};

export type PortChange = { previous: number; id: number };

export type NetworkOverview = {
  exits?: ServiceExit[];
  checkingExit?: boolean;
  publicIP?: string;
  region?: string;
  colo?: string;
  dnsMode?: string;
  dnsEndpoint?: string;
  mixedPort?: number;
  portChange?: PortChange;
  lanAddresses?: string[];
};

export type TrafficNodeUsageSummary = {
  name: string;
  upload: number;
  download: number;
  durationMs: number;
  lastUsedAt?: string;
};

export type TrafficNodeUsageStats = {
  mostUsed?: TrafficNodeUsageSummary;
  longestUsed?: TrafficNodeUsageSummary;
};

export type DailyTraffic = {
  date: string;
  upload: number;
  download: number;
};

export type TrafficHistory = {
  today: string;
  subscriptionId?: string;
  days: DailyTraffic[];
};

export type UsageQuery = {
  scope: 'current' | 'all';
  period: string;
  until?: string;
  hour?: number;
  app?: string;
  offset?: number;
};

export type UsagePoint = {
  icon?: string;
  label: string;
  upload: number;
  download: number;
  node?: string;
};

export type ProxyUsage = {
  today: string;
  first?: string;
  subscriptionId?: string;
  timeline: UsagePoint[];
  apps: UsagePoint[];
  destinations: UsagePoint[];
  destinationCount: number;
  selectedApp: string;
};

export type ProxyTotals = {
  totalUpload: number;
  totalDownload: number;
  todayUpload: number;
  todayDownload: number;
  averageDays: number;
  averageUpload: number;
  averageDownload: number;
};

export type PersistentTrafficStats = {
  proxy?: ProxyTotals;
  averageDays?: number;
  averageDownload?: number;
  averageUpload?: number;
  totalUpload: number;
  totalDownload: number;
  todayUpload: number;
  todayDownload: number;
  nodeUsage: TrafficNodeUsageStats;
  lastUpdatedAt?: string;
};

export type ConnectivityServiceKey =
  | 'steam'
  | 'steamNetwork'
  | 'chatgpt'
  | 'claude'
  | 'gemini'
  | 'googleAiApi'
  | 'flow'
  | 'github'
  | 'youtube'
  | 'discord'
  | 'turnstile'
  | 'googleSearch'
  | 'google'
  | 'cloudflare'
  | 'tco';

export type ConnectivityStatus = 'untested' | 'available' | 'blocked' | 'timeout' | 'failed';
export type ConnectivityReachability = 'ok' | 'guarded' | 'blocked' | 'unknown';
export type ConnectivityCategory = 'domestic' | 'global' | 'ai' | 'special';

export type ConnectivityTimings = {
  connectMs?: number;
  tlsMs?: number;
  firstByteMs?: number;
  totalMs?: number;
};

export type ConnectivityResult = {
  key: ConnectivityServiceKey;
  name: string;
  url: string;
  category?: ConnectivityCategory;
  status: ConnectivityStatus;
  statusText: string;
  reachability?: ConnectivityReachability;
  checkedAt?: string;
  httpCode?: number;
  finalUrl?: string;
  region?: string;
  ip?: string;
  colo?: string;
  timings: ConnectivityTimings;
  rule?: string;
  rulePayload?: string;
  chains?: string[];
  error?: string;
};

export type RepairProgress = {
  requestId?: string;
  stage?: string;
  checks: string[];
  summary?: string;
};

export type AppDiagnostics = {
  recordingUntil?: number;
  repair?: RepairProgress;
  lastError?: string;
  logs: string[];
  logCount?: number;
  errorCount?: number;
  logCapacity?: number;
  droppedLogCount?: number;
  issueKind?: DiagnosticIssueKind;
};

export type DiagnosticIssueKind =
  | 'system-proxy'
  | 'dns'
  | 'kernel'
  | 'network'
  | 'subscription'
  | 'permission'
  | 'backend'
  | 'registration'
  | 'unknown';

export type DiagnosticExportResult = {
  canceled: boolean;
  exportedCount: number;
};

export type KernelLogEntry = {
  seq: number;
  at: string;
  level: string;
  message: string;
};

export type KernelLogsSnapshot = {
  level: KernelLogLevel;
  entries: KernelLogEntry[];
};

export type RuleMatchInput = {
  target: string;
  process?: string;
  processPath?: string;
};

export type RuleMatchResult = {
  inferred?: boolean;
  target: string;
  mode: MihomoMode;
  ruleProfile: RuleProfile;
  matched: boolean;
  ruleType: string;
  rulePayload?: string;
  policy: string;
  resolvedNode?: string;
  chain: string[];
  source: 'user' | 'builtin' | 'ruleset' | 'subscription' | 'mode';
  note?: string;
};

export type AppUpdateStatus =
  'idle' | 'checking' | 'available' | 'downloading' | 'downloaded' | 'installing' | 'not-available' | 'failed';

export type AppUpdateDownloadPhase = 'downloading' | 'full-download' | 'verifying';

export type AppUpdateFailureKind =
  'refresh-check-failed' | 'installer-launch-failed' | 'permission-denied' | 'download-failed';

export type AppUpdateSnapshot = {
  revision?: number;
  currentVersion: string;
  buildChannel: AppBuildChannel;
  updateChannel: string;
  status: AppUpdateStatus;
  availableVersion?: string;
  downloadedVersion?: string;
  percent?: number;
  canResume?: boolean;
  downloadPhase?: AppUpdateDownloadPhase;
  transferredBytes?: number;
  totalBytes?: number;
  bytesPerSecond?: number;
  checkedAt?: string;
  message?: string;
  failureKind?: AppUpdateFailureKind;
};

export type AIExit = 'auto' | 'follow' | 'fixed';
export type FeatureSettings = {
  autoRegion?: string;
  autoFavoritesOnly?: boolean;
  autoFailover?: boolean;
  aiExit?: AIExit;
  aiNode?: string;
  systemProxyEnabled: boolean;
  adBlockEnabled?: boolean;
  dnsEnhanced: boolean;
  dnsSystemFallback: boolean;
  snifferEnabled: boolean;
  ipv6Enabled: boolean;
  tunEnabled: boolean;
  strictRouteEnabled: boolean;
  allowLan: boolean;
  customMixedPort: number;
  closeConnectionsOnNodeSwitch: boolean;
  updateProxyOnly: boolean;
  autoConnectOnLaunch: boolean;
  desktopPetEnabled: boolean;
  closeBehavior: CloseBehavior;
  menuBarDisplay: MenuBarDisplay;
  themePreference: ThemePreference;
  subscriptionRefreshIntervalHours: number;
  delayTestTarget: DelayTestTarget;
  delayTestTimeoutMs: DelayTestTimeoutMs;
};

export type WritableFeatureSettings = Omit<FeatureSettings, 'strictRouteEnabled'>;

export type AppSettingsInput = Partial<WritableFeatureSettings> & {
  subscriptionUrl?: string;
  mode?: MihomoMode;
  strategy?: StrategyKey;
  ruleProfile?: RuleProfile;
  selectedNode?: string | null;
};

export type OperationRequest = {
  requestId: string;
};

export type NodeTestChange = Pick<ProxyNode, 'name' | 'delay' | 'unstable'> & {
  index: number;
  testState: NonNullable<ProxyNode['testState']>;
};
export type NodeTestProgress = OperationRequest & { changes: NodeTestChange[] };
export type ConnectivityProgress = OperationRequest & { result: ConnectivityResult };

export type AppSnapshot = {
  testEpoch?: number;
  routeEpoch?: number;
  delayBatchId?: string;
  subscriptionDiff?: SubscriptionDiff;
  subscriptionTraffic?: PersistentTrafficStats;
  status: AppStatus;
  currentNode: string;
  nodes: ProxyNode[];
  changeRevision?: number;
  nodesRevision?: number;
  nodeListUnavailable?: boolean;
  nodeHealth: CurrentNodeHealth;
  strategies: StrategyGroup[];
  mode: MihomoMode;
  strategy: StrategyKey;
  ruleProfile: RuleProfile;
  features: FeatureSettings;
  runtime: RuntimeStats;
  network?: NetworkOverview;
  traffic: PersistentTrafficStats;
  nodeSelectionNotice?: {
    id: number;
    message: string;
  };
  subscriptionUrl: string;
  subscriptionRevision?: number;
  subscriptions: SubscriptionProfile[];
  activeSubscriptionId?: string;
  subscriptionUserinfo?: SubscriptionUserinfo;
  subscriptionPace?: SubscriptionPace;
  favoriteNodes: string[];
  userRules: UserRule[];
  openAtLogin?: boolean;
  update: AppUpdateSnapshot;
  diagnostics: AppDiagnostics;
};

export type AppSnapshotPatch = Partial<
  Pick<AppSnapshot, 'traffic' | 'subscriptionTraffic' | 'activeSubscriptionId' | 'runtime' | 'update'>
>;

export type NodeDelayResult = {
  name: string;
  delay?: number;
  unstable?: boolean;
  testState: 'tested' | 'failed';
};

export type NodeBandwidthResult = {
  setupMs?: number;
  sampleBytes?: number;
  shortSample?: boolean;
  nodeName: string;
  bytes: number;
  durationMs: number;
  bytesPerSecond: number;
  mbps: number;
  error?: string;
};

export type TestTask = {
  targets?: string[];
  requestId: string;
  target: string;
  startedAt: number;
};

export type TestSession = {
  testEpoch?: number;
  routeEpoch?: number;
  running?: TestTask[];
  sites?: ConnectivityResult[];
  bandwidth?: Record<string, NodeBandwidthResult>;
  delays?: NodeDelayResult[];
};

export type YouYuApi = {
  restoreSubscription: (id: string, request?: OperationRequest) => Promise<AppSnapshot>;
  getRuntimeLogs: () => Promise<RuntimeEvent[]>;
  recordDiagnostics: (enabled: boolean) => Promise<number>;
  exportBackup: (password: string) => Promise<boolean>;
  previewBackup: (password: string, rollback?: boolean) => Promise<BackupPreview>;
  restoreBackup: (token: string) => Promise<AppSnapshot>;

  getTestSession: (kind: 'sites' | 'bandwidth' | 'delays') => Promise<TestSession>;
  getSnapshot: () => Promise<AppSnapshot>;
  onSnapshotUpdated: (listener: (snapshot: AppSnapshot) => void) => () => void;
  onSnapshotPatch?: (listener: (patch: AppSnapshotPatch) => void) => () => void;
  start: (request?: OperationRequest) => Promise<AppSnapshot>;
  stop: (request?: OperationRequest) => Promise<AppSnapshot>;
  getRepairProgress: () => Promise<RepairProgress>;
  repair: (request?: OperationRequest) => Promise<AppSnapshot>;
  selectNode: (name: string) => Promise<AppSnapshot>;
  selectBestAutoNode: (request?: OperationRequest) => Promise<AppSnapshot>;
  selectStrategy: (strategy: StrategyKey) => Promise<AppSnapshot>;
  setMode: (mode: MihomoMode) => Promise<AppSnapshot>;
  testNodeBandwidth: (
    nodeName: string | null,
    durationSec?: 3 | 4 | 5,
    request?: OperationRequest
  ) => Promise<NodeBandwidthResult>;
  testNode: (name: string, request?: OperationRequest) => Promise<NodeDelayResult>;
  testAllNodes: (
    request?: OperationRequest,
    onProgress?: (changes: NodeTestChange[]) => void,
    targets?: string[]
  ) => Promise<AppSnapshot>;
  cancelNodeTests: () => Promise<AppSnapshot>;
  testConnectivity: (key: ConnectivityServiceKey, request?: OperationRequest) => Promise<ConnectivityResult>;
  testAllConnectivity: (
    request?: OperationRequest,
    onProgress?: (result: ConnectivityResult) => void
  ) => Promise<ConnectivityResult[]>;
  closeConnections: () => Promise<AppSnapshot>;
  getThroughput: () => Promise<RateSample[]>;
  getProxyUsage: (query: UsageQuery) => Promise<ProxyUsage>;
  getTrafficHistory: (scope: 'current' | 'all') => Promise<TrafficHistory>;
  getRuleDomain: (host: string) => Promise<string>;
  getConnections: (view?: 'preview' | `conn-${string}`) => Promise<ConnectionsSnapshot>;
  closeConnection: (id: string) => Promise<boolean>;
  toggleFavoriteNode: (name: string) => Promise<AppSnapshot>;
  addUserRule: (input: UserRuleInput) => Promise<AppSnapshot>;
  removeUserRule: (id: string) => Promise<AppSnapshot>;
  getKernelLogs: (afterSeq?: number) => Promise<KernelLogsSnapshot>;
  setKernelLogLevel: (level: KernelLogLevel) => Promise<KernelLogLevel>;
  testRuleMatch: (input: RuleMatchInput) => Promise<RuleMatchResult>;
  saveSubscriptionProfile: (input: SubscriptionProfileInput, request?: OperationRequest) => Promise<AppSnapshot>;
  selectSubscriptionProfile: (id: string, request?: OperationRequest) => Promise<AppSnapshot>;
  deleteSubscriptionProfile: (id: string) => Promise<AppSnapshot>;
  setOpenAtLogin: (enabled: boolean) => Promise<AppSnapshot>;
  updateSubscription: (request?: OperationRequest, intent?: 'start') => Promise<AppSnapshot>;
  saveSettings: (
    settings: AppSettingsInput,
    intent: SettingsSaveIntent,
    request?: OperationRequest
  ) => Promise<AppSnapshot>;
  resetSettings: (request?: OperationRequest) => Promise<AppSnapshot>;
  exportDiagnostics: (detail?: 'connections') => Promise<DiagnosticExportResult>;
  cancelOperation: (requestId: string) => Promise<boolean>;
  checkForUpdates: () => Promise<AppSnapshot>;
  installUpdate: () => Promise<AppSnapshot>;
};

export type BusinessApi = Omit<YouYuApi, 'onSnapshotUpdated' | 'onSnapshotPatch'>;

// Only methods returning a snapshot can supersede a state read. Keep the
// reply kind tied to the public API so new operations can't silently block it.
export const businessOperations = {
  restoreSubscription: 'snapshot',
  getRuntimeLogs: 'result',
  recordDiagnostics: 'result',
  exportBackup: 'result',
  previewBackup: 'result',
  restoreBackup: 'snapshot',

  start: 'snapshot',
  stop: 'snapshot',
  getSnapshot: 'snapshot',
  getTestSession: 'result',
  cancelOperation: 'result',
  saveSettings: 'snapshot',
  resetSettings: 'snapshot',
  setMode: 'snapshot',
  selectStrategy: 'snapshot',
  updateSubscription: 'snapshot',
  selectNode: 'snapshot',
  selectBestAutoNode: 'snapshot',
  testNode: 'result',
  testAllNodes: 'snapshot',
  cancelNodeTests: 'snapshot',
  testNodeBandwidth: 'result',
  closeConnections: 'snapshot',
  getThroughput: 'result',
  getProxyUsage: 'result',
  getTrafficHistory: 'result',
  getConnections: 'result',
  getRuleDomain: 'result',
  closeConnection: 'result',
  toggleFavoriteNode: 'snapshot',
  addUserRule: 'snapshot',
  removeUserRule: 'snapshot',
  getKernelLogs: 'result',
  setKernelLogLevel: 'result',
  testRuleMatch: 'result',
  saveSubscriptionProfile: 'snapshot',
  selectSubscriptionProfile: 'snapshot',
  deleteSubscriptionProfile: 'snapshot',
  setOpenAtLogin: 'snapshot',
  testConnectivity: 'result',
  testAllConnectivity: 'result',
  getRepairProgress: 'result',
  repair: 'snapshot',
  exportDiagnostics: 'result',
  checkForUpdates: 'snapshot',
  installUpdate: 'snapshot'
} as const satisfies {
  [K in keyof BusinessApi]: Awaited<ReturnType<BusinessApi[K]>> extends AppSnapshot ? 'snapshot' : 'result';
};

export type SubscriptionDiff = {
  added: string[];
  removed: string[];
  previousNode?: string;
  currentNode?: string;
  updatedAt?: string;
  canRestore: boolean;
  pending?: boolean;
};

export type ServiceExit = {
  service: string;
  node: string;
};

export type RuntimeEvent = {
  id: string;
  at: string;
  level: string;
  category: string;
  stage: string;
  message: string;
  before?: string;
  after?: string;
  reason?: string;
  error?: string;
  durationMs?: number;
  attempt?: number;
  outcome?: string;
};

export type BackupPreview = {
  unchanged?: boolean;
  token?: string;
  createdAt?: string;
  profiles: number;
  rules: number;
  favorites: number;
  canceled: boolean;
};
