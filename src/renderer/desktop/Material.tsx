import { lazy, Suspense, useSyncExternalStore } from 'react';
import type { GlassOptics } from './liquid-glass/glass-layer';
import './material.css';

const GlassLayer = lazy(async () => {
  const module = await import('./liquid-glass/glass-layer');
  return { default: module.GlassLayer };
});

type Material = 'control' | 'selection' | 'action' | 'panel' | 'floating';

const paint =
  typeof matchMedia !== 'function'
    ? undefined
    : matchMedia('(prefers-reduced-transparency: reduce), (prefers-contrast: more), (forced-colors: active)');
const dark = typeof matchMedia !== 'function' ? undefined : matchMedia('(prefers-color-scheme: dark)');

function subscribe(listener: () => void) {
  paint?.addEventListener('change', listener);
  dark?.addEventListener('change', listener);
  return () => {
    paint?.removeEventListener('change', listener);
    dark?.removeEventListener('change', listener);
  };
}

const getAppearance = () => (paint?.matches ? 'solid' : dark?.matches ? 'dark' : 'light');

const panelOptics: GlassOptics = {
  bevel: 0.1,
  fresnel: 0.07,
  inner: 0.03,
  reflection: 0.05,
  caustic: 0,
  rim: 0.1,
  rimWidth: 0.5,
  light: 0.08,
  shadow: 0,
  cursorLight: false,
  pointerLight: false
};
const darkPanelOptics: GlassOptics = {
  bevel: 0.06,
  fresnel: 0.04,
  inner: 0.02,
  reflection: 0.03,
  caustic: 0,
  rim: 0.06,
  rimWidth: 0.42,
  light: 0.04,
  shadow: 0,
  cursorLight: false,
  pointerLight: false
};
const selectionOptics: GlassOptics = {
  bevel: 0.08,
  fresnel: 0.05,
  inner: 0.02,
  reflection: 0.04,
  caustic: 0,
  rim: 0.09,
  rimWidth: 0.46,
  light: 0.07,
  shadow: 0,
  cursorLight: false,
  pointerLight: false
};
const darkSelectionOptics: GlassOptics = {
  bevel: 0.05,
  fresnel: 0.03,
  inner: 0.015,
  reflection: 0.025,
  caustic: 0,
  rim: 0.06,
  rimWidth: 0.4,
  light: 0.04,
  shadow: 0,
  cursorLight: false,
  pointerLight: false
};
const controlOptics: GlassOptics = {
  bevel: 0.1,
  fresnel: 0.07,
  inner: 0.03,
  reflection: 0.05,
  caustic: 0,
  rim: 0.1,
  rimWidth: 0.48,
  light: 0.08,
  shadow: 0,
  cursorLight: false,
  pointerLight: false
};
const darkControlOptics: GlassOptics = {
  bevel: 0.06,
  fresnel: 0.04,
  inner: 0.02,
  reflection: 0.03,
  caustic: 0,
  rim: 0.06,
  rimWidth: 0.42,
  light: 0.04,
  shadow: 0,
  cursorLight: false,
  pointerLight: false
};
const floating: GlassOptics = {
  bendMode: 'edge',
  bendDepth: 0.14,
  refraction: 0.14,
  dispersion: 0,
  bevel: 0.14,
  fresnel: 0.09,
  inner: 0.04,
  reflection: 0.07,
  caustic: 0,
  light: 0.09,
  rim: 0.14,
  rimWidth: 0.52,
  shadow: 0,
  cursorLight: false,
  pointerLight: false,
  dark: { tint: 0.9 }
};
const darkFloating: GlassOptics = {
  ...floating,
  bendDepth: 0.11,
  refraction: 0.11,
  bevel: 0.09,
  fresnel: 0.06,
  inner: 0.025,
  reflection: 0.045,
  rim: 0.09,
  rimWidth: 0.45,
  light: 0.05
};

export function DesktopMaterial({ kind }: { kind: Material }) {
  const appearance = useSyncExternalStore(subscribe, getAppearance, getAppearance);
  if (typeof document === 'undefined' || !document.documentElement.matches('.youyu-desktop, .youyu-desktop-notice'))
    return null;
  const clear = kind === 'floating';
  const isDark = appearance === 'dark';
  const optics = clear
    ? isDark
      ? darkFloating
      : floating
    : kind === 'panel'
      ? isDark
        ? darkPanelOptics
        : panelOptics
      : kind === 'selection'
        ? isDark
          ? darkSelectionOptics
          : selectionOptics
        : isDark
          ? darkControlOptics
          : controlOptics;
  return (
    <span className="mac-material" data-material={kind} data-glass-host="" aria-hidden="true">
      {appearance !== 'solid' && (
        <Suspense fallback={null}>
          <GlassLayer
            material={clear ? 'clear' : 'tinted'}
            swell={false}
            pull={false}
            optics={optics}
            tint={clear ? 0.88 : undefined}
            blur={clear ? 14 : undefined}
            except={clear ? '[data-youyu-floating]' : undefined}
          />
        </Suspense>
      )}
    </span>
  );
}
