import { useSyncExternalStore } from 'react';

const reduced = globalThis.matchMedia?.('(prefers-reduced-motion: reduce)');

export function petMotionAllowed() {
  return !document.fullscreenElement && !document.hidden && !reduced?.matches;
}

function subscribe(onChange: () => void) {
  document.addEventListener('fullscreenchange', onChange);
  document.addEventListener('visibilitychange', onChange);
  reduced?.addEventListener('change', onChange);
  return () => {
    document.removeEventListener('fullscreenchange', onChange);
    document.removeEventListener('visibilitychange', onChange);
    reduced?.removeEventListener('change', onChange);
  };
}

export function usePetMotion() {
  return useSyncExternalStore(subscribe, petMotionAllowed, () => false);
}
