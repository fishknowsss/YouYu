import { useId } from 'react';
import type { AppSnapshot } from '../../shared/ipc';
import { formatBytes } from '../desktop/updatePresentation';
import { WorldRouteMap } from './WorldRouteMap';

export type RoutePhase = 'starting' | 'running' | 'switching' | 'stopping' | 'stopped' | 'failed';
export type RateSample = { at: number; down: number; up: number };

const DEFAULT_IDLE_CEILING = 100 * 1024;
const NICE_STEPS = [1, 1.2, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10];

function formatRate(bytesPerSecond = 0): string {
  if (!Number.isFinite(bytesPerSecond) || bytesPerSecond <= 0) return '0B/s';
  return `${formatBytes(bytesPerSecond)}/s`;
}

function trimAxisDecimal(value: number): string {
  const fixed = value >= 100 ? value.toFixed(0) : value.toFixed(1);
  return fixed.endsWith('.0') ? fixed.slice(0, -2) : fixed;
}

export function computeChartCeiling(rawPeak: number): number {
  if (!Number.isFinite(rawPeak) || rawPeak <= 0) return DEFAULT_IDLE_CEILING;
  const clamped = Math.max(1024, rawPeak);
  const unit = clamped >= 1024 ** 3 ? 1024 ** 3 : clamped >= 1024 ** 2 ? 1024 ** 2 : clamped >= 1024 ? 1024 : 1;
  const value = clamped / unit;
  const magnitude = 10 ** Math.floor(Math.log10(value));
  const normalized = value / magnitude;
  const step = NICE_STEPS.find((candidate) => candidate >= normalized - 1e-9) ?? 10;
  return step * magnitude * unit;
}

export function formatAxisRate(bytesPerSecond: number): string {
  if (!Number.isFinite(bytesPerSecond) || bytesPerSecond <= 0) return '0';
  if (bytesPerSecond < 1024) return `${Math.round(bytesPerSecond)} B/s`;
  if (bytesPerSecond < 1024 ** 2) return `${trimAxisDecimal(bytesPerSecond / 1024)} KB/s`;
  if (bytesPerSecond < 1024 ** 3) return `${trimAxisDecimal(bytesPerSecond / 1024 ** 2)} MB/s`;
  return `${trimAxisDecimal(bytesPerSecond / 1024 ** 3)} GB/s`;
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
  now = rateHistory.at(-1)?.at ?? 0
}: {
  snapshot: AppSnapshot;
  phase: RoutePhase;
  rateHistory: RateSample[];
  now?: number;
  onOpenConnections?: () => void;
}) {
  const uid = useId().replace(/:/g, '');
  const running = snapshot.status === 'running';
  const last = rateHistory.at(-1);
  const latest = last && now - last.at <= 3500 ? last : undefined;
  const downRate = running ? (latest?.down ?? (last ? 0 : (snapshot.runtime?.downloadPerSecond ?? 0))) : 0;
  const upRate = running ? (latest?.up ?? (last ? 0 : (snapshot.runtime?.uploadPerSecond ?? 0))) : 0;
  const peakRate = running
    ? Math.max(downRate, upRate, ...rateHistory.map((sample) => Math.max(sample.down, sample.up)))
    : 0;

  return (
    <section className="home-overview-grid" aria-label="网络概览">
      <WorldRouteMap snapshot={snapshot} phase={phase} />

      <div className="network-info-panel telemetry-panel">
        <div className="telemetry-header">
          <div className="telemetry-title-group">
            <span className="panel-kicker">实时吞吐</span>
            <span className="network-telemetry-legend" aria-hidden="true">
              <span className="legend-item">
                <i className="legend-tick is-down" />
                下行
              </span>
              <span className="legend-item">
                <i className="legend-tick is-up" />
                上行
              </span>
            </span>
          </div>
          <span className="telemetry-scale">{peakRate > 0 ? `峰值 ${formatRate(peakRate)}` : '60 秒'}</span>
        </div>

        <ThroughputChart now={now} samples={rateHistory} peakRate={peakRate} uid={uid} />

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
      </div>
    </section>
  );
}

function ThroughputChart({
  samples,
  peakRate,
  uid,
  now
}: {
  now: number;
  samples: RateSample[];
  peakRate: number;
  uid: string;
}) {
  const width = 240;
  const height = 76;
  const padTop = 6;
  const padBottom = 6;
  const baseline = height - padBottom;
  const plotHeight = baseline - padTop;
  const midY = Number((padTop + plotHeight * 0.5).toFixed(1));
  const topPct = Number(((padTop / height) * 100).toFixed(2));
  const midPct = Number(((midY / height) * 100).toFixed(2));
  const botPct = Number(((baseline / height) * 100).toFixed(2));
  const hasTraffic = peakRate > 0 && samples.length > 0;
  const ceiling = computeChartCeiling(peakRate);
  const maxLabel = formatAxisRate(ceiling);
  const midLabel = formatAxisRate(ceiling / 2);

  let downLine = '';
  let downArea = '';
  let upLine = '';
  let upArea = '';
  let lastDownPercent: number | undefined;

  if (hasTraffic) {
    const toX = (at: number) => Number((width * Math.max(0, 1 - (now - at) / 60000)).toFixed(1));
    const toY = (value: number) => {
      const ratio = Math.max(0, Math.min(1, value / ceiling));
      return Number((baseline - ratio * plotHeight).toFixed(1));
    };

    const segments: RateSample[][] = [];
    for (const sample of samples) {
      const tail = segments.at(-1);
      if (!tail || sample.at - tail[tail.length - 1].at > 3500) segments.push([sample]);
      else tail.push(sample);
    }
    for (const segment of segments) {
      const down = buildSmoothCurvePath(segment.map((p) => ({ x: toX(p.at), y: toY(p.down) })));
      const up = buildSmoothCurvePath(segment.map((p) => ({ x: toX(p.at), y: toY(p.up) })));
      const close =
        ' L ' +
        toX(segment[segment.length - 1].at) +
        ' ' +
        baseline +
        ' L ' +
        toX(segment[0].at) +
        ' ' +
        baseline +
        ' Z ';
      downLine += down + ' ';
      upLine += up + ' ';
      downArea += down + close;
      upArea += up + close;
    }
    const last = samples[samples.length - 1];
    if (now - last.at < 200) lastDownPercent = Number(((toY(last.down) / height) * 100).toFixed(2));
  }

  return (
    <div className="telemetry-chart-frame" aria-label={`吞吐量走势，刻度 0 至 ${maxLabel}`}>
      <div className="telemetry-y-axis" aria-hidden="true">
        <span className="telemetry-y-tick" style={{ top: `${topPct}%` }}>
          {maxLabel}
        </span>
        <span className="telemetry-y-tick" style={{ top: `${midPct}%` }}>
          {midLabel}
        </span>
        <span className="telemetry-y-tick" style={{ top: `${botPct}%` }}>
          0
        </span>
      </div>

      <div className="telemetry-plot-area">
        <svg
          className="network-sparkline telemetry-chart"
          viewBox={`0 0 ${width} ${height}`}
          preserveAspectRatio="none"
          aria-hidden="true"
        >
          {hasTraffic && (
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
          )}
          <line
            className="sparkline-guide is-top"
            x1="0"
            y1={padTop}
            x2={width}
            y2={padTop}
            vectorEffect="non-scaling-stroke"
          />
          <line
            className="sparkline-guide is-mid"
            x1="0"
            y1={midY}
            x2={width}
            y2={midY}
            vectorEffect="non-scaling-stroke"
          />
          <line
            className="sparkline-baseline"
            x1="0"
            y1={baseline}
            x2={width}
            y2={baseline}
            vectorEffect="non-scaling-stroke"
          />
          {hasTraffic && (
            <>
              <path className="sparkline-up-area" d={upArea} fill={`url(#${uid}-up-area)`} />
              <path className="sparkline-area" d={downArea} fill={`url(#${uid}-down-area)`} />
              <path className="sparkline-up" d={upLine} vectorEffect="non-scaling-stroke" />
              <path className="sparkline-down" d={downLine} vectorEffect="non-scaling-stroke" />
            </>
          )}
        </svg>
        {lastDownPercent !== undefined && (
          <span className="telemetry-tip-dot" style={{ top: `${lastDownPercent}%` }} aria-hidden="true" />
        )}
      </div>

      <div className="telemetry-x-axis" aria-hidden="true">
        <span className="telemetry-x-tick is-start">-60s</span>
        <span className="telemetry-x-tick is-mid">-30s</span>
        <span className="telemetry-x-tick is-end">现在</span>
      </div>
    </div>
  );
}
