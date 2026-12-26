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
  it.each(['old-first', 'new-first'] as const)(
    'keeps task ownership and cancels each request once, %s',
    async (order) => {
      const api: Api = { getSnapshot: vi.fn(), cancelOperation: vi.fn(async () => true) };
      const { runner, busy, commits } = createHarness(api);
      const pending = (value: string) => {
        let finish!: () => void;
        const result = runner.run(
          () =>
            new Promise<Snapshot>((done) => {
              finish = () => done({ value });
            }),
          '',
          { kind: 'save-subscription', cancellable: true }
        );
        return {
          finish: async () => {
            finish();
            return result;
          }
        };
      };
      const old = pending('old');
      expect(runner.cancelCurrent('save-subscription')).toBe(true);
      expect(runner.cancelCurrent('save-subscription')).toBe(false);
      const next = pending('next');
      expect(runner.cancelCurrent('update-subscription')).toBe(false);
      const notice = runner.beginTask();
      notice.finish();
      expect(busy.at(-1)).toBe(true);
      if (order === 'old-first') {
        expect(await old.finish()).toBe(false);
        expect(busy.at(-1)).toBe(true);
        expect(await next.finish()).toBe(true);
      } else {
        expect(await next.finish()).toBe(true);
        expect(busy.at(-1)).toBe(false);
        expect(await old.finish()).toBe(false);
      }
      expect(api.cancelOperation).toHaveBeenCalledExactlyOnceWith('request-1');
      expect(commits).toEqual([{ value: 'next' }]);
      expect(busy).toEqual([true, true, false]);
      expect(runner.getTrackingCounts()).toEqual({ tasks: 0, requests: 0, canceledRequests: 0 });
    }
  );

  it.each(['cancel', 'recover'])('leaves busy even when %s never settles', async (blocked) => {
    vi.useFakeTimers();
    try {
      const api: Api = {
        getSnapshot: vi.fn(() =>
          blocked === 'recover' ? new Promise<Snapshot>(() => {}) : Promise.resolve({ value: 'recovered' })
        ),
        cancelOperation: vi.fn(() => (blocked === 'cancel' ? new Promise<boolean>(() => {}) : Promise.resolve(true)))
      };
      const { runner, busy, messages } = createHarness(api);
      const work = runner.run(() => new Promise<Snapshot>(() => {}), '', {
        kind: 'start',
        cancellable: true,
        timeoutMs: 100
      });
      await vi.advanceTimersByTimeAsync(11000);
      expect(busy.at(-1)).toBe(false);
      await expect(work).resolves.toBe(false);
      expect(messages.at(-1)?.tone).toBe('error');
      expect(api.cancelOperation).toHaveBeenCalledOnce();
      expect(runner.getTrackingCounts()).toEqual({ tasks: 0, requests: 0, canceledRequests: 0 });
      await expect(runner.run(async () => ({ value: 'fresh' }), 'done')).resolves.toBe(true);
    } finally {
      vi.useRealTimers();
    }
  });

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
      cancelOperation: vi.fn()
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
    expect(runner.getTrackingCounts()).toEqual({ tasks: 0, requests: 0, canceledRequests: 0 });
  });

  it('uses the same response for a structured selection notice when the bridge already delivered the snapshot', async () => {
    const api: Api = { getSnapshot: vi.fn(), cancelOperation: vi.fn() };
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
    const api: Api = { getSnapshot: vi.fn(), cancelOperation: vi.fn() };
    const { runner, commits, busy, operationKinds, busyLabels, messages } = createHarness(api);
    const older = runner.run(async () => ({ value: 'enabled' }), 'updated', {
      kind: 'update-subscription',
      cancellable: true
    });
    const newer = runner.run(async () => ({ value: 'disabled' }), 'disabled', {
      kind: 'stop',
      workingMessage: 'stopping'
    });
    expect(await older).toBe(false);
    expect(await newer).toBe(true);
    expect(commits).toEqual([{ value: 'disabled' }]);
    expect(busy).toEqual([true, true, false]);
    expect(operationKinds).toEqual(['update-subscription', 'stop', undefined]);
    expect(busyLabels).toEqual(['', 'stopping', '']);
    expect(messages).toEqual([emptyActionMessage, emptyActionMessage, createSuccessMessage('disabled')]);
    expect(runner.getTrackingCounts()).toEqual({ tasks: 0, requests: 0, canceledRequests: 0 });
  });

  it('recovers a snapshot, marks real failures as error tone, and keeps cancellations neutral', async () => {
    const api: Api = {
      getSnapshot: vi.fn(async () => ({ value: 'recovered' })),
      cancelOperation: vi.fn()
    };
    const { runner, snapshotStore, messages } = createHarness(api);
    const sink = vi.fn();

    await expect(
      runner.run(async () => Promise.reject(new Error('无法连接订阅服务')), '', {
        kind: 'update-subscription',
        messageSink: sink
      })
    ).resolves.toBe(false);

    expect(snapshotStore.getSnapshot()).toEqual({ value: 'recovered' });
    expect(messages).toEqual([]);
    expect(sink.mock.calls).toEqual([[emptyActionMessage], [createErrorMessage('无法连接订阅服务')]]);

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
      cancelOperation: vi.fn(async () => true)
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
    expect(runner.getTrackingCounts()).toEqual({ tasks: 0, requests: 0, canceledRequests: 0 });
  });

  it('aborts active tasks and performs best-effort request cleanup on dispose', async () => {
    const api: Api = {
      getSnapshot: vi.fn(),
      cancelOperation: vi.fn(async () => true)
    };
    const { runner } = createHarness(api);
    const controller = new AbortController();
    const request = { requestId: 'external-request' };
    runner.trackTask(controller);
    runner.trackRequest(api, request);

    runner.dispose();
    await vi.waitFor(() => expect(api.cancelOperation).toHaveBeenCalledWith('external-request'));

    expect(controller.signal.aborted).toBe(true);
    expect(runner.getTrackingCounts()).toEqual({ tasks: 0, requests: 0, canceledRequests: 1 });
  });

  it('coordinates runTask and aborts subordinate tasks when a foreground operation begins', async () => {
    const api: Api = {
      getSnapshot: vi.fn(async () => ({ value: 'recovered' })),
      cancelOperation: vi.fn(async () => true)
    };
    const { runner, busy, operationKinds, busyLabels, messages } = createHarness(api);

    const subordinate = runner.beginSubordinateTask();
    expect(subordinate).toBeDefined();
    expect(subordinate?.isCurrent()).toBe(true);
    expect(runner.isBusy()).toBe(false);

    let finishStop!: () => void;
    const stopWork = runner.run(
      () =>
        new Promise<Snapshot>((resolve) => {
          finishStop = () => resolve({ value: 'stopped' });
        }),
      '已停止',
      { kind: 'stop', workingMessage: '停止中' }
    );

    expect(runner.isBusy()).toBe(true);
    expect(subordinate?.signal.aborted).toBe(true);
    expect(subordinate?.isCurrent()).toBe(false);
    expect(runner.beginSubordinateTask()).toBeUndefined();
    expect(await runner.runTask(async () => 'ignored', { kind: 'export-diagnostics' })).toBe(false);

    subordinate?.finish();
    finishStop();
    await expect(stopWork).resolves.toBe(true);
    expect(runner.isBusy()).toBe(false);

    const sink = vi.fn();
    await expect(
      runner.runTask(async () => ({ exported: true }), {
        kind: 'export-diagnostics',
        workingMessage: '导出中',
        messageSink: sink,
        onSuccess: (res) => (res.exported ? '已导出' : undefined)
      })
    ).resolves.toBe(true);

    expect(busy).toEqual([true, false, true, false]);
    expect(operationKinds).toEqual(['stop', undefined, 'export-diagnostics', undefined]);
    expect(busyLabels).toEqual(['停止中', '', '导出中', '']);
    expect(messages).toEqual([emptyActionMessage, createSuccessMessage('已停止')]);
    expect(sink.mock.calls).toEqual([[emptyActionMessage], [createSuccessMessage('已导出')]]);
    expect(runner.getTrackingCounts()).toEqual({ tasks: 0, requests: 0, canceledRequests: 0 });
  });
});
