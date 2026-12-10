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

const panelOptics: GlassOptics = { rim: .24, light: .18, shadow: 0, cursorLight: false };
const darkPanelOptics: GlassOptics = { rim: .22, light: .14, shadow: 0, cursorLight: false };
const selectionOptics: GlassOptics = { rim: .34, light: .26, shadow: 0, cursorLight: false };
const darkSelectionOptics: GlassOptics = { rim: .30, light: .20, shadow: 0, cursorLight: false };
const controlOptics: GlassOptics = { rim: .28, light: .22, shadow: 0, cursorLight: false };
const darkControlOptics: GlassOptics = { rim: .26, light: .18, shadow: 0, cursorLight: false };
const floating: GlassOptics = {
  bendMode: 'edge', bendDepth: .24, refraction: .26, dispersion: 0,
  light: .20, rim: .30, shadow: 0, cursorLight: false,
  dark: { tint: .86 },
};
const darkFloating: GlassOptics = { ...floating, rim: .32, light: .18 };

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
            swell={false} optics={optics}
            tint={clear ? .86 : undefined} blur={clear ? 14 : undefined}
            except={clear ? '[data-youyu-floating]' : undefined} />
        </Suspense>
      )}
    </span>
  );
}
