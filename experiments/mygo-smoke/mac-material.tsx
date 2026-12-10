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

const tint: GlassOptics = { rim: .61, light: .49, shadow: 0, cursorLight: false };
const darkTint: GlassOptics = { ...tint, light: .42 };
const floating: GlassOptics = {
  bendMode: 'radial', bendDepth: .55, refraction: .66, dispersion: .07,
  light: .36, rim: .6, shadow: 0, cursorLight: false,
  dark: { tint: .8 },
};
const darkFloating: GlassOptics = { ...floating, rim: .66 };

export function MacMaterial({ kind }: { kind: Material }) {
  const appearance = useSyncExternalStore(subscribe, getAppearance);
  if (!document.documentElement.matches('.youyu-mac, .youyu-mac-notice')) return null;
  const clear = kind === 'floating';
  const optics = appearance === 'dark'
    ? (clear ? darkFloating : darkTint)
    : (clear ? floating : tint);
  return (
    <span className="mac-material" data-material={kind} data-glass-host="" aria-hidden="true">
      {appearance !== 'solid' && (
        <Suspense fallback={null}>
          <GlassLayer material={clear ? 'clear' : 'tinted'}
            swell={false} optics={optics}
            tint={clear ? .77 : undefined} blur={clear ? 12 : undefined}
            except={clear ? '[data-youyu-floating]' : undefined} />
        </Suspense>
      )}
    </span>
  );
}
