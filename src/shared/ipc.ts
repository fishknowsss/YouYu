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
export type UserRuleType = 'DOMAIN' | 'DOMAIN-SUFFIX' | 'PROCESS-NAME';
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

export type SubscriptionUserinfo = {
  upload?: number;
  download?: number;
  total?: number;
  expire?: number;
};

export type SubscriptionProfile = {
  id: string;
  name: string;
  kind: 'url' | 'manual';
  url?: string;
  nodeLinks?: string;
  userinfo?: SubscriptionUserinfo;
  updatedAt?: string;
  nodeCount?: number;
};

export type SubscriptionProfileInput = {
  id?: string;
  name: string;
  kind: 'url' | 'manual';
  url?: string;
  nodeLinks?: string;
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

export type ConnectionsSnapshot = {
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
  name: string;
  delay?: number;
  active?: boolean;
  favorite?: boolean;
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
  delayCheckedAt?: string;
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

export type NetworkOverview = {
  publicIP?: string;
  region?: string;
  colo?: string;
  dnsMode?: string;
  dnsEndpoint?: string;
  mixedPort?: number;
  lanAddresses?: string[];
};

export type TrafficIdentity = {
  userId: string;
  deviceId: string;
  name: string;
  deviceName?: string;
  registeredAt: string;
  lastReportedAt?: string;
  verificationStatus?: 'verified' | 'pending';
};

export type UserNotice = {
  revision: number;
  message: string;
  tone: 'info' | 'warning';
  expiresAt: string;
  updatedAt: string;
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

export type PersistentTrafficStats = {
  totalUpload: number;
  totalDownload: number;
  todayUpload: number;
  todayDownload: number;
  pendingUpload: number;
  pendingDownload: number;
  totalSource?: 'local' | 'server';
  serverSyncedAt?: string;
  nodeUsage: TrafficNodeUsageStats;
  lastUpdatedAt?: string;
  lastReportedAt?: string;
  reportStatus: 'idle' | 'synced' | 'pending' | 'failed' | 'not-configured';
  reportError?: string;
};

export type ConnectivityServiceKey =
  | 'steam'
  | 'steamNetwork'
  | 'steamCloud'
  | 'chatgpt'
  | 'claude'
  | 'gemini'
  | 'flow'
  | 'tco'
  | 'microsoftStore'
  | 'discord'
  | 'turnstile'
  | 'recaptcha'
  | 'hcaptcha'
  | 'google'
  | 'cloudflare';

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

export type AppDiagnostics = {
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
  downloadPhase?: AppUpdateDownloadPhase;
  transferredBytes?: number;
  totalBytes?: number;
  bytesPerSecond?: number;
  checkedAt?: string;
  message?: string;
  failureKind?: AppUpdateFailureKind;
};

export type FeatureSettings = {
  systemProxyEnabled: boolean;
  adBlockEnabled?: boolean;
  dnsEnhanced: boolean;
  snifferEnabled: boolean;
  tunEnabled: boolean;
  strictRouteEnabled: boolean;
  allowLan: boolean;
  customMixedPort: number;
  closeConnectionsOnNodeSwitch: boolean;
  autoConnectOnLaunch: boolean;
  desktopPetEnabled: boolean;
  closeBehavior: CloseBehavior;
  menuBarDisplay: MenuBarDisplay;
  themePreference: ThemePreference;
  subscriptionRefreshIntervalHours: number;
  delayTestTarget: DelayTestTarget;
  delayTestTimeoutMs: DelayTestTimeoutMs;
};

export type WritableFeatureSettings = Omit<FeatureSettings, 'dnsEnhanced' | 'snifferEnabled' | 'strictRouteEnabled'>;

export type AppSettingsInput = Partial<WritableFeatureSettings> & {
  subscriptionUrl?: string;
  mode?: MihomoMode;
  strategy?: StrategyKey;
  ruleProfile?: RuleProfile;
  selectedNode?: string | null;
};

export type CloudConfigInput = {
  subscriptionUrl?: string;
  ruleProfile?: RuleProfile;
};

export type TrafficRegistrationInput = {
  deviceName?: string;
  name: string;
  passphrase: string;
};

export type OperationRequest = {
  requestId: string;
};

export type NodeTestChange = Pick<ProxyNode, 'name' | 'delay'> & {
  index: number;
  testState: NonNullable<ProxyNode['testState']>;
};
export type NodeTestProgress = OperationRequest & { changes: NodeTestChange[] };
export type ConnectivityProgress = OperationRequest & { result: ConnectivityResult };

export type AppSnapshot = {
  cloudEnabled?: boolean;
  cloudRuleProfile?: RuleProfile;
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
  configSource?: 'local' | 'global' | 'user';
  canEditManagedConfig?: boolean;
  remoteConfigReady?: boolean;
  configUpdatedAt?: string;
  features: FeatureSettings;
  runtime: RuntimeStats;
  network?: NetworkOverview;
  traffic: PersistentTrafficStats;
  trafficIdentity?: TrafficIdentity;
  registrationDraft?: Pick<TrafficRegistrationInput, 'name' | 'deviceName'>;
  userNotice?: UserNotice;
  nodeSelectionNotice?: {
    id: number;
    message: string;
  };
  subscriptionUrl: string;
  remoteSubscriptionUrl?: string;
  subscriptionRevision?: number;
  subscriptions: SubscriptionProfile[];
  activeSubscriptionId?: string;
  subscriptionUserinfo?: SubscriptionUserinfo;
  favoriteNodes: string[];
  userRules: UserRule[];
  openAtLogin?: boolean;
  update: AppUpdateSnapshot;
  diagnostics: AppDiagnostics;
};

export type AppSnapshotPatch = Partial<Pick<AppSnapshot, 'traffic' | 'runtime' | 'update'>>;

export type DesktopNoticeSnapshot = {
  userNotice?: UserNotice;
};

export function toDesktopNoticeSnapshot(snapshot: Pick<AppSnapshot, 'userNotice'>): DesktopNoticeSnapshot {
  return { userNotice: snapshot.userNotice };
}

export type NodeDelayResult = {
  name: string;
  delay?: number;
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

export type YouYuApi = {
  getSnapshot: () => Promise<AppSnapshot>;
  onSnapshotUpdated: (listener: (snapshot: AppSnapshot) => void) => () => void;
  onSnapshotPatch?: (listener: (patch: AppSnapshotPatch) => void) => () => void;
  start: (request?: OperationRequest) => Promise<AppSnapshot>;
  stop: (request?: OperationRequest) => Promise<AppSnapshot>;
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
  testAllNodes: (request?: OperationRequest, onProgress?: (changes: NodeTestChange[]) => void) => Promise<AppSnapshot>;
  cancelNodeTests: () => Promise<AppSnapshot>;
  testConnectivity: (key: ConnectivityServiceKey, request?: OperationRequest) => Promise<ConnectivityResult>;
  testAllConnectivity: (
    request?: OperationRequest,
    onProgress?: (result: ConnectivityResult) => void
  ) => Promise<ConnectivityResult[]>;
  closeConnections: () => Promise<AppSnapshot>;
  getThroughput: () => Promise<RateSample[]>;
  getConnections: (view?: 'preview') => Promise<ConnectionsSnapshot>;
  closeConnection: (id: string) => Promise<boolean>;
  toggleFavoriteNode: (name: string) => Promise<AppSnapshot>;
  addUserRule: (input: UserRuleInput) => Promise<AppSnapshot>;
  removeUserRule: (id: string) => Promise<AppSnapshot>;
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
  setCloudEnabled: (enabled: boolean) => Promise<AppSnapshot>;
  saveCloudConfig: (config: CloudConfigInput, request?: OperationRequest) => Promise<AppSnapshot>;
  registerTrafficIdentity: (input: TrafficRegistrationInput) => Promise<AppSnapshot>;
  acknowledgeUserNotice: (revision: number) => Promise<AppSnapshot>;
  wakeRemoteConfig: () => Promise<void>;
  syncRemoteConfig: (request?: OperationRequest) => Promise<AppSnapshot>;
  exportDiagnostics: () => Promise<DiagnosticExportResult>;
  cancelOperation: (requestId: string) => Promise<boolean>;
  checkForUpdates: () => Promise<AppSnapshot>;
  installUpdate: () => Promise<AppSnapshot>;
};

export type DesktopNoticeApi = {
  getSnapshot: () => Promise<DesktopNoticeSnapshot>;
  onSnapshotUpdated: (listener: (snapshot: DesktopNoticeSnapshot) => void) => () => void;
  acknowledgeUserNotice: (revision: number) => Promise<DesktopNoticeSnapshot>;
};

export type RendererWindowApi = YouYuApi | DesktopNoticeApi;

export type BusinessApi = Omit<YouYuApi, 'onSnapshotUpdated' | 'onSnapshotPatch'>;

// Only methods returning a snapshot can supersede a state read. Keep the
// reply kind tied to the public API so new operations can't silently block it.
export const businessOperations = {
  start: 'snapshot',
  stop: 'snapshot',
  getSnapshot: 'snapshot',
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
  getConnections: 'result',
  closeConnection: 'result',
  toggleFavoriteNode: 'snapshot',
  addUserRule: 'snapshot',
  removeUserRule: 'snapshot',
  saveSubscriptionProfile: 'snapshot',
  selectSubscriptionProfile: 'snapshot',
  deleteSubscriptionProfile: 'snapshot',
  setOpenAtLogin: 'snapshot',
  testConnectivity: 'result',
  testAllConnectivity: 'result',
  repair: 'snapshot',
  registerTrafficIdentity: 'snapshot',
  setCloudEnabled: 'snapshot',
  acknowledgeUserNotice: 'snapshot',
  wakeRemoteConfig: 'result',
  syncRemoteConfig: 'snapshot',
  saveCloudConfig: 'snapshot',
  exportDiagnostics: 'result',
  checkForUpdates: 'snapshot',
  installUpdate: 'snapshot'
} as const satisfies {
  [K in keyof BusinessApi]: Awaited<ReturnType<BusinessApi[K]>> extends AppSnapshot ? 'snapshot' : 'result';
};
