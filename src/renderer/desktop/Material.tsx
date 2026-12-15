import { lazy, Suspense, useSyncExternalStore } from 'react';
import type { GlassOptics } from './liquid-glass/glass-layer';
import './material.css';

const GlassLayer = lazy(async () => {
  const module = await import('./liquid-glass/glass-layer');
  return { default: module.GlassLayer };
});

type Material = 'control' | 'selection' | 'action' | 'panel' | 'floating';

const paint = typeof matchMedia !== 'function'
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

const getAppearance = () => paint?.matches ? 'solid' : dark?.matches ? 'dark' : 'light';

const panelOptics: GlassOptics = {
  bevel: .10, fresnel: .07, inner: .03, reflection: .05, caustic: 0,
  rim: .10, rimWidth: .50, light: .08, shadow: 0,
  cursorLight: false, pointerLight: false,
};
const darkPanelOptics: GlassOptics = {
  bevel: .06, fresnel: .04, inner: .02, reflection: .03, caustic: 0,
  rim: .06, rimWidth: .42, light: .04, shadow: 0,
  cursorLight: false, pointerLight: false,
};
const selectionOptics: GlassOptics = {
  bevel: .08, fresnel: .05, inner: .02, reflection: .04, caustic: 0,
  rim: .09, rimWidth: .46, light: .07, shadow: 0,
  cursorLight: false, pointerLight: false,
};
const darkSelectionOptics: GlassOptics = {
  bevel: .05, fresnel: .03, inner: .015, reflection: .025, caustic: 0,
  rim: .06, rimWidth: .40, light: .04, shadow: 0,
  cursorLight: false, pointerLight: false,
};
const controlOptics: GlassOptics = {
  bevel: .10, fresnel: .07, inner: .03, reflection: .05, caustic: 0,
  rim: .10, rimWidth: .48, light: .08, shadow: 0,
  cursorLight: false, pointerLight: false,
};
const darkControlOptics: GlassOptics = {
  bevel: .06, fresnel: .04, inner: .02, reflection: .03, caustic: 0,
  rim: .06, rimWidth: .42, light: .04, shadow: 0,
  cursorLight: false, pointerLight: false,
};
const floating: GlassOptics = {
  bendMode: 'edge', bendDepth: .14, refraction: .14, dispersion: 0,
  bevel: .14, fresnel: .09, inner: .04, reflection: .07, caustic: 0,
  light: .09, rim: .14, rimWidth: .52, shadow: 0,
  cursorLight: false, pointerLight: false,
  dark: { tint: .90 },
};
const darkFloating: GlassOptics = {
  ...floating,
  bendDepth: .11, refraction: .11,
  bevel: .09, fresnel: .06, inner: .025, reflection: .045,
  rim: .09, rimWidth: .45, light: .05,
};

export function DesktopMaterial({ kind }: { kind: Material }) {
  const appearance = useSyncExternalStore(subscribe, getAppearance, getAppearance);
  if (typeof document === "undefined"||!document.documentElement.matches('.youyu-desktop, .youyu-desktop-notice')) return null;
  const clear = kind === 'floating';
  const isDark = appearance === 'dark';
  const optics = clear
    ? (isDark ? darkFloating : floating)
    : kind === 'panel'
      ? (isDark ? darkPanelOptics : panelOptics)
      : kind === 'selection'
        ? (isDark ? darkSelectionOptics : selectionOptics)
        : (isDark ? darkControlOptics : controlOptics);
  return (
    <span className="mac-material" data-material={kind} data-glass-host="" aria-hidden="true">
      {appearance !== 'solid' && (
        <Suspense fallback={null}>
          <GlassLayer material={clear ? 'clear' : 'tinted'}
            swell={false} pull={false} optics={optics}
            tint={clear ? .88 : undefined} blur={clear ? 14 : undefined}
            except={clear ? '[data-youyu-floating]' : undefined} />
        </Suspense>
      )}
    </span>
  );
}
