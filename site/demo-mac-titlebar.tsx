import type { UsageMode } from '../src/renderer/components/AppShell';
import iconUrl from '../docs/assets/youyu-icon.png';

export function DemoMacTitlebar({
  usageMode,
  onModeChange
}: {
  usageMode: UsageMode;
  onModeChange: (mode: UsageMode) => void;
}) {
  const advanced = usageMode === 'advanced';

  return (
    <header className="mac-titlebar mac-demo-titlebar">
      <span className="mac-demo-lights" aria-hidden="true">
        <i />
        <i />
        <i />
      </span>
      {advanced && (
        <span className="mac-titlebar-brand">
          <img className="mac-demo-title-icon" src={iconUrl} width={22} height={22} alt="" />
          <span>YouYu</span>
        </span>
      )}
      <button type="button" className="mac-mode-button" onClick={() => onModeChange(advanced ? 'easy' : 'advanced')}>
        <span className={advanced ? 'is-visible' : undefined}>小白模式</span>
        <span className={!advanced ? 'is-visible' : undefined}>专业模式</span>
      </button>
    </header>
  );
}
