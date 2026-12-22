import { describe, expect, it, vi } from 'vitest';
import {
  createErrorMessage,
  createNoticeMessage,
  createSuccessMessage,
  emptyActionMessage,
  type ActionMessage,
  type OperationKind
} from '../../src/renderer/actionMessages';
import { createOperationRunner } from '../../src/renderer/appOperationRunner';
import { createAppSnapshotStore } from '../../src/renderer/appSnapshotStore';

type Snapshot = { value: string };
type Api = {
  getSnapshot: () => Promise<Snapshot>;
  cancelOperation: (requestId: string) => Promise<boolean>;
  cancelNodeTests: () => Promise<unknown>;
};

function createHarness(api?: Api) {
  const commits: Snapshot[] = [];
  const snapshotStore = createAppSnapshotStore<Snapshot>({ value: 'initial' }, (snapshot) => commits.push(snapshot));
  snapshotStore.mount();
  const busy: boolean[] = [];
  const operationKinds: Array<OperationKind | undefined> = [];
  const busyLabels: string[] = [];
  const messages: ActionMessage[] = [];
  let requestSequence = 0;
  const runner = createOperationRunner<Snapshot, Api>({
    getApi: () => api,
    snapshotStore,
    createRequest: () => ({ requestId: `request-${++requestSequence}` }),
    setBusy: (value) => busy.push(value),
    setOperationKind: (value) => operationKinds.push(value),
    setBusyLabel: (value) => busyLabels.push(value),
    setMessage: (value) => messages.push(value),
    defaultTimeoutMs: 100
  });
  return { runner, snapshotStore, commits, busy, operationKinds, busyLabels, messages };
}

describe('createOperationRunner', () => {
  it('fails closed before mutating busy state when the preload API is unavailable', async () => {
    const { runner, busy, operationKinds, messages } = createHarness();

    await expect(runner.run(async () => ({ value: 'unused' }), 'done', { kind: 'start' })).resolves.toBe(false);

    expect(messages).toEqual([createErrorMessage('核心接口未加载')]);
    expect(busy).toEqual([]);
    expect(operationKinds).toEqual([]);
  });

  it('commits a successful cancellable operation with structured kind and clears all tracking state', async () => {
    const api: Api = {
      getSnapshot: vi.fn(),
      cancelOperation: vi.fn(),
      cancelNodeTests: vi.fn()
    };
    const { runner, snapshotStore, commits, busy, operationKinds, busyLabels, messages } = createHarness(api);

    await expect(
      runner.run(
        async (_api, request) => {
          expect(request?.requestId).toBe('request-1');
          return { value: 'next' };
        },
        'done',
        { kind: 'start', workingMessage: 'working', cancellable: true }
      )
    ).resolves.toBe(true);

    expect(snapshotStore.getSnapshot()).toEqual({ value: 'next' });
    expect(commits).toEqual([{ value: 'next' }]);
    expect(busy).toEqual([true, false]);
    expect(operationKinds).toEqual(['start', undefined]);
    expect(busyLabels).toEqual(['working', '']);
    expect(messages).toEqual([emptyActionMessage, createSuccessMessage('done')]);
    expect(runner.getTrackingCounts()).toEqual({ tasks: 0, requests: 0, canceledRequests: 0, nodeTests: 0 });
  });

  it('uses the same response for a structured selection notice when the bridge already delivered the snapshot', async () => {
    const api: Api = { getSnapshot: vi.fn(), cancelOperation: vi.fn(), cancelNodeTests: vi.fn() };
    const { runner, commits, messages } = createHarness(api);
    const result = { value: '日本节点不可用，已切换到其他地区' };
    await runner.run(
      async () => {
        commits.push(result);
        return result;
      },
      (next) => createNoticeMessage(next.value),
      { kind: 'switch-strategy' }
    );
    expect(messages).toEqual([emptyActionMessage, createNoticeMessage(result.value)]);
  });

  it('discards a superseded result and keeps the current operation kind in charge', async () => {
    const api: Api = { getSnapshot: vi.fn(), cancelOperation: vi.fn(), cancelNodeTests: vi.fn() };
    const { runner, commits, busy, operationKinds, busyLabels, messages } = createHarness(api);
    const older = runner.run(async () => ({ value: 'enabled' }), 'synced', { kind: 'sync-cloud', cancellable: true });
    const newer = runner.run(async () => ({ value: 'disabled' }), 'disabled', {
      kind: 'stop',
      workingMessage: 'stopping'
    });
    expect(await older).toBe(false);
    expect(await newer).toBe(true);
    expect(commits).toEqual([{ value: 'disabled' }]);
    expect(busy).toEqual([true, true, false]);
    expect(operationKinds).toEqual(['sync-cloud', 'stop', undefined]);
    expect(busyLabels).toEqual(['', 'stopping', '']);
    expect(messages).toEqual([emptyActionMessage, emptyActionMessage, createSuccessMessage('disabled')]);
    expect(runner.getTrackingCounts()).toEqual({ tasks: 0, requests: 0, canceledRequests: 0, nodeTests: 0 });
  });

  it('recovers a snapshot, marks real failures as error tone, and keeps cancellations neutral', async () => {
    const api: Api = {
      getSnapshot: vi.fn(async () => ({ value: 'recovered' })),
      cancelOperation: vi.fn(),
      cancelNodeTests: vi.fn()
    };
    const { runner, snapshotStore, messages } = createHarness(api);
    const sink = vi.fn();

    await expect(
      runner.run(async () => Promise.reject(new Error('无法连接远端配置')), '', {
        kind: 'sync-cloud',
        messageSink: sink
      })
    ).resolves.toBe(false);

    expect(snapshotStore.getSnapshot()).toEqual({ value: 'recovered' });
    expect(messages).toEqual([]);
    expect(sink.mock.calls).toEqual([[emptyActionMessage], [createErrorMessage('无法连接远端配置')]]);

    sink.mockClear();
    await expect(
      runner.run(async () => Promise.reject(new Error('operation canceled')), '', {
        kind: 'start',
        messageSink: sink
      })
    ).resolves.toBe(false);
    expect(sink.mock.calls).toEqual([[emptyActionMessage], [{ text: '已取消', tone: 'neutral', transient: true }]]);
  });

  it('cancels a timed-out request exactly once before clearing request tracking', async () => {
    const api: Api = {
      getSnapshot: vi.fn(async () => ({ value: 'recovered' })),
      cancelOperation: vi.fn(async () => true),
      cancelNodeTests: vi.fn()
    };
    const { runner } = createHarness(api);

    await expect(
      runner.run(() => new Promise<Snapshot>(() => undefined), '', {
        kind: 'start',
        cancellable: true,
        timeoutMs: 0,
        timeoutLabel: 'slow'
      })
    ).resolves.toBe(false);

    expect(api.cancelOperation).toHaveBeenCalledTimes(1);
    expect(api.cancelOperation).toHaveBeenCalledWith('request-1');
    expect(runner.getTrackingCounts()).toEqual({ tasks: 0, requests: 0, canceledRequests: 0, nodeTests: 0 });
  });

  it('aborts active tasks and performs best-effort request and node-test cleanup on dispose', async () => {
    const api: Api = {
      getSnapshot: vi.fn(),
      cancelOperation: vi.fn(async () => true),
      cancelNodeTests: vi.fn(async () => undefined)
    };
    const { runner } = createHarness(api);
    const controller = new AbortController();
    const request = { requestId: 'external-request' };
    runner.trackTask(controller);
    runner.trackRequest(api, request);
    runner.trackNodeTests(api);

    runner.dispose();
    await vi.waitFor(() => expect(api.cancelOperation).toHaveBeenCalledWith('external-request'));

    expect(controller.signal.aborted).toBe(true);
    expect(api.cancelNodeTests).toHaveBeenCalledTimes(1);
    expect(runner.getTrackingCounts()).toEqual({ tasks: 0, requests: 0, canceledRequests: 1, nodeTests: 0 });
  });
});
