// @vitest-environment jsdom

import { act, Profiler } from 'react';
import { createRoot, type Root } from 'react-dom/client';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { PetSprite } from '../../src/renderer/components/PetSprite';
import { testPetApi } from './helpers/petApi';
import { PetApp } from '../../site/PetApp';
import { PetPreviewPage } from '../../src/renderer/pages/PetPreviewPage';
import { getPetAnimation, petStates } from '../../src/renderer/pet/atlas';

let host: HTMLDivElement;
let root: Root;

beforeEach(() => {
  vi.stubGlobal('IS_REACT_ACT_ENVIRONMENT', true);
  vi.useFakeTimers();
  host = document.createElement('div');
  root = createRoot(host);
});

afterEach(() => {
  act(() => root.unmount());
  Reflect.deleteProperty(document, 'fullscreenElement');
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  vi.useRealTimers();
});

function position() {
  const element = host.querySelector<HTMLElement>('.pet-sprite:not(.pet-sprite-static)')!;
  return parseFloat(element.style.backgroundPositionX || element.style.getPropertyValue('--pet-frame-x'));
}

it('plays the original non-contiguous frames without re-rendering React for each step', () => {
  const commits = vi.fn();
  const width = getPetAnimation('idle').frameWidth;
  act(() =>
    root.render(
      <Profiler id="pet" onRender={commits}>
        <PetSprite state="idle" animated scale={1} />
      </Profiler>
    )
  );
  for (const x of [0, 1, 5, 1, 0, 1, 5, 1]) {
    expect(position()).toBeCloseTo(-width * x);
    act(() => {
      vi.advanceTimersByTime(250);
    });
  }
  expect(commits).toHaveBeenCalledTimes(1);
  act(() => root.render(<PetSprite state="wave" animated scale={1} />));
  act(() => {
    vi.advanceTimersByTime(850);
  });
  expect(position()).toBe(-5 * width);
  expect(vi.getTimerCount()).toBe(0);
  act(() => root.render(<PetSprite state="liftHold" animated scale={1} />));
  expect(position()).toBe(-width);
  expect(vi.getTimerCount()).toBe(0);
});

it('offers one preview per state and only animates the current choice', () => {
  act(() => root.render(<PetPreviewPage />));
  const controls = host.querySelectorAll('button');
  expect(controls).toHaveLength(petStates.length);
  for (const choice of controls) {
    act(() => choice.click());
    expect(host.querySelectorAll('[aria-pressed="true"]')).toHaveLength(1);
    expect(host.querySelector('.pet-sprite:not(.pet-sprite-static)')?.closest('button')).toBe(choice);
  }
});

it.each([
  ['preview', PetPreviewPage],
  ['website', PetApp]
] as const)(
  'stops animation and ambient timers for the hidden %s and resumes just the active sprite',
  (_, Component) => {
    const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(false);
    act(() => root.render(<Component api={testPetApi()} />));
    expect(host.querySelectorAll('.pet-sprite:not(.pet-sprite-static)')).toHaveLength(1);
    const activeTimers = vi.getTimerCount();
    expect(activeTimers).toBe(Component === PetApp ? 2 : 1);
    act(() => {
      vi.advanceTimersByTime(250);
    });
    expect(position()).toBeLessThan(0);
    hidden.mockReturnValue(true);
    act(() => {
      document.dispatchEvent(new Event('visibilitychange'));
    });
    expect(vi.getTimerCount()).toBe(0);
    hidden.mockReturnValue(false);
    act(() => {
      document.dispatchEvent(new Event('visibilitychange'));
    });
    expect(vi.getTimerCount()).toBe(activeTimers);
    expect(position()).toBeCloseTo(0);
    act(() => root.render(null));
    expect(vi.getTimerCount()).toBe(0);
  }
);

it('pauses the website pet while a fullscreen element covers the document', () => {
  act(() => root.render(<PetApp api={testPetApi()} />));
  const fullscreen = (element: Element | null) =>
    act(() => {
      Object.defineProperty(document, 'fullscreenElement', { value: element, configurable: true });
      document.dispatchEvent(new Event('fullscreenchange'));
    });
  fullscreen(host);
  expect(vi.getTimerCount()).toBe(0);
  expect(host.querySelector('.pet-sprite-static')).toBeTruthy();
  fullscreen(null);
  expect(vi.getTimerCount()).toBe(2);
});
