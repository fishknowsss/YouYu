import { setDesktopUsageMode } from './desktop/shell';

type PageActionDependencies<Page, UsageMode> = {
  homePage: Page;
  nodesPage: Page;
  easyMode: UsageMode;
  advancedMode: UsageMode;
  setPage: (page: Page) => void;
  setUsageMode: (mode: UsageMode) => void;
};

export function createPageActions<Page, UsageMode>(dependencies: PageActionDependencies<Page, UsageMode>) {
  let advancedUnlockClicks = 0;

  function changeUsageMode(next: UsageMode, destination?: Page): void {
    advancedUnlockClicks = 0;
    setDesktopUsageMode(next, () => {
      dependencies.setUsageMode(next);
      if (next === dependencies.easyMode) dependencies.setPage(dependencies.homePage);
      else if (destination !== undefined) dependencies.setPage(destination);
    });
  }

  return {
    changeUsageMode,
    handleAdvancedUnlockClick() {
      advancedUnlockClicks += 1;
      if (advancedUnlockClicks >= 7) changeUsageMode(dependencies.advancedMode);
    },
    openNodes: () => dependencies.setPage(dependencies.nodesPage)
  };
}
