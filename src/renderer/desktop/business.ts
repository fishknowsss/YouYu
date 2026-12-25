import {
  businessOperations,
  type AppSnapshot,
  type BusinessApi,
  type NodeDelayResult,
  type NodeTestProgress,
  type ConnectivityProgress,
  type ConnectivityResult
} from '../../shared/ipc';
import { completedMeasurements, measurementPatch, measurementScope, type Measurement } from '../nodeMeasurements';

type PendingSnapshot = { source?: string; readings?: Map<string, Measurement> };

export function liveBusiness(
  call: (name: string, args: unknown[], revision?: number) => Promise<unknown>,
  dispose: Array<() => void>,
  subscribe?: (changed: (revision?: number) => void) => () => void,
  subscribeProbe?: (listener: (progress: ConnectivityProgress) => void) => () => void,
  subscribeNodeTests?: (listener: (progress: NodeTestProgress) => void) => () => void
) {
  const listeners = new Set<(value: AppSnapshot) => void>();
  let latest = 0;
  let nodeRequest: string | undefined;
  let nodeList: { revision: number; currentNode: string; nodes: AppSnapshot['nodes'] } | undefined;
  let active = true;
  let timer: number | undefined;
  let change = 0;
  let nativeRevision = 0;
  let coveredRevision = 0;
  let externalChange = 0;
  let scope: string | undefined;
  const probes = new Set<string>();
  const inFlight = new Set<PendingSnapshot>();
  let dirty = false;

  function clearRefresh() {
    if (timer !== undefined) clearTimeout(timer);
    timer = undefined;
  }

  // A completed action already includes the new state. Only request another
  // snapshot for changes outside the main window or while reading an old one.
  async function invoke(name: keyof BusinessApi, args: unknown[]) {
    // Keep notice acknowledgement out of the main snapshot token stream so it
    // never bumps latest/snapshotGeneration or drops an in-flight start/repair.
    if (name === 'cancelOperation') {
      probes.delete(args[0] as string);
      if (args[0] === nodeRequest) nodeRequest = undefined;
    }
    if (businessOperations[name] === 'result' || name === 'acknowledgeUserNotice') return call(name, args);
    if (name === 'cancelNodeTests') nodeRequest = undefined;
    const token = ++latest;
    const revision = change;
    const batch = name === 'testAllNodes';
    const request = batch ? nodeRequest : undefined;
    const pending: PendingSnapshot = { source: scope };
    if (!batch) inFlight.add(pending);
    try {
      const previous = nodeList;
      const value = (await (previous ? call(name, args, previous.revision) : call(name, args))) as AppSnapshot;
      if (batch && request !== nodeRequest) return value;
      // Only a response to this exact list may omit its rows. Never resolve
      // an older call against a newer subscription or a partially tested list.
      if (previous && value?.nodesRevision === previous.revision) {
        value.nodes =
          value.currentNode === previous.currentNode
            ? previous.nodes
            : previous.nodes.map((node) => {
                const active = node.name === value.currentNode;
                return active === !!node.active ? node : { ...node, active };
              });
      }
      const nextScope = value?.status === 'running' && value.nodes?.length ? measurementScope(value) : undefined;
      if (pending.readings && nextScope && nextScope === pending.source)
        Object.assign(value, measurementPatch(value, pending.readings));
      // A concurrent favorite or selection owns the full snapshot. The node
      // hook merges the finished batch into the current view; do the same for
      // any outstanding replies that could still replace it.
      if (batch && request && token !== latest && nextScope && nextScope === pending.source && nextScope === scope) {
        if (inFlight.size) {
          const done = completedMeasurements(value.nodes);
          for (const other of inFlight) if (other.source === nextScope) other.readings = done;
        }
        return value;
      }
      if (value && typeof value === 'object' && 'traffic' in value && token === latest && active) {
        // Superseded calls cannot publish again. A stalled one must not block
        // changes after a successful retry; late writes still request a refresh.
        if (!batch) inFlight.clear();
        scope = nextScope;
        nodeList = value.nodesRevision
          ? { revision: value.nodesRevision, currentNode: value.currentNode, nodes: value.nodes }
          : undefined;
        coveredRevision = value.changeRevision ?? 0;
        if (
          nativeRevision <= coveredRevision &&
          externalChange <= revision &&
          (revision === change || name !== 'getSnapshot')
        ) {
          dirty = false;
          clearRefresh();
        }
        listeners.forEach((listener) => listener(value));
      }
      // Any write settling out of order may have mutated backend state after a
      // newer reply won; refresh once in-flight calls drain. Explicitly
      // canceled node-test batches clear nodeRequest and need no extra read.
      if (token !== latest && name !== 'getSnapshot') {
        externalChange = ++change;
        dirty = true;
      }
      return value;
    } finally {
      inFlight.delete(pending);
      if (dirty && !inFlight.size) scheduleRefresh();
    }
  }

  function scheduleRefresh(delay = 80) {
    if (!active || document.hidden || !listeners.size || inFlight.size) return;
    clearRefresh();
    timer = window.setTimeout(async () => {
      timer = undefined;
      if (!active || document.hidden || !listeners.size || inFlight.size) return;
      dirty = false;
      try {
        await invoke('getSnapshot', []);
      } catch {
        if (delay !== 4000) scheduleRefresh(4000);
      }
    }, delay);
  }
  function changed(delay?: number) {
    change++;
    dirty = true;
    scheduleRefresh(delay);
  }
  const onVisibilityChange = () => {
    if (document.hidden) clearRefresh();
    else changed(150);
  };
  const unsubscribe = subscribe?.((revision) => {
    // Zero marks an external tray or power change outside the service counter.
    if (revision === 0) externalChange = change + 1;
    if (revision) {
      if (revision <= coveredRevision) return;
      nativeRevision = Math.max(nativeRevision, revision);
    }
    changed();
  });
  document.addEventListener('visibilitychange', onVisibilityChange);
  dispose.push(() => {
    active = false;
    scope = undefined;
    probes.clear();
    inFlight.clear();
    nodeList = undefined;
    unsubscribe?.();
    document.removeEventListener('visibilitychange', onVisibilityChange);
    clearRefresh();
    listeners.clear();
  });
  const api = Object.fromEntries(
    (Object.keys(businessOperations) as (keyof BusinessApi)[]).map((name) => [
      name,
      (...args: unknown[]) => invoke(name, args)
    ])
  ) as BusinessApi;
  // A snapshot may already be in transit when a single probe finishes.
  // Carry just that reading into those replies, never into a later read.
  api.testNode = async (name, request) => {
    const source = scope;
    const id = request?.requestId;
    if (id) probes.add(id);
    try {
      const result = (await call('testNode', request ? [name, request] : [name])) as NodeDelayResult;
      if (active && source && source === scope && result.name === name && (!id || probes.has(id))) {
        for (const pending of inFlight) {
          if (pending.source !== source) continue;
          pending.readings ??= new Map();
          pending.readings.set(name, result);
        }
      }
      return result;
    } finally {
      if (id) probes.delete(id);
    }
  };
  // Keep the callback in this window. Only the operation ID crosses the bridge.
  api.testAllNodes = async (request, onProgress) => {
    nodeRequest = request?.requestId;
    const unsubscribeProgress =
      request &&
      onProgress &&
      subscribeNodeTests?.((event) => {
        if (active && !document.hidden && nodeRequest === request.requestId && event.requestId === nodeRequest)
          onProgress(event.changes);
      });
    try {
      return (await invoke('testAllNodes', request ? [request] : [])) as AppSnapshot;
    } finally {
      if (nodeRequest === request?.requestId) nodeRequest = undefined;
      unsubscribeProgress?.();
    }
  };
  api.testAllConnectivity = async (request, onProgress) => {
    const unsubscribeProgress =
      request &&
      onProgress &&
      subscribeProbe?.((event) => {
        if (active && event.requestId === request.requestId) onProgress(event.result);
      });
    try {
      return (await invoke('testAllConnectivity', request ? [request] : [])) as ConnectivityResult[];
    } finally {
      unsubscribeProgress?.();
    }
  };
  return Object.assign(api, {
    onSnapshotUpdated(listener: (value: AppSnapshot) => void) {
      listeners.add(listener);
      if (dirty) scheduleRefresh();
      return () => {
        listeners.delete(listener);
        if (!listeners.size) clearRefresh();
      };
    }
  });
}
