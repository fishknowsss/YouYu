import { emptyActionMessage, type ActionMessage } from './actionMessages';
import { setDesktopUsageMode } from './desktop/shell';
type PageActionDependencies<Page, UsageMode> = {
  homePage: Page;
  nodesPage: Page;
  easyMode: UsageMode;
  advancedMode: UsageMode;
  setPage: (page: Page) => void;
  setUsageMode: (mode: UsageMode) => void;
  setMessage: (message: ActionMessage) => void;
  setCloudPanelOpen: (open: boolean) => void;
};

export function createPageActions<Page, UsageMode>(dependencies: PageActionDependencies<Page, UsageMode>) {
  let advancedUnlockClicks = 0;

  function changeUsageMode(next: UsageMode, destination?: Page): void {
    advancedUnlockClicks = 0;
    setDesktopUsageMode(next, () => {
      dependencies.setUsageMode(next);
      if (destination !== undefined) dependencies.setPage(destination);
    });
    if (next === dependencies.easyMode) dependencies.setPage(dependencies.homePage);
  }

  return {
    changeUsageMode,
    handleAdvancedUnlockClick() {
      advancedUnlockClicks += 1;
      if (advancedUnlockClicks >= 7) changeUsageMode(dependencies.advancedMode);
    },
    openNodes: () => dependencies.setPage(dependencies.nodesPage),
    openCloudPanel(beforeOpen?: () => void) {
      dependencies.setMessage(emptyActionMessage);
      beforeOpen?.();
      dependencies.setCloudPanelOpen(true);
    },
    closeCloudPanel: () => dependencies.setCloudPanelOpen(false)
  };
}
