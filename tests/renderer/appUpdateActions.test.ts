import { describe, expect, it, vi } from 'vitest';
import type { ActionMessage } from '../../src/renderer/actionMessages';
import { createUpdateActions } from '../../src/renderer/appUpdateActions';

type Snapshot = { status: string };
type Api = {
  checkForUpdates: () => Promise<Snapshot>;
  installUpdate: () => Promise<Snapshot>;
};

describe('createUpdateActions', () => {
  it('keeps check and both install entry points on structured operation kinds', async () => {
    const run = vi.fn(
      async (_action: (api: Api) => Promise<Snapshot>, _doneMessage: string, _options: unknown) => true
    );
    const settingsMessages: ActionMessage[] = [];
    const actions = createUpdateActions<Api, Snapshot>({
      run,
      setSettingsMessage: (message) => settingsMessages.push(message)
    });
    const api: Api = {
      checkForUpdates: vi.fn(async () => ({ status: 'checked' })),
      installUpdate: vi.fn(async () => ({ status: 'downloading' }))
    };

    actions.checkForUpdates();
    actions.installUpdate();
    actions.installSettingsUpdate();

    expect(run).toHaveBeenCalledTimes(3);
    expect(run.mock.calls[0]?.slice(1)).toEqual([
      '',
      {
        kind: 'update-check',
        workingMessage: '检查中',
        timeoutLabel: '检查更新',
        repairable: false,
        messageSink: actions.setSettingsMessage
      }
    ]);
    expect(run.mock.calls[1]?.slice(1)).toEqual([
      '',
      {
        kind: 'update-install',
        workingMessage: '确认新版中',
        timeoutLabel: '安装更新',
        repairable: false,
        messageSink: undefined
      }
    ]);
    expect(run.mock.calls[2]?.slice(1)).toEqual([
      '',
      {
        kind: 'update-install',
        workingMessage: '确认新版中',
        timeoutLabel: '安装更新',
        repairable: false,
        messageSink: actions.setSettingsMessage
      }
    ]);

    await run.mock.calls[0]?.[0](api);
    await run.mock.calls[1]?.[0](api);
    expect(api.checkForUpdates).toHaveBeenCalledTimes(1);
    expect(api.installUpdate).toHaveBeenCalledTimes(1);
    expect(settingsMessages).toEqual([]);
  });
});
