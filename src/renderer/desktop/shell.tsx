import { useLayoutEffect, useSyncExternalStore } from 'react';
import { flushSync } from 'react-dom';
import { prepareModeMotion, rewindGather, stopModeMotion } from './modeMotion';
import { BrandMark } from '../components/BrandMark';
import type { UsageMode } from '../components/AppShell';

type DesktopHost = {
  resize(mode: UsageMode, animated: boolean): Promise<boolean>;
  professionalScale: number;
};

let desktop: DesktopHost | undefined;
let generation = 0;
let requestedMode: UsageMode | undefined;
const modeListeners = new Set<() => void>();
const subscribeMode = (listener: () => void) => {
  modeListeners.add(listener);
  return () => {
    modeListeners.delete(listener);
  };
};
const getRequestedMode = () => requestedMode;
export const useRequestedMode = () => useSyncExternalStore(subscribeMode, getRequestedMode, getRequestedMode);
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
  const active = document.activeElement;
  if (active instanceof HTMLElement && active.matches('input, textarea, select')) active.blur();
  const frame = document.getElementById('root');
  const animated =
    !!frame && !!frame.offsetWidth && !document.hidden && !reducedMotion() && typeof frame.animate === 'function';
  const rewind = animated && mode === root.dataset.youyuMode && rewindGather();
  const travel = animated && !rewind ? prepareModeMotion(frame, mode, professionalScale) : undefined;
  if (!travel && !rewind) stopModeMotion();
  if (travel) root.dataset.youyuTransition = 'gather';
  root.dataset.youyuResizing = '';
  publishMode(mode);
  const finish = () => {
    if (current !== generation) return;
    stopModeMotion();
    if (mode === 'advanced') fitProfessionalLayout(professionalScale);
    delete root.dataset.youyuResizing;
    delete root.dataset.youyuTransition;
    publishMode(undefined);
  };
  void (async () => {
    try {
      if (rewind) {
        await rewind;
        if (current === generation) flushSync(apply);
        return;
      }
      const gather = travel?.gather();
      if (gather) await gather;
      if (current !== generation) return;
      if (travel) root.dataset.youyuTransition = mode;
      const resized = resize(mode, !!travel);
      root.dataset.youyuMode = mode;
      flushSync(apply);
      const moving = travel?.fly();
      const settled = await resized;
      if (!settled || current !== generation || document.hidden) return;
      await Promise.all([waitForWindowLayout(current), moving]);
    } finally {
      finish();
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
  const pending = useRequestedMode();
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
