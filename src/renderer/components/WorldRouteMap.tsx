import { scrollViewport } from '../desktop/scrollbar';
import { memo, useEffect, useId, useMemo, useRef, useState } from 'react';
import type { AppSnapshot, CurrentNodeHealth } from '../../shared/ipc';
import type { RoutePhase } from './HomeNetworkOverview';
import { resolveMapExit, type GeoPoint } from './routeGeography';
import { copyTextToClipboard, formatCopyAnnouncement, useModalDialog } from '../utils/dialogLightDismiss';
import { isDirectMode } from '../desktop/PowerButton';
import { LAND_PATH, LAND_SCALE } from './worldLand';

const MAP_WIDTH = 640;
const MAP_HEIGHT = 280;
const DEFAULT_SIZE = { width: 415, height: 182 };
type StageSize = typeof DEFAULT_SIZE;
export type MapViewBox = { x: number; y: number; w: number; h: number };
export const GLOBAL_VIEW_BOX: MapViewBox = { x: 0, y: 0, w: MAP_WIDTH, h: MAP_HEIGHT };
export type ProjectedPoint = { x: number; y: number };

function millerY(lat: number) {
  return 1.25 * Math.log(Math.tan(Math.PI / 4 + (0.4 * lat * Math.PI) / 180));
}

const north = millerY(76);
const south = millerY(-56);

export function projectGeo({ lon, lat }: GeoPoint): ProjectedPoint {
  const wrapped = (((lon + 26) % 360) + 360) % 360;
  return {
    x: (wrapped / 360) * MAP_WIDTH,
    y: ((north - millerY(Math.min(80, Math.max(-80, lat)))) / (north - south)) * MAP_HEIGHT
  };
}

const reference = { lon: 115.6, lat: 32.2 };
const origin = projectGeo(reference);
const originTitle = 'CHN 是固定参考起点，不代表设备位置';

function buildArc(destination: GeoPoint, lane = 0, lower = false) {
  const from = origin;
  const to = projectGeo(destination);
  const dx = to.x - from.x,
    dy = to.y - from.y;
  const vertical = Math.abs(dy) > Math.abs(dx);
  const centerX = (from.x + to.x) / 2,
    centerY = (from.y + to.y) / 2;
  // A long route passes through the latitude of the great-circle midpoint.
  // Local routes need some curvature even when the projection is almost flat.
  const rad = Math.PI / 180;
  const a = reference.lat * rad,
    b = destination.lat * rad;
  const delta = (destination.lon - reference.lon) * rad;
  const lat =
    Math.atan2(
      Math.sin(a) + Math.sin(b),
      Math.hypot(Math.cos(a) + Math.cos(b) * Math.cos(delta), Math.cos(b) * Math.sin(delta))
    ) / rad;
  const lift = Math.max(0, centerY - projectGeo({ lon: reference.lon, lat }).y);
  const bend = lane === 1 ? 0.6 : lane === 2 ? -0.5 : 0.7;
  const cx = vertical ? centerX + (Math.sign(dx * dy) || 1) * Math.abs(dy) * bend : centerX;
  const arcHeight = Math.max(Math.min(24, Math.abs(dx) * 0.49), 2 * lift);
  const cy = vertical ? centerY : centerY - arcHeight * (lower ? -0.76 : 1);
  const at = (t: number) => ({
    x: from.x + 2 * t * (cx - from.x) + t * t * (from.x - 2 * cx + to.x),
    y: from.y + 2 * t * (cy - from.y) + t * t * (from.y - 2 * cy + to.y)
  });
  const extremum = vertical ? (from.x - cx) / (from.x - 2 * cx + to.x) : (from.y - cy) / (from.y - 2 * cy + to.y);
  const d = `M${from.x} ${from.y}Q${cx} ${cy} ${to.x} ${to.y}`;
  return {
    d,
    from,
    to,
    cx,
    cy,
    length:
      (2 * Math.hypot(dx, dy)) / 3 + (Math.hypot(cx - from.x, cy - from.y) + Math.hypot(cx - to.x, cy - to.y)) / 3,
    mid: at(0.5),
    edge: at(extremum > 0 && extremum < 1 ? extremum : 0.5)
  };
}

const planeShape =
  'M12 0 C11.7 -1.2 9.6 -1.55 7 -1.55 L3.7 -1.55 1.5 -4.5 1.5 -5.7 Q1.1 -6.5 .25 -6 L-3.6 -10.2 -5.4 -10.4 -2.45 -1.5 -8.1 -1.02 -10 -3.9 -11.5 -3.8 -10.55 0 -11.5 3.8 -10 3.9 -8.1 1.02 -2.45 1.5 -5.4 10.4 -3.6 10.2 .25 6 Q1.1 6.5 1.5 5.7 L1.5 4.5 3.7 1.55 7 1.55 C9.6 1.55 11.7 1.2 12 0Z';

function Flight({ arc, scale, lane }: { arc: ReturnType<typeof buildArc>; scale: number; lane: number }) {
  const distance = arc.length / scale;
  if (distance < 21) return null;
  const { from, to, cx, cy } = arc;
  const dx = to.x - from.x;
  const dy = to.y - from.y;
  // Separate the two paths at cruising distance. Short routes share a single lane.
  const split = distance >= 102;
  const offset = split ? (19 * scale) / Math.hypot(dx, dy) : 0;
  const duration = Math.min(9, 2.95 + distance / 39) * (split ? 1 : 2);
  const phase = [0.38, 0.28, 0.11][lane];
  const size = scale * 0.91 * Math.min(lane ? 0.74 : 0.98, Math.max(0.53, distance / 64));
  const tail = (10 * size) / (distance * scale);
  const wake = Math.min(0.36, 38 / distance);
  const layers = [
    { length: wake, width: 1.3, opacity: 0.21 },
    { length: wake * 0.71, width: 1.8, opacity: 0.36 },
    { length: wake * 0.4, width: 2.25, opacity: 0.67 }
  ];
  const times = split ? '0;.95;1' : '0;.46;1';
  return (
    <g className="route-flights" aria-hidden="true">
      {[false, true].map((inbound) => {
        const a = inbound ? to : from;
        const b = inbound ? from : to;
        const shift = inbound ? -offset : offset;
        const path = `M${a.x} ${a.y}Q${cx + dy * shift} ${cy - dx * shift} ${b.x} ${b.y}`;
        const start = phase + (inbound ? (split ? 0.085 : 0.5) : 0);
        const timing = { dur: duration + 's', begin: -duration * start + 's', repeatCount: 'indefinite' };
        return (
          <g key={inbound ? 'return' : 'outbound'}>
            {(!inbound || split) && (
              <path
                d={path}
                fill="none"
                stroke="currentColor"
                opacity={split ? 0.62 : 0.8}
                strokeDasharray={inbound ? '2.4 3.75' : undefined}
                strokeWidth="1.3"
                strokeLinecap="round"
                vectorEffect="non-scaling-stroke"
              />
            )}
            <g>
              <animate
                {...timing}
                attributeName="opacity"
                values="0;1;1;0;0"
                keyTimes={split ? '0;.06;.87;.95;1' : '0;.075;.38;.46;1'}
              />
              {layers.map(({ length, width, opacity }) => {
                const offset = length + tail;
                return (
                  <path
                    key={width}
                    fill="none"
                    d={path}
                    pathLength="1"
                    stroke="currentColor"
                    strokeWidth={width * scale}
                    strokeDasharray={length + ' 2'}
                    strokeLinecap="round"
                    opacity={opacity}
                  >
                    <animate
                      {...timing}
                      attributeName="stroke-dashoffset"
                      values={`${offset};${offset - 1};${offset - 1}`}
                      keyTimes={times}
                    />
                  </path>
                );
              })}
              <g className="world-map-plane">
                <animateMotion
                  {...timing}
                  path={path}
                  rotate="auto"
                  calcMode="linear"
                  keyTimes={times}
                  keyPoints="0;1;1"
                />
                <g transform={`scale(${size})`}>
                  <path d={planeShape} fill="rgb(25 31 69 / 18%)" transform="translate(-.8 2.2)" />
                  <path
                    className="world-map-plane-shape"
                    d={planeShape}
                    fill={inbound ? 'var(--panel)' : 'currentColor'}
                    stroke={inbound ? 'currentColor' : 'var(--map-land)'}
                    strokeWidth={inbound ? 1.35 : 2.4}
                    strokeLinejoin="round"
                    paintOrder={inbound ? 'normal' : 'stroke'}
                  />
                  <path d="M9 0 L2 -.3 -4 -8 -1 -1.2 -9 0Z" opacity=".56" fill={inbound ? 'currentColor' : 'white'} />
                </g>
              </g>
            </g>
          </g>
        );
      })}
    </g>
  );
}

export function computeAdaptiveViewBox(
  from: ProjectedPoint,
  to: ProjectedPoint,
  edge: ProjectedPoint,
  active: boolean,
  aspect = DEFAULT_SIZE.width / DEFAULT_SIZE.height,
  height = DEFAULT_SIZE.height,
  top = 42
): MapViewBox {
  if (!active) return GLOBAL_VIEW_BOX;
  const minX = Math.min(from.x, to.x, edge.x);
  const maxX = Math.max(from.x, to.x, edge.x);
  const minY = Math.min(from.y, to.y, edge.y);
  const maxY = Math.max(from.y, to.y, edge.y);
  // Reserve physical pixels for telemetry above, labels and IP below.
  const bottom = 60;
  const w = Math.max(43, (maxX - minX) / 0.72, ((maxY - minY) * aspect * height) / Math.max(38, height - top - bottom));
  const h = w / aspect;
  return { x: (minX + maxX - w) / 2, y: (minY + maxY - h) / 2 + ((bottom - top) * h) / (2 * height), w, h };
}

function useRouteMotion() {
  const [motion, setMotion] = useState(false);
  useEffect(() => {
    const reduced = window.matchMedia?.('(prefers-reduced-motion: reduce)');
    const update = () =>
      setMotion(!document.hidden && !reduced?.matches && typeof requestAnimationFrame === 'function');
    update();
    reduced?.addEventListener('change', update);
    document.addEventListener('visibilitychange', update);
    return () => {
      reduced?.removeEventListener('change', update);
      document.removeEventListener('visibilitychange', update);
    };
  }, []);
  return motion;
}

function sameView(a: MapViewBox, b: MapViewBox) {
  return a.x === b.x && a.y === b.y && a.w === b.w && a.h === b.h;
}

function useAnimatedViewBox(target: MapViewBox, motion: boolean) {
  const [box, setBox] = useState(target);
  const frame = useRef(target);
  useEffect(() => {
    const from = frame.current;
    if (sameView(from, target)) return;
    if (!motion) {
      frame.current = target;
      setBox(target);
      return;
    }
    let id = 0;
    let start: number | undefined;
    const tick = (time: number) => {
      start ??= time;
      const progress = Math.min(1, (time - start) / 380);
      const t = 1 - (1 - progress) ** 3;
      frame.current =
        progress === 1
          ? target
          : {
              x: from.x + (target.x - from.x) * t,
              y: from.y + (target.y - from.y) * t,
              w: from.w + (target.w - from.w) * t,
              h: from.h + (target.h - from.h) * t
            };
      setBox(frame.current);
      if (progress < 1) id = requestAnimationFrame(tick);
    };
    id = requestAnimationFrame(tick);
    return () => cancelAnimationFrame(id);
  }, [target, motion]);
  return motion ? box : target;
}

function createGrid(step: number) {
  let path = '';
  for (let lon = -360; lon < 540; lon += step) {
    const x = ((lon + 26) / 360) * MAP_WIDTH;
    path += `M${x.toFixed(1)} -100V400`;
  }
  for (let lat = -75; lat < 81; lat += step) {
    const y = projectGeo({ lon: 0, lat }).y;
    path += `M-500 ${y.toFixed(1)}H1100`;
  }
  return path;
}
const regionalGrid = createGrid(5);
const globalGrid = createGrid(30);

function Pin({
  point,
  code,
  scale,
  originPin = false,
  offset = 0
}: {
  point: ProjectedPoint;
  code: string;
  scale: number;
  originPin?: boolean;
  offset?: number;
}) {
  return (
    <g
      className={`route-pin route-pin-${originPin ? 'origin' : 'dest'}`}
      transform={`translate(${point.x} ${point.y})`}
    >
      {originPin && <title>{originTitle}</title>}
      {!originPin && <circle className="route-pin-breath" r={scale * 6} />}
      <circle className="route-pin-ring" r={scale * 5.2} vectorEffect="non-scaling-stroke" />
      <circle className="route-pin-core" r={scale * 2.6} />
      <text
        className="route-pin-code"
        textAnchor="middle"
        x={offset}
        y={offset ? 25 : 22}
        transform={`scale(${scale})`}
        vectorEffect="non-scaling-stroke"
      >
        {code}
      </text>
    </g>
  );
}

type Exit = NonNullable<ReturnType<typeof resolveMapExit>>;

type RouteLabel = { service: string; node: string; exit: Exit | null };
const RouteCanvas = memo(function RouteCanvas({
  exit,
  phase,
  lines
}: {
  exit: Exit | null;
  phase: RoutePhase;
  lines: RouteLabel[];
}) {
  const extras = useMemo(
    () =>
      lines.slice(1).flatMap((item, index) => {
        if (!item.exit) return [];
        const to = projectGeo(item.exit.point);
        return [{ ...item, to, index, arc: buildArc(item.exit.point, index + 1) }];
      }),
    [lines]
  );
  const id = useId().replace(/:/g, '');
  const stage = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState<StageSize>(DEFAULT_SIZE);
  const motion = useRouteMotion();
  useEffect(() => {
    if (!stage.current || typeof ResizeObserver !== 'function') return;
    const observer = new ResizeObserver(([entry]) => {
      const { width, height } = entry.contentRect;
      if (width > 0 && height > 0)
        setSize((prev) => (prev.width === width && prev.height === height ? prev : { width, height }));
    });
    observer.observe(stage.current);
    return () => observer.disconnect();
  }, []);
  const active = phase !== 'stopped';
  const route = useMemo(() => {
    if (!exit) return null;
    const to = projectGeo(exit.point);
    // Separate a short hop from a longer flight leaving on the same heading.
    const dx = to.x - origin.x;
    const lower = extras.some(({ to: other }) => {
      const far = other.x - origin.x;
      return far * dx > 0 && Math.abs(far) > 1.6 * Math.abs(dx) && Math.abs(other.y - origin.y) < Math.abs(far);
    });
    return { to, arc: buildArc(exit.point, 0, lower), offset: lower ? Math.sign(dx) * 8 : 0 };
  }, [exit, extras]);
  const target = useMemo(() => {
    if (!active || (!route && !extras.length)) return GLOBAL_VIEW_BOX;
    const points = [
      origin,
      ...(route ? [route.to, route.arc.edge] : []),
      ...extras.flatMap((item) => [item.to, item.arc.edge])
    ];
    const xs = points.map((p) => p.x),
      ys = points.map((p) => p.y);
    const fit = (top: number) =>
      computeAdaptiveViewBox(
        { x: Math.min(...xs), y: Math.min(...ys) },
        { x: Math.max(...xs), y: Math.max(...ys) },
        origin,
        true,
        size.width / size.height,
        size.height,
        top
      );
    if (extras.length) {
      // A high arc can pass between the latency badge and the route legend.
      const tight = fit(20);
      const clear = points.every((p) => {
        const x = ((p.x - tight.x) * size.width) / tight.w;
        const y = ((p.y - tight.y) * size.height) / tight.h;
        return y >= 42 || (x > 136 && x < size.width - 94);
      });
      if (clear) return tight;
    }
    return fit(42);
  }, [active, route, extras, size]);
  const box = useAnimatedViewBox(target, motion);
  const scale = Math.max(box.w / size.width, box.h / size.height);
  const visible = (p: ProjectedPoint) => {
    const x = (p.x - box.x - box.w / 2) / scale + size.width / 2;
    const y = (p.y - box.y - box.h / 2) / scale + size.height / 2;
    return (
      x >= 19 &&
      x <= size.width - 19 &&
      y >= (extras.length && x > 136 && x < size.width - 94 ? 18 : 36) &&
      y <= size.height - 54
    );
  };
  const separated =
    route && (Math.abs(origin.x - route.to.x) > 36 * scale || Math.abs(origin.y - route.to.y) > 32 * scale);
  const showExit = route && (separated || extras.length > 0) && visible(route.to) && visible(route.arc.edge);
  const occupied = [origin, ...(route ? [route.to] : [])];
  const flying = phase === 'running' && motion && sameView(box, target);
  const secondary = extras.map(({ to, arc, service, node, exit, index: i }) => {
    const free = occupied.every(
      (point) => Math.abs(point.x - to.x) > 37 * scale || Math.abs(point.y - to.y) > 33 * scale
    );
    occupied.push(to);
    return (
      <g key={node} className={'map-secondary route-' + i}>
        <title>
          {service} {node}
        </title>
        <path className="route-map-track" d={arc.d} vectorEffect="non-scaling-stroke" />
        <path className="route-branch" d={arc.d} vectorEffect="non-scaling-stroke" />
        {flying && <Flight arc={arc} scale={scale} lane={i + 1} />}
        <circle cx={to.x} cy={to.y} r={5 * scale} />
        <circle className="route-branch-core" cx={to.x} cy={to.y} r={2 * scale} />
        {free && (
          <text
            className="route-pin-code"
            textAnchor="middle"
            transform={`translate(${to.x} ${to.y}) scale(${scale})`}
            y="21"
          >
            {exit?.iso}
          </text>
        )}
      </g>
    );
  });

  const description = !active
    ? '全球线路示意'
    : phase === 'failed'
      ? '代理线路连接异常'
      : exit
        ? `到${exit.label}的线路示意`
        : '出口位置未知';
  return (
    <div className={`world-map-stage${motion ? ' can-animate' : ''}`} ref={stage}>
      <svg
        className="world-map-svg"
        viewBox={`${box.x} ${box.y} ${box.w} ${box.h}`}
        preserveAspectRatio="xMidYMid meet"
        role="img"
        aria-label={`${description}，${originTitle}`}
      >
        <defs>
          <path
            id={`${id}-land`}
            className="world-map-land"
            d={LAND_PATH}
            transform={`scale(${LAND_SCALE})`}
            vectorEffect="non-scaling-stroke"
          />
          {route && (
            <linearGradient
              id={`${id}-arc`}
              x1={origin.x}
              y1={origin.y}
              x2={route.to.x}
              y2={route.to.y}
              gradientUnits="userSpaceOnUse"
            >
              <stop offset="0%" className="route-grad-start" />
              <stop offset="100%" className="route-grad-end" />
            </linearGradient>
          )}
        </defs>
        <g aria-hidden="true">
          <use className="map-coast" href={`#${id}-land`} y={1.65 * scale} />
          <use href={`#${id}-land`} />
          {box.x < 32 && <use href={`#${id}-land`} x={-MAP_WIDTH} />}
          {box.x + box.w > 606 && <use href={`#${id}-land`} x={MAP_WIDTH} />}
          <path
            className="world-map-graticule"
            d={box.w < 150 ? regionalGrid : globalGrid}
            vectorEffect="non-scaling-stroke"
          />
        </g>
        {active && secondary}
        {active && route && showExit && (
          <>
            <path className="route-map-track" d={route.arc.d} vectorEffect="non-scaling-stroke" />
            <path
              className="route-map-flow"
              d={route.arc.d}
              pathLength={1}
              stroke={phase === 'running' ? `url(#${id}-arc)` : 'var(--accent-strong)'}
              vectorEffect="non-scaling-stroke"
            />
            {phase === 'failed' && (
              <g
                className="route-map-break"
                transform={`translate(${route.arc.mid.x} ${route.arc.mid.y}) scale(${scale})`}
              >
                <circle r="7" />
                <path d="M-2.6 -2.6 L2.6 2.6 M2.6 -2.6 L-2.6 2.6" />
              </g>
            )}
            {flying && <Flight key={route.arc.d} arc={route.arc} scale={scale} lane={0} />}
          </>
        )}
        <Pin point={origin} code="CHN" scale={scale} originPin />
        {exit && route && showExit && (
          <Pin point={route.to} code={separated ? exit.iso : ''} scale={scale} offset={route.offset} />
        )}
      </svg>
      {lines.length > 0 && <RouteLegend lines={lines} />}
    </div>
  );
});

function RouteLegend({ lines }: { lines: RouteLabel[] }) {
  const id = useId();
  const [state, setState] = useState<'closed' | 'preview' | 'pinned'>('closed');
  const timer = useRef<number>(undefined);
  const legend = useRef<HTMLDivElement>(null);
  const visible = state !== 'closed';

  useEffect(() => () => window.clearTimeout(timer.current), []);
  useEffect(() => {
    if (!visible) return;
    function dismiss(event: PointerEvent) {
      if (!legend.current?.contains(event.target as Node)) setState('closed');
    }
    function escape(event: KeyboardEvent) {
      if (event.key === 'Escape') setState('closed');
    }
    document.addEventListener('pointerdown', dismiss);
    document.addEventListener('keydown', escape);
    return () => {
      document.removeEventListener('pointerdown', dismiss);
      document.removeEventListener('keydown', escape);
    };
  }, [visible]);

  return (
    <div
      className="route-legend"
      ref={legend}
      onPointerEnter={(event) => {
        if (event.pointerType === 'touch') return;
        window.clearTimeout(timer.current);
        if (!visible) timer.current = window.setTimeout(() => setState('preview'), 220);
      }}
      onPointerLeave={() => {
        window.clearTimeout(timer.current);
        if (state === 'preview') timer.current = window.setTimeout(() => setState('closed'), 360);
      }}
    >
      <button
        type="button"
        className="world-map-chip"
        aria-controls={id}
        aria-expanded={visible}
        aria-label={lines.map((line) => line.service + '  ' + line.node).join('，')}
        onFocus={(event) => {
          if (event.currentTarget.matches(':focus-visible')) {
            window.clearTimeout(timer.current);
            setState('preview');
          }
        }}
        onClick={() => {
          window.clearTimeout(timer.current);
          setState(state === 'pinned' ? 'closed' : 'pinned');
        }}
        onBlur={() => {
          window.clearTimeout(timer.current);
          setState('closed');
        }}
      >
        {lines.length} 条线路
      </button>
      <div
        ref={scrollViewport}
        className="route-labels"
        id={id}
        hidden={!visible}
        onMouseDown={(event) => event.preventDefault()}
      >
        {lines.map(({ service, node, exit }, index) => (
          <div key={service} className={'route-' + (index - 1)}>
            <span>{service}</span>
            <span>
              {node}
              {!exit ? '（地区未知）' : ''}
            </span>
          </div>
        ))}
      </div>
    </div>
  );
}

function formatTakeoverMode(snapshot: AppSnapshot): string {
  const tunEnabled = snapshot.features?.tunEnabled ?? false;
  const systemProxyEnabled = snapshot.features?.systemProxyEnabled ?? false;
  if (tunEnabled && systemProxyEnabled) return 'TUN + 系统代理';
  if (tunEnabled) return 'TUN 虚拟网卡';
  if (systemProxyEnabled) return '系统代理';
  return '仅本地端口';
}

function formatDelayBadge(
  health: CurrentNodeHealth | undefined,
  running: boolean
): { text: string; tone: 'success' | 'warning' | 'danger' | 'testing'; title?: string } | null {
  if (!running || !health) return null;
  if (health.delayStatus === 'testing') return { text: '测速中', tone: 'testing' };
  if (health.delayStatus === 'failed') return { text: '延迟异常', tone: 'danger' };
  if (health.delayStatus !== 'measured' || !health.delay) return null;
  if (health.delayUnstable) {
    return {
      text: `${health.delay} ms 抖动`,
      tone: 'warning',
      title: '双源测速中有一路超时，线路可能存在抖动'
    };
  }
  const tone = health.delay <= 120 ? 'success' : health.delay <= 260 ? 'warning' : 'danger';
  return { text: `${health.delay} ms`, tone };
}

function formatAvailabilityBadge(
  health: CurrentNodeHealth | undefined,
  running: boolean
): { label: string; tone: 'success' | 'warning' | 'danger' } | null {
  const availability = health?.availability;
  if (!running || !availability || availability.status !== 'measured') return null;
  if (availability.tone === 'danger') return { label: '不良', tone: 'danger' };
  if (availability.tone === 'warning') return { label: '一般', tone: 'warning' };
  return { label: '优秀', tone: 'success' };
}

function ExitDetails({ snapshot, switching }: { snapshot: AppSnapshot; switching: boolean }) {
  const [open, setOpen] = useState(false);
  const [copy, setCopy] = useState('');
  const dialog = useRef<HTMLDialogElement>(null);
  const title = useId();
  useModalDialog(dialog, open, () => setOpen(false));
  const network = snapshot.network;
  const direct = isDirectMode(snapshot);
  const ip = direct || switching ? undefined : network?.publicIP;
  const family = ip?.includes(':') ? 'IPv6' : 'IPv4';
  const label = direct ? '直连' : switching || network?.checkingExit ? '检测出口中' : '出口未识别';
  const address = ip && ip.length > 17 ? `${ip.slice(0, 8)}…${ip.slice(-7)}` : ip;
  const takeover = formatTakeoverMode(snapshot);
  const dnsMode = network?.dnsMode;
  useEffect(() => {
    setCopy('');
  }, [ip, open]);
  return (
    <>
      <button
        type="button"
        className="world-map-chip world-map-ip"
        title={ip ? `出口 ${family} ${ip}` : label}
        aria-haspopup="dialog"
        onClick={() => setOpen(true)}
      >
        {ip ? `${family} ${address}` : label}
      </button>
      <button
        type="button"
        className="world-map-chip world-map-takeover"
        title="查看出口和 DNS"
        aria-haspopup="dialog"
        onClick={() => setOpen(true)}
      >
        {takeover}
        {dnsMode && <span>{dnsMode}</span>}
      </button>
      <dialog
        className="settings-confirm-dialog exit-dialog"
        ref={dialog}
        aria-labelledby={title}
        {...({ closedby: 'any' } as Record<string, string>)}
      >
        {open && (
          <>
            <h2 id={title} className="settings-confirm-title">
              出口与 DNS
            </h2>
            <div className="settings-confirm-body">
              {ip ? (
                <>
                  Cloudflare 检测到的 {family}
                  <code>{ip}</code>
                </>
              ) : direct ? (
                '直连模式不检测出口'
              ) : network?.checkingExit || switching ? (
                label
              ) : (
                '本次未识别出口，可在测试页重测 Cloudflare'
              )}
            </div>
            <div className="settings-confirm-body">
              <div>DNS 模式 {dnsMode}</div>
              {network?.dnsEndpoint && <div>本地监听 {network.dnsEndpoint}</div>}
              <div>
                上游配置{' '}
                {snapshot.features.dnsSystemFallback ? '加密 DNS，直连优先使用系统 DNS' : '加密 DNS，按域名分流'}
              </div>
            </div>
            <div className="settings-confirm-actions">
              {ip && (
                <button
                  type="button"
                  className="secondary-button is-compact"
                  onClick={async () => setCopy(formatCopyAnnouncement(await copyTextToClipboard(ip)))}
                >
                  {copy || '复制 IP'}
                </button>
              )}
              <button type="button" className="secondary-button is-compact" onClick={() => setOpen(false)}>
                完成
              </button>
            </div>
          </>
        )}
      </dialog>
    </>
  );
}

export function WorldRouteMap({ snapshot, phase }: { snapshot: AppSnapshot; phase: RoutePhase }) {
  const running = snapshot.status === 'running';
  const direct = isDirectMode(snapshot);
  const region = running ? (snapshot.network?.region?.trim() ?? '') : '';
  const colo = running ? (snapshot.network?.colo?.trim() ?? '') : '';
  const node = direct ? '' : snapshot.currentNode;
  const exit = useMemo(() => (direct ? null : resolveMapExit(region, colo, node)), [direct, region, colo, node]);
  const extras = snapshot.mode === 'rule' && snapshot.ruleProfile === 'ruleset' ? snapshot.network?.exits : undefined;
  const lines = useMemo(() => {
    if (!running || direct || !node) return [];
    const result: RouteLabel[] = [{ service: '主线路', node, exit }];
    for (const item of extras ?? []) {
      if (!item.node) continue;
      const existing = result.find((line) => line.node === item.node);
      if (existing) existing.service += '、' + item.service;
      else if (result.length < 3) result.push({ ...item, exit: resolveMapExit('', '', item.node) });
    }
    return result;
  }, [node, direct, running, exit, extras]);
  const zoomMode =
    !exit || phase === 'stopped'
      ? 'global'
      : Math.abs(projectGeo(exit.point).x - origin.x) < 95
        ? 'regional'
        : 'corridor';
  const delayBadge = formatDelayBadge(snapshot.nodeHealth, running && !direct);
  const availabilityBadge = formatAvailabilityBadge(snapshot.nodeHealth, running && !direct);
  const routeWarning = running ? snapshot.nodeHealth?.routeWarning?.trim() : '';
  const note = phase === 'failed' ? '线路不可达' : running && !exit && !direct ? '出口待识别' : '';
  return (
    <div className={`route-map-panel world-map-panel is-${phase}`} data-route-phase={phase} data-zoom-mode={zoomMode}>
      <RouteCanvas phase={phase} exit={exit} lines={lines} />
      <div className="world-map-overlay-top">
        {(delayBadge || availabilityBadge || routeWarning) && (
          <div className="world-map-badge">
            {delayBadge && (
              <span
                className={`world-map-badge-delay world-map-latency is-${delayBadge.tone}`}
                title={delayBadge.title}
              >
                {delayBadge.text}
              </span>
            )}
            {availabilityBadge && (
              <span
                className={`world-map-badge-delay is-${availabilityBadge.tone}`}
                aria-label={`可用度 ${availabilityBadge.label}`}
              >
                {availabilityBadge.label}
              </span>
            )}
            {routeWarning && (
              <span className="world-map-badge-delay is-warning" title={routeWarning} aria-label={routeWarning}>
                线路抖动
              </span>
            )}
          </div>
        )}
        {note && <span className="world-map-note">{note}</span>}
      </div>
      <div className="world-map-overlay-bottom">
        {running ? (
          <ExitDetails snapshot={snapshot} switching={phase === 'switching'} />
        ) : (
          <span className="world-map-chip world-map-takeover">{formatTakeoverMode(snapshot)}</span>
        )}
      </div>
    </div>
  );
}
