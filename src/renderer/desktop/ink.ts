export type Point = { x: number; y: number };

// Each tip keeps its bearing while the valleys fill in. Moving the tips
// sideways would cover labels that have already been revealed.
const rim = [
  [1, 1.08],
  [11, 0.78],
  [16, 0.81],
  [20, 0.73],
  [25, 1.14],
  [33, 0.74],
  [42, 0.96],
  [49, 0.73],
  [56, 0.81],
  [65, 0.65],
  [79, 1.08],
  [89, 0.74],
  [101, 0.9],
  [112, 0.67],
  [134, 1.05],
  [146, 0.7],
  [160, 0.93],
  [171, 0.79],
  [190, 1.07],
  [198, 0.8],
  [208, 0.86],
  [218, 0.67],
  [234, 1.1],
  [246, 0.73],
  [261, 0.96],
  [279, 0.68],
  [291, 0.78],
  [303, 0.7],
  [312, 1.08],
  [326, 0.79],
  [342, 0.98],
  [351, 0.71]
].map(([angle, radius]) => {
  const radians = (angle * Math.PI) / 180;
  return { x: Math.cos(radians), y: Math.sin(radians), radius, angle };
});

function contour(center: Point, w: number, h: number, t: number) {
  const point = (i: number, tangent = 0) => {
    const { x, y, radius } = rim[i];
    const r = t * (radius + 0.89 * t * t);
    const cx = center.x + w * r * (x - y * tangent);
    const cy = center.y + h * r * (y + x * tangent);
    return Math.round(cx * 10) / 10 + ' ' + Math.round(cy * 10) / 10;
  };
  let path = 'M' + point(0);
  for (let i = 0; i < rim.length; i++) {
    const next = (i + 1) % rim.length;
    const handle = ((((rim[next].angle - rim[i].angle + 360) % 360) * Math.PI) / 180) * 0.44;
    path += `C${point(i, handle)} ${point(next, -handle)} ${point(next)}`;
  }
  return `path("${path}Z")`;
}

export function spread(shell: HTMLElement, frame: HTMLElement, point: Point) {
  const width = shell.offsetWidth,
    height = shell.offsetHeight;
  const zoom = shell.getBoundingClientRect().width / width / (frame.getBoundingClientRect().width / frame.offsetWidth);
  const center = { x: point.x / zoom, y: point.y / zoom };
  const dx = Math.max(center.x, width - center.x),
    dy = Math.max(center.y, height - center.y);
  if (!CSS.supports('clip-path', 'path("M0 0L1 1Z")')) {
    return [0, Math.hypot(dx, dy)].map((r) => ({ clipPath: `circle(${r}px at ${center.x}px ${center.y}px)` }));
  }
  return [0, 0.106, 0.235, 0.38, 0.54, 0.68, 0.79, 0.9, 1].map((t) => ({
    clipPath: contour(center, dx, dy, t)
  }));
}

// One continuous contour, registered to the same point under the squid's eyes.
// The trailing edge lags behind the turn, then folds back into the body.
const profiles = [
  [
    0,
    'M45 8 C55 4 67 11 68 22 C69 31 60 35 58 44 C57 48 54 50 51 47 C47 43 45 42 39 39 C31 35 29 26 33 19 C35 15 39 11 45 8Z'
  ],
  [
    0.19,
    'M43 8 C57 2 67 13 65 26 C63 39 53 45 60 58 C64 65 59 68 53 61 C44 51 46 42 38 35 C31 28 30 19 36 13 C38 11 40 9 43 8Z'
  ],
  [
    0.39,
    'M47 6 C61 4 67 19 63 31 C54 55 53 59 68 75 C74 81 71 88 63 83 C45 71 47 55 39 40 C34 31 30 21 37 12 C40 8 43 7 47 6Z'
  ],
  [
    0.6,
    'M44 7 C57 3 68 14 66 27 C64 39 50 43 48 59 C47 67 40 69 37 60 C33 50 40 44 36 36 C32 29 28 22 34 14 C36 11 40 9 44 7Z'
  ],
  [
    0.81,
    'M44 10 C54 6 68 12 69 24 C70 33 58 37 60 46 C62 52 58 55 52 50 C45 44 45 42 38 38 C29 33 29 23 33 17 C36 13 40 12 44 10Z'
  ],
  [
    1,
    'M46 13 C58 10 72 15 71 25 C70 32 65 34 60 35 C54 36 53 40 47 39 C41 38 43 36 37 35 C29 33 26 25 32 20 C37 16 41 15 46 13Z'
  ]
] as const;

export const dropShape = profiles.map(([offset, path]) => ({ offset, clipPath: `path("${path}")` }));

// The native frame supplies horizontal movement. Only the contour changes
// shape, so its moving centre is independent of the window resize clock.
export function flight(a: Point, b: Point, expanding: boolean, previous?: DOMMatrixReadOnly) {
  const speed = expanding ? 6.3 : 4.2;
  const ease = (v: number) => {
    const t = Math.max(0, Math.min(1, v));
    return t * t * (3 - 2 * t);
  };
  const initialAngle = expanding ? -22 : 102;
  const initialSize = previous ? Math.hypot(previous.a, previous.b) : expanding ? 1 : 0.57;
  const turn = previous ? (((Math.atan2(previous.b, previous.a) * 180) / Math.PI - initialAngle + 540) % 360) - 180 : 0;
  return Array.from({ length: 29 }, (_, i) => {
    const t = i / 28;
    const u = (1 - (1 + speed * t) * Math.exp(-speed * t)) / (1 - (1 + speed) * Math.exp(-speed));
    const x = a.x + (b.x - a.x) * u;
    const y = a.y + (b.y - a.y) * u - 128 * u * (1 - u);
    const entering = 1 - ease(t / 0.37);
    const landing = ease((t - 0.54) / 0.46);
    const tilt = initialAngle + (expanding ? -55 : 39) * u + turn * entering;
    const volume = 1 + (initialSize - 1) * entering - (expanding ? 0.43 : 0.06) * landing;
    const stretch = Math.sin(Math.PI * Math.pow(t, 0.78));
    return {
      transform: `translate3d(${x}px,${y}px,0) rotate(${tilt}deg) scale(${volume * (1 - 0.13 * stretch)},${volume * (1 + 0.1 * stretch)})`
    };
  });
}
