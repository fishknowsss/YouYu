import { useId, useRef } from 'react';
import type { AppSettingsInput, AppSnapshot } from '../../../shared/ipc';
import { SettingsSwitch } from '../../desktop/SettingsControls';
import { useModalDialog } from '../../utils/dialogLightDismiss';

type AdvancedNetworkDialogProps = {
  open: boolean;
  snapshot: AppSnapshot;
  busy: boolean;
  onSave: (settings: AppSettingsInput) => void;
  onClose: () => void;
};

export function AdvancedNetworkDialog({ open, snapshot, busy, onSave, onClose }: AdvancedNetworkDialogProps) {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  useModalDialog(dialogRef, open, onClose);

  const ipv6Enabled = Boolean(snapshot.features.ipv6Enabled);
  const dnsEnhanced = snapshot.features.dnsEnhanced;
  const snifferEnabled = snapshot.features.snifferEnabled;
  const dnsSystemFallback = Boolean(snapshot.features.dnsSystemFallback);
  const tunWarning = snapshot.features.tunEnabled && !dnsEnhanced;

  return (
    <dialog
      ref={dialogRef}
      className="settings-modal-dialog advanced-network-dialog"
      aria-labelledby={titleId}
      {...({ closedby: 'any' } as Record<string, string>)}
    >
      {open && (
        <>
          <div className="settings-modal-head">
            <div>
              <h1 id={titleId} className="settings-confirm-title">
                高级网络选项
              </h1>
              <p className="settings-modal-subtitle">连接时更改选项会自动重新加载配置</p>
            </div>
            <button type="button" className="pro-popover-close" aria-label="关闭高级网络选项" onClick={onClose}>
              <svg viewBox="0 0 12 12" width="12" height="12" aria-hidden="true">
                <path d="M3 3l6 6M9 3L3 9" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
              </svg>
            </button>
          </div>

          <div className="settings-modal-list">
            <div className="settings-modal-row">
              <div className="settings-item-copy">
                <strong>IPv6 支持</strong>
                <span>解析并转发 IPv6 流量，适用于双栈网络</span>
              </div>
              <div className="settings-item-control">
                <SettingsSwitch
                  label="IPv6 支持"
                  checked={ipv6Enabled}
                  disabled={busy}
                  onChange={(next) => onSave({ ipv6Enabled: next })}
                />
              </div>
            </div>

            <div className="settings-modal-row">
              <div className="settings-item-copy">
                <strong>增强 DNS（Fake-IP）</strong>
                <span>
                  {tunWarning
                    ? '已改用真实 IP，TUN 模式下部分域名分流可能受影响'
                    : '与 VPN 或游戏冲突时，可关闭并改用真实 IP'}
                </span>
              </div>
              <div className="settings-item-control">
                <SettingsSwitch
                  label="增强 DNS（Fake-IP）"
                  checked={dnsEnhanced}
                  disabled={busy}
                  onChange={(next) => onSave({ dnsEnhanced: next })}
                />
              </div>
            </div>

            <div className="settings-modal-row">
              <div className="settings-item-copy">
                <strong>流量嗅探（Sniffer）</strong>
                <span>识别连接域名，帮助分流和 AI 自动避坑</span>
              </div>
              <div className="settings-item-control">
                <SettingsSwitch
                  label="流量嗅探（Sniffer）"
                  checked={snifferEnabled}
                  disabled={busy}
                  onChange={(next) => onSave({ snifferEnabled: next })}
                />
              </div>
            </div>

            <div className="settings-modal-row">
              <div className="settings-item-copy">
                <strong>系统 DNS 回退</strong>
                <span>直连时优先使用系统 DNS，兼容校园网和企业内网</span>
              </div>
              <div className="settings-item-control">
                <SettingsSwitch
                  label="系统 DNS 回退"
                  checked={dnsSystemFallback}
                  disabled={busy || !dnsEnhanced}
                  onChange={(next) => onSave({ dnsSystemFallback: next })}
                />
              </div>
            </div>
          </div>

          <form method="dialog" className="settings-confirm-actions">
            <button type="submit" value="close" className="secondary-button is-compact" onClick={onClose}>
              完成
            </button>
          </form>
        </>
      )}
    </dialog>
  );
}
