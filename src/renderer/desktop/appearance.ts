// Native windows follow the OS unless the user overrides the preference in Settings.
import type { ThemePreference } from '../../shared/ipc';

type Theme = 'dark' | 'light';
let preference: ThemePreference = 'system';

function syncColorSchemeMeta(nextPreference: ThemePreference) {
  const meta = document.querySelector<HTMLMetaElement>('meta[name="color-scheme"]');
  if (!meta) return;
  const content = nextPreference === 'system' ? 'light dark' : nextPreference;
  if (meta.content !== content) meta.content = content;
}

function resolveSystemTheme(): Theme {
  return globalThis.matchMedia?.('(prefers-color-scheme: dark)').matches ? 'dark' : 'light';
}

export function applyTheme(next: Theme) {
  const { dataset } = document.documentElement;
  if (dataset.theme !== next) dataset.theme = next;
}

export function setThemePreference(next: ThemePreference) {
  preference = next;
  syncColorSchemeMeta(next);
  applyTheme(next === 'system' ? resolveSystemTheme() : next);
}

export function getThemePreference(): ThemePreference {
  return preference;
}

export function followSystemTheme() {
  const dark = globalThis.matchMedia?.('(prefers-color-scheme: dark)');
  const update = () => {
    if (preference !== 'system') return;
    applyTheme(dark?.matches ? 'dark' : 'light');
  };
  update();
  dark?.addEventListener('change', update);
  return () => dark?.removeEventListener('change', update);
}
