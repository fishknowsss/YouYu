import type { DailyTraffic, ProxyUsage, UsagePoint, UsageQuery } from '../src/shared/ipc';
import Antigravity from './app-icons/Antigravity.png?inline';
import Chrome from './app-icons/Chrome.png?inline';
import Codex from './app-icons/Codex.png?inline';
import Safari from './app-icons/Safari.png?inline';
import Steam from './app-icons/Steam.png?inline';

// OS thumbnails for the example processes only. Desktop builds resolve their own icons.
export const demoAppIcons: Record<string, string> = { Antigravity, Chrome, Codex, Safari, Steam };

const apps = [
  ['Codex', 'chatgpt.com', 'api.openai.com', 'files.oaiusercontent.com'],
  ['Safari', 'www.youtube.com', 'i.ytimg.com', 'developer.apple.com'],
  ['Antigravity', 'cloudcode-pa.googleapis.com', 'storage.googleapis.com'],
  ['Chrome', 'github.com', 'objects.githubusercontent.com'],
  ['Steam', 'store.steampowered.com', 'cdn.akamai.steamstatic.com']
];
function add(target: Map<string, UsagePoint>, label: string, upload: number, download: number, node?: string) {
  const key = label + (node ?? '');
  const p = target.get(key) ?? { label, upload: 0, download: 0, node };
  p.upload += upload;
  p.download += download;
  target.set(key, p);
}
function rank(m: Map<string, UsagePoint>) {
  return [...m.values()].sort((a, b) => b.upload + b.download - a.upload - a.download);
}
export function demoProxyUsage(
  query: UsageQuery,
  today: string,
  days: DailyTraffic[],
  subscriptionId?: string
): ProxyUsage {
  const hourly = !query.until && query.period.includes('-');
  const selected = query.until
    ? days.filter((d) => d.date >= query.period && d.date <= query.until!)
    : hourly
      ? days.filter((d) => d.date === query.period)
      : days.slice(0, query.period === 'week' ? 7 : query.period === 'month' ? 30 : undefined);
  const timeline = new Map<string, UsagePoint>(),
    usage = new Map<string, UsagePoint>(),
    targets = new Map<string, Map<string, UsagePoint>>();
  if (hourly) for (let h = 0; h < 24; h++) add(timeline, String(h).padStart(2, '0'), 0, 0);
  for (const d of selected) {
    const last = d.date === today ? new Date(Date.now() + 28800000).getUTCHours() : 23;
    const weights = Array.from(
      { length: last + 1 },
      (_, h) => [1, 1, 1, 1, 1, 2, 6, 12, 16, 28, 20, 11, 8, 7, 55, 14, 11, 8, 24, 9, 6, 9, 3, 2][h]
    );
    let remaining = weights.reduce((s, w) => s + w, 0),
      up = d.upload,
      down = d.download;
    for (const [h, w] of weights.entries()) {
      let u = Math.round((up * w) / remaining),
        v = Math.round((down * w) / remaining);
      remaining -= w;
      up -= u;
      down -= v;
      add(timeline, hourly ? String(h).padStart(2, '0') : d.date, u, v);
      if (query.hour !== undefined && query.hour !== h) continue;
      const dist = h === 14 ? [82, 6, 8, 3, 1] : [35, 31, 19, 12, 3];
      let weight = 100;
      for (const [i, [name, ...domains]] of apps.entries()) {
        const pull = Math.round((v * dist[i]) / weight),
          push = Math.round(u * (i === 0 ? 0.78 : dist[i] / weight));
        weight -= dist[i];
        v -= pull;
        u -= push;
        add(usage, name, push, pull);
        const list = targets.get(name) ?? new Map<string, UsagePoint>();
        targets.set(name, list);
        let left = pull,
          out = push;
        for (const [idx, domain] of domains.entries()) {
          const fraction = idx === domains.length - 1 ? 1 : 0.68;
          const upload = Math.round(out * fraction),
            download = Math.round(left * fraction);
          add(list, domain, upload, download, i === 3 || idx === 2 ? '香港 01' : '日本 01');
          out -= upload;
          left -= download;
        }
      }
    }
  }
  const list = rank(usage).map((point) => ({ ...point, icon: demoAppIcons[point.label] }));
  const selectedApp = list.find((a) => a.label === query.app)?.label ?? list[0]?.label ?? '';
  const destinations = rank(targets.get(selectedApp) ?? new Map());
  return {
    today,
    first: days.at(-1)?.date,
    subscriptionId,
    timeline: [...timeline.values()].sort((a, b) => a.label.localeCompare(b.label)),
    apps: list,
    destinations,
    destinationCount: destinations.length,
    selectedApp
  };
}
