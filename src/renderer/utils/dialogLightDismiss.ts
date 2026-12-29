import { useEffect, type RefObject } from 'react';

let lastCopyAnnouncement = '';

export function formatCopyAnnouncement(ok: boolean, successText = '已复制', failText = '复制失败'): string {
  let msg = ok ? successText : failText;
  // Append NBSP when repeating the same status so VoiceOver announces repeat clicks.
  if (msg === lastCopyAnnouncement) msg += '\u00A0';
  lastCopyAnnouncement = msg;
  return msg;
}

function legacyCopyText(text: string): boolean {
  if (typeof document === 'undefined') return false;
  const previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  const field = document.createElement('textarea');
  field.value = text;
  field.setAttribute('readonly', '');
  field.style.cssText = 'position:fixed;inset-block-start:0;opacity:0;pointer-events:none';
  document.body.append(field);
  field.select();
  try {
    return typeof document.execCommand === 'function' && document.execCommand('copy');
  } catch {
    return false;
  } finally {
    field.remove();
    previousFocus?.focus({ preventScroll: true });
  }
}

export async function copyTextToClipboard(text: string): Promise<boolean> {
  const value = text.trim();
  if (!value) return false;
  try {
    if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(value);
      return true;
    }
  } catch {
    // Fall back to synchronous execCommand copy inside user interaction.
  }
  return legacyCopyText(value);
}

export function buildTerminalProxyCommand(port: number, platform?: string): string {
  const detected =
    platform ??
    (typeof document !== 'undefined' ? document.documentElement.dataset.platform : '') ??
    (typeof navigator !== 'undefined' ? navigator.platform : '');
  const isWindows = /^win(?:dows|32|64)?(?:\b|$)/i.test(detected.trim());
  const http = `http://127.0.0.1:${port}`;
  const vars = {
    HTTP_PROXY: http,
    HTTPS_PROXY: http,
    ALL_PROXY: `socks5://127.0.0.1:${port}`,
    NO_PROXY: '127.0.0.1,localhost,::1'
  };
  if (isWindows)
    return Object.entries(vars)
      .map(([key, value]) => `$env:${key}="${value}"`)
      .join('; ');
  return (
    'export ' +
    Object.entries(vars)
      .map(([key, value]) => `${key.toLowerCase()}=${value} ${key}=${value}`)
      .join(' ')
  );
}

// Synchronizes a React boolean open state with a native modal <dialog closedby="any">
// and supplies the WebKit/Safari pointerdown+pointerup outside-bounds light-dismiss fallback.
export function useModalDialog(dialogRef: RefObject<HTMLDialogElement | null>, open: boolean, onDismiss: () => void) {
  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;

    if (open) {
      dialog.returnValue = '';
      if (typeof dialog.showModal === 'function') {
        if (!dialog.open) dialog.showModal();
      } else {
        dialog.setAttribute('open', '');
      }
    } else if (dialog.open) {
      if (typeof dialog.close === 'function') {
        dialog.close();
      } else {
        dialog.removeAttribute('open');
      }
      dialog.returnValue = '';
    }
  }, [dialogRef, open]);

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;

    const handleClose = () => {
      dialog.returnValue = '';
      onDismiss();
    };
    dialog.addEventListener('close', handleClose);

    // Fallback light-dismiss when native `closedby="any"` is unavailable (Safari / WebKit).
    const supportsClosedBy = typeof HTMLDialogElement !== 'undefined' && 'closedBy' in HTMLDialogElement.prototype;
    if (supportsClosedBy) {
      return () => dialog.removeEventListener('close', handleClose);
    }

    const isOutside = (event: PointerEvent) => {
      const rect = dialog.getBoundingClientRect();
      return (
        event.clientX < rect.left ||
        event.clientX > rect.right ||
        event.clientY < rect.top ||
        event.clientY > rect.bottom
      );
    };

    let pressedOutside = false;
    const handlePointerDown = (event: PointerEvent) => {
      pressedOutside = isOutside(event);
    };
    const handlePointerUp = (event: PointerEvent) => {
      if (pressedOutside && isOutside(event) && dialog.open) {
        if (typeof dialog.close === 'function') dialog.close();
        else {
          dialog.removeAttribute('open');
          handleClose();
        }
      }
      pressedOutside = false;
    };

    dialog.addEventListener('pointerdown', handlePointerDown);
    dialog.addEventListener('pointerup', handlePointerUp);
    return () => {
      dialog.removeEventListener('close', handleClose);
      dialog.removeEventListener('pointerdown', handlePointerDown);
      dialog.removeEventListener('pointerup', handlePointerUp);
    };
  }, [dialogRef, onDismiss]);
}
