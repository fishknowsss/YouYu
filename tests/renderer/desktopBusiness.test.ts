// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { liveBusiness } from '../../src/renderer/desktop/business';
import { businessOperations, toDesktopNoticeSnapshot } from '../../src/shared/ipc';
import type { ConnectivityProgress, NodeTestProgress } from '../../src/shared/ipc';

function deferred() {
  let resolve!: (value: unknown) => void;
  const promise = new Promise<unknown>((done) => {
    resolve = done;
  });
  return { promise, resolve };
}
const dispose: Array<() => void> = [];
function visibility(hidden: boolean) {
  Object.defineProperty(document, 'hidden', { value: hidden, configurable: true });
  document.dispatchEvent(new Event('visibilitychange'));
}
beforeEach(() => {
  vi.useFakeTimers();
  visibility(false);
});
afterEach(() => {
  for (const close of dispose.splice(0)) close();
  Reflect.deleteProperty(document, 'hidden');
  vi.useRealTimers();
});
describe('desktop business API', () => {
  it('refreshes only changes newer than the snapshot captured by an action', async () => {
    const pending = deferred();
    let changed!: (revision: number) => void;
    const call = vi
      .fn()
      .mockReturnValueOnce(pending.promise)
      .mockResolvedValue({ traffic: {}, status: 'running', changeRevision: 3 });
    const api = liveBusiness(call, dispose, (listener) => {
      changed = listener;
      return () => {};
    });
    const receive = vi.fn();
    api.onSnapshotUpdated(receive);
    const action = api.stop();
    changed(1);
    changed(2);
    changed(3);
    pending.resolve({ traffic: {}, status: 'stopped', changeRevision: 1 });
    await action;
    await vi.advanceTimersByTimeAsync(500);
    expect(receive.mock.lastCall?.[0].status).toBe('running');
    expect(call).toHaveBeenCalledTimes(2);
  });

  it('reuses only the list acknowledged by that request, even if a new list arrives first', async () => {
    const late = deferred();
    const rows = [{ name: 'A', active: true }, { name: 'B' }, { name: 'C' }];
    const replacement = [{ name: 'D', active: true }];
    const call = vi
      .fn()
      .mockResolvedValueOnce({ traffic: {}, currentNode: 'A', nodesRevision: 3, nodes: rows })
      .mockResolvedValueOnce({ traffic: {}, currentNode: 'A', nodesRevision: 3, nodes: [] })
      .mockReturnValueOnce(late.promise)
      .mockResolvedValueOnce({ traffic: {}, currentNode: 'D', nodesRevision: 4, nodes: replacement })
      .mockResolvedValueOnce({ traffic: {}, currentNode: 'D', nodesRevision: 4, nodes: [] })
      .mockResolvedValueOnce({ traffic: {}, nodes: [] })
      .mockResolvedValueOnce({ traffic: {}, nodes: [] });
    const api = liveBusiness(call, dispose);
    const receive = vi.fn();
    api.onSnapshotUpdated(receive);
    await api.getSnapshot();
    expect((await api.getSnapshot()).nodes).toBe(rows);
    const old = api.selectNode('B');
    expect(call).toHaveBeenLastCalledWith('selectNode', ['B'], 3);
    await api.updateSubscription();
    late.resolve({ traffic: {}, currentNode: 'B', nodesRevision: 3, nodes: [] });
    const result = await old;
    expect(result.nodes.map((n) => !!n.active)).toEqual([false, true, false]);
    expect(result.nodes[2]).toBe(rows[2]);
    expect(rows[0].active).toBe(true);
    expect(receive.mock.lastCall?.[0].nodes).toBe(replacement);
    expect((await api.getSnapshot()).nodes).toBe(replacement);
    expect(call).toHaveBeenLastCalledWith('getSnapshot', [], 4);
    await api.stop();
    await api.getSnapshot();
    expect(call).toHaveBeenLastCalledWith('getSnapshot', []);
  });

  it('routes progress only to the active batch without serializing callbacks', async () => {
    const pending = deferred();
    const call = vi.fn(() => pending.promise);
    const close = vi.fn();
    let emit!: (event: ConnectivityProgress) => void;
    const api = liveBusiness(call, dispose, undefined, (listener) => {
      emit = listener;
      return close;
    });
    const request = { requestId: 'op-12345678' };
    const progress = vi.fn();
    const result: ConnectivityProgress['result'] = {
      key: 'steam',
      name: 'Steam',
      url: 'https://example.invalid',
      status: 'available',
      statusText: '可用',
      reachability: 'ok',
      timings: {}
    };
    const done = api.testAllConnectivity(request, progress);
    expect(call).toHaveBeenCalledWith('testAllConnectivity', [request]);
    emit({ requestId: 'op-00000000', result });
    emit({ ...request, result });
    expect(progress).toHaveBeenCalledTimes(1);
    expect(progress).toHaveBeenCalledWith(result);
    pending.resolve([result]);
    await expect(done).resolves.toEqual([result]);
    expect(close).toHaveBeenCalledOnce();
  });

  it('merges probe progress locally and drops late rows on stop without an extra read', async () => {
    const running = deferred();
    const call = vi.fn().mockReturnValueOnce(running.promise).mockResolvedValueOnce({ traffic: {}, nodes: [] });
    let emit!: (event: NodeTestProgress) => void;
    const off = vi.fn();
    const api = liveBusiness(call, dispose, undefined, undefined, (listener) => {
      emit = listener;
      return off;
    });
    const receive = vi.fn();
    api.onSnapshotUpdated(receive);
    const req = { requestId: 'nodes-1234' };
    const progress = vi.fn();
    const done = api.testAllNodes(req, progress);
    const changes: NodeTestProgress['changes'] = [{ index: 0, name: 'A', testState: 'testing' }];
    emit({ requestId: 'other-1234', changes });
    emit({ ...req, changes });
    expect(progress).toHaveBeenCalledExactlyOnceWith(changes);
    expect(call).toHaveBeenCalledExactlyOnceWith('testAllNodes', [req]);
    await api.cancelNodeTests();
    emit({ ...req, changes });
    running.resolve({ traffic: {}, nodes: [{ name: 'old' }] });
    await done;
    await vi.advanceTimersByTimeAsync(500);
    expect(progress).toHaveBeenCalledOnce();
    expect(receive).toHaveBeenCalledExactlyOnceWith({ traffic: {}, nodes: [] });
    expect(off).toHaveBeenCalledOnce();
    expect(call).toHaveBeenCalledTimes(2);
  });

  it('receives tray changes during a long batch and ignores its reply after scoped cancellation', async () => {
    const running = deferred();
    let changed!: () => void;
    const call = vi.fn().mockReturnValueOnce(running.promise).mockResolvedValueOnce({ traffic: {}, status: 'stopped' });
    const api = liveBusiness(call, dispose, (notify) => {
      changed = notify;
      return vi.fn();
    });
    const receive = vi.fn();
    api.onSnapshotUpdated(receive);
    const done = api.testAllNodes({ requestId: 'nodes-1234' });
    changed();
    await vi.advanceTimersByTimeAsync(100);
    expect(receive).toHaveBeenCalledExactlyOnceWith({ traffic: {}, status: 'stopped' });
    await api.cancelOperation('nodes-1234');
    running.resolve({ traffic: {}, status: 'running' });
    await done;
    await vi.advanceTimersByTimeAsync(500);
    expect(receive).toHaveBeenCalledTimes(1);
    expect(call).toHaveBeenCalledTimes(3);
  });

  it('keeps manual selection when the node batch returns after a switch', async () => {
    const running = deferred();
    const call = vi
      .fn()
      .mockReturnValueOnce(running.promise)
      .mockResolvedValueOnce({ traffic: {}, currentNode: 'B' })
      .mockResolvedValueOnce({ traffic: {}, currentNode: 'B', nodes: [{ name: 'A', delay: 38 }] });
    const api = liveBusiness(call, dispose);
    const receive = vi.fn();
    api.onSnapshotUpdated(receive);
    const done = api.testAllNodes({ requestId: 'nodes-1234' });
    await api.selectNode('B');
    running.resolve({ traffic: {}, currentNode: 'A' });
    await done;
    await vi.advanceTimersByTimeAsync(100);
    expect(receive.mock.calls.map(([s]) => s.currentNode)).toEqual(['B', 'B']);
    expect(receive.mock.lastCall?.[0].nodes[0].delay).toBe(38);
    expect(call).toHaveBeenLastCalledWith('getSnapshot', []);
  });

  it('keeps a required refresh when the earlier write settles just before a stale newer reply', async () => {
    const newer = deferred();
    const call = vi
      .fn()
      .mockResolvedValueOnce({ traffic: {}, favoriteNodes: ['A'] })
      .mockReturnValueOnce(newer.promise)
      .mockResolvedValue({ traffic: {}, favoriteNodes: ['A'] });
    const api = liveBusiness(call, dispose);
    const receive = vi.fn();
    api.onSnapshotUpdated(receive);
    const first = api.toggleFavoriteNode('A');
    const second = api.selectNode('B');
    await first;
    newer.resolve({ traffic: {}, favoriteNodes: [] });
    await second;
    await vi.advanceTimersByTimeAsync(100);
    expect(receive.mock.lastCall?.[0].favoriteNodes).toEqual(['A']);
    expect(call).toHaveBeenCalledTimes(3);
  });

  it('marks dirty and refreshes when any non-getSnapshot write settles out of order', async () => {
    const slowWrite = deferred();
    const call = vi
      .fn()
      .mockReturnValueOnce(slowWrite.promise)
      .mockResolvedValueOnce({ traffic: {}, status: 'running', currentNode: 'B' })
      .mockResolvedValueOnce({
        traffic: {},
        status: 'running',
        currentNode: 'B',
        favoriteNodes: ['A']
      });
    const api = liveBusiness(call, dispose);
    const receive = vi.fn();
    api.onSnapshotUpdated(receive);

    const fav = api.toggleFavoriteNode('A');
    await api.selectNode('B');
    slowWrite.resolve({ traffic: {}, status: 'running', currentNode: 'A', favoriteNodes: ['A'] });
    await fav;
    await vi.advanceTimersByTimeAsync(100);

    expect(call).toHaveBeenCalledTimes(3);
    expect(call).toHaveBeenLastCalledWith('getSnapshot', []);
    expect(receive.mock.lastCall?.[0]).toEqual({
      traffic: {},
      status: 'running',
      currentNode: 'B',
      favoriteNodes: ['A']
    });
  });

  it('keeps acknowledgeUserNotice out of snapshot stream so concurrent repair/start is never dropped', async () => {
    const slowRepair = deferred();
    const call = vi.fn((name: string) => {
      if (name === 'repair') return slowRepair.promise;
      if (name === 'acknowledgeUserNotice')
        return Promise.resolve({ traffic: {}, status: 'failed', userNotice: undefined });
      return Promise.resolve({ traffic: {}, status: 'running' });
    });
    const api = liveBusiness(call, dispose);
    const receive = vi.fn();
    api.onSnapshotUpdated(receive);

    const repairing = api.repair();
    const acked = await api.acknowledgeUserNotice(9);
    expect(acked).toEqual({ traffic: {}, status: 'failed', userNotice: undefined });
    // Notice ack must not broadcast to snapshot listeners (which would bump snapshotGeneration).
    expect(receive).not.toHaveBeenCalled();

    slowRepair.resolve({ traffic: {}, status: 'running', userNotice: undefined });
    await repairing;
    expect(receive).toHaveBeenCalledOnce();
    expect(receive).toHaveBeenCalledWith({ traffic: {}, status: 'running', userNotice: undefined });
  });

  it('exposes classified main operations and keeps native and auxiliary controls separate', async () => {
    const call = vi.fn(async () => ({ mbps: 21 }));
    const api = liveBusiness(call, dispose);
    const ops = Object.keys(businessOperations).sort();
    expect(Object.keys(api).sort()).toEqual([...ops, 'onSnapshotUpdated'].sort());
    for (const method of [
      'prepareUpdate',
      'prepareSleep',
      'resumeNetwork',
      'startPetDrag',
      'reopenService',
      'publishNotice'
    ])
      expect(api).not.toHaveProperty(method);
    await expect(api.testNodeBandwidth('日本 1', 4)).resolves.toEqual({ mbps: 21 });
    expect(call).toHaveBeenCalledWith('testNodeBandwidth', ['日本 1', 4]);
    const snapshot = { userNotice: undefined, subscriptionUrl: 'secret', traffic: {}, deviceKey: 'private' };
    expect(Object.keys(toDesktopNoticeSnapshot(snapshot))).toEqual(['userNotice']);
  });

  it('delivers the newest snapshot, ignores stale replies and detaches on navigation', async () => {
    const first = deferred();
    const late = deferred();
    const call = vi
      .fn<() => Promise<unknown>>()
      .mockReturnValueOnce(first.promise)
      .mockResolvedValueOnce({ traffic: {}, status: 'stopped' })
      .mockReturnValueOnce(late.promise);
    const api = liveBusiness(call, dispose);
    const receive = vi.fn();
    api.onSnapshotUpdated(receive);
    const pending = api.getSnapshot();
    await api.stop();
    first.resolve({ traffic: {}, status: 'running' });
    await pending;
    expect(receive).toHaveBeenCalledOnce();
    expect(receive).toHaveBeenCalledWith({ traffic: {}, status: 'stopped' });
    const closing = api.getSnapshot();
    dispose.pop()!();
    late.resolve({ traffic: {} });
    await closing;
    expect(receive).toHaveBeenCalledOnce();
    await vi.advanceTimersByTimeAsync(8000);
    expect(call).toHaveBeenCalledTimes(3);
  });

  it('restores live changes after retry succeeds while the first read is still stalled', async () => {
    const first = deferred();
    const call = vi
      .fn()
      .mockReturnValueOnce(first.promise)
      .mockResolvedValueOnce({ traffic: {}, status: 'stopped', changeRevision: 1 })
      .mockResolvedValueOnce({ traffic: {}, status: 'running', changeRevision: 2 });
    let changed!: (revision: number) => void;
    const api = liveBusiness(call, dispose, (listener) => {
      changed = listener;
      return () => {};
    });
    const receive = vi.fn();
    api.onSnapshotUpdated(receive);
    const stalled = api.getSnapshot();
    await api.getSnapshot();
    changed(2);
    await vi.advanceTimersByTimeAsync(100);
    expect(receive.mock.lastCall?.[0].status).toBe('running');
    first.resolve({ traffic: {}, status: 'stopped', changeRevision: 0 });
    await stalled;
    expect(receive).toHaveBeenCalledTimes(2);
  });

  it('delivers a pending snapshot even if cancellation completes first', async () => {
    const read = deferred();
    const call = vi.fn((name: string) => (name === 'getSnapshot' ? read.promise : Promise.resolve(true)));
    const api = liveBusiness(call, dispose);
    const receive = vi.fn();
    api.onSnapshotUpdated(receive);
    const snapshot = api.getSnapshot();
    expect(await api.cancelOperation('old')).toBe(true);
    read.resolve({ traffic: {}, status: 'stopped' });
    await snapshot;
    expect(receive).toHaveBeenCalledWith({ traffic: {}, status: 'stopped' });
  });

  it('reflects native changes during a bandwidth test without rereading after it', async () => {
    let notify!: () => void;
    const download = deferred();
    const call = vi.fn((name: string) =>
      name === 'testNodeBandwidth' ? download.promise : Promise.resolve({ traffic: {}, status: 'stopped' })
    );
    const api = liveBusiness(call, dispose, (changed) => {
      notify = changed;
      return vi.fn();
    });
    const receive = vi.fn();
    api.onSnapshotUpdated(receive);
    const running = api.testNodeBandwidth('Local', 5);
    notify();
    notify();
    await vi.advanceTimersByTimeAsync(100);
    expect(receive).toHaveBeenCalledWith({ traffic: {}, status: 'stopped' });
    download.resolve({ mbps: 2 });
    await running;
    await vi.advanceTimersByTimeAsync(5000);
    expect(call).toHaveBeenCalledTimes(2);
  });

  it('has no idle polling and folds native changes into action replies', async () => {
    let changed!: () => void;
    const pending = deferred();
    const call = vi.fn(async (): Promise<unknown> => ({ traffic: {}, status: 'running' }));
    const api = liveBusiness(call, dispose, (notify) => {
      changed = notify;
      return vi.fn();
    });
    const remove = api.onSnapshotUpdated(vi.fn());
    await api.getSnapshot();
    await vi.advanceTimersByTimeAsync(60000);
    expect(call).toHaveBeenCalledOnce();
    changed();
    changed();
    await vi.advanceTimersByTimeAsync(100);
    expect(call).toHaveBeenCalledTimes(2);
    call.mockReturnValueOnce(pending.promise);
    const stopping = api.stop();
    changed();
    await vi.advanceTimersByTimeAsync(200);
    pending.resolve({ traffic: {}, status: 'stopped' });
    await stopping;
    await vi.advanceTimersByTimeAsync(60000);
    expect(call).toHaveBeenCalledTimes(3);
    remove();
    changed();
    expect(vi.getTimerCount()).toBe(0);
  });

  it('pauses background refresh, coalesces wakeup, retries errors and stops when unsubscribed', async () => {
    visibility(true);
    const call = vi.fn(async (): Promise<unknown> => ({ traffic: {} })).mockRejectedValueOnce(new Error('offline'));
    const api = liveBusiness(call, dispose);
    const receive = vi.fn();
    const remove = api.onSnapshotUpdated(receive);
    await vi.advanceTimersByTimeAsync(8000);
    expect(call).not.toHaveBeenCalled();
    visibility(false);
    visibility(false);
    await vi.advanceTimersByTimeAsync(150);
    expect(call).toHaveBeenCalledTimes(1);
    expect(receive).not.toHaveBeenCalled();
    await vi.advanceTimersByTimeAsync(4000);
    expect(receive).toHaveBeenCalledOnce();
    visibility(true);
    await vi.advanceTimersByTimeAsync(9000);
    expect(call).toHaveBeenCalledTimes(2);
    visibility(false);
    remove();
    await vi.advanceTimersByTimeAsync(9000);
    expect(call).toHaveBeenCalledTimes(2);
  });
});
