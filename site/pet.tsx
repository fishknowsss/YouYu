import { createRoot } from 'react-dom/client';
import { useEffect } from 'react';
import { PetApp, type PetControls } from './PetApp';
import type { DesktopPetState } from '../src/shared/ipc';
import spriteStyles from '../src/renderer/styles/pet.css?inline';
import macPetStyles from './pet-pose.css?inline';
import styles from './pet.css?inline';

type Point = { x: number; y: number };
type Options = {
  origin: Point;
  menuPoint?: Point;
  running: boolean;
  onReturn: () => void;
  quick?: { open: (at: Point) => void; active: () => boolean; home: () => void };
};

const PET_W = 184;
const PET_H = 194;
// Match the real app's 44px magnetic snap and 18px dock hold thresholds (native/mygo/geometry.go).
const SNAP_THRESHOLD = 44;
const DOCK_THRESHOLD = 18;
const BLINK_INTERVAL_MS = 7000;
const BLINK_DURATION_MS = 900;
const SIDE_SLEEP_MS = 24000;
const TOP_TIRED_DROP_MS = 52000;
const SIDE_TIRED_DROP_MS = 65000;

function FocusedPet({ container, autoFocus, api }: { container: HTMLElement; autoFocus: boolean; api: PetControls }) {
  useEffect(() => {
    if (autoFocus) {
      container.querySelector<HTMLButtonElement>('.pet-hit-target')?.focus({ preventScroll: true });
    }
  }, [container, autoFocus]);
  return <PetApp api={api} />;
}

function getHeaderBottom(): number {
  const header = document.querySelector<HTMLElement>('.header-shell');
  return header ? Math.round(header.getBoundingClientRect().bottom) : 0;
}

function getSiteTheme(): 'light' | 'dark' {
  return document.documentElement.dataset.theme === 'dark' ||
    (!document.documentElement.dataset.theme && matchMedia('(prefers-color-scheme: dark)').matches)
    ? 'dark'
    : 'light';
}

export function mountPet(host: HTMLElement, { origin, menuPoint, running, onReturn, quick }: Options) {
  const keyboardLaunch = Boolean(document.activeElement?.matches?.(':focus-visible'));
  const shadow = host.attachShadow({ mode: 'open' });
  const style = document.createElement('style');
  style.textContent = spriteStyles + macPetStyles + styles;

  const windowFrame = document.createElement('div');
  windowFrame.className = 'pet-browser-window youyu-desktop-pet';
  windowFrame.dataset.theme = getSiteTheme();

  const container = document.createElement('div');
  windowFrame.append(container);
  shadow.append(style, windowFrame);

  const root = createRoot(container);
  const reduced = matchMedia('(prefers-reduced-motion: reduce)');

  const start = { x: origin.x - PET_W / 2, y: origin.y - PET_H / 2 };
  let position: Point = start;
  let held: { start: Point; pointer: Point; id: number; target: HTMLElement } | undefined;
  let animFrame = 0;
  let holdTimer: ReturnType<typeof setTimeout> | undefined;
  let dockTicker: ReturnType<typeof setInterval> | undefined;
  let stepTimers: ReturnType<typeof setTimeout>[] = [];
  let menu: HTMLDivElement | undefined;
  let petListener: ((state: DesktopPetState) => void) | undefined;
  let baseState: DesktopPetState = running ? 'happy' : 'idle';
  let currentDock: 'edgeLeft' | 'edgeRight' | 'topSleep' | 'bottomSleep' | '' = '';
  let dockSince = 0;
  let nextBlinkAt = 0;
  let currentState: DesktopPetState = baseState;
  let disposed = false;

  function workArea() {
    const headerBottom = getHeaderBottom();
    // Top docks flush right under the sticky glass header (just like macOS menu bar).
    return {
      minX: 0,
      maxX: Math.max(0, innerWidth - PET_W),
      minY: Math.max(0, headerBottom),
      maxY: Math.max(headerBottom, innerHeight - PET_H)
    };
  }

  function clampPoint(p: Point): Point {
    const a = workArea();
    return {
      x: Math.max(a.minX, Math.min(a.maxX, p.x)),
      y: Math.max(a.minY, Math.min(a.maxY, p.y))
    };
  }

  function applyTransform(p: Point) {
    position = clampPoint(p);
    windowFrame.style.transform = `translate3d(${Math.round(position.x)}px,${Math.round(position.y)}px,0)`;
  }

  function cancelMotion() {
    cancelAnimationFrame(animFrame);
    animFrame = 0;
  }

  function clearStepTimers() {
    stepTimers.forEach((t) => clearTimeout(t));
    stepTimers = [];
  }

  function resetDockLifecycle() {
    currentDock = '';
    dockSince = 0;
    nextBlinkAt = 0;
    clearStepTimers();
  }

  function pushState(next: DesktopPetState) {
    currentState = next;
    petListener?.(next);
  }

  function glideTo(target: Point, durationMs: number, onDone?: () => void) {
    cancelMotion();
    const clampedTarget = clampPoint(target);
    if (reduced.matches || durationMs <= 0) {
      applyTransform(clampedTarget);
      onDone?.();
      return;
    }
    const from = { ...position };
    const started = performance.now();
    const step = (now: number) => {
      if (disposed) return;
      const t = Math.min(1, (now - started) / durationMs);
      // Smooth cubic ease-out matching native/mygo/pet_idle.go
      const eased = 1 - Math.pow(1 - t, 3);
      applyTransform({
        x: from.x + (clampedTarget.x - from.x) * eased,
        y: from.y + (clampedTarget.y - from.y) * eased
      });
      if (t < 1) {
        animFrame = requestAnimationFrame(step);
      } else {
        animFrame = 0;
        onDone?.();
      }
    };
    animFrame = requestAnimationFrame(step);
  }

  // Exact port of native/mygo/geometry.go settlePet():
  // - Within 44px of left/right/top/bottom -> magnetically snap and enter dock state
  // - Released in the middle -> stay RIGHT WHERE RELEASED and play fallRecover -> bottomDizzy -> bottomAngry -> idle
  function computeSettle(p: Point): { target: Point; state: DesktopPetState } {
    const a = workArea();
    const b = clampPoint(p);
    if (b.x - a.minX <= SNAP_THRESHOLD) b.x = a.minX;
    else if (a.maxX - b.x <= SNAP_THRESHOLD) b.x = a.maxX;
    if (b.y - a.minY <= SNAP_THRESHOLD) b.y = a.minY;
    else if (a.maxY - b.y <= SNAP_THRESHOLD) b.y = a.maxY;

    const left = Math.abs(b.x - a.minX) <= DOCK_THRESHOLD;
    const right = Math.abs(a.maxX - b.x) <= DOCK_THRESHOLD;
    if (Math.abs(b.y - a.minY) <= DOCK_THRESHOLD && !left && !right) {
      return { target: b, state: 'topSleep' };
    }
    if (Math.abs(a.maxY - b.y) <= DOCK_THRESHOLD && !left && !right) {
      return { target: b, state: 'bottomSleep' };
    }
    if (left && (!right || Math.abs(b.x - a.minX) <= Math.abs(a.maxX - b.x))) {
      return { target: b, state: 'edgeLeft' };
    }
    if (right) {
      return { target: b, state: 'edgeRight' };
    }
    return { target: b, state: 'fallRecover' };
  }

  function startDockLifecycle(dock: 'edgeLeft' | 'edgeRight' | 'topSleep' | 'bottomSleep') {
    resetDockLifecycle();
    currentDock = dock;
    dockSince = Date.now();
    nextBlinkAt = dockSince + BLINK_INTERVAL_MS;
  }

  function dockTo(kind: 'edgeLeft' | 'edgeRight' | 'topSleep' | 'bottomSleep') {
    closeMenu();
    const a = workArea();
    const target: Point =
      kind === 'edgeLeft'
        ? { x: a.minX, y: Math.min(Math.max(position.y, a.minY + 80), a.maxY - 80) }
        : kind === 'edgeRight'
          ? { x: a.maxX, y: Math.min(Math.max(position.y, a.minY + 80), a.maxY - 80) }
          : kind === 'topSleep'
            ? { x: Math.min(Math.max(position.x, a.minX + 90), a.maxX - 90), y: a.minY }
            : { x: Math.min(Math.max(position.x, a.minX + 90), a.maxX - 90), y: a.maxY };
    startDockLifecycle(kind);
    glideTo(target, 280, () => {
      pushState(kind);
    });
  }

  function settle(moved: boolean): DesktopPetState {
    clearTimeout(holdTimer);
    held = undefined;
    if (!moved) {
      return currentDock || baseState;
    }
    const { target, state } = computeSettle(position);
    if (state === 'edgeLeft' || state === 'edgeRight' || state === 'topSleep' || state === 'bottomSleep') {
      startDockLifecycle(state);
      glideTo(target, 180);
      pushState(state);
      return state;
    }
    // Released away from edges: stay cleanly in place (no abrupt drop to the page bottom!).
    resetDockLifecycle();
    glideTo(target, 120);
    return 'fallRecover';
  }

  // Real autonomous edge-dock lifecycle (port of native/mygo/pet_idle.go).
  dockTicker = setInterval(() => {
    if (disposed || document.hidden || held || menu || quick?.active() || animFrame) return;
    if (!currentDock || currentDock === 'bottomSleep') return;
    const now = Date.now();
    const elapsed = now - dockSince;
    if (
      (currentDock === 'topSleep' && elapsed >= TOP_TIRED_DROP_MS) ||
      (currentDock !== 'topSleep' && elapsed >= SIDE_TIRED_DROP_MS)
    ) {
      const a = workArea();
      const inset = Math.round(PET_W * 0.45);
      const lo = a.minX + inset;
      const hi = a.maxX - inset;
      const targetX = hi > lo ? Math.min(Math.max(position.x, lo), hi) : Math.round((a.minX + a.maxX) / 2);
      resetDockLifecycle();
      pushState('fallRecover');
      glideTo({ x: targetX, y: a.maxY }, 620, () => {
        pushState('bottomDizzy');
        stepTimers.push(
          setTimeout(() => pushState('bottomAngry'), 650),
          setTimeout(() => pushState('idle'), 1500),
          setTimeout(() => {
            startDockLifecycle('bottomSleep');
            pushState('bottomSleep');
          }, 2600)
        );
      });
      return;
    }
    if (currentDock === 'topSleep') return;
    if (elapsed >= SIDE_SLEEP_MS) {
      const sleepState: DesktopPetState = currentDock === 'edgeLeft' ? 'edgeLeftSleep' : 'edgeRightSleep';
      if (currentState !== sleepState) pushState(sleepState);
    } else if (now >= nextBlinkAt) {
      const side = currentDock;
      const blinkState: DesktopPetState = side === 'edgeLeft' ? 'edgeLeftBlink' : 'edgeRightBlink';
      pushState(blinkState);
      nextBlinkAt = now + BLINK_INTERVAL_MS;
      stepTimers.push(
        setTimeout(() => {
          if (currentDock === side && !held) pushState(side);
        }, BLINK_DURATION_MS)
      );
    }
  }, 500);

  function closeMenu() {
    menu?.remove();
    menu = undefined;
  }

  function showMenu(at: Point = { x: position.x + PET_W / 2, y: position.y + PET_H / 2 }) {
    closeMenu();
    cancelMotion();
    if (quick) {
      quick.open(at);
      return;
    }
    windowFrame.dataset.theme = getSiteTheme();
    menu = document.createElement('div');
    menu.className = 'pet-menu';
    menu.setAttribute('role', 'menu');
    menu.setAttribute('aria-label', '桌宠操作');

    const actions: Array<[string, () => void]> = [
      [
        '挥手打招呼',
        () => {
          closeMenu();
          resetDockLifecycle();
          pushState('wave');
          stepTimers.push(setTimeout(() => pushState(baseState), 1200));
        }
      ],
      ['贴到右侧边缘', () => dockTo('edgeRight')],
      ['顶栏倒睡', () => dockTo('topSleep')],
      ['底栏趴睡', () => dockTo('bottomSleep')],
      ['收回桌宠', () => smoothReturn()]
    ];

    for (const [label, handler] of actions) {
      const btn = document.createElement('button');
      btn.type = 'button';
      btn.setAttribute('role', 'menuitem');
      btn.textContent = label;
      btn.onclick = handler;
      menu.append(btn);
    }
    windowFrame.append(menu);
    const margin = 8;
    const minY = getHeaderBottom() + margin;
    menu.style.maxHeight = Math.max(40, innerHeight - minY - margin) + 'px';
    const place = (where: number, size: number, min: number, max: number) =>
      Math.max(min, Math.min(max - size, where + size + 4 <= max ? where + 4 : where - size - 4));
    const x = place(at.x, menu.offsetWidth, margin, innerWidth - margin);
    const y = place(at.y, menu.offsetHeight, minY, innerHeight - margin);
    menu.style.left = x - Math.round(position.x) + 'px';
    menu.style.top = y - Math.round(position.y) + 'px';
    menu.style.transformOrigin = at.x - x + 'px ' + (at.y - y) + 'px';
    menu.querySelector('button')?.focus({ preventScroll: true });
  }

  function smoothReturn() {
    if (disposed) return;
    closeMenu();
    resetDockLifecycle();
    const stageChar = document.querySelector<HTMLElement>('.pet-character');
    if (stageChar && !reduced.matches) {
      const rect = stageChar.getBoundingClientRect();
      if (rect.bottom > 0 && rect.top < innerHeight) {
        windowFrame.classList.add('is-returning');
        glideTo({ x: rect.left + (rect.width - PET_W) / 2, y: rect.top + (rect.height - PET_H) / 2 }, 240, () =>
          onReturn()
        );
        return;
      }
    }
    onReturn();
  }

  // PetApp owns its real gestures and animation sequences. The page supplies its own drag and docking behavior.
  const api: PetControls = {
    onPetStateUpdated(listener) {
      petListener = listener;
      listener(currentState);
      return () => {
        petListener = undefined;
      };
    },
    async startPetDrag() {
      cancelMotion();
      resetDockLifecycle();
    },
    async stopPetDrag(moved = false) {
      return settle(moved);
    },
    async wavePet() {
      resetDockLifecycle();
    }
  };

  function down(event: PointerEvent) {
    if (event.button !== 0 || !(event.target instanceof HTMLElement) || !event.target.closest('.pet-hit-target'))
      return;
    const hitTarget = event.target.closest<HTMLElement>('.pet-hit-target');
    if (hitTarget && document.activeElement === host) {
      hitTarget.blur();
    }
    cancelMotion();
    closeMenu();
    held = {
      start: { ...position },
      pointer: { x: event.clientX, y: event.clientY },
      id: event.pointerId,
      target: event.target
    };
    if (event.pointerType === 'touch') {
      holdTimer = setTimeout(() => {
        if (held) {
          held.target.dispatchEvent(new PointerEvent('pointercancel', { bubbles: true, pointerId: held.id }));
          showMenu({ x: event.clientX, y: event.clientY });
        }
      }, 650);
    }
  }

  function drag(event: PointerEvent) {
    if (!held || held.id !== event.pointerId) return;
    const dx = event.clientX - held.pointer.x;
    const dy = event.clientY - held.pointer.y;
    if (Math.max(Math.abs(dx), Math.abs(dy)) <= 7) return;
    clearTimeout(holdTimer);
    applyTransform({ x: held.start.x + dx, y: held.start.y + dy });
  }

  function keys(event: KeyboardEvent) {
    if (event.key === 'Escape') {
      event.stopPropagation();
      event.preventDefault();
      if (menu) {
        closeMenu();
        windowFrame.querySelector<HTMLButtonElement>('.pet-hit-target')?.focus({ preventScroll: true });
      } else smoothReturn();
    } else if (menu && ['ArrowUp', 'ArrowDown', 'Home', 'End'].includes(event.key)) {
      event.preventDefault();
      const items = Array.from(menu.querySelectorAll('button'));
      const i = items.findIndex((el) => el === shadow.activeElement);
      const next =
        event.key === 'Home'
          ? 0
          : event.key === 'End'
            ? items.length - 1
            : (i + (event.key === 'ArrowUp' ? -1 : 1) + items.length) % items.length;
      items[next]?.focus({ preventScroll: true });
    } else if (event.key === 'ContextMenu' || (event.shiftKey && event.key === 'F10')) {
      event.preventDefault();
      showMenu();
    } else if (['ArrowLeft', 'ArrowRight', 'ArrowUp', 'ArrowDown'].includes(event.key)) {
      event.preventDefault();
      cancelMotion();
      resetDockLifecycle();
      applyTransform({
        x: position.x + (event.key === 'ArrowLeft' ? -24 : event.key === 'ArrowRight' ? 24 : 0),
        y: position.y + (event.key === 'ArrowUp' ? -24 : event.key === 'ArrowDown' ? 24 : 0)
      });
    }
  }

  function resize() {
    cancelMotion();
    applyTransform(position);
    closeMenu();
  }

  function visibility() {
    cancelMotion();
    clearTimeout(holdTimer);
    held = undefined;
    closeMenu();
    root.render(document.hidden ? null : <PetApp api={api} />);
  }

  function blur() {
    if (held) held.target.dispatchEvent(new PointerEvent('pointercancel', { bubbles: true, pointerId: held.id }));
  }

  function outside(event: PointerEvent) {
    if (!event.composedPath().includes(windowFrame)) closeMenu();
  }

  function dismiss(event: KeyboardEvent) {
    if (!quick && event.key === 'Escape') smoothReturn();
  }

  function onThemeChange() {
    windowFrame.dataset.theme = getSiteTheme();
  }

  windowFrame.addEventListener('pointerdown', down, true);
  window.addEventListener('pointermove', drag, true);
  if (quick) windowFrame.addEventListener('dblclick', quick.home);
  windowFrame.addEventListener('contextmenu', (event) => {
    event.preventDefault();
    showMenu({ x: event.clientX, y: event.clientY });
  });
  windowFrame.addEventListener('keydown', keys);
  document.addEventListener('pointerdown', outside);
  document.addEventListener('keydown', dismiss);
  document.addEventListener('youyu:theme-change', onThemeChange);
  window.addEventListener('resize', resize);
  window.addEventListener('blur', blur);
  document.addEventListener('visibilitychange', visibility);

  applyTransform(position);
  root.render(<FocusedPet api={api} container={container} autoFocus={keyboardLaunch} />);
  if (menuPoint) showMenu(menuPoint);
  else
    stepTimers.push(
      setTimeout(() => {
        if (!held && !disposed) {
          pushState('wave');
          stepTimers.push(setTimeout(() => !held && !currentDock && pushState(baseState), 1100));
        }
      }, 120)
    );

  const dispose = () => {
    disposed = true;
    cancelMotion();
    clearTimeout(holdTimer);
    clearStepTimers();
    if (dockTicker) clearInterval(dockTicker);
    document.removeEventListener('pointerdown', outside);
    document.removeEventListener('keydown', dismiss);
    document.removeEventListener('youyu:theme-change', onThemeChange);
    window.removeEventListener('pointermove', drag, true);
    window.removeEventListener('resize', resize);
    window.removeEventListener('blur', blur);
    document.removeEventListener('visibilitychange', visibility);
    root.unmount();
    host.remove();
  };

  return Object.assign(dispose, {
    moveFromStage(dx: number, dy: number) {
      clearStepTimers();
      if (currentState !== 'drag') pushState('drag');
      applyTransform({ x: start.x + dx, y: start.y + dy });
    },
    dropFromStage() {
      if (settle(true) === 'fallRecover') {
        pushState('fallRecover');
        stepTimers.push(setTimeout(() => pushState(baseState), 380));
      }
    },
    showMenu,
    setRunning(next: boolean) {
      baseState = next ? 'happy' : 'idle';
      if (!currentDock && !held) pushState(baseState);
    }
  });
}
