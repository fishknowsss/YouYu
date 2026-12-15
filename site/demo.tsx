import { createRoot } from 'react-dom/client';
import { DemoMacTitlebar } from './demo-mac-titlebar';
import { App } from '../src/renderer/App';
import { RendererErrorBoundary } from '../src/renderer/components/RendererErrorBoundary';
import { createDevYouYuApi } from '../src/renderer/devApi';
import type { AppSnapshot } from '../src/shared/ipc';
import '../src/renderer/styles.css';
import '../src/renderer/desktop/material.css';
import '../src/renderer/desktop/shell.css';
import '../src/renderer/desktop/dark.css';
import './demo-mac.css';

declare const __YOUYU_APP_VERSION__: string;

const params = new URLSearchParams(location.search);
const initialTheme =
  params.get('theme') === 'dark' || params.get('theme') === 'light'
    ? params.get('theme')!
    : window.matchMedia('(prefers-color-scheme: dark)').matches
      ? 'dark'
      : 'light';

document.documentElement.classList.add('youyu-desktop');
document.documentElement.dataset.theme = initialTheme;
document.documentElement.dataset.youyuMode = params.get('mode') === 'easy' ? 'easy' : 'advanced';

// Clean macOS showcase snapshot: remove test warning notice and allow interactive rule slider.
function sanitizeDemoSnapshot(snapshot: AppSnapshot): AppSnapshot {
  return {
    ...snapshot,
    userNotice: undefined,
    remoteConfigReady: true,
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

const demoBandwidthByNode: Record<string, number> = {
  '日本 01': 196.4,
  '香港 01': 168.2,
  '新加坡 01': 142.7,
  '香港 02': 118.5
};

const api = createDevYouYuApi({ preset: 'readme' });
const features: Record<string, string> = {
  getSnapshot: 'snapshot',
  start: 'connect',
  stop: 'stop',
  repair: 'repair',
  selectNode: 'select',
  selectBestAutoNode: 'auto',
  selectStrategy: 'auto',
  setMode: 'mode',
  testNode: 'speed',
  testAllNodes: 'speed',
  testConnectivity: 'test',
  testAllConnectivity: 'test',
  saveSettings: 'settings',
  updateSubscription: 'subscription',
  exportDiagnostics: 'diagnostics',
  checkForUpdates: 'update'
};

function report(key: string) {
  const mode = document.querySelector('.easy-shell') ? 'easy' : 'advanced';
  window.parent.postMessage({ source: 'youyu-demo', type: 'feature', key, mode }, location.origin);
}

const enhancedApi = Object.assign({}, api, {
  async testNodeBandwidth(nodeName: string) {
    await new Promise((resolve) => setTimeout(resolve, 480));
    const mbps = demoBandwidthByNode[nodeName] ?? 134.6;
    report('speed');
    return {
      nodeName,
      bytes: Math.round(mbps * 125000 * 4),
      durationMs: 4000,
      bytesPerSecond: mbps * 125000,
      mbps
    };
  }
});

window.youyu = new Proxy(enhancedApi, {
  get(target, property, receiver) {
    if (property === 'onSnapshotUpdated') {
      return (listener: (snapshot: AppSnapshot) => void) =>
        target.onSnapshotUpdated((snapshot) => listener(sanitizeDemoSnapshot(snapshot)));
    }
    const method = Reflect.get(target, property, receiver);
    if (typeof method !== 'function') return method;
    const feature = features[String(property)];
    if (!feature) {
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
      report(property === 'setMode' ? String(args[0]) : feature);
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

const root = createRoot(document.getElementById('root')!);
root.render(
  <RendererErrorBoundary>
    <App Titlebar={DemoMacTitlebar} demo />
  </RendererErrorBoundary>
);

let previous = '';
let loaded = false;
let themeSwitchTimer: number | undefined;
const pages: Record<string, string> = {
  首页: 'advanced',
  节点: 'nodes',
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
    report('ready');
  }
  const activeText = document.querySelector('[aria-current="page"]')?.textContent?.trim() ?? '首页';
  const key = isEasy ? 'easy' : (pages[activeText] ?? 'advanced');
  if (key !== previous) {
    previous = key;
    report(key);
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
      document.documentElement.dataset.theme = event.data.theme;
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
    !['home', 'nodes', 'test', 'settings', 'petPreview'].includes(page)
  )
    return;
  const url = new URL(location.href);
  url.searchParams.set('mode', mode);
  url.searchParams.set('page', page);
  history.replaceState(null, '', url);
  // Navigate live inside the mounted React App — zero remount, zero flash, state preserved!
  window.__youyuDemoNavigate?.(mode, page);
});
