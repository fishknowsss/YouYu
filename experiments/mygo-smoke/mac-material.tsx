import { lazy, Suspense, useSyncExternalStore } from 'react';
import type { GlassOptics } from './components/liquid-glass/glass-layer';
import './mac-material.css';

const GlassLayer = lazy(async () => {
  const module = await import('./components/liquid-glass/glass-layer');
  return { default: module.GlassLayer };
});

type Material = 'control' | 'selection' | 'action' | 'panel' | 'floating';

const paint = typeof window === 'undefined'
  ? undefined
  : matchMedia('(prefers-reduced-transparency: reduce), (prefers-contrast: more), (forced-colors: active)');
const dark = typeof window === 'undefined' ? undefined : matchMedia('(prefers-color-scheme: dark)');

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
  bevel: .20, fresnel: .12, inner: .06, reflection: .10, caustic: 0,
  rim: .14, rimWidth: .60, light: .12, shadow: 0,
  cursorLight: false, pointerLight: false,
};
const darkPanelOptics: GlassOptics = {
  ...panelOptics, rim: .16, light: .12,
};
const selectionOptics: GlassOptics = {
  bevel: .24, fresnel: .16, inner: .08, reflection: .12, caustic: 0,
  rim: .20, rimWidth: .64, light: .16, shadow: 0,
  cursorLight: false, pointerLight: false,
};
const darkSelectionOptics: GlassOptics = {
  ...selectionOptics, rim: .22, light: .16,
};
const controlOptics: GlassOptics = {
  bevel: .22, fresnel: .14, inner: .07, reflection: .12, caustic: 0,
  rim: .18, rimWidth: .62, light: .15, shadow: 0,
  cursorLight: false, pointerLight: false,
};
const darkControlOptics: GlassOptics = {
  ...controlOptics, rim: .20, light: .15,
};
const floating: GlassOptics = {
  bendMode: 'edge', bendDepth: .18, refraction: .18, dispersion: 0,
  bevel: .22, fresnel: .14, inner: .06, reflection: .12, caustic: 0,
  light: .14, rim: .22, rimWidth: .64, shadow: 0,
  cursorLight: false, pointerLight: false,
  dark: { tint: .88 },
};
const darkFloating: GlassOptics = { ...floating, rim: .24, light: .14 };

export function MacMaterial({ kind }: { kind: Material }) {
  const appearance = useSyncExternalStore(subscribe, getAppearance);
  if (!document.documentElement.matches('.youyu-mac, .youyu-mac-notice')) return null;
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
