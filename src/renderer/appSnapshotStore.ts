export type AppSnapshotStore<Snapshot> = {
  mount: () => void;
  unmount: () => void;
  isMounted: () => boolean;
  isCurrent: (source: Snapshot) => boolean;
  getSnapshot: () => Snapshot;
  getGeneration: () => number;
  commit: (next: Snapshot, expectedGeneration?: number) => boolean;
  patch: (patch: Partial<Snapshot>) => void;
};

export function createAppSnapshotStore<Snapshot>(
  initialSnapshot: Snapshot,
  onCommit: (snapshot: Snapshot) => void,
  onPatch: (snapshot: Snapshot, patch: Partial<Snapshot>) => void = onCommit,
  reconcile?: (current: Snapshot, next: Snapshot) => Snapshot
): AppSnapshotStore<Snapshot> {
  let snapshot = initialSnapshot;
  let source = initialSnapshot;
  let generation = 0;
  let mounted = false;

  function commit(next: Snapshot, expectedGeneration?: number): boolean {
    if (!mounted) return false;
    if (expectedGeneration !== undefined && generation !== expectedGeneration) return false;
    generation += 1;
    source = next;
    snapshot = reconcile ? reconcile(snapshot, next) : next;
    onCommit(snapshot);
    return true;
  }

  return {
    mount() {
      mounted = true;
    },
    unmount() {
      mounted = false;
    },
    isMounted: () => mounted,
    isCurrent: (next) => mounted && (source === next || snapshot === next),
    getSnapshot: () => snapshot,
    getGeneration: () => generation,
    commit,
    patch(patch) {
      if (!mounted) return;
      const next = { ...snapshot, ...patch };
      snapshot = reconcile ? reconcile(snapshot, next) : next;
      onPatch(snapshot, patch);
    }
  };
}
