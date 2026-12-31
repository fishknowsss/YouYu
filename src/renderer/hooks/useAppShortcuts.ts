import { useEffect, useRef } from 'react';
import type { PageKey, UsageMode } from '../components/AppShell';
import { hideMainWindow } from '../desktop/bridge';

const advancedSequence = [
  'ArrowUp',
  'ArrowUp',
  'ArrowDown',
  'ArrowDown',
  'ArrowLeft',
  'ArrowRight',
  'ArrowLeft',
  'ArrowRight',
  'KeyB',
  'KeyA'
];

export const shortcutPageOrder: readonly PageKey[] = [
  'home',
  'nodes',
  'connections',
  'test',
  'petPreview',
  'settings',
  'traffic'
];

type AppShortcutOptions = {
  usageMode: UsageMode;
  busy: boolean;
  disabled?: boolean;
  canRefreshSubscription: boolean;
  onPageChange: (page: PageKey) => void;
  onUsageModeChange: (mode: UsageMode, destination?: PageKey) => void;
  onRefreshSubscription: () => void;
  onHideMain?: () => void;
};

export function useAppShortcuts(options: AppShortcutOptions): void {
  const optionsRef = useRef(options);

  useEffect(() => {
    optionsRef.current = options;
  });

  useEffect(() => {
    let sequenceIndex = 0;

    function navigateToPage(target: PageKey) {
      const current = optionsRef.current;
      if (current.usageMode === 'advanced') current.onPageChange(target);
      else current.onUsageModeChange('advanced', target);
    }

    function triggerRefresh() {
      const current = optionsRef.current;
      if (!current.busy && current.canRefreshSubscription) {
        current.onRefreshSubscription();
      }
    }

    function triggerHide() {
      const hide = optionsRef.current.onHideMain ?? (() => void hideMainWindow());
      hide();
    }

    function handleShortcutAction(action: string) {
      if (action === 'settings') {
        navigateToPage('settings');
        return;
      }
      if (action === 'hide') {
        triggerHide();
        return;
      }
      if (isEditableShortcutTarget(document.activeElement)) return;
      if (action === 'refresh') {
        triggerRefresh();
        return;
      }
      const match = /^page:([1-7])$/.exec(action);
      if (match) {
        const target = shortcutPageOrder[Number(match[1]) - 1];
        if (target) navigateToPage(target);
      }
    }

    function shortcutsBlocked() {
      return optionsRef.current.disabled || !!document.querySelector('dialog[open]');
    }

    function handleKeyDown(event: KeyboardEvent) {
      if (shortcutsBlocked()) {
        sequenceIndex = 0;
        return;
      }

      if (isPrimaryShortcutModifier(event)) {
        const key = event.key.toLowerCase();
        if (key === ',' || event.code === 'Comma') {
          event.preventDefault();
          navigateToPage('settings');
          return;
        }
        if (key === 'w' || event.code === 'KeyW') {
          event.preventDefault();
          triggerHide();
          return;
        }
        if (isEditableShortcutTarget(event.target)) return;
        if (key === 'r' || event.code === 'KeyR') {
          event.preventDefault();
          triggerRefresh();
          return;
        }
        if (key >= '1' && key <= '7') {
          const target = shortcutPageOrder[Number(key) - 1];
          if (target) {
            event.preventDefault();
            navigateToPage(target);
          }
          return;
        }
        return;
      }

      if (event.metaKey || event.ctrlKey || event.altKey || isEditableShortcutTarget(event.target)) return;

      const expectedKey = advancedSequence[sequenceIndex];
      if (event.code === expectedKey) {
        sequenceIndex += 1;
        if (sequenceIndex === advancedSequence.length) {
          const current = optionsRef.current;
          current.onUsageModeChange(current.usageMode === 'advanced' ? 'easy' : 'advanced');
          sequenceIndex = 0;
        }
        return;
      }
      sequenceIndex = event.code === advancedSequence[0] ? 1 : 0;
    }

    function handleNativeSettings() {
      if (shortcutsBlocked()) return;
      navigateToPage('settings');
    }

    function handleNativeShortcut(event: Event) {
      if (shortcutsBlocked()) return;
      const detail = (event as CustomEvent<unknown>).detail;
      if (typeof detail === 'string') handleShortcutAction(detail);
    }

    window.addEventListener('keydown', handleKeyDown);
    window.addEventListener('youyu:settings', handleNativeSettings);
    window.addEventListener('youyu:shortcut', handleNativeShortcut);
    return () => {
      window.removeEventListener('keydown', handleKeyDown);
      window.removeEventListener('youyu:settings', handleNativeSettings);
      window.removeEventListener('youyu:shortcut', handleNativeShortcut);
    };
  }, []);
}

export function isPrimaryShortcutModifier(
  event: Pick<KeyboardEvent, 'metaKey' | 'ctrlKey' | 'altKey' | 'shiftKey'>
): boolean {
  if (event.altKey || event.shiftKey) return false;
  const platform = typeof document !== 'undefined' ? document.documentElement.dataset.platform : undefined;
  const isMac = platform
    ? platform === 'darwin'
    : typeof navigator !== 'undefined' && /mac/i.test(navigator.platform || navigator.userAgent || '');
  return isMac ? event.metaKey && !event.ctrlKey : event.ctrlKey && !event.metaKey;
}

export function isEditableShortcutTarget(target: EventTarget | null): boolean {
  return (
    target instanceof HTMLInputElement ||
    target instanceof HTMLSelectElement ||
    target instanceof HTMLTextAreaElement ||
    (target instanceof HTMLElement &&
      (target.isContentEditable || Boolean(target.closest('[role="combobox"], [role="listbox"], [role="radiogroup"]'))))
  );
}
