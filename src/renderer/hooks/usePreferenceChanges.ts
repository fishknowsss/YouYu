import { useCallback, useRef, useState } from 'react';
import type { AppSettingsInput, AppSnapshot, MihomoMode } from '../../shared/ipc';
import { emptyActionMessage, type ActionMessage } from '../actionMessages';
import type { OperationRunner } from '../appOperationRunner';
import type { AppSnapshotStore } from '../appSnapshotStore';

export type Preferences = Omit<AppSettingsInput, 'subscriptionUrl' | 'strategy' | 'selectedNode'> & {
  openAtLogin?: boolean;
};
type Sink = (message: ActionMessage) => void;
type Edit = { field: keyof Preferences; input: Preferences };

function pendingPreferences(edits: Edit[]) {
  if (!edits.length) return;
  const pending: Preferences = {};
  for (const { field, input } of edits) {
    Object.assign(pending, input);
    if (field === 'aiExit') pending.aiNode = input.aiNode;
  }
  return pending;
}

export function usePreferenceChanges(
  runner: OperationRunner<AppSnapshot, NonNullable<Window['youyu']>>,
  store: AppSnapshotStore<AppSnapshot>,
  settingsMessage: Sink,
  homeMessage: Sink
) {
  const queue = useRef<Edit[]>([]);
  const [pending, setPending] = useState<Preferences>();

  const enqueue = useCallback(
    async (input: Preferences) => {
      const edits = queue.current;
      const field = input.aiExit !== undefined ? 'aiExit' : (Object.keys(input)[0] as keyof Preferences);
      // Keep the in-flight write. Only the last unstarted choice for each control matters.
      const replaced = edits.findIndex((edit, i) => i > 0 && edit.field === field);
      if (replaced > 0) edits.splice(replaced, 1);
      edits.push({ field, input });
      setPending(pendingPreferences(edits));
      (field === 'mode' ? homeMessage : settingsMessage)(emptyActionMessage);
      if (edits.length > 1) return;

      while (edits.length && store.isMounted()) {
        const edit = edits[0];
        const { openAtLogin, mode, ...settings } = edit.input;
        const sink = mode ? homeMessage : settingsMessage;
        await runner.run(
          (api, request) => {
            if (mode) return api.setMode(mode);
            if (openAtLogin !== undefined) return api.setOpenAtLogin(openAtLogin);
            return api.saveSettings(settings, 'advanced-save', request);
          },
          '',
          {
            kind: mode ? 'switch-mode' : 'apply-preference',
            timeoutLabel: mode ? '切换模式' : openAtLogin !== undefined ? '开机自启' : '应用设置',
            cancellable: !mode && openAtLogin === undefined,
            clearMessage: false,
            messageSink: (message) => {
              if (message.text && !edits.some((next) => next !== edit && next.field === edit.field)) sink(message);
            }
          }
        );
        edits.shift();
        if (!store.isMounted()) break;
        setPending(pendingPreferences(edits));
      }
    },
    [runner, store, settingsMessage, homeMessage]
  );

  const saveSettings = useCallback(
    (input: AppSettingsInput) => {
      const count = Object.keys(input).length;
      const aiChoice = count === 2 && input.aiExit !== undefined && input.aiNode !== undefined;
      if (
        input.subscriptionUrl !== undefined ||
        input.strategy !== undefined ||
        input.selectedNode !== undefined ||
        (count !== 1 && !aiChoice)
      ) {
        const replace = !!input.subscriptionUrl && store.getSnapshot().status === 'running';
        void runner.run((api, request) => api.saveSettings(input, 'advanced-save', request), '', {
          kind: replace ? 'save-subscription' : 'save-settings',
          workingMessage: replace ? '保存订阅中' : '应用中',
          timeoutLabel: '应用设置',
          messageSink: settingsMessage,
          cancellable: true
        });
        return;
      }
      void enqueue(input);
    },
    [enqueue, runner, settingsMessage, store]
  );
  const setOpenAtLogin = useCallback((openAtLogin: boolean) => void enqueue({ openAtLogin }), [enqueue]);
  const setMode = useCallback((mode: MihomoMode) => void enqueue({ mode }), [enqueue]);
  return { pending, saveSettings, setOpenAtLogin, setMode };
}
