import type {
  AppSettingsInput,
  AppSnapshot,
  MihomoMode,
  ProxyNode,
  RemoteControlConfig,
  RuleProfile,
  SettingsSaveIntent,
  StrategyKey
} from '../shared/ipc';
import type { LifecycleController } from './lifecycle';
import type { MihomoApiClient } from './mihomo/api';
import { runRuntimeOperationWithSafeRetry } from './runtimeRecoveryPolicy';
import type { AppSettings } from './storage/settings';

type SettingsAccess = {
  read: () => Promise<AppSettings>;
  update: (next: AppSettingsInput) => Promise<AppSettings>;
};

type CreateMihomoApi = (options: {
  secret: string;
}) => Pick<
  MihomoApiClient,
  'updateProvider' | 'setMode' | 'selectStrategy' | 'testNodeDelay' | 'testAllNodes' | 'closeConnections'
>;

type TestAllNodesOptions = {
  signal?: AbortSignal;
  onProgress?: () => void | Promise<void>;
  onNodeTested?: (node: ProxyNode) => void | Promise<void>;
};

type TestNodeOptions = {
  onDelayTested?: (name: string, delay: number | undefined) => void | Promise<void>;
};

type AppActionDeps = {
  settingsStore: SettingsAccess;
  lifecycle: LifecycleController;
  runtime?: {
    start: (signal?: AbortSignal) => Promise<void>;
    restart: (signal?: AbortSignal) => Promise<void>;
  };
  subscription?: {
    usesManagedProvider: () => boolean;
    prepareRefresh: (url: string, signal?: AbortSignal, nextSettings?: Partial<AppSettings>) => Promise<() => void>;
    restore: () => Promise<void>;
  };
  remoteConfig?: {
    readSnapshot: () => Promise<{
      binding?: string;
      ready: boolean;
      canEditManagedConfig: boolean;
      config?: RemoteControlConfig;
    }>;
    update: (
      input: { subscriptionUrl?: string | null; ruleProfile?: RuleProfile },
      signal?: AbortSignal
    ) => Promise<RemoteControlConfig | undefined>;
    apply: (config?: RemoteControlConfig) => Promise<void>;
  };
  createMihomoApi: CreateMihomoApi;
  createSnapshot: () => Promise<AppSnapshot>;
};

export async function saveSubscriptionSettings(
  deps: Pick<
    AppActionDeps,
    'settingsStore' | 'lifecycle' | 'runtime' | 'remoteConfig' | 'subscription' | 'createSnapshot'
  >,
  settings: AppSettingsInput | string,
  options: { signal?: AbortSignal; intent?: SettingsSaveIntent } = {}
): Promise<AppSnapshot> {
  options.signal?.throwIfAborted();
  const input = typeof settings === 'string' ? { subscriptionUrl: settings } : settings;
  const next = {
    ...input,
    subscriptionUrl: typeof input.subscriptionUrl === 'string' ? input.subscriptionUrl.trim() : undefined
  };
  const previous = await deps.settingsStore.read();
  const running = deps.lifecycle.getStatus() === 'running';
  const managed = await readManagedSettingsChange(
    deps.remoteConfig,
    previous,
    next,
    options.intent ?? 'advanced-save',
    options.signal
  );
  const local = managed ? omitManagedSettings(next) : next;
  if (
    previous.bundledSubscription &&
    local.subscriptionUrl !== undefined &&
    local.subscriptionUrl !== previous.localSubscriptionUrl
  ) {
    throw new Error('内置订阅不可修改');
  }
  const getPrevious = (key: keyof AppSettingsInput) =>
    key === 'subscriptionUrl' ? previous.localSubscriptionUrl : previous[key];
  const entries = (Object.entries(local) as [keyof AppSettingsInput, unknown][]).filter(
    ([key, value]) => value !== undefined && value !== getPrevious(key)
  );
  const changes: AppSettingsInput = Object.fromEntries(entries);
  const rollback: AppSettingsInput = Object.fromEntries(entries.map(([key]) => [key, getPrevious(key) ?? null]));

  const restart =
    running &&
    (Boolean(managed?.update) ||
      entries.some(
        ([key]) =>
          key !== 'subscriptionRefreshIntervalHours' &&
          key !== 'petWindow' &&
          (key !== 'subscriptionUrl' || !previous.remoteSubscriptionUrl)
      ));
  const candidateUrl =
    managed?.update?.subscriptionUrl === null
      ? previous.localSubscriptionUrl
      : (managed?.update?.subscriptionUrl ??
        (previous.remoteSubscriptionUrl || (changes.subscriptionUrl ?? previous.localSubscriptionUrl)));
  if (typeof changes.subscriptionUrl === 'string' && changes.subscriptionUrl) {
    const url = URL.parse(changes.subscriptionUrl);
    if (!url || !/^https?:$/.test(url.protocol)) throw new Error('订阅地址应使用 HTTPS 或 HTTP');
  }
  const candidateRule = managed?.update?.ruleProfile ?? changes.ruleProfile;
  const release =
    restart && candidateUrl && candidateUrl !== previous.subscriptionUrl
      ? await deps.subscription?.prepareRefresh(candidateUrl, options.signal, {
          ...(candidateRule ? { ruleProfile: candidateRule } : {}),
          ...(changes.tunEnabled !== undefined ? { tunEnabled: changes.tunEnabled } : {})
        })
      : undefined;
  let localApplied = false;
  let remoteApplied: RemoteControlConfig | undefined;
  let restartAttempted = false;
  try {
    if (managed?.update && deps.remoteConfig) {
      remoteApplied = await deps.remoteConfig.update(managed.update, options.signal);
      if (
        managed.update.subscriptionUrl &&
        (!remoteApplied?.enabled || remoteApplied.subscriptionUrl !== managed.update.subscriptionUrl)
      ) {
        throw new Error('云端订阅未生效');
      }
      await deps.remoteConfig.apply(remoteApplied);
    }
    options.signal?.throwIfAborted();
    if (Object.keys(changes).length > 0) {
      await deps.settingsStore.update(changes);
      localApplied = true;
    }
    options.signal?.throwIfAborted();
    if (restart) {
      restartAttempted = true;
      await restartWithSafeRetry(deps, options.signal);
    }
  } catch (error) {
    release?.();
    const recoveryErrors: unknown[] = [];
    if (localApplied) await deps.settingsStore.update(rollback).catch((failure) => recoveryErrors.push(failure));
    if (remoteApplied && managed?.rollback && deps.remoteConfig) {
      const remote = deps.remoteConfig;
      try {
        const active = await remote.readSnapshot();
        if (
          active.binding !== managed.binding ||
          active.config?.version !== remoteApplied.version ||
          active.config?.subscriptionUrl !== remoteApplied.subscriptionUrl ||
          active.config?.ruleProfile !== remoteApplied.ruleProfile
        ) {
          recoveryErrors.push(new Error('cloud config changed during settings recovery'));
        } else {
          const restored = await remote.update(managed.rollback);
          await remote.apply(restored);
        }
      } catch (failure) {
        recoveryErrors.push(failure);
      }
    }
    if (restartAttempted && deps.lifecycle.getStatus() !== 'running') {
      await (deps.subscription?.restore() ?? startWithSafeRetry(deps)).catch((failure) => recoveryErrors.push(failure));
    }
    if (recoveryErrors.length)
      throw new AggregateError([error, ...recoveryErrors], 'settings recovery failed', { cause: error });
    throw error;
  } finally {
    release?.();
  }
  return deps.createSnapshot();
}

type ManagedFields = { subscriptionUrl?: string | null; ruleProfile?: RuleProfile };

async function readManagedSettingsChange(
  remoteConfig: AppActionDeps['remoteConfig'],
  previous: AppSettings,
  input: AppSettingsInput,
  intent: SettingsSaveIntent,
  signal?: AbortSignal
): Promise<{ binding: string; update?: ManagedFields; rollback?: ManagedFields } | undefined> {
  if (!remoteConfig || intent !== 'advanced-save') return undefined;
  if (typeof input.subscriptionUrl !== 'string' && !input.ruleProfile) return undefined;
  const snapshot = await remoteConfig.readSnapshot();
  signal?.throwIfAborted();
  if (!snapshot.binding) return undefined;
  if (!snapshot.ready) throw new Error('请先同步云端配置');
  if (!snapshot.canEditManagedConfig) throw new Error('此账号未获配置修改权限');
  const current = snapshot.config;
  const update: ManagedFields = {};
  const rollback: ManagedFields = {};
  if (
    typeof input.subscriptionUrl === 'string' &&
    input.subscriptionUrl !==
      (current?.enabled ? (current.subscriptionUrl ?? previous.subscriptionUrl) : previous.subscriptionUrl)
  ) {
    update.subscriptionUrl = input.subscriptionUrl || null;
    rollback.subscriptionUrl = current?.subscriptionUrl ?? null;
  }
  const currentRule = current?.ruleProfile ?? previous.ruleProfile;
  if (input.ruleProfile && input.ruleProfile !== currentRule) {
    update.ruleProfile = input.ruleProfile;
    rollback.ruleProfile = currentRule;
  }
  return Object.keys(update).length ? { binding: snapshot.binding, update, rollback } : { binding: snapshot.binding };
}

function omitManagedSettings(input: AppSettingsInput): AppSettingsInput {
  const { subscriptionUrl: _subscriptionUrl, ruleProfile: _ruleProfile, ...localSettings } = input;
  return localSettings;
}

export async function updateSubscriptionNodes(
  deps: AppActionDeps,
  options: { signal?: AbortSignal } = {}
): Promise<AppSnapshot> {
  options.signal?.throwIfAborted();
  const settings = await deps.settingsStore.read();
  if (!settings.subscriptionUrl.trim()) {
    throw new Error('missing subscription url');
  }

  const wasStopped = deps.lifecycle.getStatus() !== 'running';
  if (wasStopped) {
    await startWithSafeRetry(deps, options.signal);
    return deps.createSnapshot();
  }

  if (deps.subscription && !deps.subscription.usesManagedProvider()) {
    const release = await deps.subscription.prepareRefresh(settings.subscriptionUrl, options.signal);
    try {
      await restartWithSafeRetry(deps, options.signal);
    } catch (error) {
      release();
      if (deps.lifecycle.getStatus() !== 'running') {
        const recovery = await deps.subscription.restore().then(
          () => undefined,
          (failure: unknown) => ({ failure })
        );
        if (recovery) {
          throw new AggregateError([error, recovery.failure], 'subscription recovery failed', { cause: error });
        }
      }
      throw error;
    } finally {
      release();
    }
    return deps.createSnapshot();
  }

  try {
    await deps.createMihomoApi({ secret: settings.controllerSecret }).updateProvider({ signal: options.signal });
  } catch (_error) {
    options.signal?.throwIfAborted();
    if (deps.subscription) throw _error;
    await restartWithSafeRetry(deps, options.signal);
  }
  return deps.createSnapshot();
}

export async function setMihomoMode(deps: AppActionDeps, mode: MihomoMode): Promise<AppSnapshot> {
  const settings = await deps.settingsStore.update({ mode });
  if (deps.lifecycle.getStatus() === 'running') {
    await deps.createMihomoApi({ secret: settings.controllerSecret }).setMode(mode);
  }
  return deps.createSnapshot();
}

export async function selectMihomoStrategy(deps: AppActionDeps, strategy: StrategyKey): Promise<AppSnapshot> {
  const settings = await deps.settingsStore.update({ strategy, selectedNode: null });
  if (deps.lifecycle.getStatus() === 'running') {
    await deps.createMihomoApi({ secret: settings.controllerSecret }).selectStrategy(strategy);
  }
  return deps.createSnapshot();
}

export async function testMihomoNode(
  deps: Omit<AppActionDeps, 'createMihomoApi'> & {
    createMihomoApi: (options: { secret: string }) => Pick<MihomoApiClient, 'testNodeDelay'>;
  },
  name: string,
  options: TestNodeOptions = {}
): Promise<AppSnapshot> {
  const settings = await deps.settingsStore.read();
  if (deps.lifecycle.getStatus() !== 'running') {
    await startWithSafeRetry(deps);
  }
  const delay = await deps.createMihomoApi({ secret: settings.controllerSecret }).testNodeDelay(name);
  await options.onDelayTested?.(name, delay);
  return deps.createSnapshot();
}

export async function testAllMihomoNodes(deps: AppActionDeps, options: TestAllNodesOptions = {}): Promise<AppSnapshot> {
  const settings = await deps.settingsStore.read();
  if (deps.lifecycle.getStatus() !== 'running') {
    await startWithSafeRetry(deps);
  }
  await deps.createMihomoApi({ secret: settings.controllerSecret }).testAllNodes({
    signal: options.signal,
    onNodeTested: async (node) => {
      await options.onNodeTested?.(node);
      await options.onProgress?.();
    }
  });
  return deps.createSnapshot();
}

export async function closeMihomoConnections(deps: AppActionDeps): Promise<AppSnapshot> {
  const settings = await deps.settingsStore.read();
  if (deps.lifecycle.getStatus() === 'running') {
    await deps.createMihomoApi({ secret: settings.controllerSecret }).closeConnections();
  }
  return deps.createSnapshot();
}

async function startWithSafeRetry(
  deps: Pick<AppActionDeps, 'lifecycle' | 'runtime'>,
  signal?: AbortSignal
): Promise<void> {
  if (deps.runtime) {
    await deps.runtime.start(signal);
    return;
  }
  await runRuntimeOperationWithSafeRetry(() => deps.lifecycle.start(signal), { signal });
}

async function restartWithSafeRetry(
  deps: Pick<AppActionDeps, 'lifecycle' | 'runtime'>,
  signal?: AbortSignal
): Promise<void> {
  if (deps.runtime) {
    await deps.runtime.restart(signal);
    return;
  }
  await deps.lifecycle.stop();
  signal?.throwIfAborted();
  await startWithSafeRetry(deps, signal);
}
