import { installDesktopShell } from './shell';
import { setServiceUnavailable, installServiceRecovery } from './ServiceState';
import type {
  AppSnapshotPatch,
  AppUpdateSnapshot,
  DesktopNoticeApi,
  DesktopNoticeSnapshot,
  DesktopPetApi,
  DesktopPetState,
  RendererWindowApi
} from '../../shared/ipc';

type Reply = { role: 'main' | 'pet' | 'notice'; state: DesktopPetState; snapshot: DesktopNoticeSnapshot };
type NativeRuntime = {
  call<T = Reply>(method: string, ...args: unknown[]): Promise<T>;
  platform: string;
  on<T>(name: string, listener: (value: T) => void): () => void;
};

export async function installNativeBridge() {
  const native = (window as unknown as { mygo: NativeRuntime }).mygo;
  if (!native) throw new Error('无法连接本机服务');
  const invoke = (op: string, input = {}) => native.call('Desktop.Invoke', op, input);
  const { role, state: initialState } = await invoke('role');
  document.documentElement.dataset.platform = native.platform === 'win32' ? 'windows' : native.platform;
  if (role === 'pet') {
    document.documentElement.classList.add('youyu-desktop-pet');
    await import('./pet.css');
  }
  if (role === 'notice') {
    document.documentElement.classList.add('youyu-desktop-notice');
    await import('./dark.css');
  }
  if (role === 'main') {
    await installDesktopShell((mode, animated) => native.call<boolean>('Desktop.ResizeMain', mode, animated));
    const observer = new MutationObserver(() => {
      if (!document.querySelector('.app-shell,.renderer-snapshot-actions,.renderer-snapshot-state[role="alert"]'))
        return;
      const mounted = !!document.querySelector('.app-shell');
      if (mounted) observer.disconnect();
      void invoke('mainReady', { value: mounted });
    });
    observer.observe(document.documentElement, { childList: true, subtree: true });
  }
  const disposers: Array<() => void> = [];
  const petListeners = new Set<(state: DesktopPetState) => void>();
  let state = initialState;
  if (role !== 'notice') {
    disposers.push(
      native.on<DesktopPetState>('youyu:pet', (next) => {
        state = next;
        petListeners.forEach((listener) => listener(next));
      })
    );
  }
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

  let api: RendererWindowApi;
  if (role === 'notice') {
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
    const { liveBusiness } = await import('./business');
    installServiceRecovery(() => native.call('Business.Invoke', 'reopenService', '[]'));
    disposers.push(native.on<string>('youyu:serviceExit', setServiceUnavailable));
    if (JSON.parse(await native.call<string>('Business.Invoke', 'serviceAvailable', '[]')) === false)
      setServiceUnavailable();
    const business = liveBusiness(
      (name, args) => native.call<string>('Business.Invoke', name, JSON.stringify(args)),
      disposers,
      (changed) => native.on<boolean>('youyu:changed', changed)
    );
    disposers.push(
      native.on<number>('youyu:acknowledged', () => {
        void business.getSnapshot().catch(() => undefined);
      })
    );
    api = Object.assign(business, pet, {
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
}
