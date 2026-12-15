import { useSyncExternalStore } from 'react';

const reduced = globalThis.matchMedia?.('(prefers-reduced-motion: reduce)');

let suppressed = false;
export function setPetSuppressed(next: boolean) {
  if (suppressed === next) return;
  suppressed = next;
  window.dispatchEvent(new Event('youyu:pet-visibility'));
}

export function petMotionAllowed() {
  return !suppressed && !document.hidden && !reduced?.matches;
}

function subscribe(onChange: () => void) {
  window.addEventListener('youyu:pet-visibility', onChange);
  document.addEventListener('visibilitychange', onChange);
  reduced?.addEventListener('change', onChange);
  return () => {
    window.removeEventListener('youyu:pet-visibility', onChange);
    document.removeEventListener('visibilitychange', onChange);
    reduced?.removeEventListener('change', onChange);
  };
}

export function usePetMotion() {
  return useSyncExternalStore(subscribe, petMotionAllowed, () => false);
}
