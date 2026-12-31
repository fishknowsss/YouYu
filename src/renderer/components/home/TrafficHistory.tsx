import { useEffect, useState } from 'react';
import type { TrafficHistory as History } from '../../../shared/ipc';
import { scrollViewport } from '../../desktop/scrollbar';
import { SegmentedControl } from '../../desktop/SettingsControls';
import { formatBytes } from '../../desktop/updatePresentation';

const ranges = [
  { value: 7, label: '近 7 天' },
  { value: 30, label: '近 30 天' },
  { value: 0, label: '全部' }
] as const;

export function TrafficHistory({
  subscriptionId,
  cumulative,
  onDismiss
}: {
  subscriptionId?: string;
  cumulative: number;
  onDismiss: () => void;
}) {
  const [range, setRange] = useState<number>(7);
  const [history, setHistory] = useState<History | null>();
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    let active = true;
    async function load() {
      try {
        const result = await window.youyu!.getTrafficHistory(subscriptionId ? 'current' : 'all');
        if (active) setHistory(result.subscriptionId === subscriptionId ? result : null);
      } catch {
        if (active) setHistory(null);
      }
    }
    void load();
    return () => {
      active = false;
    };
  }, [subscriptionId, attempt]);

  const from =
    history && range ? new Date(Date.parse(history.today) - (range - 1) * 86400000).toISOString().slice(0, 10) : '';
  const days = history?.days.filter((day) => day.date >= from) ?? [];
  const peak = Math.max(1, ...days.map((day) => day.upload + day.download));
  const total = days.reduce((sum, day) => sum + day.upload + day.download, 0);
  return (
    <section className="panel history-dialog" aria-label="本机汇总">
      <div className="settings-modal-head">
        <div>
          <h2 className="settings-confirm-title">本机汇总</h2>
          <p className="settings-modal-subtitle">
            {subscriptionId ? '本订阅' : '全部订阅'}累计 {formatBytes(cumulative)}，含直连和旧版用量，按北京时间统计
          </p>
        </div>
        <SegmentedControl
          className="history-range"
          label="统计时段"
          value={range}
          options={ranges}
          onChange={setRange}
        />
      </div>
      <div className="history-scroll" key={range} ref={scrollViewport}>
        {history === null ? (
          <div className="empty">
            <span>未能读取流量记录</span>
            <button
              type="button"
              className="secondary-button"
              onClick={() => {
                setHistory(undefined);
                setAttempt(attempt + 1);
              }}
            >
              重试
            </button>
          </div>
        ) : !history || !days.length ? (
          <div className="empty">{history ? '这段时间没有流量记录' : '正在读取流量记录'}</div>
        ) : (
          <table>
            <thead>
              <tr>
                <th>日期</th>
                <th>下载</th>
                <th>上传</th>
                <th>合计</th>
              </tr>
            </thead>
            <tbody>
              {days.map(({ date, upload, download }) => (
                <tr key={date}>
                  <td>
                    <time dateTime={date}>{date}</time>
                    <span aria-hidden="true" className="history-bar">
                      <i style={{ width: (download / peak) * 100 + '%' }} />
                      <i style={{ width: (upload / peak) * 100 + '%' }} />
                    </span>
                  </td>
                  <td>{formatBytes(download)}</td>
                  <td>{formatBytes(upload)}</td>
                  <td>{formatBytes(upload + download)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
      <div className="settings-confirm-actions">
        <span>
          {history && days.length > 0 ? `表内合计 ${formatBytes(total)}，` : ''}此表最多保留 400 个有记录的日期
        </span>
        <button type="button" className="wide-button" onClick={onDismiss}>
          返回流量页
        </button>
      </div>
    </section>
  );
}
