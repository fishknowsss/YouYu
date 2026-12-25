import type { AppSnapshot, ProxyNode } from '../shared/ipc';
import { getEffectiveSubscriptionSourceKey } from '../shared/subscription';

export type Measurement = Pick<ProxyNode, 'testState' | 'delay' | 'unstable'>;

export function measurementScope(s: AppSnapshot) {
  return JSON.stringify([
    s.status,
    s.activeSubscriptionId,
    getEffectiveSubscriptionSourceKey(s),
    s.subscriptionRevision,
    s.network?.mixedPort,
    s.features.delayTestTarget,
    s.features.delayTestTimeoutMs
  ]);
}

export function completedMeasurements(nodes: ProxyNode[]) {
  const done = new Map<string, Measurement>();
  for (const node of nodes) {
    if (node.testState === 'tested' || node.testState === 'failed') done.set(node.name, node);
  }
  return done;
}

export function measurementPatch(s: AppSnapshot, results: Map<string, Measurement>) {
  let nodes: ProxyNode[] | undefined;
  let measured: Measurement | undefined;
  for (let i = 0; i < s.nodes.length; i++) {
    const node = s.nodes[i];
    const result = results.get(node.name);
    if (!result) continue;
    if (node.name === s.currentNode) measured = result;
    if (
      result.testState === node.testState &&
      result.delay === node.delay &&
      Boolean(result.unstable) === Boolean(node.unstable)
    )
      continue;
    nodes ??= s.nodes.slice();
    nodes[i] = { ...node, testState: result.testState, delay: result.delay, unstable: result.unstable };
  }
  const patch: Partial<AppSnapshot> = {};
  if (nodes) patch.nodes = nodes;
  if (measured && s.nodeHealth.nodeName === s.currentNode) {
    patch.nodeHealth = {
      ...s.nodeHealth,
      delay: measured.delay,
      delayUnstable: measured.delay ? Boolean(measured.unstable) || undefined : undefined,
      delayStatus: measured.delay ? 'measured' : 'failed',
      delayCheckedAt: new Date().toISOString()
    };
  }
  if (nodes || patch.nodeHealth) return patch;
}
