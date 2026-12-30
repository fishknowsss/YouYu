import { useLayoutEffect, useSyncExternalStore } from 'react';
import { flushSync } from 'react-dom';
import { BrandMark } from '../components/BrandMark';
import type { UsageMode } from '../components/AppShell';

type DesktopHost = {
  resize(mode: UsageMode, animated: boolean): Promise<boolean>;
  professionalScale: number;
};

let desktop: DesktopHost | undefined;
let generation = 0;
let revealTimer: ReturnType<typeof setTimeout> | undefined;
let requestedMode: UsageMode | undefined;
const modeRevealMs = 160;
const modeFadeMs = 140;
const modeListeners = new Set<() => void>();
const subscribeMode = (listener: () => void) => {
  modeListeners.add(listener);
  return () => {
    modeListeners.delete(listener);
  };
};
const getRequestedMode = () => requestedMode;
const publishMode = (mode: UsageMode | undefined) => {
  requestedMode = mode;
  modeListeners.forEach((listener) => listener());
};
const reducedMotion = () => matchMedia('(prefers-reduced-motion: reduce)').matches;
const nextPaint = () =>
  new Promise<void>((resolve) => {
    const frame = requestAnimationFrame(() => {
      clearTimeout(fallback);
      resolve();
    });
    // AppKit can settle a window while its WebView is hidden or the screen is locked.
    const fallback = setTimeout(() => {
      cancelAnimationFrame(frame);
      resolve();
    }, 42);
  });
async function waitForWindowLayout(token: number) {
  let width = innerWidth;
  let height = innerHeight;
  let consecutive = 0;
  for (let frame = 0; frame < 8 && token === generation; frame++) {
    await nextPaint();
    consecutive = width === innerWidth && height === innerHeight ? consecutive + 1 : 0;
    if (consecutive === 2) return;
    width = innerWidth;
    height = innerHeight;
  }
}
const fitProfessionalLayout = (scale: number) => {
  // The native titlebar stays at its original height when the workspace shrinks.
  const titlebar = 52;
  if (innerWidth <= 0 || innerHeight <= titlebar) return;
  const maxScale = Math.max(1, scale);
  const fitted = Math.min(maxScale, innerWidth / 900, (innerHeight - titlebar) / (600 - titlebar));
  document.documentElement.style.setProperty('--mac-professional-scale', String(fitted));
};

export function installDesktopShell(mode: UsageMode, scale: number, resize: DesktopHost['resize']) {
  desktop = { resize, professionalScale: scale };
  const root = document.documentElement;
  root.classList.add('youyu-desktop');
  root.style.setProperty('--mac-professional-scale', String(scale));
  root.dataset.youyuMode = mode;
  if (mode === 'advanced') fitProfessionalLayout(scale);
  const fit = () => {
    if (root.dataset.youyuMode === 'advanced' && !('youyuResizing' in root.dataset)) {
      fitProfessionalLayout(scale);
    }
  };
  window.addEventListener('resize', fit);
  document.addEventListener('visibilitychange', fit);
}

export function setDesktopUsageMode(mode: unknown, apply: () => void) {
  if (!desktop || (mode !== 'easy' && mode !== 'advanced')) {
    apply();
    return;
  }
  const current = ++generation;
  const root = document.documentElement;
  const { resize, professionalScale } = desktop;
  publishMode(mode);
  if (revealTimer) clearTimeout(revealTimer);
  const active = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  const textFocused = Boolean(active?.matches('input, textarea, select'));
  if (textFocused) active?.blur();
  const reduced = reducedMotion() || document.hidden || (!textFocused && Boolean(active?.matches(':focus-visible')));
  root.dataset.youyuTransition = 'out';
  const commit = () => {
    root.dataset.youyuMode = mode;
    apply();
  };
  // The compact layout fits either frame. Keep the artwork hidden during the
  // spring and give the professional layout its final viewport on first paint.
  if (mode === 'easy') commit();
  void (async () => {
    try {
      if (!reduced) {
        await new Promise<void>((resolve) => setTimeout(resolve, modeFadeMs));
      }
      if (current !== generation) return;
      root.dataset.youyuResizing = '';
      const settled = await resize(mode, !reduced);
      if (!settled || current !== generation) return;
      if (!document.hidden) await waitForWindowLayout(current);
      if (current !== generation) return;
      if (mode === 'advanced') {
        root.dataset.youyuTransition = 'handoff';
        fitProfessionalLayout(professionalScale);
        flushSync(commit);
      }
    } finally {
      if (current === generation) {
        delete root.dataset.youyuResizing;
        publishMode(undefined);
        if (reduced || document.hidden) {
          delete root.dataset.youyuTransition;
        } else {
          root.dataset.youyuTransition = 'in';
          revealTimer = setTimeout(() => {
            if (current === generation) delete root.dataset.youyuTransition;
          }, modeRevealMs);
        }
      }
    }
  })();
}

export function DesktopTitlebar({
  usageMode,
  inert = false,
  onModeChange
}: {
  usageMode: UsageMode;
  inert?: boolean;
  onModeChange: (mode: UsageMode) => void;
}) {
  const active = Boolean(desktop);
  const pending = useSyncExternalStore(subscribeMode, getRequestedMode, getRequestedMode);
  const targetMode = pending ?? usageMode;
  useLayoutEffect(() => {
    if (!active) return;
    document.documentElement.dataset.youyuMode = usageMode;
    if (usageMode === 'advanced' && desktop && !('youyuResizing' in document.documentElement.dataset)) {
      fitProfessionalLayout(desktop.professionalScale);
    }
  }, [active, usageMode]);
  if (!active) return null;
  return (
    <header className="mac-titlebar" inert={inert} aria-hidden={inert || undefined}>
      {usageMode === 'advanced' && (
        <div className="mac-titlebar-brand">
          <BrandMark size="sm" />
          <span>YouYu</span>
        </div>
      )}
      <button
        type="button"
        className="mac-mode-button"
        aria-label={targetMode === 'easy' ? '专业视图' : '简洁视图'}
        data-mode-target={targetMode === 'easy' ? 'advanced' : 'easy'}
        onClick={() => onModeChange(targetMode === 'easy' ? 'advanced' : 'easy')}
      >
        <span aria-hidden="true">专业视图</span>
        <span aria-hidden="true">简洁视图</span>
      </button>
    </header>
  );
}
