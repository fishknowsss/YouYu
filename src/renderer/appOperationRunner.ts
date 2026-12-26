import type { OperationRequest } from '../shared/ipc';
import {
  createErrorMessage,
  createSuccessMessage,
  emptyActionMessage,
  toActionMessageFromError,
  type ActionMessage,
  type OperationKind
} from './actionMessages';
import { ActionTimeoutError, withTimeout } from './appActions';
import type { AppSnapshotStore } from './appSnapshotStore';
import { createOperationRequest } from './operationRequest';

const recoveryTimeoutMs = 4000;

type OperationApi<Snapshot> = {
  getSnapshot: () => Promise<Snapshot>;
  cancelOperation: (requestId: string) => Promise<boolean>;
};

export type OperationAction<Api, Snapshot> = (api: Api, request?: OperationRequest) => Promise<Snapshot>;

export type OperationOptions<Api> = {
  kind?: OperationKind;
  workingMessage?: string;
  timeoutMs?: number;
  timeoutLabel?: string;
  messageSink?: (value: ActionMessage) => void;
  cancellable?: boolean;
  recoverSnapshotOnError?: boolean;
  clearMessage?: boolean;
  repairable?: boolean;
  onTimeout?: (api: Api) => void;
};

export type TaskOptions<Result> = {
  kind?: OperationKind;
  workingMessage?: string;
  timeoutMs?: number;
  timeoutLabel?: string;
  messageSink?: (value: ActionMessage) => void;
  clearMessage?: boolean;
  supersede?: boolean;
  onSuccess?: (result: Result) => ActionMessage | string | undefined;
  onError?: (error: unknown) => ActionMessage;
};

type OperationRunnerDependencies<Snapshot, Api> = {
  getApi: () => Api | undefined;
  snapshotStore: AppSnapshotStore<Snapshot>;
  createRequest?: () => OperationRequest;
  setBusy: (value: boolean) => void;
  setOperationKind?: (value: OperationKind | undefined) => void;
  setBusyLabel: (value: string) => void;
  setMessage: (value: ActionMessage) => void;
  formatError?: (error: unknown) => ActionMessage;
  defaultTimeoutMs: number;
};

export type OperationRunner<Snapshot, Api extends OperationApi<Snapshot>> = ReturnType<
  typeof createOperationRunner<Snapshot, Api>
>;

function normalizeDoneMessage(value: ActionMessage | string): ActionMessage {
  if (typeof value === 'string') return value ? createSuccessMessage(value) : emptyActionMessage;
  return value;
}

export function createOperationRunner<Snapshot, Api extends OperationApi<Snapshot>>(
  dependencies: OperationRunnerDependencies<Snapshot, Api>
) {
  const activeRequests = new Map<string, Api>();
  const canceledRequests = new Set<string>();
  const activeTasks = new Set<AbortController>();
  const subordinateTasks = new Set<AbortController>();
  // A stop or opt-out may take over before the request it cancels settles.
  let currentTask: { controller: AbortController; kind?: OperationKind; request?: OperationRequest } | undefined;
  const makeRequest = dependencies.createRequest ?? createOperationRequest;
  const formatError = dependencies.formatError ?? toActionMessageFromError;

  async function cancelOperationOnce(api: Api, request?: OperationRequest): Promise<boolean> {
    if (!request || canceledRequests.has(request.requestId)) return false;
    canceledRequests.add(request.requestId);
    try {
      return await withTimeout(api.cancelOperation(request.requestId), recoveryTimeoutMs, '取消');
    } catch {
      return false;
    }
  }

  function trackRequest(api: Api, request: OperationRequest): void {
    activeRequests.set(request.requestId, api);
  }

  function untrackRequest(request?: OperationRequest): void {
    if (!request) return;
    activeRequests.delete(request.requestId);
    canceledRequests.delete(request.requestId);
  }

  function trackTask(controller: AbortController): void {
    activeTasks.add(controller);
  }

  function untrackTask(controller: AbortController): void {
    activeTasks.delete(controller);
  }

  function abortSubordinateTasks(): void {
    for (const controller of subordinateTasks) {
      controller.abort(new Error('operation superseded'));
    }
    subordinateTasks.clear();
  }

  function beginTask(busy?: { kind?: OperationKind; workingMessage: string; request?: OperationRequest }) {
    const controller = new AbortController();
    trackTask(controller);
    if (busy) {
      abortSubordinateTasks();
      currentTask = { controller, kind: busy.kind, request: busy.request };
      dependencies.setBusy(true);
      dependencies.setOperationKind?.(busy.kind);
      dependencies.setBusyLabel(busy.workingMessage);
    }
    const isCurrent = () =>
      dependencies.snapshotStore.isMounted() &&
      !controller.signal.aborted &&
      (!busy || currentTask?.controller === controller);
    return {
      signal: controller.signal,
      isCurrent,
      async recover(api: Api) {
        try {
          return await withTimeout(api.getSnapshot(), recoveryTimeoutMs, '重新读取状态', undefined, controller.signal);
        } catch {
          return undefined;
        }
      },
      finish() {
        untrackTask(controller);
        untrackRequest(busy?.request);
        if (busy && currentTask?.controller === controller) {
          currentTask = undefined;
          if (!dependencies.snapshotStore.isMounted()) return;
          dependencies.setBusy(false);
          dependencies.setOperationKind?.(undefined);
          dependencies.setBusyLabel('');
        }
      }
    };
  }

  function beginSubordinateTask() {
    if (currentTask) return undefined;
    const controller = new AbortController();
    trackTask(controller);
    subordinateTasks.add(controller);
    const isCurrent = () =>
      dependencies.snapshotStore.isMounted() && !controller.signal.aborted && currentTask === undefined;
    return {
      signal: controller.signal,
      isCurrent,
      async recover(api: Api) {
        try {
          return await withTimeout(api.getSnapshot(), recoveryTimeoutMs, '重新读取状态', undefined, controller.signal);
        } catch {
          return undefined;
        }
      },
      finish() {
        subordinateTasks.delete(controller);
        untrackTask(controller);
      }
    };
  }

  function cancelCurrent(kind: OperationKind | undefined) {
    const request = currentTask?.request;
    if (!request || currentTask?.kind !== kind || canceledRequests.has(request.requestId)) return false;
    const api = activeRequests.get(request.requestId);
    if (!api) return false;
    void cancelOperationOnce(api, request);
    return true;
  }

  async function run(
    action: OperationAction<Api, Snapshot>,
    doneMessage: ActionMessage | string | ((next: Snapshot) => ActionMessage | string),
    options: OperationOptions<Api> = {}
  ): Promise<boolean> {
    const {
      kind,
      workingMessage = '',
      timeoutMs = dependencies.defaultTimeoutMs,
      timeoutLabel = workingMessage.replace(/中$/, '') || '操作',
      messageSink,
      cancellable = false,
      recoverSnapshotOnError = true,
      clearMessage = true,
      repairable,
      onTimeout
    } = options;
    const api = dependencies.getApi();
    if (!api) {
      const unavailable = createErrorMessage('核心接口未加载');
      if (messageSink) messageSink(unavailable);
      else dependencies.setMessage(unavailable);
      return false;
    }

    const request = cancellable ? makeRequest() : undefined;
    const task = beginTask({ kind, workingMessage, request });
    if (request) trackRequest(api, request);
    const snapshotGeneration = dependencies.snapshotStore.getGeneration();
    if (clearMessage) {
      if (messageSink) messageSink(emptyActionMessage);
      else dependencies.setMessage(emptyActionMessage);
    }
    try {
      const next = await withTimeout(
        action(api, request),
        timeoutMs,
        timeoutLabel,
        () => onTimeout?.(api),
        task.signal
      );
      if (!task.isCurrent()) return false;
      dependencies.snapshotStore.commit(next, snapshotGeneration);
      const rawMessage = typeof doneMessage === 'function' ? doneMessage(next) : doneMessage;
      const message = normalizeDoneMessage(rawMessage);
      if (messageSink) messageSink(message);
      else dependencies.setMessage(message);
      return true;
    } catch (error) {
      if (!dependencies.snapshotStore.isMounted() || task.signal.aborted) return false;
      if (error instanceof ActionTimeoutError && request) {
        await cancelOperationOnce(api, request);
      }
      if (!task.isCurrent()) return false;
      if (recoverSnapshotOnError) {
        const next = await task.recover(api);
        if (!task.isCurrent()) return false;
        if (next !== undefined) dependencies.snapshotStore.commit(next, snapshotGeneration);
      }
      const rawError = formatError(error);
      const errorMessage =
        repairable === false && rawError.tone === 'error' ? { ...rawError, repairable: false } : rawError;
      if (messageSink) messageSink(errorMessage);
      else dependencies.setMessage(errorMessage);
      return false;
    } finally {
      task.finish();
    }
  }

  async function runTask<Result>(
    action: (api: Api, signal: AbortSignal) => Promise<Result>,
    options: TaskOptions<Result> = {}
  ): Promise<boolean> {
    const {
      kind,
      workingMessage = '',
      timeoutMs = dependencies.defaultTimeoutMs,
      timeoutLabel = workingMessage.replace(/中$/, '') || '操作',
      messageSink,
      clearMessage = true,
      supersede = false,
      onSuccess,
      onError
    } = options;
    const sink = messageSink ?? dependencies.setMessage;
    const api = dependencies.getApi();
    if (!api) {
      sink(createErrorMessage('核心接口未加载'));
      return false;
    }
    if (currentTask && !supersede) return false;

    const task = beginTask({ kind, workingMessage });
    if (clearMessage) sink(emptyActionMessage);
    try {
      const result = await withTimeout(action(api, task.signal), timeoutMs, timeoutLabel, undefined, task.signal);
      if (!task.isCurrent()) return false;
      const done = onSuccess?.(result);
      if (done !== undefined) sink(normalizeDoneMessage(done));
      return true;
    } catch (error) {
      if (!dependencies.snapshotStore.isMounted() || task.signal.aborted || !task.isCurrent()) return false;
      sink(onError ? onError(error) : formatError(error));
      return false;
    } finally {
      task.finish();
    }
  }

  function dispose(): void {
    currentTask = undefined;
    subordinateTasks.clear();
    for (const controller of activeTasks) {
      controller.abort(new Error('operation canceled'));
    }
    activeTasks.clear();
    for (const [requestId, api] of activeRequests) {
      void cancelOperationOnce(api, { requestId });
    }
    activeRequests.clear();
  }

  return {
    run,
    runTask,
    isBusy: () => currentTask !== undefined,
    cancelCurrent,
    beginTask,
    beginSubordinateTask,
    trackRequest,
    trackTask,
    dispose,
    getTrackingCounts: () => ({
      tasks: activeTasks.size,
      requests: activeRequests.size,
      canceledRequests: canceledRequests.size
    })
  };
}
