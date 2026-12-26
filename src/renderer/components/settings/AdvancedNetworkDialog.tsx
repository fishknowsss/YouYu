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
              <p className="settings-modal-subtitle">修改后若代理运行中将自动无感热重载内核配置</p>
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
                <span>允许内核与 DNS 解析并转发 IPv6 流量（适配教育网与双栈线路）</span>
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
                    ? '已关闭：TUN 模式下可能影响域名分流准确度'
                    : '默认开启；与企业 VPN、Tailscale 或部分游戏冲突时可关闭作为逃生开关'}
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
                <span>从 HTTP / TLS / QUIC 握手中还原真实域名，提升分流与 AI 避坑精度</span>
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
                <span>直连优先兼容系统 DNS 并增加海外 DoH 回退，适配企业内网私有域名与校园网</span>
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
