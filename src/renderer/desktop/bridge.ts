import type { ComponentType } from 'react';
import { followSystemTheme } from './appearance';
import type {
  AppSnapshotPatch,
  ConnectivityProgress,
  NodeTestProgress,
  AppUpdateSnapshot,
  DesktopNoticeApi,
  DesktopNoticeSnapshot,
  RendererWindowApi
} from '../../shared/ipc';

type Reply = {
  mode: 'advanced' | 'easy';
  professionalScale: number;
  role: 'main' | 'notice';
  snapshot: DesktopNoticeSnapshot;
};
type NativeRuntime = {
  call<T = Reply>(method: string, ...args: unknown[]): Promise<T>;
  platform: string;
  on<T>(name: string, listener: (value: T) => void): () => void;
};

let hideMainHandler: (() => Promise<void>) | undefined;

export async function hideMainWindow(): Promise<void> {
  if (!hideMainHandler) return;
  await hideMainHandler().catch(() => undefined);
}

export async function installNativeBridge(): Promise<ComponentType> {
  const native = (window as unknown as { mygo: NativeRuntime }).mygo;
  if (!native) throw new Error('无法连接本机服务');
  const invoke = (op: string, input = {}) => native.call('Desktop.Invoke', op, input);
  const { role, mode, professionalScale } = await invoke('role');
  document.documentElement.dataset.platform = native.platform === 'win32' ? 'windows' : native.platform;
  if (role === 'notice') {
    document.documentElement.classList.add('desktop-notice-window', 'youyu-desktop-notice');
    document.body.classList.add('desktop-notice-window');
  }
  const disposers: Array<() => void> = [followSystemTheme()];

  let Window: ComponentType;
  let api: RendererWindowApi;
  if (role === 'notice') {
    Window = (await import('../DesktopNoticeApp')).DesktopNoticeApp;
    const notice: DesktopNoticeApi = {
      async getSnapshot() {
        return (await invoke('notice')).snapshot;
      },
      onSnapshotUpdated(listener) {
        return native.on('youyu:notice', listener);
      },
      async acknowledgeUserNotice(revision) {
        return (await invoke('acknowledge', { revision })).snapshot;
      }
    };
    api = notice;
  } else {
    const { App, installDesktopShell, liveBusiness, deferGlassUntilShown } = await import('./mainWindow');
    const showGlass = native.platform === 'darwin' || native.platform === 'win32' ? deferGlassUntilShown() : undefined;
    Window = App;
    installDesktopShell(mode, professionalScale, (next, animated) =>
      native.call<boolean>('Desktop.ResizeMain', next, animated)
    );
    let failureReported = false;
    const root = document.getElementById('root')!;
    let pendingIcon: HTMLImageElement | undefined;
    let pendingShell: HTMLElement | null = null;
    let stopPaint: (() => void) | undefined;
    const observer = new MutationObserver(() => {
      const shell = document.querySelector<HTMLElement>('.app-shell');
      const mounted = !!shell;
      // The title bar and app shell are siblings under the same React root.
      if (pendingIcon && pendingShell === shell && root.contains(pendingIcon)) return;
      stopPaint?.();
      if (
        !mounted &&
        (failureReported ||
          !document.querySelector(
            '.renderer-snapshot-actions,.renderer-snapshot-state[role="alert"],.renderer-error-state'
          ))
      )
        return;
      failureReported = !mounted;
      const present = () => {
        // A late native probe can recover a lost message. DOM insertion by
        // itself is not evidence that the first frame has been painted.
        if (shell) shell.dataset.youyuPainted = 'true';
        const shown = invoke('mainReady', { value: mounted });
        if (showGlass && mounted) void shown.then(showGlass, showGlass);
      };
      if (!mounted) return present();
      const icon = root.querySelector<HTMLImageElement>(
        '.easy-power-button .brand-mark, .mac-titlebar-brand .brand-mark'
      );
      // WebView2 can run animation callbacks before its first frame is
      // presented. Observe the visible icon, not the hidden sidebar logo.
      if (native.platform === 'win32' && globalThis.PerformanceObserver?.supportedEntryTypes.includes('element')) {
        if (icon) {
          pendingIcon = icon;
          pendingShell = shell;
          const painted = new PerformanceObserver((list) => {
            if (list.getEntries().some((entry) => 'element' in entry && entry.element === icon)) finish();
          });
          const dispose = () => {
            pendingIcon = undefined;
            pendingShell = null;
            stopPaint = undefined;
            painted.disconnect();
            icon.removeEventListener('error', finish);
          };
          const finish = () => {
            if (pendingIcon !== icon || pendingShell !== shell || !shell?.isConnected || !root.contains(icon)) return;
            observer.disconnect();
            dispose();
            present();
          };
          stopPaint = dispose;
          icon.addEventListener('error', finish);
          painted.observe({ type: 'element', buffered: true });
          if (!icon.hasAttribute('elementtiming')) icon.setAttribute('elementtiming', 'youyu-main');
          return;
        }
      }
      observer.disconnect();
      // WebKit and runtimes without Element Timing need a paint between
      // callbacks after the image has decoded.
      const mark = icon ?? document.querySelector<HTMLImageElement>('.app-shell .brand-mark');
      const paint = () => requestAnimationFrame(() => requestAnimationFrame(present));
      if (mark) void mark.decode().then(paint, paint);
      else paint();
    });
    observer.observe(root, { childList: true, subtree: true });
    disposers.push(() => {
      observer.disconnect();
      stopPaint?.();
    });
    hideMainHandler = async () => {
      await invoke('hideMain', {});
    };
    disposers.push(() => {
      hideMainHandler = undefined;
    });
    disposers.push(native.on<boolean>('youyu:settings', () => window.dispatchEvent(new Event('youyu:settings'))));
    disposers.push(
      native.on<string>('youyu:shortcut', (action) =>
        window.dispatchEvent(new CustomEvent<string>('youyu:shortcut', { detail: action }))
      )
    );
    const business = liveBusiness(
      (name, args, revision = 0) => native.call<unknown>('Business.Invoke', name, args, revision),
      disposers,
      (changed) => native.on<boolean>('youyu:changed', changed),
      (listener) => native.on<ConnectivityProgress>('youyu:connectivity', listener),
      (listener) => native.on<NodeTestProgress>('youyu:node-tests', listener)
    );
    api = Object.assign(business, {
      onSnapshotPatch: (listener: (patch: AppSnapshotPatch) => void) => {
        const clearUpdate = native.on<AppUpdateSnapshot>('youyu:update', (update) => listener({ update }));
        const clearUsage = native.on<AppSnapshotPatch>('youyu:usage', (patch) => {
          if (!document.hidden) listener(patch);
        });
        return () => {
          clearUpdate();
          clearUsage();
        };
      }
    });
  }
  // Auxiliary windows deliberately expose a narrower API than Window.youyu's
  // main-window declaration. Native authorization remains authoritative.
  Object.defineProperty(window, 'youyu', { value: Object.freeze(api), configurable: true });
  addEventListener('pagehide', () => disposers.forEach((dispose) => dispose()), { once: true });
  return Window;
}
