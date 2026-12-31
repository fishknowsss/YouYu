import { dropShape, flight, spread, type Point } from './ink';
import type { UsageMode } from '../components/AppShell';

type Size = { width: number; height: number };
let lastProfessional: Size | undefined;
let motion: { layer: HTMLElement; animations: Animation[]; dispose: () => void } | undefined;

function position(frame: HTMLElement, el: HTMLElement) {
  const box = frame.getBoundingClientRect();
  const scale = box.width / frame.offsetWidth || 1;
  const r = el.getBoundingClientRect();
  return {
    x: (r.left + r.width / 2 - box.left) / scale - frame.clientLeft,
    y: (r.top + r.height / 2 - box.top) / scale - frame.clientTop,
    width: r.width / scale
  };
}

function logo(frame: HTMLElement) {
  return frame.querySelector<HTMLImageElement>('.mac-titlebar-brand img, .easy-power-button .brand-mark');
}

export function rewindGather() {
  if (!motion || document.documentElement.dataset.youyuTransition !== 'gather') return;
  return Promise.all(
    motion.animations.map((a) => {
      a.reverse();
      return a.finished.catch(() => undefined);
    })
  );
}

export function stopModeMotion() {
  motion?.dispose();
  motion = undefined;
}

export function prepareModeMotion(frame: HTMLElement, mode: UsageMode, professionalScale: number) {
  const root = document.documentElement;
  const source = logo(frame);
  const shell = frame.querySelector<HTMLElement>('.app-shell');
  if (!source || !shell) return;
  const markInFlight = motion?.layer.querySelector('img');
  const visibleMark = markInFlight && Number(getComputedStyle(markInFlight).opacity) > 0.5 ? markInFlight : null;
  const previous = !visibleMark && motion?.layer.querySelector<HTMLElement>('.ink-head');
  const startShape = previous && getComputedStyle(previous.firstElementChild!).clipPath;
  const startPose = previous && getComputedStyle(previous).transform;
  const startInk = previous && getComputedStyle(previous.firstElementChild!).backgroundColor;
  const surfaces = () => [
    ...shell.querySelectorAll<HTMLElement>('.sidebar, .workspace:not(:has(.advanced-board)), .advanced-board > *')
  ];
  const outgoing = surfaces().map((el) => ({ el, opacity: getComputedStyle(el).opacity }));
  const startClip = visibleMark && getComputedStyle(shell).clipPath;
  const a = position(frame, visibleMark || previous || source);
  const filter = (el: HTMLElement) => getComputedStyle(el.closest('.startup-mark') || el).filter;
  const fromFilter = filter(visibleMark || source);
  if (!motion && shell.classList.contains('advanced-shell'))
    lastProfessional = { width: frame.clientWidth, height: frame.clientHeight };
  stopModeMotion();
  const size = lastProfessional ?? {
    width: Math.round(900 * professionalScale),
    height: Math.round(600 * professionalScale)
  };
  root.style.setProperty('--mode-frame-width', size.width + 'px');
  root.style.setProperty('--mode-frame-height', size.height + 'px');
  const layer = document.createElement('div');
  layer.className = 'mode-transfer';
  layer.setAttribute('aria-hidden', 'true');
  layer.inert = true;
  const mark = new Image();
  mark.src = source.src;
  const part = (className: string) => {
    const el = document.createElement('i');
    el.className = className;
    layer.append(el);
    return el;
  };
  const head = part('ink-head');
  const ink = document.createElement('i');
  head.append(ink);
  const morph = CSS.supports('clip-path', dropShape[0].clipPath);
  if (morph) ink.style.clipPath = dropShape[0].clipPath;
  const silhouette = part('ink-silhouette');
  silhouette.style.maskImage = 'url("' + source.src + '")';
  layer.append(mark);
  frame.append(layer);
  const animations: Animation[] = [];
  const play = (el: Element, frames: Keyframe[], duration: number, delay = 0, easing = 'linear') => {
    const animation = el.animate(frames, { duration, delay, easing, fill: 'both' });
    animations.push(animation);
    return animation.finished.catch(() => undefined);
  };
  const dispose = () => {
    animations.forEach((animation) => animation.cancel());
    layer.remove();
    root.style.removeProperty('--mode-frame-width');
    root.style.removeProperty('--mode-frame-height');
  };
  motion = { layer, animations, dispose };
  const pose = (p: Point, x: number, y = x, angle = 0) => ({
    transform: `translate3d(${p.x}px,${p.y}px,0) rotate(${angle}deg) scale(${x},${y})`
  });
  const expanding = mode === 'advanced';
  const launch = { x: a.x, y: a.y + (previous ? 0 : expanding ? -12 : 8) };
  const gather = () => {
    if (previous) return;
    const closing = spread(shell, frame, a).reverse();
    if (startClip && startClip !== 'none') closing.splice(0, closing.length - 1, { clipPath: startClip });
    const size = a.width / 146;
    const dip = { x: a.x + size * 3, y: a.y + size * 8 };
    const stamp = expanding ? 0.245 : 0.158;
    const poses = [
      { ...pose(a, size), offset: 0, easing: 'cubic-bezier(.22,0,.46,1)' },
      { ...pose(dip, size * 1.065, size * 0.84, -4), offset: 0.31, easing: 'cubic-bezier(.36,0,.64,.52)' },
      { ...pose(a, size * 0.65, size * 0.82, -11), offset: 0.62, easing: 'cubic-bezier(.24,.45,.42,1)' },
      { ...pose(launch, stamp, stamp * 1.1, expanding ? -22 : 10), offset: 1 }
    ];
    const duration = 168;
    void play(shell, closing, duration, 0, 'cubic-bezier(.46,0,.56,1)');
    for (const { el, opacity } of outgoing) void play(el, [{ opacity }, { opacity: 0.18 }], duration, 0, 'ease-out');
    void play(mark, poses, duration);
    void play(
      mark,
      [
        { filter: fromFilter, opacity: 1 },
        { filter: 'none', opacity: 0 }
      ],
      85,
      61,
      'ease-in-out'
    );
    void play(silhouette, poses, duration);
    void play(
      silhouette,
      [{ opacity: 0 }, { opacity: 1, offset: 0.37 }, { opacity: 1, offset: 0.74 }, { opacity: 0 }],
      duration - 48,
      48,
      'ease-in-out'
    );
    const scale = expanding ? 1 : 0.57;
    return play(
      head,
      [pose(a, 0), pose(launch, scale, scale, expanding ? -22 : 102)],
      74,
      duration - 74,
      'ease-in-out'
    );
  };
  const fly = () => {
    const target = logo(frame);
    if (!target) return;
    const b = position(frame, target);
    const toFilter = filter(target);
    const previousPose = startPose && startPose !== 'none' ? new DOMMatrixReadOnly(startPose) : undefined;
    const path = flight(launch, b, expanding, previousPose);
    const travel = 282;
    const tint = getComputedStyle(silhouette).backgroundColor;
    void play(
      ink,
      [{ backgroundColor: startInk || tint }, { backgroundColor: '#c18af1', offset: 0.43 }, { backgroundColor: tint }],
      travel,
      0,
      'ease-in-out'
    );
    if (morph) {
      const profile =
        startShape && startShape !== 'none' ? [{ offset: 0, clipPath: startShape }, ...dropShape.slice(1)] : dropShape;
      void play(ink, profile, travel);
    }
    void play(head, path, travel);
    const contact = travel - 44;
    void play(head, [{ opacity: 1 }, { opacity: 0 }], 94, contact, 'ease-in-out');
    const size = b.width / 146;
    const stamp = Math.min(size, 0.25);
    const settle = [
      pose(b, stamp, stamp * 0.92, expanding ? -6 : 6),
      { ...pose(b, size * 1.018, size * 0.985, 1), offset: 0.71 },
      pose(b, size)
    ];
    const duration = expanding ? 185 : 242;
    const ease = 'cubic-bezier(.33,0,.23,1)';
    void play(silhouette, settle, duration, contact, ease);
    void play(mark, settle, duration, contact, ease);
    void play(
      silhouette,
      [{ opacity: 0 }, { opacity: 1, offset: 0.27 }, { opacity: 1, offset: 0.6 }, { opacity: 0 }],
      170,
      contact,
      'ease-in-out'
    );
    void play(
      mark,
      [
        { filter: toFilter, opacity: 0 },
        { filter: toFilter, opacity: 1 }
      ],
      124,
      contact + 34,
      'ease-in-out'
    );
    const reveal = travel - 102;
    const opening = spread(shell, frame, b);
    const { height, top } = shell.getBoundingClientRect();
    const parts = surfaces().map((el) => ({
      el,
      delay: Math.round(142 * Math.max(0, Math.min(1, (el.getBoundingClientRect().top - top) / height)))
    }));
    for (const { el, delay } of parts) {
      void play(el, [{ opacity: 0.09 }, { opacity: 1 }], 423 - delay, reveal + delay, 'cubic-bezier(.38,0,.34,1)');
    }
    return play(shell, opening, 424, reveal, 'cubic-bezier(.23,.12,.48,.98)');
  };
  return { gather, fly };
}
