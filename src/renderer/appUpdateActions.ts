import type { ActionMessage, OperationKind } from './actionMessages';

type UpdateApi<Snapshot> = {
  checkForUpdates: () => Promise<Snapshot>;
  installUpdate: () => Promise<Snapshot>;
};

type UpdateActionOptions = {
  kind: OperationKind;
  workingMessage: string;
  timeoutLabel: string;
  repairable?: boolean;
  messageSink?: (value: ActionMessage) => void;
};

type UpdateActionsDependencies<Api, Snapshot> = {
  run: (action: (api: Api) => Promise<Snapshot>, doneMessage: string, options: UpdateActionOptions) => Promise<boolean>;
  setSettingsMessage: (value: ActionMessage) => void;
};

export function createUpdateActions<Api extends UpdateApi<Snapshot>, Snapshot>(
  dependencies: UpdateActionsDependencies<Api, Snapshot>
) {
  const handleInstallUpdate = (messageSink?: (value: ActionMessage) => void) =>
    void dependencies.run((api) => api.installUpdate(), '', {
      kind: 'update-install',
      workingMessage: '确认新版中',
      timeoutLabel: '安装更新',
      repairable: false,
      messageSink
    });

  return {
    setSettingsMessage: dependencies.setSettingsMessage,
    checkForUpdates: () =>
      void dependencies.run((api) => api.checkForUpdates(), '', {
        kind: 'update-check',
        workingMessage: '检查中',
        timeoutLabel: '检查更新',
        repairable: false,
        messageSink: dependencies.setSettingsMessage
      }),
    installUpdate: () => handleInstallUpdate(),
    installSettingsUpdate: () => handleInstallUpdate(dependencies.setSettingsMessage)
  };
}
