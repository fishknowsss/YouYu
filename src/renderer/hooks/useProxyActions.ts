import { useCallback, useRef, useState } from 'react';
import type { Dispatch, SetStateAction } from 'react';
import type { AppSnapshot, MihomoMode, StrategyKey, UserRuleInput } from '../../shared/ipc';
import { hasActiveSubscriptionSource } from '../../shared/subscription';
import {
  createErrorMessage,
  createNoticeMessage,
  createSuccessMessage,
  emptyActionMessage,
  toActionMessageFromError,
  type ActionMessage
} from '../actionMessages';
import { withTimeout } from '../appActions';
import type { OperationRunner } from '../appOperationRunner';
import type { AppSnapshotStore } from '../appSnapshotStore';
import { useNodeTests } from './useNodeTests';

type AppApi = NonNullable<Window['youyu']>;

export function useProxyActions({
  snapshot,
  snapshotStore,
  commitSnapshot,
  operationRunner,
  timeoutMs,
  setMessage,
  openSubscription
}: {
  snapshot: AppSnapshot;
  snapshotStore: AppSnapshotStore<AppSnapshot>;
  commitSnapshot: (next: AppSnapshot, expectedGeneration?: number) => boolean;
  operationRunner: OperationRunner<AppSnapshot, AppApi>;
  timeoutMs: number;
  setMessage: Dispatch<SetStateAction<ActionMessage>>;
  openSubscription: (kind?: 'url' | 'manual') => void;
}) {
  const [switchingNode, setSwitchingNode] = useState('');
  const switchingTaskRef = useRef<{ finish: () => void } | undefined>(undefined);
  const runAction = operationRunner.run;

  const { testNode, testAllNodes, cancelNodeTests, testingAllNodes, nodes } = useNodeTests(
    snapshot,
    snapshotStore,
    setMessage
  );

  const quickStart = useCallback(
    async (subscriptionUrl: string) => {
      if (!snapshotStore.isMounted()) return;
      const snap = snapshotStore.getSnapshot();
      const current = snap.subscriptionUrl.trim();
      const next = subscriptionUrl.trim() || current;
      if (!next && !hasActiveSubscriptionSource(snap)) {
        openSubscription();
        return;
      }
      await runAction(
        (api, request) =>
          api.saveSettings(
            {
              ...(next === current || !next ? {} : { subscriptionUrl: next })
            },
            'easy-start',
            request
          ),
        '已启动',
        {
          kind: 'start',
          workingMessage: '启动中',
          timeoutLabel: '启动',
          cancellable: true
        }
      );
    },
    [openSubscription, runAction, snapshotStore]
  );

  const selectNode = useCallback(
    async (name: string) => {
      const api = window.youyu;
      if (!api) {
        setMessage(createErrorMessage('核心接口未加载'));
        return;
      }
      if (switchingTaskRef.current || operationRunner.isBusy()) return;

      const task = operationRunner.beginSubordinateTask();
      if (!task) return;

      const generation = snapshotStore.getGeneration();
      const accept = (next: AppSnapshot) =>
        task.isCurrent() && (snapshotStore.isCurrent(next) || commitSnapshot(next, generation));
      switchingTaskRef.current = task;
      setSwitchingNode(name);
      setMessage(emptyActionMessage);
      try {
        const next = await withTimeout(api.selectNode(name), timeoutMs, '切换节点', undefined, task.signal);
        if (!accept(next)) return;
        const activeNode = next.nodes.find((node) => node.active)?.name || next.currentNode;
        const selected = activeNode === name || next.currentNode === name;
        setMessage(
          selected
            ? createSuccessMessage('已切换')
            : activeNode
              ? createSuccessMessage(`已切至${activeNode}`)
              : createErrorMessage('切换失败')
        );
      } catch (error) {
        if (
          !snapshotStore.isMounted() ||
          task.signal.aborted ||
          !task.isCurrent() ||
          generation !== snapshotStore.getGeneration()
        )
          return;
        const next = await task.recover(api);
        if (!task.isCurrent() || (next ? !accept(next) : generation !== snapshotStore.getGeneration())) return;
        setMessage(toActionMessageFromError(error));
      } finally {
        task.finish();
        if (switchingTaskRef.current === task) {
          switchingTaskRef.current = undefined;
          if (snapshotStore.isMounted()) setSwitchingNode('');
        }
      }
    },
    [commitSnapshot, operationRunner, setMessage, snapshotStore, timeoutMs]
  );

  const toggleFavoriteNode = useCallback(
    async (name: string) => {
      const api = window.youyu;
      if (!api?.toggleFavoriteNode) return;
      const generation = snapshotStore.getGeneration();
      try {
        commitSnapshot(await api.toggleFavoriteNode(name), generation);
      } catch (error) {
        if (snapshotStore.isMounted() && snapshotStore.getGeneration() === generation)
          setMessage(toActionMessageFromError(error));
      }
    },
    [commitSnapshot, setMessage, snapshotStore]
  );

  const addUserRule = useCallback(
    async (input: UserRuleInput): Promise<boolean> => {
      const api = window.youyu;
      if (!api?.addUserRule) return false;
      const generation = snapshotStore.getGeneration();
      commitSnapshot(await api.addUserRule(input), generation);
      return true;
    },
    [commitSnapshot, snapshotStore]
  );

  const removeUserRule = useCallback(
    async (id: string): Promise<boolean> => {
      const api = window.youyu;
      if (!api?.removeUserRule) return false;
      const generation = snapshotStore.getGeneration();
      commitSnapshot(await api.removeUserRule(id), generation);
      return true;
    },
    [commitSnapshot, snapshotStore]
  );

  const start = useCallback(() => {
    if (!hasActiveSubscriptionSource(snapshotStore.getSnapshot())) return openSubscription();
    void runAction((api, request) => api.start(request), '已启动', {
      kind: 'start',
      workingMessage: '启动中',
      timeoutLabel: '启动',
      cancellable: true
    });
  }, [openSubscription, runAction, snapshotStore]);

  const stop = useCallback(
    () =>
      void runAction((api) => api.stop(), '已停止', {
        kind: 'stop',
        workingMessage: '停止中',
        timeoutLabel: '停止'
      }),
    [runAction]
  );

  const repair = useCallback(
    () =>
      void runAction((api, request) => api.repair(request), '已修复', {
        kind: 'repair',
        workingMessage: '修复中',
        timeoutLabel: '修复',
        cancellable: true
      }),
    [runAction]
  );

  const setMode = useCallback(
    (mode: MihomoMode) => void runAction((api) => api.setMode(mode), '模式已切换', { kind: 'switch-mode' }),
    [runAction]
  );

  const selectStrategy = useCallback(
    (strategy: StrategyKey) =>
      void (strategy === 'auto'
        ? runAction(
            (api, request) => api.selectBestAutoNode(request),
            (next) =>
              next.nodeSelectionNotice?.message
                ? createNoticeMessage(next.nodeSelectionNotice.message)
                : createSuccessMessage('已切换'),
            {
              kind: 'switch-strategy',
              workingMessage: '选择中',
              timeoutLabel: '切换',
              cancellable: true
            }
          )
        : runAction((api) => api.selectStrategy(strategy), '已切换', { kind: 'switch-strategy' })),
    [runAction]
  );

  return {
    nodes,
    testingAllNodes,
    switchingNode,
    quickStart,
    start,
    stop,
    repair,
    setMode,
    selectStrategy,
    selectNode,
    toggleFavoriteNode,
    addUserRule,
    removeUserRule,
    testNode,
    testAllNodes,
    cancelNodeTests
  };
}
