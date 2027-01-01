// @vitest-environment jsdom
import { createElement } from 'react';
import { renderToStaticMarkup } from 'react-dom/server';
import { BrandMark } from '../../src/renderer/components/BrandMark';
import { afterEach, expect, it, vi } from 'vitest';
import { hideMainWindow, installNativeBridge } from '../../src/renderer/desktop/bridge';

vi.mock('../../src/renderer/desktop/appearance', () => ({ followSystemTheme: () => () => {} }));
vi.mock('../../src/renderer/desktop/mainWindow', () => ({
  App: () => null,
  installDesktopShell: () => {},
  liveBusiness: (call: (name: string, args: unknown[]) => Promise<unknown>) => ({
    getSnapshot: () => call('getSnapshot', [])
  })
}));

afterEach(() => {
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

it('includes the paint marker in the first image markup, before observing mutations', () => {
  const fragment = document.createElement('template');
  fragment.innerHTML = renderToStaticMarkup(createElement(BrandMark));
  expect(fragment.content.querySelector('img')?.getAttribute('elementtiming')).toBe('youyu-main');
});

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
  const logo = `<div class="${container}"><img class="brand-mark"></div>`;
  // The professional title bar is a sibling of AppShell. The easy power
  // button is a descendant of AppShell.
  root.innerHTML =
    container === 'mac-titlebar-brand'
      ? `<header>${logo}</header><div class="app-shell"><aside hidden><img class="brand-mark"></aside></div>`
      : `<div class="app-shell"><aside hidden><img class="brand-mark"></aside>${logo}</div>`;
  await Promise.resolve();
  const icon = root.querySelector(`.${container} img`)!;
  const hidden = root.querySelector('aside img')!;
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

it('decodes the visible Mac icon before notifying the native host that the window is ready', async () => {
  const { root, call } = await openWindow('darwin');
  const frames: FrameRequestCallback[] = [];
  vi.stubGlobal('requestAnimationFrame', (cb: FrameRequestCallback) => frames.push(cb));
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
});

it('shows the Windows error page without acknowledging a successful installation', async () => {
  const { root, call } = await openWindow('win32');
  root.innerHTML = '<div class="renderer-error-state"></div>';
  await Promise.resolve();
  expect(call).toHaveBeenCalledExactlyOnceWith('Desktop.Invoke', 'mainReady', { value: false });
});

it('waits for the replacement icon when the first Windows shell changes before paint', async () => {
  const { root, call } = await openWindow('win32');
  const reports: ((element: Element) => void)[] = [];
  vi.stubGlobal(
    'PerformanceObserver',
    class {
      static supportedEntryTypes = ['element'];
      constructor(notify: (list: { getEntries: () => { element: Element }[] }) => void) {
        reports.push((element) => notify({ getEntries: () => [{ element }] }));
      }
      observe() {}
      disconnect() {}
    }
  );
  root.innerHTML = '<div class="app-shell"><div class="easy-power-button"><img class="brand-mark"></div></div>';
  await Promise.resolve();
  const oldIcon = root.querySelector('img')!;
  root.innerHTML =
    '<header><div class="mac-titlebar-brand"><img class="brand-mark"></div></header><div class="app-shell"></div>';
  await Promise.resolve();
  const current = root.querySelector('img')!;
  reports[0](oldIcon);
  oldIcon.dispatchEvent(new Event('error'));
  expect(call).not.toHaveBeenCalled();
  expect(current.getAttribute('elementtiming')).toBe('youyu-main');
  reports.at(-1)!(current);
  expect(root.querySelector('.app-shell')?.getAttribute('data-youyu-painted')).toBe('true');
  expect(call).toHaveBeenCalledExactlyOnceWith('Desktop.Invoke', 'mainReady', { value: true });
});

it('bridges youyu:shortcut events and hideMainWindow to the native runtime', async () => {
  const listeners = new Map<string, (value: unknown) => void>();
  const call = vi.fn().mockResolvedValue({ role: 'main', mode: 'advanced', professionalScale: 1 });
  vi.stubGlobal('mygo', {
    platform: 'darwin',
    call,
    on: (name: string, fn: (value: unknown) => void) => {
      listeners.set(name, fn);
      return () => listeners.delete(name);
    }
  });
  const root = document.createElement('div');
  root.id = 'root';
  document.body.append(root);
  await installNativeBridge();
  call.mockClear();

  const received: string[] = [];
  const onShortcut = (event: Event) => received.push(String((event as CustomEvent).detail));
  window.addEventListener('youyu:shortcut', onShortcut);
  listeners.get('youyu:shortcut')?.('page:3');
  window.removeEventListener('youyu:shortcut', onShortcut);
  expect(received).toEqual(['page:3']);

  await hideMainWindow();
  expect(call).toHaveBeenCalledWith('Desktop.Invoke', 'hideMain', {});
});

it('overlaps the first Mac snapshot with mounting and retries a failed read without reusing it', async () => {
  const call = vi
    .fn()
    .mockResolvedValueOnce({ role: 'main', mode: 'easy', professionalScale: 1 })
    .mockRejectedValueOnce(new Error('unavailable'))
    .mockResolvedValueOnce({ status: 'running' });
  vi.stubGlobal('mygo', { platform: 'darwin', call, on: () => () => {} });
  document.body.innerHTML = '<div id="root"></div>';
  await installNativeBridge();
  expect(call).toHaveBeenCalledTimes(2);
  await expect(window.youyu!.getSnapshot()).rejects.toThrow('unavailable');
  await expect(window.youyu!.getSnapshot()).resolves.toMatchObject({ status: 'running' });
  expect(call).toHaveBeenCalledTimes(3);
});

it('consumes document-start replies once and reads subsequent snapshots from the live bridge', async () => {
  const call = vi.fn().mockResolvedValue({ status: 'running' });
  vi.stubGlobal('mygo', { platform: 'darwin', call, on: () => () => {} });
  vi.stubGlobal('__youyuFirst', {
    role: Promise.resolve({ mode: 'easy', professionalScale: 1, role: 'main' }),
    snapshot: Promise.resolve({ status: 'stopped' })
  });
  document.body.innerHTML = '<div id="root"></div>';
  await installNativeBridge();
  await expect(window.youyu!.getSnapshot()).resolves.toMatchObject({ status: 'stopped' });
  expect(call).not.toHaveBeenCalled();
  await expect(window.youyu!.getSnapshot()).resolves.toMatchObject({ status: 'running' });
  expect(call).toHaveBeenCalledExactlyOnceWith('Business.Invoke', 'getSnapshot', [], 0);
});
