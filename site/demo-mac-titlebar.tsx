import { useCallback, useEffect } from 'react';
import type { PageKey, UsageMode } from '../src/renderer/components/AppShell';
import { useRequestedMode } from '../src/renderer/desktop/shell';
import { BrandMark } from '../src/renderer/components/BrandMark';

declare global {
  interface Window {
    __youyuDemoNavigate?: (mode: UsageMode, page?: PageKey) => void;
  }
}

export function DemoMacTitlebar({
  usageMode,
  onModeChange,
  onPageChange
}: {
  usageMode: UsageMode;
  onModeChange: (mode: UsageMode, destination?: PageKey) => void;
  onPageChange: (page: PageKey) => void;
}) {
  const pending = useRequestedMode();
  const advanced = (pending ?? usageMode) === 'advanced';
  const transitionTo = useCallback(
    (mode: UsageMode, page?: PageKey) => {
      if (mode !== usageMode || (pending && mode !== pending)) onModeChange(mode, page);
      else if (page && mode === 'advanced') onPageChange(page);
    },
    [pending, usageMode, onModeChange, onPageChange]
  );
  useEffect(() => {
    window.__youyuDemoNavigate = transitionTo;
    return () => {
      delete window.__youyuDemoNavigate;
    };
  }, [transitionTo]);

  return (
    <header className="mac-titlebar mac-demo-titlebar">
      <span className="mac-demo-lights" aria-hidden="true">
        <i />
        <i />
        <i />
      </span>
      {usageMode === 'advanced' && (
        <span className="mac-titlebar-brand">
          <BrandMark size="sm" />
          <span>YouYu</span>
        </span>
      )}
      <button
        type="button"
        className="mac-mode-button"
        aria-label={advanced ? '切换为简洁视图' : '切换为专业视图'}
        onClick={() => transitionTo(advanced ? 'easy' : 'advanced')}
      >
        <span className={advanced ? 'is-visible' : undefined} aria-hidden="true">
          简洁视图
        </span>
        <span className={!advanced ? 'is-visible' : undefined} aria-hidden="true">
          专业视图
        </span>
      </button>
    </header>
  );
}
