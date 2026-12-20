import { useCallback, useEffect, useRef } from 'react';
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
  const modeRef = useRef<UsageMode>(usageMode);
  const tokenRef = useRef(0);
  const timersRef = useRef<number[]>([]);

  useEffect(() => {
    modeRef.current = usageMode;
  }, [usageMode]);

  const clearTimers = useCallback(() => {
    timersRef.current.forEach((id) => window.clearTimeout(id));
    timersRef.current = [];
  }, []);

  const transitionTo = useCallback(
    (nextMode: UsageMode, nextPage?: PageKey) => {
      const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
      const rootEl = document.documentElement;
      const currentMode = modeRef.current;

      // A second click may reverse a change before React commits the new mode.
      if (nextMode === currentMode) {
        if (rootEl.dataset.demoTransition === 'out') {
          ++tokenRef.current;
          clearTimers();
          delete rootEl.dataset.demoTransition;
        }
        if (nextMode === 'advanced' && nextPage) {
          onPageChange(nextPage);
        }
        return;
      }

      const token = ++tokenRef.current;
      clearTimers();

      if (reduced) {
        delete rootEl.dataset.demoTransition;
        modeRef.current = nextMode;
        rootEl.dataset.youyuMode = nextMode;
        onModeChange(nextMode);
        if (nextMode === 'advanced' && nextPage) onPageChange(nextPage);
        return;
      }

      rootEl.dataset.demoTransition = 'out';

      timersRef.current.push(
        window.setTimeout(() => {
          if (token !== tokenRef.current) return;
          modeRef.current = nextMode;
          rootEl.dataset.youyuMode = nextMode;
          rootEl.dataset.demoTransition = 'morph';
          onModeChange(nextMode);
          if (nextMode === 'advanced' && nextPage) onPageChange(nextPage);

          timersRef.current.push(
            window.setTimeout(() => {
              if (token !== tokenRef.current) return;
              rootEl.dataset.demoTransition = 'in';

              timersRef.current.push(
                window.setTimeout(() => {
                  if (token !== tokenRef.current) return;
                  delete rootEl.dataset.demoTransition;
                }, 200)
              );
            }, 260)
          );
        }, 115)
      );
    },
    [clearTimers, onModeChange, onPageChange]
  );

  useEffect(() => {
    window.__youyuDemoNavigate = transitionTo;
    return () => {
      clearTimers();
      delete window.__youyuDemoNavigate;
    };
  }, [clearTimers, transitionTo]);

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
