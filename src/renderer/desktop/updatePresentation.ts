import type { AppUpdateSnapshot } from '../../shared/ipc';
import { updateInstallingMessage } from '../../shared/updateProgress';
import { formatUpdateUserMessage, type OperationKind } from '../../shared/userFacingCopy';

const BYTE_UNITS = ['B', 'KB', 'MB', 'GB', 'TB', 'PB', 'EB'];

export function byteScale(bytes: number) {
  let index = 0;
  while (index < BYTE_UNITS.length - 1 && Math.round(bytes / 1024 ** index) >= 1024) index++;
  return { unit: BYTE_UNITS[index], size: 1024 ** index };
}

export function formatBytes(bytes: number) {
  if (!Number.isFinite(bytes) || bytes <= 0) return '0B';
  const { unit, size } = byteScale(bytes);
  const amount = bytes / size;
  const value = amount.toFixed(size === 1 || Math.round(amount) >= 1000 ? 0 : 1);
  return value + unit;
}

export function formatTransferRate(bytesPerSecond = 0) {
  return `${formatBytes(bytesPerSecond)}/s`;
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
  const speed =
    downloading && !verifying && Number.isFinite(update.bytesPerSecond) && (update.bytesPerSecond ?? 0) > 0
      ? formatTransferRate(update.bytesPerSecond)
      : '';
  let transferText = '';
  if (verifying) transferText = '下载完成，正在校验';
  else if (downloading && !hasKnownProgress) transferText = '准备下载';
  else if (downloading) {
    const amount = hasByteRatio
      ? `${formatBytes(update.transferredBytes!)} / ${formatBytes(update.totalBytes!)}`
      : `${progress}%`;
    transferText = speed ? `${amount} ${speed}` : amount;
  }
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
      status +
        (version ? ' ' + version : '') +
        (Number.isFinite(update.percent) && !verifying ? ' ' + progress + '%' : '');
    progressValueText = verifying ? '正在校验更新包' : hasByteRatio ? `${progress}%，${transferText}` : transferText;
  } else if (confirming || checking) {
    text = confirming ? '正在确认最新版' : '正在检查更新';
    label = confirming ? '确认中' : '检查中';
    progressValueText = text;
  } else if (ready) {
    const resume = update.status === 'available' && update.canResume;
    label = resume ? '继续' : '安装';
    text =
      update.status === 'available'
        ? version
          ? (resume ? '可继续更新至 ' : '可更新至 ') + version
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
    compactText:
      downloading && !verifying && hasByteRatio && !update.message
        ? [version, progress + '%'].filter(Boolean).join(' ')
        : text,
    version,
    full,
    hasByteRatio,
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
