export type AppStatus = 'stopped' | 'running' | 'failed';
export type AppBuildChannel = 'standard' | 'in' | 'no';
export type MihomoMode = 'rule' | 'global' | 'direct';
export type StrategyKey = 'manual' | 'auto' | 'fallback' | 'load-balance' | 'direct';
export type RuleProfile = 'ruleset' | 'subscription';
export type SettingsSaveIntent = 'easy-start' | 'advanced-save';
export type PreferredNodeRegion = 'auto' | 'jp' | 'hk' | 'tw' | 'sg' | 'us' | 'kr';
export type RegionFallback = 'strict' | 'global';
export type RemoteControlConfig = {
  version: number;
  enabled: boolean;
  configSource?: 'global' | 'user';
  canEditManagedConfig?: boolean;
  subscriptionUrl?: string;
  ruleProfile?: RuleProfile;
  preferredRegion?: PreferredNodeRegion;
  regionFallback?: RegionFallback;
  preferredNode?: string;
  preferredStrategy?: StrategyKey;
  directRules: string[];
  proxyRules: string[];
  anomalyThresholdBytes?: number;
  updatedAt?: string;
};
export type PetWindowPosition = {
  x: number;
  y: number;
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

export type RuntimeConnectionStats = {
  id?: string;
  start?: string;
  upload?: number;
  download?: number;
  chains?: string[];
  metadata?: {
    network?: string;
    type?: string;
    host?: string;
    destinationIP?: string;
    process?: string;
    processPath?: string;
    sourceIP?: string;
    sourcePort?: string;
    destinationPort?: string;
  };
};

export type RuntimeStats = {
  activeConnections: number;
  uploadTotal: number;
  downloadTotal: number;
  connections?: RuntimeConnectionStats[];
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
  dnsEnhanced: boolean;
  snifferEnabled: boolean;
  tunEnabled: boolean;
  strictRouteEnabled: boolean;
  allowLan: boolean;
  subscriptionRefreshIntervalHours: number;
};

export type AppSettingsInput = Partial<FeatureSettings> & {
  subscriptionUrl?: string;
  remoteSubscriptionUrl?: string | null;
  mode?: MihomoMode;
  strategy?: StrategyKey;
  ruleProfile?: RuleProfile;
  selectedNode?: string | null;
  petWindow?: PetWindowPosition | null;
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

export type AppSnapshot = {
  cloudEnabled?: boolean;
  cloudRuleProfile?: RuleProfile;
  status: AppStatus;
  currentNode: string;
  nodes: ProxyNode[];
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
  traffic: PersistentTrafficStats;
  trafficIdentity?: TrafficIdentity;
  userNotice?: UserNotice;
  nodeSelectionNotice?: {
    id: number;
    message: string;
  };
  subscriptionUrl: string;
  remoteSubscriptionUrl?: string;
  bundledSubscription?: boolean;
  subscriptionRevision?: number;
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

export type YouYuApi = {
  getSnapshot: () => Promise<AppSnapshot>;
  onSnapshotUpdated: (listener: (snapshot: AppSnapshot) => void) => () => void;
  onSnapshotPatch?: (listener: (patch: AppSnapshotPatch) => void) => () => void;
  onPetStateUpdated: (listener: (state: DesktopPetState) => void) => () => void;
  wavePet: () => Promise<void>;
  startPetDrag: () => Promise<void>;
  stopPetDrag: (moved?: boolean) => Promise<DesktopPetState | undefined>;
  setPetMousePassthrough: (passthrough: boolean) => Promise<void>;
  showMainWindow: () => Promise<void>;
  start: (request?: OperationRequest) => Promise<AppSnapshot>;
  stop: (request?: OperationRequest) => Promise<AppSnapshot>;
  repair: (request?: OperationRequest) => Promise<AppSnapshot>;
  selectNode: (name: string) => Promise<AppSnapshot>;
  selectBestAutoNode: (request?: OperationRequest) => Promise<AppSnapshot>;
  selectStrategy: (strategy: StrategyKey) => Promise<AppSnapshot>;
  setMode: (mode: MihomoMode) => Promise<AppSnapshot>;
  testNode: (name: string) => Promise<AppSnapshot>;
  testAllNodes: () => Promise<AppSnapshot>;
  cancelNodeTests: () => Promise<AppSnapshot>;
  testConnectivity: (key: ConnectivityServiceKey, request?: OperationRequest) => Promise<ConnectivityResult>;
  testAllConnectivity: () => Promise<ConnectivityResult[]>;
  closeConnections: () => Promise<AppSnapshot>;
  updateSubscription: (request?: OperationRequest) => Promise<AppSnapshot>;
  saveSettings: (
    settings: AppSettingsInput,
    intent: SettingsSaveIntent,
    request?: OperationRequest
  ) => Promise<AppSnapshot>;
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

export type DesktopPetApi = Pick<
  YouYuApi,
  'onPetStateUpdated' | 'wavePet' | 'startPetDrag' | 'stopPetDrag' | 'setPetMousePassthrough' | 'showMainWindow'
>;

export type RendererWindowApi = YouYuApi | DesktopNoticeApi | DesktopPetApi;

export const ipcChannels = {
  getSnapshot: 'youyu:get-snapshot',
  snapshotUpdated: 'youyu:snapshot-updated',
  snapshotPatch: 'youyu:snapshot-patch',
  getDesktopNoticeSnapshot: 'youyu:get-desktop-notice-snapshot',
  desktopNoticeUpdated: 'youyu:desktop-notice-updated',
  acknowledgeDesktopNotice: 'youyu:acknowledge-desktop-notice',
  petStateUpdated: 'youyu:pet-state-updated',
  wavePet: 'youyu:wave-pet',
  startPetDrag: 'youyu:start-pet-drag',
  stopPetDrag: 'youyu:stop-pet-drag',
  setPetMousePassthrough: 'youyu:set-pet-mouse-passthrough',
  showMainWindow: 'youyu:show-main-window',
  start: 'youyu:start',
  stop: 'youyu:stop',
  repair: 'youyu:repair',
  selectNode: 'youyu:select-node',
  selectBestAutoNode: 'youyu:select-best-auto-node',
  selectStrategy: 'youyu:select-strategy',
  setMode: 'youyu:set-mode',
  testNode: 'youyu:test-node',
  testAllNodes: 'youyu:test-all-nodes',
  cancelNodeTests: 'youyu:cancel-node-tests',
  testConnectivity: 'youyu:test-connectivity',
  testAllConnectivity: 'youyu:test-all-connectivity',
  closeConnections: 'youyu:close-connections',
  updateSubscription: 'youyu:update-subscription',
  saveSettings: 'youyu:save-settings',
  setCloudEnabled: 'youyu:set-cloud-enabled',
  saveCloudConfig: 'youyu:save-cloud-config',
  registerTrafficIdentity: 'youyu:register-traffic-identity',
  acknowledgeUserNotice: 'youyu:acknowledge-user-notice',
  wakeRemoteConfig: 'youyu:wake-remote-config',
  syncRemoteConfig: 'youyu:sync-remote-config',
  exportDiagnostics: 'youyu:export-diagnostics',
  cancelOperation: 'youyu:cancel-operation',
  checkForUpdates: 'youyu:check-for-updates',
  installUpdate: 'youyu:install-update'
} as const;

export type RendererWindowRole = 'main' | 'notice' | 'pet';

const mainWindowInvokeChannels = new Set<string>([
  ipcChannels.getSnapshot,
  ipcChannels.wavePet,
  ipcChannels.startPetDrag,
  ipcChannels.stopPetDrag,
  ipcChannels.setPetMousePassthrough,
  ipcChannels.showMainWindow,
  ipcChannels.start,
  ipcChannels.stop,
  ipcChannels.repair,
  ipcChannels.selectNode,
  ipcChannels.selectBestAutoNode,
  ipcChannels.selectStrategy,
  ipcChannels.setMode,
  ipcChannels.testNode,
  ipcChannels.testAllNodes,
  ipcChannels.cancelNodeTests,
  ipcChannels.testConnectivity,
  ipcChannels.testAllConnectivity,
  ipcChannels.closeConnections,
  ipcChannels.updateSubscription,
  ipcChannels.saveSettings,
  ipcChannels.setCloudEnabled,
  ipcChannels.saveCloudConfig,
  ipcChannels.registerTrafficIdentity,
  ipcChannels.acknowledgeUserNotice,
  ipcChannels.wakeRemoteConfig,
  ipcChannels.syncRemoteConfig,
  ipcChannels.exportDiagnostics,
  ipcChannels.cancelOperation,
  ipcChannels.checkForUpdates,
  ipcChannels.installUpdate
]);
const noticeWindowInvokeChannels = new Set<string>([
  ipcChannels.getDesktopNoticeSnapshot,
  ipcChannels.acknowledgeDesktopNotice
]);
const petWindowInvokeChannels = new Set<string>([
  ipcChannels.wavePet,
  ipcChannels.startPetDrag,
  ipcChannels.stopPetDrag,
  ipcChannels.setPetMousePassthrough,
  ipcChannels.showMainWindow
]);

export function canWindowRoleInvokeIpc(role: RendererWindowRole, channel: string): boolean {
  if (role === 'main') return mainWindowInvokeChannels.has(channel);
  if (role === 'notice') return noticeWindowInvokeChannels.has(channel);
  return petWindowInvokeChannels.has(channel);
}
