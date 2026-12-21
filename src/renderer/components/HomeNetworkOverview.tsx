import { useId } from 'react';
import type { AppSnapshot, CurrentNodeHealth, MihomoMode, NetworkOverview } from '../../shared/ipc';
import { formatBytes } from '../desktop/updatePresentation';

export type RoutePhase = 'starting' | 'running' | 'switching' | 'stopping' | 'stopped' | 'failed';
export type RateSample = { down: number; up: number };

type RouteDestination = {
  x: number;
  y: number;
  label: string;
  direct?: boolean;
};

const CANVAS_WIDTH = 384;
const CANVAS_HEIGHT = 96;
const ORIGIN = { x: 76, y: 48 };

// 48x12 stylized Pacific-rim cartographic dot matrix (8px lattice, centered in 384x96).
const LAND_MATRIX = [
  '..##########.......................############.',
  '.##############..................###############',
  '.###############................################',
  '.###############........###.....################',
  '.##############.....##..####....###############.',
  '..#############.....##.###......###############.',
  '..############......#...#........##############.',
  '...#########......##.##............###########..',
  '....#######.......#...#.............#########...',
  '.....####........##..##..............######.....',
  '.................#####..#####.........###.......',
  '......................########..................'
];

const LAND_DOTS: Array<{ x: number; y: number }> = [];
for (let row = 0; row < LAND_MATRIX.length; row += 1) {
  const line = LAND_MATRIX[row];
  for (let col = 0; col < line.length; col += 1) {
    if (line[col] === '#') {
      LAND_DOTS.push({ x: col * 8 + 4, y: row * 8 + 4 });
    }
  }
}

const REGION_ANCHORS: Array<{ tokens: string[]; x: number; y: number; fallbackLabel: string }> = [
  { tokens: ['香港', 'hk', 'hkg', 'hong kong'], x: 164, y: 60, fallbackLabel: '中国香港' },
  { tokens: ['台湾', 'tw', 'tpe', 'taipei', 'taiwan'], x: 184, y: 54, fallbackLabel: '中国台湾' },
  { tokens: ['新加坡', 'sg', 'sin', 'singapore'], x: 172, y: 78, fallbackLabel: '新加坡' },
  { tokens: ['韩国', 'kr', 'icn', 'sel', 'korea', 'seoul'], x: 196, y: 38, fallbackLabel: '韩国' },
  { tokens: ['日本', 'jp', 'nrt', 'kix', 'hnd', 'tokyo', 'osaka', 'japan'], x: 224, y: 38, fallbackLabel: '日本' },
  {
    tokens: ['欧洲', '德国', '英国', '法国', '荷兰', 'fra', 'lhr', 'ams', 'cdg', 'europe', 'germany', 'uk'],
    x: 280,
    y: 22,
    fallbackLabel: '欧洲'
  },
  {
    tokens: ['美国', 'us', 'usa', 'sjc', 'lax', 'sea', 'sfo', 'nyc', 'iad', 'ord', 'dfw', 'united states'],
    x: 324,
    y: 40,
    fallbackLabel: '美国'
  }
];

function resolveDestination(snapshot: AppSnapshot, phase: RoutePhase): RouteDestination {
  const network = snapshot.network;
  const direct = snapshot.mode === 'direct' || snapshot.strategy === 'direct';
  if (direct && (phase === 'running' || phase === 'switching')) {
    return { x: 224, y: 48, label: '直连出口', direct: true };
  }
  const haystack = `${network?.region ?? ''} ${network?.colo ?? ''} ${snapshot.currentNode}`.toLowerCase();
  const matched = REGION_ANCHORS.find(({ tokens }) => tokens.some((token) => haystack.includes(token)));
  if (matched) {
    return {
      x: matched.x,
      y: matched.y,
      label: network?.region || matched.fallbackLabel
    };
  }
  if (phase === 'failed') return { x: 268, y: 42, label: '连接异常' };
  if (phase === 'stopped') return { x: 268, y: 42, label: '等待连接' };
  return {
    x: 268,
    y: 42,
    label: network?.region || network?.colo || '代理出口'
  };
}

function formatModeName(mode: MihomoMode): string {
  if (mode === 'global') return '全局转发';
  if (mode === 'direct') return '直连放行';
  return '规则分流';
}

function formatRate(bytesPerSecond = 0): string {
  if (!Number.isFinite(bytesPerSecond) || bytesPerSecond <= 0) return '0B/s';
  return `${formatBytes(bytesPerSecond)}/s`;
}

function formatRegionColo(network: NetworkOverview | undefined, running: boolean): string {
  if (!running) return '未连接';
  if (network?.region && network?.colo && network.region !== network.colo) {
    return `${network.region} · ${network.colo}`;
  }
  return network?.region || network?.colo || '待探测';
}

function formatDnsDisplay(network: NetworkOverview | undefined, running: boolean): { text: string; title: string } {
  const mode = network?.dnsMode || '系统 DNS';
  const endpoint = network?.dnsEndpoint;
  if (!running || !endpoint) {
    return { text: mode, title: endpoint ? `${mode} (${endpoint})` : mode };
  }
  const portMatch = endpoint.match(/:(\d+)$/);
  const compact = portMatch ? `${mode} :${portMatch[1]}` : endpoint;
  return { text: compact, title: `${mode} (${endpoint})` };
}

function formatTakeoverMode(snapshot: AppSnapshot): string {
  const tunEnabled = snapshot.features?.tunEnabled ?? false;
  const systemProxyEnabled = snapshot.features?.systemProxyEnabled ?? false;
  if (tunEnabled && systemProxyEnabled) return 'TUN + 系统代理';
  if (tunEnabled) return 'TUN 虚拟网卡';
  if (systemProxyEnabled) return '系统代理';
  return '仅本地端口';
}

function routeStatusCopy(phase: RoutePhase, mode: MihomoMode): string {
  if (phase === 'running') return `线路正常 · ${formatModeName(mode)}`;
  if (phase === 'switching') return '正在切换线路';
  if (phase === 'starting') return '正在建立连接';
  if (phase === 'stopping') return '正在断开连接';
  if (phase === 'failed') return '线路连接失败';
  return '未连接';
}

function delayQuality(
  health: CurrentNodeHealth,
  running: boolean
): {
  bars: number;
  tone: 'success' | 'warning' | 'danger' | 'testing' | 'muted';
  label: string;
} {
  if (!running) return { bars: 0, tone: 'muted', label: '未连接' };
  if (health.delayStatus === 'testing') return { bars: 2, tone: 'testing', label: '测试中' };
  if (health.delayStatus === 'failed') return { bars: 0, tone: 'danger', label: '异常' };
  if (typeof health.delay !== 'number') return { bars: 0, tone: 'muted', label: '未测' };
  const label = `${health.delay} ms`;
  if (health.delay <= 120) return { bars: 4, tone: 'success', label };
  if (health.delay <= 220) return { bars: 3, tone: 'success', label };
  if (health.delay <= 340) return { bars: 2, tone: 'warning', label };
  return { bars: 1, tone: 'danger', label };
}

export function HomeNetworkOverview({
  snapshot,
  phase,
  rateHistory
}: {
  snapshot: AppSnapshot;
  phase: RoutePhase;
  rateHistory: RateSample[];
}) {
  const uid = useId().replace(/:/g, '');
  const running = snapshot.status === 'running';
  const network = snapshot.network;
  const dest = resolveDestination(snapshot, phase);
  const dx = dest.x - ORIGIN.x;
  const ctrlX = ORIGIN.x + dx * 0.5;
  const ctrlY = dest.direct
    ? Math.min(ORIGIN.y, dest.y) - 12
    : Math.min(ORIGIN.y, dest.y) - Math.max(20, Math.min(30, dx * 0.13));
  const arcPath = `M ${ORIGIN.x} ${ORIGIN.y} Q ${ctrlX.toFixed(1)} ${ctrlY.toFixed(1)} ${dest.x} ${dest.y}`;
  const midX = 0.25 * ORIGIN.x + 0.5 * ctrlX + 0.25 * dest.x;
  const midY = 0.25 * ORIGIN.y + 0.5 * ctrlY + 0.25 * dest.y;
  const tangentAngle = (Math.atan2(dest.y - ORIGIN.y, dest.x - ORIGIN.x) * 180) / Math.PI;

  const dns = formatDnsDisplay(network, running);
  const regionColo = formatRegionColo(network, running);
  const takeover = formatTakeoverMode(snapshot);
  const quality = delayQuality(snapshot.nodeHealth, running);
  const hasExitProbe = Boolean(running && network?.publicIP);
  const routeSummary =
    phase === 'running' || phase === 'switching'
      ? `本地 → ${dest.direct ? '直连出口' : regionColo !== '待探测' ? regionColo : '代理出口'}`
      : phase === 'starting'
        ? '正在协商代理路由'
        : phase === 'failed'
          ? '本地 × 节点不可达'
          : '连接后显示路由路径';
  const networkStateLabel = !running ? '未连接' : hasExitProbe ? '实时' : '待探测';

  return (
    <section className="home-overview-grid" aria-label="网络概览">
      <div className={`route-map-panel is-${phase}`} data-route-phase={phase}>
        <div className="route-map-heading">
          <div className="route-map-title-group">
            <span className="panel-kicker">连接路径</span>
            <strong title={routeSummary}>{routeSummary}</strong>
          </div>
          <span className="route-map-node" title={snapshot.currentNode}>
            {snapshot.currentNode}
          </span>
        </div>

        <div className="route-map-stage">
          <svg
            className="route-map"
            viewBox={`0 0 ${CANVAS_WIDTH} ${CANVAS_HEIGHT}`}
            preserveAspectRatio="xMidYMid slice"
            role="img"
            aria-label={`本地到${dest.label}的连接路径，当前${routeStatusCopy(phase, snapshot.mode)}`}
          >
            <defs>
              <linearGradient
                id={`${uid}-arc`}
                x1={ORIGIN.x}
                y1={ORIGIN.y}
                x2={dest.x}
                y2={dest.y}
                gradientUnits="userSpaceOnUse"
              >
                <stop offset="0%" className="route-grad-start" />
                <stop offset="100%" className="route-grad-end" />
              </linearGradient>
            </defs>

            <g className="route-map-graticule" aria-hidden="true">
              <line x1="0" y1="24" x2={CANVAS_WIDTH} y2="24" />
              <line x1="0" y1="48" x2={CANVAS_WIDTH} y2="48" />
              <line x1="0" y1="72" x2={CANVAS_WIDTH} y2="72" />
              <line x1="96" y1="0" x2="96" y2={CANVAS_HEIGHT} />
              <line x1="192" y1="0" x2="192" y2={CANVAS_HEIGHT} />
              <line x1="288" y1="0" x2="288" y2={CANVAS_HEIGHT} />
            </g>

            {/* Architectural Pacific-rim cartographic dot matrix */}
            <g className="route-map-matrix" aria-hidden="true">
              {LAND_DOTS.map((dot) => (
                <circle key={`${dot.x}-${dot.y}`} cx={dot.x} cy={dot.y} r="1.45" />
              ))}
            </g>

            <path className="route-map-track" d={arcPath} pathLength={1} />

            <path
              className="route-map-flow"
              d={arcPath}
              pathLength={1}
              stroke={phase === 'running' ? `url(#${uid}-arc)` : undefined}
            />

            {phase === 'failed' ? (
              <g className="route-map-break" transform={`translate(${midX.toFixed(1)}, ${midY.toFixed(1)})`}>
                <circle r="6.5" />
                <path d="M-2.4 -2.4 L2.4 2.4 M2.4 -2.4 L-2.4 2.4" />
              </g>
            ) : (
              <path
                className="route-map-arrow"
                d="M-3.2 -2.8 L2.4 0 L-3.2 2.8"
                transform={`translate(${midX.toFixed(1)}, ${midY.toFixed(1)}) rotate(${tangentAngle.toFixed(1)})`}
              />
            )}

            <g className="route-pin route-pin-origin">
              <circle className="route-pin-ring" cx={ORIGIN.x} cy={ORIGIN.y} r="5.8" />
              <circle className="route-pin-core" cx={ORIGIN.x} cy={ORIGIN.y} r="2.9" />
            </g>

            <g className="route-pin route-pin-dest">
              <circle className="route-pin-breath" cx={dest.x} cy={dest.y} r="6.5" />
              <circle className="route-pin-ring" cx={dest.x} cy={dest.y} r="5.8" />
              <circle className="route-pin-core" cx={dest.x} cy={dest.y} r="3.1" />
            </g>

            <text className="route-map-label" x={ORIGIN.x} y={ORIGIN.y + 17} textAnchor="middle">
              本地
            </text>
            <text
              className="route-map-label route-map-label-dest"
              x={dest.x}
              y={dest.y > 68 ? dest.y - 11 : dest.y + 17}
              textAnchor="middle"
            >
              {dest.label}
            </text>
          </svg>
        </div>

        <div className="route-map-footer">
          <span className="route-map-status">
            <i className="connection-phase-dot" aria-hidden="true" />
            {routeStatusCopy(phase, snapshot.mode)}
          </span>
          <span className="route-map-rates">
            {formatRate(snapshot.runtime?.downloadPerSecond)} ↓ · {formatRate(snapshot.runtime?.uploadPerSecond)} ↑
          </span>
        </div>
      </div>

      <div className="network-info-panel">
        <div className="network-info-heading">
          <span className="panel-kicker">网络信息</span>
          <span className={`network-info-state ${hasExitProbe ? 'is-live' : ''}`}>{networkStateLabel}</span>
        </div>

        <div className="network-info-grid">
          <div className="network-info-cell">
            <span>出口 IP</span>
            <strong className="is-mono" title={network?.publicIP || (running ? '探测中' : '未连接')}>
              {network?.publicIP || (running ? '探测中' : '未连接')}
            </strong>
          </div>
          <div className="network-info-cell">
            <span>区域 / Colo</span>
            <strong title={regionColo}>{regionColo}</strong>
          </div>
          <div className="network-info-cell">
            <span>DNS</span>
            <strong title={dns.title}>{dns.text}</strong>
          </div>
          <div className="network-info-cell">
            <span>接管方式</span>
            <strong title={takeover}>{takeover}</strong>
          </div>
        </div>

        <div className="network-telemetry-strip">
          <div className="network-telemetry-head">
            <span className="network-telemetry-legend">
              实时吞吐
              <i className="legend-tick is-down" aria-hidden="true" />
              <i className="legend-tick is-up" aria-hidden="true" />
            </span>
            <span className={`delay-quality is-${quality.tone}`} aria-label={`延迟质量 ${quality.label}`}>
              <span className="delay-bars" aria-hidden="true">
                {[1, 2, 3, 4].map((level) => (
                  <i key={level} className={level <= quality.bars ? 'is-active' : ''} />
                ))}
              </span>
              <strong>{quality.label}</strong>
            </span>
          </div>
          <TrafficSparkline samples={rateHistory} running={running} uid={uid} />
        </div>
      </div>
    </section>
  );
}

function TrafficSparkline({ samples, running, uid }: { samples: RateSample[]; running: boolean; uid: string }) {
  const width = 240;
  const height = 24;
  const baseline = height - 2;
  const hasTraffic = running && samples.some((sample) => sample.down > 0 || sample.up > 0);

  if (!hasTraffic) {
    return (
      <svg
        className="network-sparkline"
        viewBox={`0 0 ${width} ${height}`}
        preserveAspectRatio="none"
        aria-hidden="true"
      >
        <line className="sparkline-baseline" x1="0" y1={baseline} x2={width} y2={baseline} />
      </svg>
    );
  }

  const series = samples.length === 1 ? [samples[0], samples[0]] : samples;
  const peak = Math.max(1024, ...series.map((sample) => Math.max(sample.down, sample.up)));
  const stepX = width / Math.max(1, series.length - 1);
  const toY = (value: number) => {
    const ratio = Math.max(0, Math.min(1, value / peak));
    return Number((baseline - ratio * (height - 6)).toFixed(1));
  };

  const downPoints = series.map((sample, index) => `${(index * stepX).toFixed(1)},${toY(sample.down)}`);
  const upPoints = series.map((sample, index) => `${(index * stepX).toFixed(1)},${toY(sample.up)}`);
  const downPath = `M ${downPoints.join(' L ')}`;
  const downArea = `${downPath} L ${width},${baseline} L 0,${baseline} Z`;
  const upPath = `M ${upPoints.join(' L ')}`;
  const lastDownY = toY(series[series.length - 1].down);

  return (
    <svg className="network-sparkline" viewBox={`0 0 ${width} ${height}`} preserveAspectRatio="none" aria-hidden="true">
      <defs>
        <linearGradient id={`${uid}-spark`} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" className="sparkline-fill-top" />
          <stop offset="100%" className="sparkline-fill-bottom" />
        </linearGradient>
      </defs>
      <line className="sparkline-baseline" x1="0" y1={baseline} x2={width} y2={baseline} />
      <path className="sparkline-area" d={downArea} fill={`url(#${uid}-spark)`} />
      <path className="sparkline-down" d={downPath} />
      <path className="sparkline-up" d={upPath} />
      <circle className="sparkline-tip" cx={width - 2} cy={lastDownY} r="2" />
    </svg>
  );
}
