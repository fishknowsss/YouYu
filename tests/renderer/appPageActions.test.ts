import { describe, expect, it, vi } from 'vitest';
import { createPageActions } from '../../src/renderer/appPageActions';

type Page = 'home' | 'nodes';
type Mode = 'easy' | 'advanced';

function createHarness() {
  const setPage = vi.fn<(page: Page) => void>();
  const setUsageMode = vi.fn<(mode: Mode) => void>();
  const actions = createPageActions<Page, Mode>({
    homePage: 'home',
    nodesPage: 'nodes',
    easyMode: 'easy',
    advancedMode: 'advanced',
    setPage,
    setUsageMode
  });
  return { actions, setPage, setUsageMode };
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

  it('preserves page navigation to nodes', () => {
    const { actions, setPage } = createHarness();

    actions.openNodes();

    expect(setPage).toHaveBeenCalledWith('nodes');
  });
});
