import './material.css';

export type Material = 'control' | 'selection' | 'action' | 'panel' | 'floating';

export function DesktopMaterial({ kind }: { kind: Material }) {
  if (typeof document === 'undefined' || !document.documentElement.matches('.youyu-desktop, .youyu-desktop-notice')) {
    return null;
  }
  return <span className="mac-material" data-material={kind} aria-hidden="true" />;
}
