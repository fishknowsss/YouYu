// Native windows follow the OS. The site demo can use a theme chosen by its host.
type Theme = 'dark' | 'light';
let theme: Theme = 'light';
const solid = globalThis.matchMedia?.(
  '(prefers-reduced-transparency: reduce), (prefers-contrast: more), (forced-colors: active)'
);
const listeners = new Set<() => void>();

function notify() {
  for (const listener of listeners) listener();
}

export function applyTheme(next: Theme) {
  document.documentElement.dataset.theme = next;
  if (theme === next) return;
  theme = next;
  notify();
}

export function followSystemTheme() {
  const dark = matchMedia('(prefers-color-scheme: dark)');
  const update = () => applyTheme(dark.matches ? 'dark' : 'light');
  update();
  dark.addEventListener('change', update);
  return () => dark.removeEventListener('change', update);
}

export function subscribeAppearance(listener: () => void) {
  if (!listeners.size) solid?.addEventListener('change', notify);
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
    if (!listeners.size) solid?.removeEventListener('change', notify);
  };
}

export const getAppearance = () => (solid?.matches ? 'solid' : theme);
