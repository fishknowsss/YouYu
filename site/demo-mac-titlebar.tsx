import { useCallback, useEffect, useRef } from 'react';
import { flushSync } from 'react-dom';
import type { PageKey, UsageMode } from '../src/renderer/components/AppShell';
import iconUrl from '../docs/assets/youyu-icon.png';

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
  onModeChange: (mode: UsageMode) => void;
  onPageChange: (page: PageKey) => void;
}) {
  const advanced = usageMode === 'advanced';
  const revision = useRef(0);
  const active = useRef<ViewTransition | null>(null);
  const transitionTo = useCallback(
    (nextMode: UsageMode, nextPage?: PageKey) => {
      const request = ++revision.current;
      active.current?.skipTransition();
      const update = () => {
        if (request !== revision.current) return;
        if (nextMode !== usageMode) onModeChange(nextMode);
        if (nextMode === 'advanced' && nextPage) onPageChange(nextPage);
      };
      if (
        nextMode === usageMode ||
        !document.startViewTransition ||
        matchMedia('(prefers-reduced-motion: reduce)').matches
      ) {
        update();
        return;
      }
      const transition = document.startViewTransition(() => flushSync(update));
      active.current = transition;
      void transition.finished.then(() => {
        if (active.current === transition) active.current = null;
      });
    },
    [usageMode, onModeChange, onPageChange]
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
      {advanced && (
        <span className="mac-titlebar-brand">
          <img className="mac-demo-title-icon" src={iconUrl} width={22} height={22} alt="" />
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
