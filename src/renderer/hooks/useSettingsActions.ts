import { useCallback, useRef } from 'react';
import type { Dispatch, SetStateAction } from 'react';
import type { AppSettingsInput, AppSnapshot, SubscriptionProfileInput } from '../../shared/ipc';
import { hasActiveSubscriptionSource } from '../../shared/subscription';
import {
  createErrorMessage,
  createSuccessMessage,
  toActionMessageFromError,
  type ActionMessage,
  type OperationKind
} from '../actionMessages';
import { ActionTimeoutError } from '../appActions';
import type { OperationRunner } from '../appOperationRunner';
import type { AppSnapshotStore } from '../appSnapshotStore';
import { setThemePreference } from '../desktop/appearance';

type AppApi = NonNullable<Window['youyu']>;

export function useSettingsActions({
  snapshotStore,
  commitSnapshot,
  operationRunner,
  operationKind,
  setOperationKind,
  setBusyLabel,
  setSettingsMessage,
  openSubscription
}: {
  snapshotStore: AppSnapshotStore<AppSnapshot>;
  commitSnapshot: (next: AppSnapshot, expectedGeneration?: number) => boolean;
  operationRunner: OperationRunner<AppSnapshot, AppApi>;
  operationKind: OperationKind | undefined;
  setOperationKind: Dispatch<SetStateAction<OperationKind | undefined>>;
  setBusyLabel: Dispatch<SetStateAction<string>>;
  setSettingsMessage: Dispatch<SetStateAction<ActionMessage>>;
  openSubscription: (kind?: 'url' | 'manual') => void;
}) {
  const runAction = operationRunner.run;
  const themePreview = useRef(0);

  const removeSettingsUserRule = useCallback(
    async (id: string): Promise<boolean> => {
      const api = window.youyu;
      if (!api?.removeUserRule) {
        setSettingsMessage(createErrorMessage('核心接口未加载'));
        return false;
      }
      const generation = snapshotStore.getGeneration();
      try {
        const next = await api.removeUserRule(id);
        if (snapshotStore.isMounted() && (snapshotStore.isCurrent(next) || commitSnapshot(next, generation))) {
          setSettingsMessage(createSuccessMessage('已删除规则'));
        }
        return true;
      } catch (error) {
        if (snapshotStore.isMounted()) setSettingsMessage(toActionMessageFromError(error));
        return false;
      }
    },
    [commitSnapshot, setSettingsMessage, snapshotStore]
  );

  const exportDiagnostics = useCallback(async () => {
    await operationRunner.runTask((api) => api.exportDiagnostics(), {
      kind: 'export-diagnostics',
      workingMessage: '导出中',
      timeoutLabel: '导出',
      messageSink: setSettingsMessage,
      onSuccess: (result) => (!result.canceled ? createSuccessMessage('已导出') : undefined),
      onError: (error) =>
        error instanceof ActionTimeoutError ? toActionMessageFromError(error) : createErrorMessage('导出失败')
    });
  }, [operationRunner, setSettingsMessage]);

  const updateSubscription = useCallback(() => {
    const current = snapshotStore.getSnapshot();
    if (!hasActiveSubscriptionSource(current)) return openSubscription();
    const connect = current.status !== 'running';
    void runAction(
      (api, request) => (connect ? api.updateSubscription(request, 'start') : api.updateSubscription(request)),
      '已更新',
      {
        kind: connect ? 'start' : 'update-subscription',
        workingMessage: connect ? '启动中' : '更新中',
        timeoutLabel: '更新',
        cancellable: true
      }
    );
  }, [openSubscription, runAction, snapshotStore]);

  const cancelSubscription = useCallback(() => {
    if (operationRunner.cancelCurrent(operationKind)) {
      setOperationKind('cancel-operation');
      setBusyLabel('取消中');
    }
  }, [operationKind, operationRunner, setBusyLabel, setOperationKind]);

  const settingsRepair = useCallback(
    () =>
      void runAction((api, request) => api.repair(request), '已修复', {
        kind: 'repair',
        workingMessage: '修复中',
        timeoutLabel: '修复',
        messageSink: setSettingsMessage,
        cancellable: true
      }),
    [runAction, setSettingsMessage]
  );

  const saveSettings = useCallback(
    (settings: AppSettingsInput) => {
      const replace = !!settings.subscriptionUrl && snapshotStore.getSnapshot().status === 'running';
      const preview = settings.themePreference ? ++themePreview.current : undefined;
      const saved = runAction((api, request) => api.saveSettings(settings, 'advanced-save', request), '已保存', {
        kind: replace ? 'save-subscription' : 'save-settings',
        workingMessage: replace ? '保存订阅中' : '保存中',
        timeoutLabel: '保存',
        messageSink: setSettingsMessage,
        cancellable: true
      });
      if (preview !== undefined)
        void saved.then((ok) => {
          if (!ok && snapshotStore.isMounted() && themePreview.current === preview)
            setThemePreference(snapshotStore.getSnapshot().features.themePreference ?? 'system');
        });
    },
    [runAction, setSettingsMessage, snapshotStore]
  );

  const resetSettings = useCallback(
    () =>
      void runAction((api, request) => api.resetSettings(request), '已恢复推荐默认设置', {
        kind: 'reset-settings',
        workingMessage: '恢复中',
        timeoutLabel: '恢复默认设置',
        messageSink: setSettingsMessage,
        cancellable: true
      }),
    [runAction, setSettingsMessage]
  );

  const setOpenAtLogin = useCallback(
    (enabled: boolean) =>
      void runAction((api) => api.setOpenAtLogin(enabled), '已保存', {
        kind: 'save-settings',
        workingMessage: '保存中',
        timeoutLabel: '开机自启',
        messageSink: setSettingsMessage
      }),
    [runAction, setSettingsMessage]
  );

  const saveSubscriptionProfile = useCallback(
    (input: SubscriptionProfileInput) => {
      const replace = input.kind === 'url' && snapshotStore.getSnapshot().status === 'running';
      const urlSave = input.kind === 'url';
      return runAction((api, request) => api.saveSubscriptionProfile(input, request), '已保存', {
        kind: urlSave ? 'save-subscription' : 'save-settings',
        workingMessage: replace ? '保存订阅中' : '保存中',
        timeoutLabel: '保存订阅',
        messageSink: setSettingsMessage,
        cancellable: true
      });
    },
    [runAction, setSettingsMessage, snapshotStore]
  );

  const selectSubscriptionProfile = useCallback(
    (id: string) =>
      void runAction((api, request) => api.selectSubscriptionProfile(id, request), '已切换', {
        kind: 'switch-subscription',
        workingMessage: '切换中',
        timeoutLabel: '切换订阅',
        messageSink: setSettingsMessage,
        cancellable: true
      }),
    [runAction, setSettingsMessage]
  );

  const deleteSubscriptionProfile = useCallback(
    (id: string) =>
      void runAction((api) => api.deleteSubscriptionProfile(id), '已删除', {
        kind: 'delete-subscription',
        workingMessage: '删除中',
        timeoutLabel: '删除订阅',
        messageSink: setSettingsMessage
      }),
    [runAction, setSettingsMessage]
  );

  return {
    removeSettingsUserRule,
    exportDiagnostics,
    updateSubscription,
    cancelSubscription,
    settingsRepair,
    saveSettings,
    resetSettings,
    setOpenAtLogin,
    saveSubscriptionProfile,
    selectSubscriptionProfile,
    deleteSubscriptionProfile
  };
}
