import { useEffect, useId, useRef, useState } from 'react';
import { regionEntries, isStrategyGroupName } from '../../../shared/regionCatalog';
import type { AppSettingsInput, AppSnapshot, DelayTestTarget, DelayTestTimeoutMs } from '../../../shared/ipc';
import type { ActionMessage } from '../../actionMessages';
import { SettingsSegmented, SettingsSwitch } from '../../desktop/SettingsControls';
import { useModalDialog } from '../../utils/dialogLightDismiss';

type AdvancedNetworkDialogProps = {
  open: boolean;
  snapshot: AppSnapshot;
  busy: boolean;
  message: ActionMessage;
  onSave: (settings: AppSettingsInput) => void;
  onClose: () => void;
};

type PortMode = 'auto' | 'custom';

const portModeOptions: ReadonlyArray<{ value: PortMode; label: string }> = [
  { value: 'auto', label: '自动' },
  { value: 'custom', label: '自定义' }
];

const delayTestTargetOptions: ReadonlyArray<{ value: DelayTestTarget; label: string }> = [
  { value: 'auto', label: '双源均衡' },
  { value: 'gstatic', label: 'Google' },
  { value: 'cloudflare', label: 'Cloudflare' }
];

const delayTestTimeoutOptions: ReadonlyArray<{ value: DelayTestTimeoutMs; label: string }> = [
  { value: 1500, label: '1.5s' },
  { value: 2000, label: '2s' },
  { value: 3000, label: '3s' },
  { value: 5000, label: '5s' }
];

export function AdvancedNetworkDialog({ open, snapshot, busy, message, onSave, onClose }: AdvancedNetworkDialogProps) {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  useModalDialog(dialogRef, open, onClose);

  const running = snapshot.status === 'running';
  const mixedPort = snapshot.network?.mixedPort;
  const savedPort = snapshot.features.customMixedPort ?? 0;
  const savedPortMode: PortMode = savedPort > 0 ? 'custom' : 'auto';
  const [portMode, setPortMode] = useState<PortMode>(savedPortMode);
  const [portDraft, setPortDraft] = useState(savedPort > 0 ? String(savedPort) : '17890');
  const [portDirty, setPortDirty] = useState(false);
  const [portError, setPortError] = useState('');
  const pendingSavedPortRef = useRef<number | undefined>(undefined);
  const pendingSawBusyRef = useRef(false);
  const prevBusyRef = useRef(busy);
  const prevSavedPortRef = useRef(savedPort);
  const prevMessageRef = useRef(message);

  useEffect(() => {
    const savedPortChanged = prevSavedPortRef.current !== savedPort;
    const busyEnded = prevBusyRef.current && !busy;
    const newErrorMessage = prevMessageRef.current !== message && message.tone === 'error' && Boolean(message.text);
    prevSavedPortRef.current = savedPort;
    prevBusyRef.current = busy;
    prevMessageRef.current = message;

    const pending = pendingSavedPortRef.current;
    if (pending !== undefined) {
      if (savedPort === pending) {
        pendingSavedPortRef.current = undefined;
        pendingSawBusyRef.current = false;
        setPortDirty(false);
        setPortMode(savedPortMode);
        if (savedPort > 0) setPortDraft(String(savedPort));
        setPortError('');
        return;
      }
      if (busy) {
        pendingSawBusyRef.current = true;
        return;
      }
      if ((busyEnded && pendingSawBusyRef.current) || newErrorMessage) {
        pendingSavedPortRef.current = undefined;
        pendingSawBusyRef.current = false;
        if (pending === 0) {
          setPortDirty(false);
          setPortMode(savedPortMode);
          if (savedPort > 0) setPortDraft(String(savedPort));
          setPortError('');
        }
      }
      return;
    }

    if (savedPortChanged && !portDirty) {
      setPortMode(savedPortMode);
      if (savedPort > 0) setPortDraft(String(savedPort));
      setPortError('');
    }
  }, [savedPort, savedPortMode, busy, message, portDirty]);

  const delayTestTarget = snapshot.features.delayTestTarget ?? 'auto';
  const delayTestTimeoutMs = snapshot.features.delayTestTimeoutMs ?? 2000;
  function handlePortModeChange(next: PortMode) {
    setPortMode(next);
    setPortError('');
    if (next === 'auto') {
      if (savedPort !== 0) {
        pendingSavedPortRef.current = 0;
        pendingSawBusyRef.current = false;
        setPortDirty(true);
        onSave({ customMixedPort: 0 });
      } else {
        pendingSavedPortRef.current = undefined;
        pendingSawBusyRef.current = false;
        setPortDirty(false);
      }
      return;
    }
    pendingSavedPortRef.current = undefined;
    pendingSawBusyRef.current = false;
    setPortDirty(savedPort === 0 || portDraft.trim() !== String(savedPort));
  }

  function applyCustomPort() {
    if (busy) return;
    const trimmed = portDraft.trim();
    if (!/^\d+$/.test(trimmed)) {
      setPortError('请输入 1024–65535 的端口');
      return;
    }
    const parsed = Number(trimmed);
    if (!Number.isSafeInteger(parsed) || parsed < 1024 || parsed > 65535) {
      setPortError('端口范围为 1024–65535');
      return;
    }
    setPortError('');
    if (parsed === savedPort) {
      pendingSavedPortRef.current = undefined;
      pendingSawBusyRef.current = false;
      setPortDirty(false);
    } else {
      pendingSavedPortRef.current = parsed;
      pendingSawBusyRef.current = false;
      setPortDirty(true);
    }
    onSave({ customMixedPort: parsed });
  }

  const [panel, setPanel] = useState<'network' | 'routes'>('network');
  const dnsEnhanced = snapshot.features.dnsEnhanced;
  const snifferEnabled = snapshot.features.snifferEnabled;
  const dnsSystemFallback = Boolean(snapshot.features.dnsSystemFallback);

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
              <p className="settings-modal-subtitle">
                {panel === 'network' ? '自定义端口需点「应用」，可能短暂中断连接' : '不影响手动选择的主节点'}
              </p>
            </div>
            <SettingsSegmented<'network' | 'routes'>
              inline
              toneOverride="neutral"
              label="高级网络分组"
              value={panel}
              options={[
                { value: 'network', label: '网络与测速' },
                { value: 'routes', label: '选点与分流' }
              ]}
              onChange={setPanel}
            />
            <button type="button" className="pro-popover-close" aria-label="关闭高级网络选项" onClick={onClose}>
              <svg viewBox="0 0 12 12" width="12" height="12" aria-hidden="true">
                <path d="M3 3l6 6M9 3L3 9" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
              </svg>
            </button>
          </div>

          <div className="settings-modal-list">
            {panel === 'routes' ? (
              <RoutingOptions snapshot={snapshot} busy={busy} onSave={onSave} />
            ) : (
              <>
                {' '}
                <div className="settings-modal-row">
                  <div className="settings-item-copy">
                    <strong>监听端口</strong>
                    {portError ? (
                      <span className="is-error" role="alert">
                        {portError}
                      </span>
                    ) : (
                      <span className="settings-lan-inline">
                        <span>
                          {portMode === 'custom'
                            ? running && mixedPort
                              ? `当前 :${mixedPort}`
                              : savedPort > 0
                                ? `固定 :${savedPort}`
                                : '推荐 10240–32000'
                            : running && mixedPort
                              ? `当前 :${mixedPort}`
                              : '自动分配可用端口'}
                        </span>
                      </span>
                    )}
                  </div>
                  <div className="settings-item-control settings-port-controls">
                    <div className="settings-port-mode">
                      <SettingsSegmented<PortMode>
                        label="监听端口模式"
                        inline
                        toneOverride="neutral"
                        value={portMode}
                        options={portModeOptions}
                        field="customMixedPort"
                        disabled={busy}
                        onChange={handlePortModeChange}
                      />
                    </div>
                    {portMode === 'custom' && (
                      <div className="settings-port-input-group">
                        <input
                          type="text"
                          inputMode="numeric"
                          aria-label="自定义端口"
                          className="settings-port-input"
                          value={portDraft}
                          disabled={busy}
                          maxLength={5}
                          placeholder="17890"
                          onChange={(event) => {
                            const nextValue = event.target.value;
                            setPortError('');
                            setPortDraft(nextValue);
                            setPortDirty(savedPort === 0 || nextValue.trim() !== String(savedPort));
                          }}
                          onKeyDown={(event) => {
                            if (event.key === 'Enter') {
                              event.preventDefault();
                              applyCustomPort();
                            }
                          }}
                        />
                        <button
                          type="button"
                          className="wide-button is-compact"
                          disabled={busy || !portDraft.trim()}
                          onClick={applyCustomPort}
                        >
                          应用
                        </button>
                      </div>
                    )}
                  </div>
                </div>
                <div className="settings-modal-row">
                  <div className="settings-item-copy">
                    <strong>测速目标</strong>
                    <span>节点延迟测速使用的探测地址</span>
                  </div>
                  <div className="settings-item-control is-wide">
                    <SettingsSegmented<DelayTestTarget>
                      label="测速目标"
                      inline
                      toneOverride="neutral"
                      value={delayTestTarget}
                      options={delayTestTargetOptions}
                      field="delayTestTarget"
                      onChange={(next) => onSave({ delayTestTarget: next })}
                    />
                  </div>
                </div>
                <div className="settings-modal-row">
                  <div className="settings-item-copy">
                    <strong>测速超时</strong>
                    <span>单次节点测速等待上限</span>
                  </div>
                  <div className="settings-item-control is-wide">
                    <SettingsSegmented<DelayTestTimeoutMs>
                      label="测速超时"
                      inline
                      toneOverride="neutral"
                      value={delayTestTimeoutMs}
                      options={delayTestTimeoutOptions}
                      field="delayTestTimeoutMs"
                      onChange={(next) => onSave({ delayTestTimeoutMs: next })}
                    />
                  </div>
                </div>
                <div className="settings-modal-row">
                  <div className="settings-item-copy">
                    <strong>流量嗅探</strong>
                    <span>识别连接域名，帮助分流和 AI 自动避坑</span>
                  </div>
                  <div className="settings-item-control">
                    <SettingsSwitch
                      label="流量嗅探"
                      checked={snifferEnabled}
                      field="snifferEnabled"
                      onChange={(next) => onSave({ snifferEnabled: next })}
                    />
                  </div>
                </div>
                <div className="settings-modal-row">
                  <div className="settings-item-copy">
                    <strong>系统 DNS 回退</strong>
                    <span>
                      {dnsEnhanced ? '直连时优先使用系统 DNS，兼容校园网和企业内网' : '开启增强 DNS 后可调整'}
                    </span>
                  </div>
                  <div className="settings-item-control">
                    <SettingsSwitch
                      label="系统 DNS 回退"
                      checked={dnsSystemFallback}
                      field="dnsSystemFallback"
                      disabled={!dnsEnhanced}
                      onChange={(next) => onSave({ dnsSystemFallback: next })}
                    />
                  </div>
                </div>
              </>
            )}
          </div>

          <form method="dialog" className="settings-confirm-actions">
            {message.tone === 'error' && (
              <span className="settings-action-status is-error" role="alert" title={message.detail || message.text}>
                {message.text}
              </span>
            )}
            <button type="submit" value="close" className="secondary-button is-compact" onClick={onClose}>
              完成
            </button>
          </form>
        </>
      )}
    </dialog>
  );
}

function RoutingOptions({ snapshot, busy, onSave }: Pick<AdvancedNetworkDialogProps, 'snapshot' | 'busy' | 'onSave'>) {
  const candidates = snapshot.nodes.filter((n) => !isStrategyGroupName(n.name));
  const {
    aiExit = 'auto',
    aiNode = '',
    autoRegion = '',
    autoFavoritesOnly = false,
    autoFailover = true
  } = snapshot.features;
  const missing = aiExit === 'fixed' && !candidates.some((n) => n.name === aiNode);
  return (
    <>
      {' '}
      <div className="settings-modal-row">
        <div className="settings-item-copy">
          <strong>AI 服务出口</strong>
          <span>
            {snapshot.ruleProfile !== 'ruleset' || snapshot.mode !== 'rule'
              ? '仅在智能规则模式生效'
              : missing
                ? '指定节点不可用，暂用自动'
                : aiExit === 'fixed'
                  ? '主节点切换时保持指定出口'
                  : aiExit === 'follow'
                    ? '与主线路同步'
                    : '根据线路情况选择出口'}
          </span>
        </div>
        <select
          className="route-select"
          aria-label="AI 服务出口"
          disabled={busy}
          value={aiExit === 'fixed' ? 'node:' + aiNode : aiExit}
          onChange={(e) => {
            const choice = e.target.value;
            onSave(
              choice.startsWith('node:')
                ? { aiExit: 'fixed', aiNode: choice.slice(5) }
                : { aiExit: choice === 'follow' ? 'follow' : 'auto' }
            );
          }}
        >
          <option value="auto">自动</option>
          <option value="follow">跟随主节点</option>
          {missing && (
            <option disabled value={'node:' + aiNode}>
              {aiNode}（不可用）
            </option>
          )}
          <optgroup label="指定节点">
            {candidates.map((n) => (
              <option key={n.name} value={'node:' + n.name}>
                {n.name}
              </option>
            ))}
          </optgroup>
        </select>
      </div>
      <div className="settings-modal-row">
        <div className="settings-item-copy">
          <strong>自动节点</strong>
          <span>优先地区</span>
        </div>
        <select
          className="route-select"
          aria-label="优先地区"
          value={autoRegion}
          disabled={busy}
          onChange={(e) => onSave({ autoRegion: e.target.value })}
        >
          <option value="">不限</option>
          {regionEntries
            .filter((r) => r.preferredKey)
            .map((r) => (
              <option key={r.code} value={r.preferredKey}>
                {r.label}
              </option>
            ))}
        </select>
      </div>
      <div className="settings-modal-row">
        <div className="settings-item-copy">
          <strong>仅使用收藏节点</strong>
          <span>限制自动选点范围</span>
        </div>
        <SettingsSwitch
          field="autoFavoritesOnly"
          label="仅使用收藏节点"
          checked={autoFavoritesOnly}
          onChange={(autoFavoritesOnly) => onSave({ autoFavoritesOnly })}
        />
      </div>
      <div className="settings-modal-row">
        <div className="settings-item-copy">
          <strong>自动故障切换</strong>
          <span>仅自动模式在线路复测失败后切换</span>
        </div>
        <SettingsSwitch
          field="autoFailover"
          label="自动故障切换"
          checked={autoFailover}
          onChange={(autoFailover) => onSave({ autoFailover })}
        />
      </div>
    </>
  );
}
