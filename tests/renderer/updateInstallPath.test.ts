import { describe, expect, it, vi } from 'vitest';
import { createUpdateActions } from '../../src/renderer/appUpdateActions';

describe('update install entry points', () => {
  it.each(['installUpdate', 'installSettingsUpdate'] as const)(
    'shares the async native update operation for %s',
    (method) => {
      const setSettingsMessage = vi.fn();
      const installUpdate = vi.fn(async () => ({ status: 'downloading' }));
      const checkForUpdates = vi.fn();
      const api = { installUpdate, checkForUpdates };
      const run = vi.fn(async (action: (client: typeof api) => Promise<unknown>) => {
        await action(api);
        return true;
      });

      const actions = createUpdateActions<typeof api, unknown>({ run, setSettingsMessage });
      actions[method]();
      expect(installUpdate).toHaveBeenCalledOnce();
      expect(checkForUpdates).not.toHaveBeenCalled();
      expect(run).toHaveBeenCalledWith(
        expect.any(Function),
        '',
        expect.objectContaining({
          kind: 'update-install',
          timeoutLabel: '安装更新',
          messageSink: method === 'installUpdate' ? undefined : setSettingsMessage
        })
      );
    }
  );
});
