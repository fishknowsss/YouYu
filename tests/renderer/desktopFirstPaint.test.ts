// @vitest-environment jsdom
import { afterEach, expect, it, vi } from 'vitest';
import { installNativeBridge } from '../../src/renderer/desktop/bridge';

const showGlass = vi.hoisted(() => vi.fn());
vi.mock('../../src/renderer/desktop/appearance', () => ({ followSystemTheme: () => () => {} }));
vi.mock('../../src/renderer/desktop/mainWindow', () => ({
  App: () => null,
  deferGlassUntilShown: () => showGlass,
  installDesktopShell: () => {},
  liveBusiness: () => ({})
}));

afterEach(() => {
  showGlass.mockClear();
  window.dispatchEvent(new Event('pagehide'));
  document.body.replaceChildren();
  delete document.documentElement.dataset.platform;
  Reflect.deleteProperty(window, 'youyu');
  vi.unstubAllGlobals();
});

async function openWindow(platform: string) {
  const call = vi.fn().mockResolvedValue({ role: 'main', mode: 'easy', professionalScale: 1 });
  vi.stubGlobal('mygo', { platform, call, on: () => () => {} });
  const root = document.createElement('div');
  root.id = 'root';
  document.body.append(root);
  await installNativeBridge();
  call.mockClear();
  return { root, call };
}

it.each(['easy-power-button', 'mac-titlebar-brand'])('waits for WebView2 to paint the %s icon', async (container) => {
  const { root, call } = await openWindow('win32');
  let report!: (element: Element) => void;
  const disconnect = vi.fn();
  vi.stubGlobal(
    'PerformanceObserver',
    class {
      static supportedEntryTypes = ['element'];
      disconnect = disconnect;
      constructor(notify: (list: { getEntries: () => { element: Element }[] }) => void) {
        report = (element) => notify({ getEntries: () => [{ element }] });
      }
      observe(options: PerformanceObserverInit) {
        expect(options.type).toBe('element');
      }
    }
  );
  root.innerHTML = `<div class="app-shell">
    <aside hidden><img class="brand-mark"></aside>
    <div class="${container}"><img class="brand-mark"></div>
  </div>`;
  await Promise.resolve();
  const [hidden, icon] = root.querySelectorAll('img');
  expect(icon.getAttribute('elementtiming')).toBeTruthy();
  report(hidden);
  expect(call).not.toHaveBeenCalled();
  expect(root.querySelector('[data-youyu-painted]')).toBeNull();
  report(icon);
  expect(root.querySelector('.app-shell[data-youyu-painted="true"]')).not.toBeNull();
  expect(disconnect).toHaveBeenCalledOnce();
  icon.dispatchEvent(new Event('error'));
  expect(call).toHaveBeenCalledExactlyOnceWith('Desktop.Invoke', 'mainReady', { value: true });
});

it.each(['win32', 'darwin'])('waits for decoding and a paint on %s without Element Timing', async (platform) => {
  vi.stubGlobal('PerformanceObserver', undefined);
  const { root, call } = await openWindow(platform);
  const frames: FrameRequestCallback[] = [];
  vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback) => frames.push(cb));
  let decoded!: () => void;
  const image = document.createElement('img');
  image.className = 'brand-mark';
  image.decode = () => new Promise<void>((resolve) => (decoded = resolve));
  root.className = 'app-shell';
  root.append(image);
  await Promise.resolve();
  expect(call).not.toHaveBeenCalled();
  expect(frames).toHaveLength(0);
  decoded();
  await Promise.resolve();
  frames.shift()!(0);
  expect(call).not.toHaveBeenCalled();
  expect(root.dataset.youyuPainted).toBeUndefined();
  frames.shift()!(16);
  expect(root.dataset.youyuPainted).toBe('true');
  expect(call).toHaveBeenCalledExactlyOnceWith('Desktop.Invoke', 'mainReady', { value: true });
});

it('decodes the visible Mac icon and defers glass until the host has presented the window', async () => {
  const { root, call } = await openWindow('darwin');
  const frames: FrameRequestCallback[] = [];
  vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback) => frames.push(cb));
  let shown!: () => void;
  call.mockReturnValueOnce(new Promise<void>((resolve) => (shown = resolve)));
  root.innerHTML = `<div class="app-shell">
    <aside hidden><img class="brand-mark"></aside>
    <div class="mac-titlebar-brand"><img class="brand-mark"></div>
  </div>`;
  const [hidden, icon] = root.querySelectorAll('img');
  hidden.decode = vi.fn().mockResolvedValue(undefined);
  icon.decode = vi.fn().mockResolvedValue(undefined);
  await Promise.resolve();
  await Promise.resolve();
  expect(icon.decode).toHaveBeenCalledOnce();
  expect(hidden.decode).not.toHaveBeenCalled();
  frames.shift()!(0);
  frames.shift()!(16);
  expect(call).toHaveBeenCalledExactlyOnceWith('Desktop.Invoke', 'mainReady', { value: true });
  expect(showGlass).not.toHaveBeenCalled();
  shown();
  await Promise.resolve();
  expect(showGlass).toHaveBeenCalledOnce();
});

it('shows the Windows error page without acknowledging a successful installation', async () => {
  const { root, call } = await openWindow('win32');
  root.innerHTML = '<div class="renderer-error-state"></div>';
  await Promise.resolve();
  expect(call).toHaveBeenCalledExactlyOnceWith('Desktop.Invoke', 'mainReady', { value: false });
});
