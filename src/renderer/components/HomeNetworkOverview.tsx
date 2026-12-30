import { memo, useId } from 'react';
import type { AppSnapshot, RateSample } from '../../shared/ipc';
import { CurrentBandwidth } from '../desktop/NodeBandwidth';
import { byteScale, formatTransferRate } from '../desktop/updatePresentation';
import { RATE_GAP_MS, RATE_WINDOW_MS, useThroughput } from '../hooks/useThroughput';
import { WorldRouteMap } from './WorldRouteMap';

export type RoutePhase = 'starting' | 'running' | 'switching' | 'stopping' | 'stopped' | 'failed';

const NICE_STEPS = [1, 1.2, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10];

export function computeChartCeiling(peak: number): number {
  if (!Number.isFinite(peak) || peak <= 0) return 100 * 1024;
  const { size } = byteScale(peak);
  const value = Math.max(peak / size, 1);
  const magnitude = 10 ** Math.floor(Math.log10(value));
  const step = NICE_STEPS.find((candidate) => candidate * magnitude >= value) ?? 10;
  const top = Math.min(step * magnitude, 1024);
  return size === 1 ? Math.ceil(top / 2) * 2 : top * size;
}

export function HomeNetworkOverview({
  snapshot,
  phase,
  rateHistory,
  now = rateHistory?.at(-1)?.at
}: {
  snapshot: AppSnapshot;
  phase: RoutePhase;
  rateHistory?: RateSample[];
  now?: number;
}) {
  const running = snapshot.status === 'running';
  const live = useThroughput(running && rateHistory === undefined);
  const samples = running ? (rateHistory ?? live.samples) : [];
  now ??= live.now;
  const last = samples.at(-1);
  const latest = last && now - last.at <= RATE_GAP_MS ? last : undefined;
  const peak = samples.reduce((max, sample) => Math.max(max, sample.down, sample.up), 0);

  return (
    <section className="home-overview-grid" aria-label="网络概览">
      <WorldRouteMap snapshot={snapshot} phase={phase} />
      <div className="network-info-panel telemetry-panel">
        <div className="telemetry-header">
          <span className="panel-kicker">实时吞吐</span>
          <span className="telemetry-scale">峰值 {formatTransferRate(peak)}</span>
          <CurrentBandwidth snapshot={snapshot} iconOnly />
        </div>

        <ThroughputChart now={now} samples={samples} peak={peak} />

        <div className="telemetry-rates" aria-label="实时速率">
          {(['down', 'up'] as const).map((direction) => (
            <div key={direction} className={`telemetry-rate-item is-${direction}`}>
              <span className="telemetry-rate-label">
                <svg viewBox="0 0 12 12" width="13" height="13" aria-hidden="true">
                  <path
                    d="M6 1.5v9M2.5 7l3.5 3.5L9.5 7"
                    transform={direction === 'up' ? 'rotate(180 6 6)' : undefined}
                    fill="none"
                    stroke="currentColor"
                    strokeWidth="1.6"
                    strokeLinecap="round"
                    strokeLinejoin="round"
                  />
                </svg>
                {direction === 'down' ? '下行' : '上行'}
              </span>
              <strong className="telemetry-rate-value">{formatTransferRate(latest?.[direction])}</strong>
            </div>
          ))}
        </div>
      </div>
    </section>
  );
}

const WIDTH = 240;
const HEIGHT = 100;
const PAD = 8;
const BASE = HEIGHT - PAD;

function seriesPaths(samples: RateSample[], now: number, ceiling: number, direction: 'up' | 'down') {
  let line = '';
  let area = '';
  let start = 0;
  let prevX = 0;
  let prevY = 0;
  const close = () => `${line}L${prevX} ${BASE}H${start}Z`;
  let lines = '';
  for (let i = 0; i < samples.length; i++) {
    const sample = samples[i];
    const x = Math.round(WIDTH * (1 - (now - sample.at) / RATE_WINDOW_MS) * 10) / 10;
    const y = Math.round((BASE - (sample[direction] / ceiling) * (BASE - PAD)) * 10) / 10;
    if (!i || sample.at - samples[i - 1].at > RATE_GAP_MS) {
      if (line) {
        area += close();
        lines += line;
      }
      start = x;
      line = `M${x} ${y}h0`;
    } else {
      const mid = Math.round((prevX + x) * 5) / 10;
      line += `C${mid} ${prevY} ${mid} ${y} ${x} ${y}`;
    }
    prevX = x;
    prevY = y;
  }
  return { line: lines + line, area: area + close(), x: prevX, y: prevY };
}

const ThroughputChart = memo(function ThroughputChart({
  samples,
  peak,
  now
}: {
  now: number;
  samples: RateSample[];
  peak: number;
}) {
  const uid = useId();
  const ceiling = computeChartCeiling(peak);
  const { unit, size } = byteScale(ceiling);
  const top = ceiling / size;
  return (
    <div className="telemetry-chart-frame" role="img" aria-label={`最近 60 秒吞吐量，刻度 0 至 ${top} ${unit}/s`}>
      <div className="telemetry-y-axis" aria-hidden="true">
        {[PAD, HEIGHT / 2, BASE].map((y, i) => (
          <span className="telemetry-y-tick" key={y} style={{ top: `${y}%` }}>
            {top * (1 - i / 2)}
          </span>
        ))}
      </div>
      <div className="telemetry-plot">
        <svg
          className="telemetry-chart"
          viewBox={`0 0 ${WIDTH} ${HEIGHT}`}
          preserveAspectRatio="none"
          aria-hidden="true"
        >
          <path
            className="sparkline-guide"
            d={`M0 ${PAD}H${WIDTH} M0 50H${WIDTH} M60 ${PAD}V${BASE} M120 ${PAD}V${BASE} M180 ${PAD}V${BASE}`}
          />
          <path className="sparkline-baseline" d={`M0 ${BASE}H${WIDTH}`} />
          {peak > 0 &&
            (['down', 'up'] as const).map((direction) => {
              const { area, line, x, y } = seriesPaths(samples, now, ceiling, direction);
              const id = `${uid}-${direction}`;
              return (
                <g className={`is-${direction}`} key={direction}>
                  <defs>
                    <linearGradient id={id} x1="0" y1="0" x2="0" y2="1">
                      <stop offset="0%" stopColor="currentColor" stopOpacity="0.2" />
                      <stop offset="100%" stopColor="currentColor" stopOpacity="0" />
                    </linearGradient>
                  </defs>
                  <path className="sparkline-area" d={area} fill={`url(#${id})`} />
                  <path className={`sparkline-line sparkline-${direction}`} d={line} />
                  {y < BASE && <circle className="sparkline-tip" cx={x} cy={y} r="2.5" />}
                </g>
              );
            })}
        </svg>
      </div>
      <span className="telemetry-unit" aria-hidden="true">
        {unit}/s
      </span>
      <div className="telemetry-x-axis" aria-hidden="true">
        <span>60 秒前</span>
        <span>30 秒前</span>
        <span>现在</span>
      </div>
    </div>
  );
});
