import { useEffect, useMemo, useSyncExternalStore } from 'react';
import type { AppSnapshot, NodeTestChange, OperationRequest, ProxyNode, TestSession } from '../../shared/ipc';
import { completedMeasurements, measurementPatch, measurementScope, type Measurement } from '../nodeMeasurements';
import type { AppSnapshotStore } from '../appSnapshotStore';
import { followTestSession } from '../testSession';
import { createOperationRequest } from '../operationRequest';
import { isStrategyGroupNode } from '../desktop/NodeControls';
import { withTimeout } from '../appActions';
import { createSuccessMessage, toActionMessageFromError, type ActionMessage } from '../actionMessages';

type Store = AppSnapshotStore<AppSnapshot>;
export type DelayBatch = { targets: ReadonlySet<string>; baseline: ProxyNode[] };
type Test = OperationRequest & { controller: AbortController; restored?: boolean; batch?: DelayBatch };

function createBatch(baseline: ProxyNode[], selected?: string[]): DelayBatch {
  const targets = new Set(selected ?? baseline.filter((node) => !isStrategyGroupNode(node)).map((node) => node.name));
  return { targets, baseline };
}

function createTests(store: Store, scope: string, report: (value: ActionMessage) => void) {
  const active = new Map<string, Test>();
  const listeners = new Set<() => void>();
  let revision = 0;
  let view: { batch?: DelayBatch; rows: Map<string, Measurement> } = { rows: new Map() };
  function publish(rows: Map<string, Measurement>) {
    view = { batch: active.get('')?.batch, rows };
    listeners.forEach((notify) => notify());
  }
  function current(name: string, task: Test) {
    return active.get(name) === task && store.isMounted() && measurementScope(store.getSnapshot()) === scope;
  }
  function remove(name: string) {
    revision++;
    active.delete(name);
    const rows = new Map(name ? view.rows : undefined);
    rows.delete(name);
    publish(rows);
  }
  function cancel(name: string) {
    const task = active.get(name);
    if (!task) return;
    remove(name);
    task.controller.abort();
    void window.youyu?.cancelOperation(task.requestId).catch(() => false);
  }
  function cancelAll() {
    for (const name of active.keys()) cancel(name);
  }
  function saveMeasurements(results: Map<string, Measurement>) {
    const patch = measurementPatch(store.getSnapshot(), results);
    if (patch) store.patch(patch);
  }
  async function run(name: string, selected?: string[]) {
    if (name && active.has(name)) return cancel(name);
    const api = window.youyu;
    const s = store.getSnapshot();
    if (!api || !store.isMounted() || measurementScope(s) !== scope || s.status !== 'running' || s.nodeListUnavailable)
      return;
    if (active.has('') || (!name && active.size) || (name && isStrategyGroupNode({ name }))) return;
    const batch = name ? undefined : createBatch(s.nodes, selected);
    if (batch && !batch.targets.size) return;
    const request = createOperationRequest();
    const task = { ...request, controller: new AbortController(), batch };
    revision++;
    active.set(name, task);
    const rows = new Map(view.rows);
    if (name) rows.set(name, { testState: 'testing', delay: undefined, unstable: undefined });
    publish(rows);
    const timeout = () => void api.cancelOperation(request.requestId).catch(() => false);
    try {
      if (!batch) {
        const result = await withTimeout(api.testNode(name, request), 10_000, '测速', timeout, task.controller.signal);
        if (current(name, task) && result.name === name) saveMeasurements(new Map([[name, result]]));
        return;
      }
      const progress = (changes: NodeTestChange[]) => {
        if (!current(name, task)) return;
        let next: Map<string, Measurement> | undefined;
        for (const item of changes) {
          if (s.nodes[item.index]?.name !== item.name || !batch.targets.has(item.name)) continue;
          const previous = (next ?? view.rows).get(item.name);
          if (previous && (previous.testState !== 'testing' || item.testState === 'testing')) continue;
          next ??= new Map(view.rows);
          next.set(item.name, { testState: item.testState, delay: item.delay, unstable: item.unstable });
        }
        if (next) publish(next);
      };
      const result = await withTimeout(
        api.testAllNodes(request, progress, selected ? [...batch.targets] : undefined),
        600_000,
        '测速',
        timeout,
        task.controller.signal
      );
      if (!current(name, task) || measurementScope(result) !== scope || result === store.getSnapshot()) return;
      saveMeasurements(completedMeasurements(result.nodes, batch.targets));
    } catch (error) {
      if (current(name, task)) report(toActionMessageFromError(error));
    } finally {
      if (active.get(name) === task) remove(name);
    }
  }
  return {
    subscribe(notify: () => void) {
      listeners.add(notify);
      return () => {
        listeners.delete(notify);
      };
    },
    get: () => view,
    version: () => revision,
    testNode: (name: string) => void run(name),
    testAllNodes: (targets?: string[]) => void run('', targets),
    cancelNodeTests: () => {
      if (!active.has('')) return;
      cancel('');
      report(createSuccessMessage('已停止'));
    },
    restore(state: TestSession) {
      const s = store.getSnapshot();
      if (!store.isMounted() || measurementScope(s) !== scope || s.status !== 'running') return false;
      const prior = active.get('');
      if (prior && !prior.restored) return false;
      const before = [...active.values()].some((t) => t.restored);
      if (!before && !state.running?.length) return false;
      const rows = new Map(prior ? undefined : view.rows);
      for (const [name, t] of active) {
        if (!t.restored) continue;
        active.delete(name);
        rows.delete(name);
      }
      let following = false;
      for (const task of state.running ?? []) {
        if (active.has(task.target) || active.has('') || (!task.target && active.size)) continue;
        following = true;
        const batch = task.target
          ? undefined
          : prior?.requestId === task.requestId
            ? prior.batch
            : createBatch(s.nodes, task.targets);
        active.set(task.target, {
          requestId: task.requestId,
          controller: new AbortController(),
          restored: true,
          batch
        });
        if (task.target) rows.set(task.target, { testState: 'testing', delay: undefined, unstable: undefined });
        else for (const item of state.delays ?? []) if (batch?.targets.has(item.name)) rows.set(item.name, item);
      }
      if (before || following) publish(rows);
      if (before && !following) void window.youyu?.getSnapshot().catch(() => {});
      return following;
    },
    detach() {
      for (const task of active.values()) task.controller.abort();
      active.clear();
    },
    cancelAll
  };
}

export function useNodeTests(snapshot: AppSnapshot, store: Store, report: (value: ActionMessage) => void) {
  const scope = measurementScope(snapshot);
  const tests = useMemo(() => createTests(store, scope, report), [scope, store, report]);
  const view = useSyncExternalStore(tests.subscribe, tests.get, tests.get);
  useEffect(() => {
    if (window.youyu?.getTestSession) return tests.detach;
    window.addEventListener('pagehide', tests.cancelAll);
    return () => {
      window.removeEventListener('pagehide', tests.cancelAll);
      tests.cancelAll();
    };
  }, [tests]);
  useEffect(() => {
    if (snapshot.status === 'running') {
      return followTestSession('delays', tests.restore, { testEpoch: snapshot.testEpoch }, tests.version);
    }
  }, [tests, snapshot.status, snapshot.testEpoch, snapshot.delayBatchId]);
  const nodes = useMemo(() => {
    if (!view.batch && !view.rows.size) return snapshot.nodes;
    return snapshot.nodes.map((node) => {
      const result = view.rows.get(node.name);
      if (result) return { ...node, ...result };
      if (view.batch?.targets.has(node.name))
        return { ...node, delay: undefined, unstable: undefined, testState: undefined };
      return node;
    });
  }, [snapshot.nodes, view]);
  return { ...tests, testingAllNodes: view.batch ?? (false as const), nodes };
}
