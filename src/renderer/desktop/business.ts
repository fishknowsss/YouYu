import {
  businessOperations,
  type AppSnapshot,
  type BusinessApi,
  type NodeTestProgress,
  type ConnectivityProgress,
  type ConnectivityResult
} from '../../shared/ipc';

export function liveBusiness(
  call: (name: string, args: unknown[], revision?: number) => Promise<unknown>,
  dispose: Array<() => void>,
  subscribe?: (changed: () => void) => () => void,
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
  let inFlight = 0;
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
    if (businessOperations[name] === 'result' || name === 'acknowledgeUserNotice') return call(name, args);
    if (name === 'cancelNodeTests') nodeRequest = undefined;
    const token = ++latest;
    const revision = change;
    inFlight++;
    try {
      const previous = nodeList;
      const value = (await (previous ? call(name, args, previous.revision) : call(name, args))) as AppSnapshot;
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
      if (value && typeof value === 'object' && 'traffic' in value && token === latest && active) {
        nodeList = value.nodesRevision
          ? { revision: value.nodesRevision, currentNode: value.currentNode, nodes: value.nodes }
          : undefined;
        if (revision === change || name !== 'getSnapshot') {
          dirty = false;
          clearRefresh();
        }
        listeners.forEach((listener) => listener(value));
      }
      // Any write settling out of order may have mutated backend state after a
      // newer reply won; refresh once in-flight calls drain. Explicitly
      // canceled node-test batches clear nodeRequest and need no extra read.
      if (token !== latest && name !== 'getSnapshot' && (name !== 'testAllNodes' || nodeRequest)) dirty = true;
      return value;
    } finally {
      inFlight--;
      if (dirty && !inFlight) scheduleRefresh();
    }
  }

  function scheduleRefresh(delay = 80) {
    if (!active || document.hidden || !listeners.size || inFlight) return;
    clearRefresh();
    timer = window.setTimeout(async () => {
      timer = undefined;
      if (!active || document.hidden || !listeners.size || inFlight) return;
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
  const unsubscribe = subscribe?.(() => changed());
  document.addEventListener('visibilitychange', onVisibilityChange);
  dispose.push(() => {
    active = false;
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
