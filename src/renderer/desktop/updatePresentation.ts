import type { AppUpdateSnapshot } from '../../shared/ipc';
import { updateInstallingMessage } from '../../shared/updateProgress';
import { formatUpdateUserMessage, type OperationKind } from '../../shared/userFacingCopy';

export function formatBytes(bytes: number) {
  if (bytes < 1024) return `${bytes}B`;
  if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(1) + 'KB';
  if (bytes < 1024 ** 3) return (bytes / 1024 ** 2).toFixed(1) + 'MB';
  return (bytes / 1024 ** 3).toFixed(1) + 'GB';
}

export function formatTransferRate(bytesPerSecond?: number) {
  if (typeof bytesPerSecond !== 'number' || !Number.isFinite(bytesPerSecond) || bytesPerSecond <= 0) {
    return '';
  }
  return `${formatBytes(bytesPerSecond)}/s`;
}

function transfer(update: AppUpdateSnapshot, progress: number, speed: string) {
  if (update.downloadPhase === 'verifying') return '下载完成，正在校验';
  const { transferredBytes, totalBytes } = update;
  if (transferredBytes != null && totalBytes != null && totalBytes > 0) {
    const base = formatBytes(transferredBytes) + ' / ' + formatBytes(totalBytes);
    return speed ? `${base} · ${speed}` : base;
  }
  if (update.percent == null) return '准备下载';
  const pct = `${progress}%`;
  return speed ? `${pct} · ${speed}` : pct;
}

// The native updater can offer an install directly. Older pending downloads
// keep their handoff and recovery messages across a profile migration.
export function updatePresentation(update: AppUpdateSnapshot, busy: boolean, operationKind?: OperationKind) {
  const version = update.downloadedVersion || update.availableVersion;
  const failed = update.status === 'failed';
  const checking = update.status === 'checking' || (busy && operationKind === 'update-check');
  const downloading = update.status === 'downloading';
  const installing = update.status === 'installing';
  const offered = update.status === 'downloaded' || update.status === 'available';
  const confirming = offered && busy && operationKind === 'update-install';
  const verifying = downloading && update.downloadPhase === 'verifying';
  const full = downloading && update.downloadPhase === 'full-download';
  const active = checking || confirming || downloading || installing;
  const ready = offered && !active;
  const hasByteRatio =
    update.transferredBytes != null &&
    update.totalBytes != null &&
    Number.isFinite(update.transferredBytes) &&
    Number.isFinite(update.totalBytes) &&
    update.totalBytes > 0;
  const hasKnownProgress = Number.isFinite(update.percent) || hasByteRatio;
  const progress = Number.isFinite(update.percent)
    ? Math.max(0, Math.min(100, Math.round(update.percent!)))
    : hasByteRatio
      ? Math.max(0, Math.min(100, Math.round((update.transferredBytes! / update.totalBytes!) * 100)))
      : 0;
  const speed = downloading && !verifying ? formatTransferRate(update.bytesPerSecond) : '';
  const transferText = downloading ? transfer(update, progress, speed) : '';
  const showProgress = active;
  const indeterminate = checking || confirming || installing || verifying || (downloading && !hasKnownProgress);

  let text = '尚未检查';
  let label = '检查更新';
  let progressValueText = '';
  if (installing) {
    text = updateInstallingMessage;
    label = '安装中';
    progressValueText = updateInstallingMessage;
  } else if (downloading) {
    label = verifying ? '校验中' : full ? '完整包' : '下载中';
    const status = verifying ? '正在校验更新包' : full ? '正在下载完整更新包' : '正在下载更新包';
    text =
      update.message ||
      status + (version ? ' ' + version : '') + (update.percent != null && !verifying ? ' ' + progress + '%' : '');
    progressValueText = verifying
      ? '正在校验更新包'
      : hasKnownProgress
        ? transferText
          ? `${progress}%，${transferText}`
          : `${progress}%`
        : '准备下载';
  } else if (confirming || checking) {
    text = confirming ? '正在确认最新版' : '正在检查更新';
    label = confirming ? '确认中' : '检查中';
    progressValueText = text;
  } else if (ready) {
    label = '安装';
    text =
      update.status === 'available'
        ? version
          ? '可更新至 ' + version
          : '发现更新'
        : formatUpdateUserMessage(update) || '已下载 ' + (version || '新版本');
  } else if (failed) {
    text = formatUpdateUserMessage(update) || '检查失败，请重试';
    label = '重新检查';
  } else if (update.status === 'not-available') {
    text = update.message || '已是最新版本';
  }
  return {
    label,
    text,
    active,
    ready,
    failed,
    checking,
    confirming,
    installing,
    downloading,
    verifying,
    showProgress,
    indeterminate,
    progress,
    progressValueText,
    speed,
    transfer: transferText,
    visible: active || ready || failed
  };
}
