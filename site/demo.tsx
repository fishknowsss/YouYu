import '../src/renderer/styles.css';
import '../src/renderer/desktop/mainWindowStyles';
import { createRoot } from 'react-dom/client';
import { applyTheme } from '../src/renderer/desktop/appearance';
import { DemoMacTitlebar } from './demo-mac-titlebar';
import { App } from '../src/renderer/App';
import { RendererErrorBoundary } from '../src/renderer/components/RendererErrorBoundary';
import { createDevYouYuApi } from './demo-api';
import type { AppSnapshot } from '../src/shared/ipc';
import './demo-mac.css';

declare const __YOUYU_APP_VERSION__: string;

const params = new URLSearchParams(location.search);
const requestedTheme = params.get('theme');
document.documentElement.classList.add('youyu-desktop');
document.documentElement.dataset.platform = 'darwin';
applyTheme(
  requestedTheme === 'dark' || requestedTheme === 'light'
    ? requestedTheme
    : window.matchMedia('(prefers-color-scheme: dark)').matches
      ? 'dark'
      : 'light'
);
document.documentElement.dataset.youyuMode = params.get('mode') === 'easy' ? 'easy' : 'advanced';

// Clean macOS showcase snapshot: remove test warning notice and allow interactive rule slider.
function sanitizeDemoSnapshot(snapshot: AppSnapshot): AppSnapshot {
  return {
    ...snapshot,
    userNotice: undefined,
    remoteConfigReady: false,
    canEditManagedConfig: true,
    update: {
      ...snapshot.update,
      currentVersion: __YOUYU_APP_VERSION__,
      updateChannel: 'mac-arm64',
      status: snapshot.update.status === 'idle' ? 'not-available' : snapshot.update.status,
      message: snapshot.update.status === 'idle' ? '已是最新版本' : snapshot.update.message
    }
  };
}

const api = createDevYouYuApi({ preset: 'readme', liveTraffic: true });
const operations: Record<string, string> = {
  start: 'connect',
  stop: 'stop',
  repair: 'repair',
  selectNode: 'select',
  selectBestAutoNode: 'auto',
  selectStrategy: 'auto',
  setMode: 'mode',
  testNode: 'speed',
  testNodeBandwidth: 'speed',
  testAllNodes: 'speed',
  testConnectivity: 'test',
  testAllConnectivity: 'test',
  closeConnection: 'connections',
  closeConnections: 'connections',
  toggleFavoriteNode: 'favorite',
  addUserRule: 'rules',
  removeUserRule: 'rules',
  saveSubscriptionProfile: 'subscription',
  selectSubscriptionProfile: 'subscription',
  deleteSubscriptionProfile: 'subscription',
  setOpenAtLogin: 'settings',
  saveSettings: 'settings',
  updateSubscription: 'subscription',
  exportDiagnostics: 'diagnostics',
  checkForUpdates: 'update'
};

function currentMode(): 'easy' | 'advanced' {
  return document.querySelector('.easy-shell') ? 'easy' : 'advanced';
}

function reportReady() {
  window.parent.postMessage({ source: 'youyu-demo', type: 'ready', mode: currentMode() }, location.origin);
}

function reportScene(key: string) {
  window.parent.postMessage({ source: 'youyu-demo', type: 'scene', key, mode: currentMode() }, location.origin);
}

function reportOperation(key: string) {
  window.parent.postMessage({ source: 'youyu-demo', type: 'operation', key, mode: currentMode() }, location.origin);
}

window.youyu = new Proxy(api, {
  get(target, property, receiver) {
    if (property === 'onSnapshotUpdated') {
      return (listener: (snapshot: AppSnapshot) => void) =>
        target.onSnapshotUpdated((snapshot) => listener(sanitizeDemoSnapshot(snapshot)));
    }
    const method = Reflect.get(target, property, receiver);
    if (typeof method !== 'function') return method;
    const operation = operations[String(property)];
    if (!operation && property !== 'getSnapshot') {
      return (...args: unknown[]) => {
        const result: unknown = Reflect.apply(method, target, args);
        if (result instanceof Promise) {
          return result.then((value: unknown) =>
            value && typeof value === 'object' && 'subscriptionRevision' in value
              ? sanitizeDemoSnapshot(value as AppSnapshot)
              : value
          );
        }
        return result;
      };
    }
    return async (...args: unknown[]) => {
      const raw: unknown = await Reflect.apply(method, target, args);
      const result =
        raw && typeof raw === 'object' && 'subscriptionRevision' in raw
          ? sanitizeDemoSnapshot(raw as AppSnapshot)
          : raw;
      if (operation) {
        const operationKey =
          property === 'setMode'
            ? String(args[0])
            : property === 'saveSettings' && args[1] === 'easy-start'
              ? 'connect'
              : operation;
        reportOperation(operationKey);
      }
      if (
        result &&
        typeof result === 'object' &&
        'status' in result &&
        (result.status === 'running' || result.status === 'stopped')
      ) {
        window.parent.postMessage(
          { source: 'youyu-demo', type: 'runtime', running: result.status === 'running' },
          location.origin
        );
      }
      return result;
    };
  }
});

const demoNow = Date.now();
const demoRates = Array.from({ length: 60 }, (_, i) => {
  const seconds = 59 - i;
  return {
    at: demoNow - seconds * 1000,
    down: (8.6 + 1.1 * Math.sin(seconds / 2) + 2.6 * Math.sin(seconds / 5) + 0.5 * Math.sin(seconds * 2)) * 1024 ** 2,
    up: (420 + 160 * Math.sin(seconds * 0.8)) * 1024
  };
});

const root = createRoot(document.getElementById('root')!);
root.render(
  <RendererErrorBoundary>
    <App Titlebar={DemoMacTitlebar} demo initialThroughput={demoRates} />
  </RendererErrorBoundary>
);

let previous = '';
let loaded = false;
let themeSwitchTimer: number | undefined;
const pages: Record<string, string> = {
  首页: 'advanced',
  节点: 'nodes',
  连接: 'connections',
  测试: 'test',
  桌宠: 'petPreview',
  设置: 'settings'
};

const observer = new MutationObserver(() => {
  const shell = document.querySelector('.app-shell');
  if (!shell) return;
  const isEasy = shell.classList.contains('easy-shell');
  if (!document.documentElement.dataset.demoTransition) {
    document.documentElement.dataset.youyuMode = isEasy ? 'easy' : 'advanced';
  }
  if (!loaded) {
    loaded = true;
    reportReady();
  }
  const activeText = document.querySelector('[aria-current="page"]')?.textContent?.trim() ?? '首页';
  const key = isEasy ? 'easy' : (pages[activeText] ?? 'advanced');
  if (key !== previous) {
    previous = key;
    reportScene(key);
  }
});
observer.observe(document.getElementById('root')!, {
  subtree: true,
  childList: true,
  attributes: true,
  attributeFilter: ['class', 'aria-current']
});

window.addEventListener('message', (event) => {
  if (event.source !== parent || event.origin !== location.origin || event.data?.source !== 'youyu-site') return;
  if (event.data.type === 'theme' && (event.data.theme === 'light' || event.data.theme === 'dark')) {
    if (document.documentElement.dataset.theme !== event.data.theme) {
      document.documentElement.classList.add('is-theme-switching');
      applyTheme(event.data.theme);
      window.clearTimeout(themeSwitchTimer);
      themeSwitchTimer = window.setTimeout(() => {
        document.documentElement.classList.remove('is-theme-switching');
      }, 280);
    }
    return;
  }
  const { mode, page = 'home' } = event.data;
  if (
    event.data.type !== 'scene' ||
    !['easy', 'advanced'].includes(mode) ||
    !['home', 'nodes', 'connections', 'test', 'settings', 'petPreview'].includes(page)
  )
    return;
  const url = new URL(location.href);
  url.searchParams.set('mode', mode);
  url.searchParams.set('page', page);
  history.replaceState(null, '', url);
  window.__youyuDemoNavigate?.(mode, page);
});
