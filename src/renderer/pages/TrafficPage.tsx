import { useEffect, useState, useMemo } from 'react';
import type { AppSnapshot, ProxyUsage, UsagePoint, UsageQuery } from '../../shared/ipc';
import { SegmentedControl } from '../desktop/SettingsControls';
import { scrollViewport } from '../desktop/scrollbar';
import { formatBytes } from '../desktop/updatePresentation';
import { NodeNameWithFlag } from '../components/FlagIcon';
import { BrandMark } from '../components/BrandMark';
import { TrafficHistory } from '../components/home/TrafficHistory';

const ranges = [
  { value: 'today', label: '今天' },
  { value: 'week', label: '7 天' },
  { value: 'month', label: '30 天' },
  { value: 'all', label: '累计' }
] as const;
type RangeKey = (typeof ranges)[number]['value'];
type Amount = Pick<UsagePoint, 'upload' | 'download'>;
const total = (x: Amount) => x.upload + x.download;
function combined(items: UsagePoint[]) {
  return items.reduce((s, r) => ({ upload: s.upload + r.upload, download: s.download + r.download }), {
    upload: 0,
    download: 0
  });
}
function Pair({ value }: { value: Amount }) {
  return (
    <span className="usage-pair">
      <span>
        <i />
        下载 <b>{formatBytes(value.download)}</b>
      </span>
      <span>
        <i />
        上传 <b>{formatBytes(value.upload)}</b>
      </span>
    </span>
  );
}
function UsageArrow({ next = false }: { next?: boolean }) {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" aria-hidden="true">
      <path
        d={next ? 'm6 3 5 5-5 5' : 'm10 3-5 5 5 5'}
        stroke="currentColor"
        strokeWidth="1.6"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}
function AppIcon({ point }: { point: UsagePoint }) {
  return point.icon?.startsWith('data:image/png;base64,') ? (
    <img className="usage-icon" alt="" width="24" height="24" src={point.icon} />
  ) : (
    <span className="usage-icon" aria-hidden="true">
      {point.label === '未识别应用' ? '?' : Array.from(point.label)[0]?.toUpperCase()}
    </span>
  );
}

function chartBuckets(points: UsagePoint[], hourly: boolean) {
  const width = Math.max(1, Math.ceil(points.length / 31));
  const bars = [];
  for (let i = 0; i < points.length; i += width) {
    const part = points.slice(i, i + width),
      first = part[0].label,
      last = part.at(-1)!.label;
    const label = hourly ? first + ':00' : first + (last === first ? '' : ' 至 ' + last);
    bars.push({ label, first, last, ...combined(part) });
  }
  return bars;
}
function usagePath(values: number[], peak: number) {
  const dx = 100 / values.length;
  let path = '';
  for (const [i, value] of values.entries()) {
    const x = dx * (i + 0.5),
      y = 100 - (value / peak) * 100;
    const previous = i ? 100 - (values[i - 1] / peak) * 100 : y;
    path += i ? ` C${x - dx * 0.57} ${previous} ${x - dx * 0.43} ${y} ${x} ${y}` : `M${x} ${y}`;
  }
  return path;
}
function chartScale(maximum: number) {
  const unit = 1024 ** Math.max(0, Math.floor(Math.log(Math.max(1, maximum)) / Math.log(1024)));
  const step = 10 ** Math.floor(Math.log10(Math.max(1, maximum / unit)));
  return unit * step * ([1, 2, 3, 4, 5, 6, 8, 10].find((n) => n * unit * step >= maximum) ?? 10);
}

function UsageChart({
  amount,
  rangeLabel,
  points,
  hourly,
  hour,
  onSelect
}: {
  amount: Amount;
  rangeLabel: string;
  points: UsagePoint[];
  hourly: boolean;
  hour?: number;
  onSelect: (first: string, last: string) => void;
}) {
  const [hover, setHover] = useState<string>();
  const bars = useMemo(() => chartBuckets(points, hourly), [points, hourly]);
  const peak = chartScale(Math.max(...bars.map((b) => Math.max(b.download, b.upload)), 1));
  const interval = Math.max(1, Math.ceil(bars.length / 8));
  const focused = bars.find((b) => b.first === hover);
  const summary = focused ?? amount;
  const caption = focused
    ? hourly
      ? focused.label
      : focused.first === focused.last
        ? focused.first
        : focused.first.slice(5) + ' – ' + focused.last.slice(5)
    : rangeLabel;
  const compact = bars.length > 8;
  return (
    <div className="usage-chart">
      <div className="usage-summary">
        <span>{caption}</span>
        <strong>{formatBytes(total(summary))}</strong>
        <Pair value={summary} />
      </div>
      <div className={'usage-plot' + (compact ? ' is-dense' : '')}>
        <div className="usage-guides" aria-hidden="true">
          {[peak, peak / 2, 0].map((n) => (
            <span key={n}>{n ? formatBytes(n).replace(/\.0(?=[A-Z])/, '') : 0}</span>
          ))}
        </div>
        <svg className="usage-curves" viewBox="0 0 100 100" preserveAspectRatio="none" aria-hidden="true">
          {(['download', 'upload'] as const).map((key) => {
            const d = usagePath(
              bars.map((b) => b[key]),
              peak
            );
            return (
              <g key={key} className={'usage-' + key}>
                {bars.length > 1 && (
                  <path
                    d={d + ' V100 H' + 50 / bars.length + ' Z'}
                    stroke="none"
                    fill="currentColor"
                    fillOpacity=".065"
                  />
                )}
                <path
                  d={d}
                  stroke="currentColor"
                  strokeWidth="2.2"
                  strokeLinecap="round"
                  fill="none"
                  vectorEffect="non-scaling-stroke"
                />
              </g>
            );
          })}
        </svg>
        <div className="usage-columns">
          {bars.map((b, i) => {
            const active = hourly && Number(b.first) === hour;
            const marked = focused === b || (!focused && active);
            const tick = hourly ? b.first + ':00' : b.first.slice(5).replace('-', '/');
            return (
              <button
                type="button"
                key={b.first}
                aria-label={
                  b.label +
                  ' 合计 ' +
                  formatBytes(total(b)) +
                  '，下载 ' +
                  formatBytes(b.download) +
                  '，上传 ' +
                  formatBytes(b.upload)
                }
                className={marked ? 'is-point' : undefined}
                aria-pressed={hourly ? active : undefined}
                disabled={!total(b)}
                onMouseEnter={() => setHover(b.first)}
                onMouseLeave={() => setHover(undefined)}
                onFocus={() => setHover(b.first)}
                onBlur={() => setHover(undefined)}
                onClick={() => {
                  setHover(undefined);
                  onSelect(b.first, b.last);
                }}
              >
                {(!compact || marked) &&
                  (['download', 'upload'] as const).map((key) => (
                    <i key={key} className={'usage-' + key} style={{ bottom: (b[key] * 100) / peak + '%' }} />
                  ))}
                {i % interval === 0 && <span className="usage-tick">{tick}</span>}
              </button>
            );
          })}
        </div>
      </div>
    </div>
  );
}

function UsageEmpty({
  first,
  hasArchive,
  onShowAll,
  onArchive
}: {
  first?: string;
  hasArchive: boolean;
  onShowAll: () => void;
  onArchive: () => void;
}) {
  return (
    <div className="usage-breakdown usage-empty">
      <div className="usage-route" aria-hidden="true">
        <svg viewBox="0 0 36 36">
          <rect x="3" y="5" width="30" height="26" rx="6" />
          <path d="M3 13h30M9 9h1m4 0h1m-5 15 5-5 4 4 6-6" />
        </svg>
        <i />
        <BrandMark />
        <i />
        <svg viewBox="0 0 36 36">
          <circle cx="18" cy="18" r="15" />
          <ellipse cx="18" cy="18" rx="7" ry="15" />
          <path d="M4 13h28M4 23h28" />
        </svg>
      </div>
      <h2>{first ? '这段时间没有代理流量' : '还没有代理流量'}</h2>
      <p>
        {first
          ? '换个日期，或查看从 ' + first + ' 起的全部记录。'
          : '应用通过订阅节点联网后，就能按小时查看用量和访问的域名。'}
      </p>
      <p>直连不计入，明细仅保存在这台设备上。</p>
      {first ? (
        <button type="button" className="secondary-button" onClick={onShowAll}>
          查看累计
        </button>
      ) : hasArchive ? (
        <button type="button" className="secondary-button" onClick={onArchive}>
          查看汇总
        </button>
      ) : null}
    </div>
  );
}

function UsageBreakdown({
  data,
  amount,
  offset,
  onApp,
  onOffset
}: {
  data: ProxyUsage;
  amount: number;
  offset: number;
  onApp: (app: string) => void;
  onOffset: (n: number) => void;
}) {
  const selected = data.apps.find((a) => a.label === data.selectedApp);
  const [filter, setFilter] = useState('');
  const apps = filter
    ? data.apps.filter((a) => a.label.toLowerCase().includes(filter.trim().toLowerCase()))
    : data.apps;
  return (
    <div className="panel usage-breakdown">
      <section className="usage-apps">
        <h2>
          应用
          {filter || data.apps.length > 6 ? (
            <input
              className="usage-search"
              type="search"
              placeholder="搜索应用"
              aria-label="搜索应用"
              value={filter}
              onChange={(event) => setFilter(event.target.value)}
            />
          ) : (
            <small>{data.apps.length} 个</small>
          )}
        </h2>
        <div className="usage-scroll" ref={scrollViewport} key={filter}>
          {apps.map((app) => (
            <button
              type="button"
              className="usage-app"
              key={app.label}
              aria-pressed={app === selected}
              onClick={() => onApp(app.label)}
            >
              <AppIcon point={app} />
              <span title={app.label}>{app.label}</span>
              <b>{formatBytes(total(app))}</b>
              <span className="usage-share" aria-hidden="true">
                <i style={{ width: (total(app) / amount) * 100 + '%' }} />
              </span>
            </button>
          ))}
          {!apps.length && <div className="usage-blank">没有匹配的应用</div>}
        </div>
      </section>
      <section className="usage-targets">
        {selected ? (
          <>
            <div className="usage-selected">
              <h2 title={selected.label}>{selected.label}</h2>
              <small>{total(selected) < amount * 0.01 ? '<1' : Math.round((total(selected) * 100) / amount)}%</small>
              <Pair value={selected} />
            </div>
            <div className="usage-dest usage-labels">
              <span>域名</span>
              <span>节点</span>
              <span>下载</span>
              <span>上传</span>
            </div>
            <div ref={scrollViewport} className="usage-scroll" key={selected.label + '/' + offset}>
              {data.destinations.map((d) => (
                <div className="usage-dest" key={JSON.stringify([d.label, d.node])}>
                  <span title={d.label}>{d.label}</span>
                  <NodeNameWithFlag name={d.node ?? '—'} />
                  <span>{formatBytes(d.download)}</span>
                  <span>{formatBytes(d.upload)}</span>
                </div>
              ))}
            </div>
            {data.destinationCount > 50 && (
              <div className="usage-paging">
                <button type="button" disabled={!offset} onClick={() => onOffset(offset - 50)}>
                  上一页
                </button>
                {offset + 1}–{offset + data.destinations.length} / {data.destinationCount}
                <button
                  type="button"
                  disabled={offset + 50 >= data.destinationCount}
                  onClick={() => onOffset(offset + 50)}
                >
                  下一页
                </button>
              </div>
            )}
          </>
        ) : (
          <>
            <h2>流量去向</h2>
            <div className="usage-blank">选择应用查看域名和节点</div>
          </>
        )}
      </section>
    </div>
  );
}

const beijingToday = () => new Date(Date.now() + 28800000).toISOString().slice(0, 10);
function adjacent(date: string, offset: number) {
  return new Date(Date.parse(date) + offset * 86400000).toISOString().slice(0, 10);
}

type TrafficProps = { snapshot: AppSnapshot; all: boolean; onAll: (v: boolean) => void };
export function TrafficPage(props: TrafficProps) {
  return (
    <section className="workspace advanced-workspace">
      <header className="workspace-header">
        <h1>流量</h1>
      </header>
      <TrafficContent {...props} />
    </section>
  );
}
function TrafficContent({ snapshot, all, onAll }: TrafficProps) {
  const current = (!all && snapshot.activeSubscriptionId) || undefined;
  const [legacy, setLegacy] = useState(false);
  const [range, setRange] = useState<RangeKey>('week');
  const [zoom, setZoom] = useState<[string, string]>();
  const [day, setDay] = useState<string>();
  const [hour, setHour] = useState<number>();
  const [app, setApp] = useState<string>();
  const [offset, setOffset] = useState(0);
  const [retry, setRetry] = useState(0);
  const [reply, setReply] = useState<{ query: UsageQuery; data: ProxyUsage | null; owner?: string }>();
  const [today, setToday] = useState(beijingToday);
  const selectedDay = day ?? (range === 'today' ? today : undefined);
  const query = useMemo<UsageQuery>(
    () => ({
      scope: current ? 'current' : 'all',
      period: selectedDay ?? zoom?.[0] ?? range,
      until: selectedDay ? undefined : zoom?.[1],
      hour,
      app,
      offset
    }),
    [current, selectedDay, zoom, range, hour, app, offset]
  );
  useEffect(() => {
    if (legacy) return;
    let alive = true,
      busy = false,
      timer: number;
    async function load() {
      if (!alive || busy || document.hidden) return;
      busy = true;
      try {
        const data = await window.youyu!.getProxyUsage(query);
        if (!alive) return;
        if (data.subscriptionId !== current) throw new Error();
        setToday(data.today);
        setReply({ query, data, owner: current });
      } catch {
        if (alive) setReply({ query, data: null, owner: current });
      }
      busy = false;
      if (alive && snapshot.status === 'running' && (!selectedDay || selectedDay === today))
        timer = window.setTimeout(() => {
          if (!document.hidden) void load();
        }, 15000);
    }
    function resume() {
      window.clearTimeout(timer);
      if (!document.hidden) void load();
    }
    void load();
    document.addEventListener('visibilitychange', resume);
    return () => {
      alive = false;
      window.clearTimeout(timer);
      document.removeEventListener('visibilitychange', resume);
    };
  }, [query, current, legacy, retry, selectedDay, snapshot.status, today]);
  const data =
    reply?.owner === current &&
    reply?.query.period === query.period &&
    reply.query.until === query.until &&
    reply.query.hour === query.hour
      ? reply.data
      : undefined;
  const error = reply?.query === query && data === null;
  const chartPoints = data?.timeline ?? [];
  const amount = combined(data?.apps ?? []);
  const hourly = Boolean(selectedDay);
  const options =
    day && day !== today
      ? [{ value: 'date', label: '按日' }, ...ranges.slice(1)]
      : zoom && !day
        ? [{ value: 'segment', label: '选段' }, ...ranges.slice(1)]
        : ranges;
  const selectedRange = day ? (day === today ? 'today' : 'date') : zoom ? 'segment' : range;
  function reset(next?: string, h?: number) {
    setDay(next);
    setHour(h);
    setOffset(0);
  }
  function selectRange(next: RangeKey) {
    setRange(next);
    setZoom(undefined);
    setApp(undefined);
    reset();
  }
  const scope = (
    <SegmentedControl
      className="usage-scope"
      label="订阅范围"
      options={[
        { value: 'current', label: '本订阅', title: '本机当前订阅，跨套餐周期' },
        { value: 'all', label: '全部', title: '本机全部订阅，跨套餐周期' }
      ]}
      value={current ? 'current' : 'all'}
      disabled={!snapshot.activeSubscriptionId}
      onChange={(v) => {
        onAll(v === 'all');
        setOffset(0);
      }}
    />
  );
  const historic = current ? snapshot.subscriptionTraffic : snapshot.traffic;
  const hasArchive = !!historic && historic.totalUpload + historic.totalDownload > 0;
  const empty = !!data && !data.apps.length;
  if (legacy)
    return (
      <section className="usage-workspace legacy-workspace">
        <TrafficHistory
          key={current ?? ''}
          subscriptionId={current}
          cumulative={historic ? historic.totalDownload + historic.totalUpload : 0}
          onDismiss={() => setLegacy(false)}
        />
      </section>
    );
  return (
    <section className="usage-workspace" aria-label="流量">
      <section className={'panel usage-overview' + (empty ? ' is-empty' : '') + (hourly || zoom ? ' is-detail' : '')}>
        <div className="usage-heading">
          <h2 title="仅统计经过订阅代理的上下行流量，按北京时间记录">
            {hasArchive && (!empty || data.first) ? (
              <label className="usage-view">
                代理流量{' '}
                <svg viewBox="0 0 16 16" width="15" height="15" aria-hidden="true">
                  <path
                    d="m4 6 4 4 4-4"
                    stroke="currentColor"
                    strokeWidth="1.6"
                    strokeLinecap="round"
                    strokeLinejoin="round"
                    fill="none"
                  />
                </svg>
                <select aria-label="统计内容" value="proxy" onChange={(e) => setLegacy(e.target.value === 'history')}>
                  <option value="proxy">代理流量</option>
                  <option value="history">本机汇总（含直连）</option>
                </select>
              </label>
            ) : (
              '代理流量'
            )}
          </h2>
          {scope}
          <SegmentedControl
            className="usage-period"
            label="统计时段"
            value={selectedRange}
            options={options}
            onChange={(v) => {
              if (v !== 'date' && v !== 'segment') selectRange(v as RangeKey);
            }}
          />
        </div>
        {(hourly || zoom) && (
          <div className="usage-drill">
            {day || zoom ? (
              <button
                type="button"
                className="usage-back"
                onClick={() => {
                  reset();
                  if (!day) setZoom(undefined);
                }}
              >
                <UsageArrow />
                返回
              </button>
            ) : null}
            {hourly && (
              <div className="usage-days">
                <button
                  type="button"
                  aria-label="前一天"
                  disabled={!data?.first || selectedDay! <= data.first}
                  onClick={() => reset(adjacent(selectedDay!, -1))}
                >
                  <UsageArrow />
                </button>
                <label>
                  <input
                    type="date"
                    aria-label="选择日期"
                    value={selectedDay}
                    max={today}
                    min={data?.first}
                    onChange={(e) => {
                      if (e.target.value && e.target.validity.valid) reset(e.target.value);
                    }}
                  />
                </label>
                <button
                  type="button"
                  aria-label="后一天"
                  disabled={selectedDay! >= today}
                  onClick={() => reset(adjacent(selectedDay!, 1))}
                >
                  <UsageArrow next />
                </button>
              </div>
            )}
            {day && day !== today && (
              <button type="button" className="usage-back" onClick={() => selectRange('today')}>
                今天
              </button>
            )}
            {hour !== undefined && (
              <button type="button" onClick={() => reset(day)} className="usage-back">
                查看全天
              </button>
            )}
          </div>
        )}
        {error ? (
          <div className="usage-blank">
            未能读取流量记录{' '}
            <button className="secondary-button" onClick={() => setRetry(retry + 1)}>
              重试
            </button>
          </div>
        ) : !data ? (
          <div className="usage-blank">正在读取流量记录</div>
        ) : empty ? (
          <UsageEmpty
            first={data.first}
            hasArchive={hasArchive}
            onShowAll={() => selectRange('all')}
            onArchive={() => setLegacy(true)}
          />
        ) : (
          <UsageChart
            amount={amount}
            rangeLabel={
              hour !== undefined
                ? String(hour).padStart(2, '0') + ':00 – ' + String(hour + 1).padStart(2, '0') + ':00'
                : hourly
                  ? '全天合计'
                  : (chartPoints[0]?.label.slice(5) + ' – ' + chartPoints.at(-1)?.label.slice(5)).replaceAll('-', '/')
            }
            points={chartPoints}
            hourly={hourly}
            hour={hour}
            onSelect={(start, end) => {
              if (hourly) reset(day, hour === Number(start) ? undefined : Number(start));
              else if (start !== end) {
                setZoom([start, end]);
                setOffset(0);
              } else reset(start);
            }}
          />
        )}
      </section>
      {data && !empty && (
        <UsageBreakdown
          data={data}
          amount={total(amount)}
          offset={offset}
          onApp={(name) => {
            setApp(name);
            setOffset(0);
          }}
          onOffset={setOffset}
        />
      )}
    </section>
  );
}
