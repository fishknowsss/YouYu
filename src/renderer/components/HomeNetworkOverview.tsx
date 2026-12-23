import { useId } from 'react';
import type { AppSnapshot } from '../../shared/ipc';
import { formatBytes } from '../desktop/updatePresentation';
import { WorldRouteMap } from './WorldRouteMap';

export type RoutePhase = 'starting' | 'running' | 'switching' | 'stopping' | 'stopped' | 'failed';
export type RateSample = { down: number; up: number };

function formatRate(bytesPerSecond = 0): string {
  if (!Number.isFinite(bytesPerSecond) || bytesPerSecond <= 0) return '0B/s';
  return `${formatBytes(bytesPerSecond)}/s`;
}

function buildSmoothCurvePath(points: Array<{ x: number; y: number }>): string {
  if (points.length === 0) return '';
  if (points.length === 1) return `M ${points[0].x} ${points[0].y}`;
  if (points.length === 2) {
    return `M ${points[0].x} ${points[0].y} L ${points[1].x} ${points[1].y}`;
  }
  const segments = [`M ${points[0].x} ${points[0].y}`];
  for (let i = 1; i < points.length - 1; i += 1) {
    const midX = Number(((points[i].x + points[i + 1].x) / 2).toFixed(1));
    const midY = Number(((points[i].y + points[i + 1].y) / 2).toFixed(1));
    segments.push(`Q ${points[i].x} ${points[i].y} ${midX} ${midY}`);
  }
  const last = points[points.length - 1];
  segments.push(`L ${last.x} ${last.y}`);
  return segments.join(' ');
}

export function HomeNetworkOverview({
  snapshot,
  phase,
  rateHistory,
  onOpenConnections
}: {
  snapshot: AppSnapshot;
  phase: RoutePhase;
  rateHistory: RateSample[];
  onOpenConnections?: () => void;
}) {
  const uid = useId().replace(/:/g, '');
  const running = snapshot.status === 'running';
  const downRate = running ? (snapshot.runtime?.downloadPerSecond ?? 0) : 0;
  const upRate = running ? (snapshot.runtime?.uploadPerSecond ?? 0) : 0;
  const activeConnections = running ? (snapshot.runtime?.activeConnections ?? 0) : 0;
  const peakRate =
    running && rateHistory.length > 0
      ? Math.max(0, ...rateHistory.map((sample) => Math.max(sample.down, sample.up)))
      : 0;

  return (
    <section className="home-overview-grid" aria-label="网络概览">
      <WorldRouteMap snapshot={snapshot} phase={phase} />

      <div className="network-info-panel telemetry-panel">
        <div className="telemetry-header">
          <div className="telemetry-title-group">
            <span className="panel-kicker">实时吞吐</span>
            <span className="network-telemetry-legend" aria-hidden="true">
              <i className="legend-tick is-down" />
              <i className="legend-tick is-up" />
            </span>
          </div>
          <span className="telemetry-scale">{peakRate > 0 ? `峰值 ${formatRate(peakRate)}` : '60 秒'}</span>
        </div>

        <div className="telemetry-chart-wrap">
          <ThroughputChart samples={rateHistory} running={running} uid={uid} />
        </div>

        <div className="telemetry-rates" aria-label="实时速率">
          <div className="telemetry-rate-item is-down">
            <span className="telemetry-rate-label">
              <svg viewBox="0 0 12 12" width="11" height="11" aria-hidden="true">
                <path
                  d="M6 2.2v7.6M3.2 7l2.8 2.8L8.8 7"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.5"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              </svg>
              下行
            </span>
            <strong className="telemetry-rate-value">{formatRate(downRate)}</strong>
          </div>
          <div className="telemetry-rate-item is-up">
            <span className="telemetry-rate-label">
              <svg viewBox="0 0 12 12" width="11" height="11" aria-hidden="true">
                <path
                  d="M6 9.8V2.2M3.2 5L6 2.2 8.8 5"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.5"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              </svg>
              上行
            </span>
            <strong className="telemetry-rate-value">{formatRate(upRate)}</strong>
          </div>
        </div>

        <button
          type="button"
          className="telemetry-connections-button"
          onClick={onOpenConnections}
          disabled={!onOpenConnections}
          aria-label={`活动连接 ${activeConnections}，查看连接详情`}
        >
          <span className="telemetry-connections-label">活动连接</span>
          <span className="telemetry-connections-value">
            <strong>{activeConnections}</strong>
            {onOpenConnections && (
              <svg viewBox="0 0 12 12" width="12" height="12" aria-hidden="true">
                <path
                  d="M4.5 2.5L8 6l-3.5 3.5"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.5"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              </svg>
            )}
          </span>
        </button>
      </div>
    </section>
  );
}

function ThroughputChart({ samples, running, uid }: { samples: RateSample[]; running: boolean; uid: string }) {
  const width = 260;
  const height = 84;
  const padTop = 6;
  const baseline = height - 4;
  const plotHeight = baseline - padTop;
  const hasTraffic = running && samples.some((sample) => sample.down > 0 || sample.up > 0);

  if (!hasTraffic) {
    return (
      <svg
        className="network-sparkline telemetry-chart"
        viewBox={`0 0 ${width} ${height}`}
        preserveAspectRatio="none"
        aria-hidden="true"
      >
        <line
          className="sparkline-guide"
          x1="0"
          y1={padTop + plotHeight * 0.5}
          x2={width}
          y2={padTop + plotHeight * 0.5}
        />
        <line className="sparkline-baseline" x1="0" y1={baseline} x2={width} y2={baseline} />
      </svg>
    );
  }

  const series = samples.length === 1 ? [samples[0], samples[0]] : samples.slice(-60);
  const peak = Math.max(1024, ...series.map((sample) => Math.max(sample.down, sample.up)));
  const stepX = width / Math.max(1, series.length - 1);
  const toY = (value: number) => {
    const ratio = Math.max(0, Math.min(1, value / peak));
    return Number((baseline - ratio * plotHeight).toFixed(1));
  };

  const downPts = series.map((sample, index) => ({
    x: Number((index * stepX).toFixed(1)),
    y: toY(sample.down)
  }));
  const upPts = series.map((sample, index) => ({
    x: Number((index * stepX).toFixed(1)),
    y: toY(sample.up)
  }));

  const downLine = buildSmoothCurvePath(downPts);
  const downArea = `${downLine} L ${width} ${baseline} L 0 ${baseline} Z`;
  const upLine = buildSmoothCurvePath(upPts);
  const upArea = `${upLine} L ${width} ${baseline} L 0 ${baseline} Z`;
  const lastDown = downPts[downPts.length - 1];

  return (
    <svg
      className="network-sparkline telemetry-chart"
      viewBox={`0 0 ${width} ${height}`}
      preserveAspectRatio="none"
      aria-hidden="true"
    >
      <defs>
        <linearGradient id={`${uid}-down-area`} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" className="sparkline-fill-top" />
          <stop offset="100%" className="sparkline-fill-bottom" />
        </linearGradient>
        <linearGradient id={`${uid}-up-area`} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" className="sparkline-up-fill-top" />
          <stop offset="100%" className="sparkline-up-fill-bottom" />
        </linearGradient>
      </defs>
      <line
        className="sparkline-guide"
        x1="0"
        y1={padTop + plotHeight * 0.5}
        x2={width}
        y2={padTop + plotHeight * 0.5}
      />
      <line className="sparkline-baseline" x1="0" y1={baseline} x2={width} y2={baseline} />
      <path className="sparkline-up-area" d={upArea} fill={`url(#${uid}-up-area)`} />
      <path className="sparkline-area" d={downArea} fill={`url(#${uid}-down-area)`} />
      <path className="sparkline-up" d={upLine} />
      <path className="sparkline-down" d={downLine} />
      <circle className="sparkline-tip" cx={Math.max(2, lastDown.x - 1)} cy={lastDown.y} r="2.2" />
    </svg>
  );
}
