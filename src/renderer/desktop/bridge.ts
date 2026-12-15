import { installDesktopShell } from './shell';
import { setServiceUnavailable, installServiceRecovery } from './ServiceState';
import { createDevYouYuApi } from '../devApi';
import type {
  AppSnapshot,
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
  if (import.meta.env.DEV && new URLSearchParams(location.search).get('native') !== '1') return;
  const native = (window as unknown as { mygo: NativeRuntime }).mygo;
  if (!native) throw new Error('MyGo runtime required for native desktop preview');
  const invoke = (op: string, input = {}) => native.call('Desktop.Invoke', op, input);
  const { role, state: initialState } = await invoke('role');
 document.documentElement.dataset.platform = native.platform;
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
      if (!document.querySelector('.app-shell,.renderer-snapshot-actions,.renderer-snapshot-state[role="alert"]')) return;
      observer.disconnect();
      void invoke('mainReady');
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
  } else if (import.meta.env.PROD) {
    const { liveBusiness } = await import('./business');
    installServiceRecovery(() => native.call('Business.Invoke', 'reopenService', '[]'));
    disposers.push(native.on<string>('youyu:serviceExit', setServiceUnavailable));
    if (JSON.parse(await native.call<string>('Business.Invoke', 'serviceAvailable', '[]')) === false)
      setServiceUnavailable();
    const business = liveBusiness(
      (name, args) => native.call<string>('Business.Invoke', name, JSON.stringify(args)),
      (value) => invoke('publishNotice', { snapshot: { userNotice: value.userNotice } }),
      disposers
    );
    disposers.push(
      native.on<number>('youyu:acknowledged', () => {
        void business.getSnapshot().catch(() => undefined);
      })
    );
    api = Object.assign(business, pet);
  } else {
    const params = new URLSearchParams(location.search);
    const mock = createDevYouYuApi({
      preset: 'readme',
      noticeTone: params.get('notice') === 'warning' ? 'warning' : undefined
    });
    const listeners = new Set<(snapshot: AppSnapshot) => void>();
    const publish = async (snapshot: AppSnapshot) => {
      await invoke('publishNotice', { snapshot: { userNotice: snapshot.userNotice } });
      listeners.forEach((listener) => listener(snapshot));
      return snapshot;
    };
    // Wrap existing mock operations so all windows observe their resulting state.
    // Real business methods are intentionally still owned by devApi.ts.
    const wrapped = new Proxy(mock, {
      get(target, key: keyof typeof mock) {
        const method = target[key];
        if (typeof method !== 'function') return method;
        return (...args: unknown[]) => {
          const result: unknown = Reflect.apply(method, target, args);
          if (!(result instanceof Promise)) return result;
          return result.then((value: unknown) => {
            if (value && typeof value === 'object' && 'subscriptionRevision' in value)
              return publish(value as AppSnapshot);
            return value;
          });
        };
      }
    });
    api = Object.assign({}, wrapped, pet, {
      onSnapshotUpdated(listener: (snapshot: AppSnapshot) => void) {
        listeners.add(listener);
        return () => {
          listeners.delete(listener);
        };
      },
      async acknowledgeUserNotice(revision: number) {
        await invoke('acknowledge', { revision });
        return publish(await mock.acknowledgeUserNotice(revision));
      },
      async testNodeBandwidth(nodeName: string) {
        return { nodeName, bytes: 24_000_000, durationMs: 4000, bytesPerSecond: 6_000_000, mbps: 48.0 };
      },
      async testConnectivity(key: Parameters<typeof mock.testConnectivity>[0], request?: Parameters<typeof mock.testConnectivity>[1]) {
        if ((key as string) === 'tco') {
          return {
            key,
            name: 't.co 短链',
            url: 'https://t.co',
            category: 'special',
            status: 'available',
            statusText: '可用',
            reachability: 'ok',
            httpCode: 200,
            finalUrl: 'https://t.co',
            timings: { totalMs: 112 }
          };
        }
        return mock.testConnectivity(key, request);
      }
    });
    disposers.push(
      native.on<number>('youyu:acknowledged', (revision) => {
        void mock.acknowledgeUserNotice(revision).then(publish);
      })
    );
    await publish(await mock.getSnapshot());
  }
  // Auxiliary windows deliberately expose a narrower API than Window.youyu's
  // legacy main-window declaration. Native authorization remains authoritative.
  Object.defineProperty(window, 'youyu', { value: Object.freeze(api), configurable: true });
  addEventListener('pagehide', () => disposers.forEach((dispose) => dispose()), { once: true });
}
