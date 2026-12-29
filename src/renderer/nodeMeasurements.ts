import type { AppSnapshot, ProxyNode } from '../shared/ipc';
import { getEffectiveSubscriptionSourceKey } from '../shared/subscription';

export type Measurement = Pick<ProxyNode, 'testState' | 'delay' | 'unstable'>;

export function nodeScope(s: AppSnapshot) {
  return JSON.stringify([
    s.status,
    s.activeSubscriptionId,
    getEffectiveSubscriptionSourceKey(s),
    s.testEpoch ?? `revision:${s.subscriptionRevision}`,
    s.network?.mixedPort,
    s.features.tunEnabled,
    s.features.allowLan,
    s.features.ipv6Enabled,
    s.features.dnsEnhanced,
    s.features.dnsSystemFallback,
    s.features.snifferEnabled
  ]);
}

export function measurementScope(s: AppSnapshot) {
  return JSON.stringify([nodeScope(s), s.features.delayTestTarget, s.features.delayTestTimeoutMs]);
}

// An unavailable catalog can replace the displayed node without changing the route.
export function testRouteScope(s: AppSnapshot) {
  return s.testEpoch === undefined ? routeScope(s) : (s.routeEpoch ?? 0);
}

export function routeScope(s: AppSnapshot) {
  return JSON.stringify([
    s.routeEpoch ?? 0,
    s.currentNode,
    s.mode,
    s.strategy,
    s.ruleProfile,
    s.userRules,
    s.features.systemProxyEnabled,
    s.features.adBlockEnabled ?? true,
    s.features.strictRouteEnabled,
    s.features.aiExit,
    s.features.aiNode
  ]);
}

export function completedMeasurements(nodes: ProxyNode[], targets?: ReadonlySet<string>) {
  const done = new Map<string, Measurement>();
  for (const node of nodes) {
    if ((!targets || targets.has(node.name)) && (node.testState === 'tested' || node.testState === 'failed'))
      done.set(node.name, node);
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
