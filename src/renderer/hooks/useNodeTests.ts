import { useEffect, useMemo, useSyncExternalStore } from 'react';
import type { AppSnapshot, NodeTestChange, OperationRequest } from '../../shared/ipc';
import { completedMeasurements, measurementPatch, measurementScope, type Measurement } from '../nodeMeasurements';
import type { AppSnapshotStore } from '../appSnapshotStore';
import { createOperationRequest } from '../operationRequest';
import { isStrategyGroupNode } from '../desktop/NodeControls';
import { withTimeout } from '../appActions';
import { createSuccessMessage, toActionMessageFromError, type ActionMessage } from '../actionMessages';

type Store = AppSnapshotStore<AppSnapshot>;
type Test = OperationRequest & { controller: AbortController };

function createTests(store: Store, scope: string, report: (value: ActionMessage) => void) {
  const active = new Map<string, Test>();
  const listeners = new Set<() => void>();
  let view = { batch: false, rows: new Map<string, Measurement>() };
  function publish(rows: Map<string, Measurement>) {
    view = { batch: active.has(''), rows };
    listeners.forEach((notify) => notify());
  }
  function current(name: string, task: Test) {
    return active.get(name) === task && store.isMounted() && measurementScope(store.getSnapshot()) === scope;
  }
  function remove(name: string) {
    active.delete(name);
    const rows = new Map(view.rows);
    if (!name) rows.clear();
    else rows.delete(name);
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
  async function run(name: string) {
    if (name && active.has(name)) return cancel(name);
    const api = window.youyu;
    const s = store.getSnapshot();
    if (!api || !store.isMounted() || measurementScope(s) !== scope || s.status !== 'running' || s.nodeListUnavailable)
      return;
    if (active.has('') || (!name && active.size) || (name && isStrategyGroupNode({ name }))) return;
    const request = createOperationRequest();
    const task = { ...request, controller: new AbortController() };
    active.set(name, task);
    const rows = new Map(view.rows);
    if (name) rows.set(name, { testState: 'testing', delay: undefined, unstable: undefined });
    publish(rows);
    const timeout = () => void api.cancelOperation(request.requestId).catch(() => false);
    try {
      if (name) {
        const result = await withTimeout(api.testNode(name, request), 10_000, '测速', timeout, task.controller.signal);
        if (current(name, task) && result.name === name) saveMeasurements(new Map([[name, result]]));
        return;
      }
      const progress = (changes: NodeTestChange[]) => {
        if (!current(name, task)) return;
        let next: Map<string, Measurement> | undefined;
        for (const item of changes) {
          if (s.nodes[item.index]?.name !== item.name || isStrategyGroupNode(item)) continue;
          const previous = (next ?? view.rows).get(item.name);
          if (previous && (previous.testState !== 'testing' || item.testState === 'testing')) continue;
          next ??= new Map(view.rows);
          next.set(item.name, { testState: item.testState, delay: item.delay, unstable: item.unstable });
        }
        if (next) publish(next);
      };
      const result = await withTimeout(
        api.testAllNodes(request, progress),
        600_000,
        '测速',
        timeout,
        task.controller.signal
      );
      if (!current(name, task) || measurementScope(result) !== scope || result === store.getSnapshot()) return;
      saveMeasurements(completedMeasurements(result.nodes));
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
    testNode: (name: string) => void run(name),
    testAllNodes: () => void run(''),
    cancelNodeTests: () => {
      if (!active.has('')) return;
      cancel('');
      report(createSuccessMessage('已停止'));
    },
    cancelAll
  };
}

export function useNodeTests(snapshot: AppSnapshot, store: Store, report: (value: ActionMessage) => void) {
  const scope = measurementScope(snapshot);
  const tests = useMemo(() => createTests(store, scope, report), [scope, store, report]);
  const view = useSyncExternalStore(tests.subscribe, tests.get, tests.get);
  useEffect(() => {
    const hide = () => {
      if (document.hidden) tests.cancelAll();
    };
    document.addEventListener('visibilitychange', hide);
    window.addEventListener('pagehide', tests.cancelAll);
    return () => {
      document.removeEventListener('visibilitychange', hide);
      window.removeEventListener('pagehide', tests.cancelAll);
      tests.cancelAll();
    };
  }, [tests]);
  const nodes = useMemo(() => {
    if (!view.batch && !view.rows.size) return snapshot.nodes;
    return snapshot.nodes.map((node) => {
      const result = view.rows.get(node.name);
      if (result) return { ...node, ...result };
      if (view.batch && !isStrategyGroupNode(node))
        return { ...node, delay: undefined, unstable: undefined, testState: undefined };
      return node;
    });
  }, [snapshot.nodes, view]);
  return { ...tests, testingAllNodes: view.batch, nodes };
}
