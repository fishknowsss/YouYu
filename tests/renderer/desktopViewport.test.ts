// @vitest-environment jsdom
import { expect, it, vi } from 'vitest';
import { installDesktopShell } from '../../src/renderer/desktop/shell';

it('fits the professional surface immediately through snap, reverse, restore and a hidden resize', () => {
  const root = document.documentElement;
  const resize = (width: number, height: number) => {
    vi.stubGlobal('innerWidth', width);
    vi.stubGlobal('innerHeight', height);
    window.dispatchEvent(new Event('resize'));
  };
  const fit = () => Number(root.style.getPropertyValue('--mac-professional-scale'));
  const move = vi.fn(async () => true);
  installDesktopShell('advanced', 1, move);
  try {
    resize(900, 600);
    expect(fit()).toBe(1);
    resize(512, 720);
    expect(fit()).toBeCloseTo(512 / 900);
    resize(960, 1040);
    expect(fit()).toBe(1);
    resize(768, 500);
    expect(fit()).toBeCloseTo((500 - 52) / (600 - 52));
    resize(900, 420);
    expect(52 + 548 * fit()).toBeCloseTo(420);
    const visibleScale = fit();
    resize(0, 0);
    expect(fit()).toBe(visibleScale);
    vi.stubGlobal('innerWidth', 900);
    vi.stubGlobal('innerHeight', 600);
    document.dispatchEvent(new Event('visibilitychange'));
    expect(fit()).toBe(1);
    expect(move).not.toHaveBeenCalled();
  } finally {
    vi.unstubAllGlobals();
    root.style.removeProperty('--mac-professional-scale');
  }
});
