import '../src/renderer/styles.css';
import '../src/renderer/desktop/mainWindowStyles';
import { installDesktopShell } from '../src/renderer/desktop/shell';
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
const trial = params.has('trial');
const viewport = document.getElementById('root')!;
let resizeAnimation: Animation | undefined;
installDesktopShell(params.get('mode') === 'easy' ? 'easy' : 'advanced', 1, async (mode, animated) => {
  const from = [viewport.offsetWidth, viewport.offsetHeight];
  resizeAnimation?.cancel();
  if (!animated) return true;
  const to = mode === 'easy' ? [380, 420] : [900, 600];
  // Sample the desktop window's critically damped spring in CSS pixels.
  const frames = Array.from({ length: 31 }, (_, i) => {
    const t = (18.5 * i) / 60;
    const fraction = i === 30 ? 1 : 1 - (1 + t) * Math.exp(-t);
    const size = (axis: number) => from[axis] + (to[axis] - from[axis]) * fraction + 'px';
    return { width: size(0), height: size(1) };
  });
  const animation = viewport.animate(frames, { duration: 500 });
  resizeAnimation = animation;
  return animation.finished.then(
    () => true,
    () => false
  );
});
if (trial) {
  const stage = document.createElement('section');
  stage.className = 'trial-stage';
  viewport.replaceWith(stage);
  stage.append(viewport);
  document.documentElement.classList.add('is-trial');
  document.title = 'YouYu 桌面体验';
}

// Clean macOS showcase snapshot for interactive demo.
function sanitizeDemoSnapshot(snapshot: AppSnapshot): AppSnapshot {
  return {
    ...snapshot,
    update: {
      ...snapshot.update,
      currentVersion: __YOUYU_APP_VERSION__,
      updateChannel: 'mac-arm64',
      status: snapshot.update.status === 'idle' ? 'not-available' : snapshot.update.status,
      message: snapshot.update.status === 'idle' ? '已是最新版本' : snapshot.update.message
    }
  };
}

const api = createDevYouYuApi({ preset: 'readme', liveTraffic: true, syncActions: trial });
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

const root = createRoot(viewport);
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
  连接: 'connections',
  流量: 'traffic',
  测试: 'test',
  桌宠: 'petPreview',
  设置: 'settings'
};

const observer = new MutationObserver(() => {
  const shell = document.querySelector('.app-shell');
  if (!shell) return;
  const isEasy = shell.classList.contains('easy-shell');
  document.documentElement.dataset.youyuMode = isEasy ? 'easy' : 'advanced';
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
    !['home', 'nodes', 'connections', 'traffic', 'test', 'settings', 'petPreview'].includes(page)
  )
    return;
  const url = new URL(location.href);
  url.searchParams.set('mode', mode);
  url.searchParams.set('page', page);
  history.replaceState(null, '', url);
  window.__youyuDemoNavigate?.(mode, page);
});

if (trial) void import('./Trial').then(({ mountTrial }) => mountTrial(window.youyu!));
