import { describe, expect, it, vi } from 'vitest';
import { emptyActionMessage, type ActionMessage } from '../../src/renderer/actionMessages';
import { createPageActions } from '../../src/renderer/appPageActions';

type Page = 'home' | 'nodes';
type Mode = 'easy' | 'advanced';

function createHarness() {
  const setPage = vi.fn<(page: Page) => void>();
  const setUsageMode = vi.fn<(mode: Mode) => void>();
  const setMessage = vi.fn<(message: ActionMessage) => void>();
  const setCloudPanelOpen = vi.fn<(open: boolean) => void>();
  const actions = createPageActions<Page, Mode>({
    homePage: 'home',
    nodesPage: 'nodes',
    easyMode: 'easy',
    advancedMode: 'advanced',
    setPage,
    setUsageMode,
    setMessage,
    setCloudPanelOpen
  });
  return { actions, setPage, setUsageMode, setMessage, setCloudPanelOpen };
}

describe('createPageActions', () => {
  it('returns to home when switching to easy mode and keeps advanced mode on the current page', () => {
    const { actions, setPage, setUsageMode } = createHarness();

    actions.changeUsageMode('advanced');
    actions.changeUsageMode('easy');

    expect(setUsageMode.mock.calls).toEqual([['advanced'], ['easy']]);
    expect(setPage).toHaveBeenCalledTimes(1);
    expect(setPage).toHaveBeenCalledWith('home');
  });

  it('unlocks advanced mode only on the seventh click and resets the counter after an explicit mode change', () => {
    const { actions, setUsageMode } = createHarness();

    for (let index = 0; index < 6; index += 1) actions.handleAdvancedUnlockClick();
    expect(setUsageMode).not.toHaveBeenCalled();
    actions.handleAdvancedUnlockClick();
    expect(setUsageMode).toHaveBeenLastCalledWith('advanced');

    actions.changeUsageMode('easy');
    setUsageMode.mockClear();
    actions.handleAdvancedUnlockClick();
    expect(setUsageMode).not.toHaveBeenCalled();
  });

  it('preserves page navigation and registration switch side-effect ordering', () => {
    const events: string[] = [];
    const { actions, setPage, setMessage, setCloudPanelOpen } = createHarness();

    actions.openNodes();
    actions.openCloudPanel(() => events.push('focus'));
    actions.closeCloudPanel();

    expect(setPage).toHaveBeenCalledWith('nodes');
    expect(setMessage).toHaveBeenCalledWith(emptyActionMessage);
    expect(setCloudPanelOpen.mock.calls).toEqual([[true], [false]]);
    expect(events).toEqual(['focus']);
  });
});
