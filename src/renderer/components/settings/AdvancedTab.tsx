import { scrollViewport } from '../../desktop/scrollbar';
import { useEffect, useRef, useState } from 'react';
import { regionEntries, isStrategyGroupName } from '../../../shared/regionCatalog';
import type { AppSettingsInput, AppSnapshot, DelayTestTarget, DelayTestTimeoutMs } from '../../../shared/ipc';
import type { ActionMessage } from '../../actionMessages';
import { SettingsSegmented, SettingsSwitch } from '../../desktop/SettingsControls';
import { ChoiceMenu } from '../../desktop/ChoiceMenu';

type AdvancedTabProps = {
  snapshot: AppSnapshot;
  busy: boolean;
  message: ActionMessage;
  onSave: (settings: AppSettingsInput) => void;
};

type PortMode = 'auto' | 'custom';

const portModeOptions: ReadonlyArray<{ value: PortMode; label: string }> = [
  { value: 'auto', label: '自动' },
  { value: 'custom', label: '自定义' }
];

const delayTestTargetOptions: ReadonlyArray<{ value: DelayTestTarget; label: string }> = [
  { value: 'auto', label: '双源' },
  { value: 'gstatic', label: 'Google' },
  { value: 'cloudflare', label: 'Cloudflare' }
];

const delayTestTimeoutOptions: ReadonlyArray<{ value: DelayTestTimeoutMs; label: string }> = [
  { value: 1500, label: '1.5 秒' },
  { value: 2000, label: '2 秒' },
  { value: 3000, label: '3 秒' },
  { value: 5000, label: '5 秒' }
];

export function AdvancedTab({ snapshot, busy, message, onSave }: AdvancedTabProps) {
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

  const { snifferEnabled, dnsSystemFallback = false } = snapshot.features;
  return (
    <div ref={scrollViewport} className="settings-tab-stack settings-advanced-tab">
      <div className="settings-group">
        <RoutingOptions snapshot={snapshot} busy={busy} onSave={onSave} />
      </div>
      <div className="settings-group">
        <div className="settings-item-row">
          <div className="settings-item-copy">
            <strong>测速目标</strong>
            <span>双源会同时测试 Google 和 Cloudflare</span>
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
        <div className="settings-item-row">
          <div className="settings-item-copy">
            <strong>测速超时</strong>
            <span>单次延迟测试的最长等待时间</span>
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
      </div>
      <div className="settings-group">
        <div className="settings-item-row">
          <div className="settings-item-copy">
            <strong>流量嗅探</strong>
            <span>从流量中识别域名，以便按域名分流</span>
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
        <div className="settings-item-row">
          <div className="settings-item-copy">
            <strong>系统 DNS 回退</strong>
            <span>直连时优先使用系统 DNS，适合校园网和公司内网</span>
          </div>
          <div className="settings-item-control">
            <SettingsSwitch
              label="系统 DNS 回退"
              checked={dnsSystemFallback}
              field="dnsSystemFallback"
              onChange={(next) => onSave({ dnsSystemFallback: next })}
            />
          </div>
        </div>
        <div className="settings-item-row">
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
                      ? `当前端口 ${mixedPort}`
                      : savedPort > 0
                        ? `固定端口 ${savedPort}`
                        : '应用后使用固定端口'
                    : running && mixedPort
                      ? `当前端口 ${mixedPort}`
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
                  disabled={busy || !portDraft.trim() || !portDirty}
                  onClick={applyCustomPort}
                >
                  应用
                </button>
              </div>
            )}
          </div>
        </div>
      </div>
    </div>
  );
}

function RoutingOptions({ snapshot, busy, onSave }: Pick<AdvancedTabProps, 'snapshot' | 'busy' | 'onSave'>) {
  const candidates = snapshot.nodes.filter((n) => !isStrategyGroupName(n.name));
  const {
    aiExit = 'auto',
    aiNode = '',
    autoRegion = '',
    autoFavoritesOnly = false,
    autoFailover = true
  } = snapshot.features;
  const available = snapshot.ruleProfile === 'ruleset' && snapshot.mode === 'rule';
  const hasFavorites = candidates.some((n) => n.favorite);
  const missing = aiExit === 'fixed' && !candidates.some((n) => n.name === aiNode);
  return (
    <>
      <div className="settings-item-row">
        <div className="settings-item-copy">
          <strong>AI 服务出口</strong>
          <span>
            {!available
              ? '切到规则模式并选择智能规则后生效'
              : missing
                ? '指定节点不可用，暂用自动'
                : aiExit === 'fixed'
                  ? '主节点切换时保持指定出口'
                  : aiExit === 'follow'
                    ? '与主线路同步'
                    : '根据线路情况选择出口'}
          </span>
        </div>
        <ChoiceMenu
          label="AI 服务出口"
          disabled={busy || !available}
          value={aiExit === 'fixed' ? 'node:' + aiNode : aiExit}
          options={[
            { value: 'auto', label: '自动' },
            { value: 'follow', label: '跟随主节点' },
            ...(missing ? [{ value: 'node:' + aiNode, label: aiNode + '（不可用）', disabled: true }] : []),
            ...candidates.map((n) => ({ value: 'node:' + n.name, label: n.name, node: true }))
          ]}
          onChange={(choice) =>
            onSave(
              choice.startsWith('node:')
                ? { aiExit: 'fixed', aiNode: choice.slice(5) }
                : { aiExit: choice === 'follow' ? 'follow' : 'auto' }
            )
          }
        />
      </div>
      <div className="settings-item-row">
        <div className="settings-item-copy">
          <strong>优先地区</strong>
          <span>自动选点时优先考虑此地区</span>
        </div>
        <ChoiceMenu
          label="优先地区"
          value={autoRegion}
          disabled={busy}
          onChange={(autoRegion) => onSave({ autoRegion })}
          options={[
            { value: '', label: '不限' },
            ...regionEntries.flatMap((r) => (r.preferredKey ? [{ value: r.preferredKey, label: r.label }] : []))
          ]}
        />
      </div>
      <div className="settings-item-row">
        <div className="settings-item-copy">
          <strong>仅使用收藏节点</strong>
          <span>{hasFavorites ? '自动选点时只从收藏中选择' : '请先在节点页收藏可用节点'}</span>
        </div>
        <SettingsSwitch
          disabled={!hasFavorites && !autoFavoritesOnly}
          field="autoFavoritesOnly"
          label="仅使用收藏节点"
          checked={autoFavoritesOnly}
          onChange={(autoFavoritesOnly) => onSave({ autoFavoritesOnly })}
        />
      </div>
      <div className="settings-item-row">
        <div className="settings-item-copy">
          <strong>自动故障切换</strong>
          <span>自动节点复测失败时，换一条可用线路</span>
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
