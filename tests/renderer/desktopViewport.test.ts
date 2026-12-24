// @vitest-environment jsdom
import { expect, it, vi } from 'vitest';
import { installDesktopShell } from '../../src/renderer/desktop/shell';

it('reveals only the latest native viewport after two matching paints and recovers when a transition is canceled', () => {
  vi.useFakeTimers();
  let reduced = false;
  vi.stubGlobal('matchMedia', () => ({ matches: reduced }));
  const root = document.documentElement;
  const resize = (width: number, height: number) => {
    vi.stubGlobal('innerWidth', width);
    vi.stubGlobal('innerHeight', height);
    window.dispatchEvent(new Event('resize'));
  };
  const viewport = installDesktopShell('advanced', 1, async () => true);
  try {
    resize(900, 600);
    viewport(null);
    viewport({ width: 1440, height: 900 });
    vi.advanceTimersToNextFrame();
    vi.advanceTimersToNextFrame();
    expect(root.dataset.youyuViewport).toBeTruthy();
    resize(1440, 900);
    vi.advanceTimersToNextFrame();
    expect(root.dataset.youyuViewport).toBeTruthy();
    viewport(null);
    viewport({ width: 750, height: 500 });
    vi.advanceTimersToNextFrame();
    expect(root.dataset.youyuViewport).toBeTruthy();
    resize(750, 500);
    vi.advanceTimersToNextFrame();
    vi.advanceTimersToNextFrame();
    expect(root.dataset.youyuViewport).toBeUndefined();
    expect(Number(root.style.getPropertyValue('--mac-professional-scale'))).toBeCloseTo(750 / 900);
    viewport(null);
    vi.runAllTimers();
    expect(root.dataset.youyuViewport).toBeUndefined();
    reduced = true;
    viewport(null);
    expect(root.dataset.youyuViewport).toBeUndefined();
    expect(vi.getTimerCount()).toBe(0);
  } finally {
    vi.useRealTimers();
    vi.unstubAllGlobals();
  }
});
