import type { AppSnapshot } from '../../shared/ipc';

export function UpdateControl({
  snapshot,
  busy,
  onCheckUpdate,
  onInstallUpdate
}: {
  snapshot: AppSnapshot;
  busy: boolean;
  busyLabel?: string;
  onCheckUpdate: () => void;
  onInstallUpdate: () => void;
}) {
  const update = snapshot.update;
  const installable = update.status === 'available';
  const loading = ['checking', 'downloading', 'installing'].includes(update.status);
  const status =
    update.message ||
    (
      {
        available: '可更新至 ' + update.availableVersion,
        checking: '正在检查',
        downloading: '正在下载 ' + Math.round(update.percent ?? 0) + '%',
        installing: '正在重新打开',
        failed: '检查失败',
        'not-available': '已是最新版本',
        idle: '当前版本 ' + update.currentVersion
      } as Record<string, string>
    )[update.status] ||
    '当前版本 ' + update.currentVersion;
  return (
    <div className="update-row" aria-busy={loading}>
      <div className="update-copy" role="status">
        <span>软件更新</span>
        <strong>{status}</strong>
      </div>
      <button
        className={`${installable ? 'wide-button' : 'secondary-button'} settings-footer-action settings-action-update`}
        disabled={busy || loading}
        onClick={installable ? onInstallUpdate : onCheckUpdate}
      >
        {installable ? '安装更新' : '检查更新'}
      </button>
    </div>
  );
}
