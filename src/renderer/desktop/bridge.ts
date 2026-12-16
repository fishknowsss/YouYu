import { createElement, type ComponentType } from 'react';
import { followSystemTheme } from './appearance';
import { setPetSuppressed } from '../pet/motion';
import type {
  AppSnapshotPatch,
  ConnectivityProgress,
  AppUpdateSnapshot,
  DesktopNoticeApi,
  DesktopNoticeSnapshot,
  DesktopPetApi,
  DesktopPetState,
  RendererWindowApi
} from '../../shared/ipc';

type Reply = {
  mode: 'advanced' | 'easy';
  professionalScale: number;
  suppressed?: boolean;
  role: 'main' | 'pet' | 'notice';
  state: DesktopPetState;
  snapshot: DesktopNoticeSnapshot;
};
type NativeRuntime = {
  call<T = Reply>(method: string, ...args: unknown[]): Promise<T>;
  platform: string;
  on<T>(name: string, listener: (value: T) => void): () => void;
};

export async function installNativeBridge(): Promise<ComponentType> {
  const native = (window as unknown as { mygo: NativeRuntime }).mygo;
  if (!native) throw new Error('无法连接本机服务');
  const invoke = (op: string, input = {}) => native.call('Desktop.Invoke', op, input);
  const { role, mode, professionalScale, state: initialState, suppressed } = await invoke('role');
  document.documentElement.dataset.platform = native.platform === 'win32' ? 'windows' : native.platform;
  if (role !== 'main') {
    const name = role === 'pet' ? 'pet-window' : 'desktop-notice-window';
    document.documentElement.classList.add(name, role === 'pet' ? 'youyu-desktop-pet' : 'youyu-desktop-notice');
    document.body.classList.add(name);
  }
  const disposers: Array<() => void> = [];
  if (role !== 'pet') disposers.push(followSystemTheme());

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
  } else if (role === 'pet') {
    const petListeners = new Set<(state: DesktopPetState) => void>();
    let state = initialState;
    setPetSuppressed(!!suppressed);
    disposers.push(
      native.on<boolean>('youyu:pet-suppressed', setPetSuppressed),
      native.on<DesktopPetState>('youyu:pet', (next) => {
        state = next;
        petListeners.forEach((listener) => listener(next));
      })
    );
    const pet: DesktopPetApi = {
      onPetStateUpdated(listener) {
        petListeners.add(listener);
        listener(state);
        return () => {
          petListeners.delete(listener);
        };
      },
      async wavePet() {
        await invoke('wave');
      },
      async startPetDrag() {
        await invoke('startDrag');
      },
      async stopPetDrag(moved = false) {
        return (await invoke('stopDrag', { value: moved })).state;
      },
      async setPetMousePassthrough(value) {
        await invoke('passthrough', { value });
      },
      async showMainWindow() {
        await invoke('showMain');
      }
    };
    const { PetApp } = await import('../PetApp');
    Window = () => createElement(PetApp, { api: pet });
    api = pet;
    // MyGo has no Electron-style forward:true. Native cursor polling must know
    // the current hit target even while this transparent window ignores input.
    let last = '';
    const updateHitRegion = () => {
      const rect = document.querySelector('.pet-hit-target')?.getBoundingClientRect();
      if (!rect) return;
      const region = {
        x: Math.round(rect.x),
        y: Math.round(rect.y),
        width: Math.round(rect.width),
        height: Math.round(rect.height)
      };
      const key = JSON.stringify(region);
      if (key === last) return;
      last = key;
      void invoke('hitRegion', { region });
    };
    const observer = new MutationObserver(updateHitRegion);
    observer.observe(document.documentElement, {
      childList: true,
      subtree: true,
      attributes: true,
      attributeFilter: ['class']
    });
    addEventListener('resize', updateHitRegion);
    const contextMenu = (event: MouseEvent) => {
      event.preventDefault();
      void invoke('petMenu');
    };
    addEventListener('contextmenu', contextMenu);
    disposers.push(
      () => observer.disconnect(),
      () => removeEventListener('resize', updateHitRegion),
      () => removeEventListener('contextmenu', contextMenu)
    );
  } else {
    const { App, installDesktopShell, liveBusiness } = await import('./mainWindow');
    Window = App;
    installDesktopShell(mode, professionalScale, (next, animated) =>
      native.call<boolean>('Desktop.ResizeMain', next, animated)
    );
    const observer = new MutationObserver(() => {
      const mounted = !!document.querySelector('.app-shell');
      if (mounted) observer.disconnect();
      else if (
        !document.querySelector(
          '.renderer-snapshot-actions,.renderer-snapshot-state[role="alert"],.renderer-error-state'
        )
      )
        return;
      void invoke('mainReady', { value: mounted });
    });
    observer.observe(document.getElementById('root')!, { childList: true, subtree: true });
    disposers.push(() => observer.disconnect());
    disposers.push(native.on<boolean>('youyu:settings', () => window.dispatchEvent(new Event('youyu:settings'))));
    const business = liveBusiness(
      (name, args) => native.call<string>('Business.Invoke', name, JSON.stringify(args)),
      disposers,
      (changed) => native.on<boolean>('youyu:changed', changed),
      (listener) => native.on<ConnectivityProgress>('youyu:connectivity', listener)
    );
    disposers.push(
      native.on<number>('youyu:acknowledged', () => {
        void business.getSnapshot().catch(() => undefined);
      })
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
