import { useEffect, useRef, useState } from 'react';
import type { AppSettingsInput, AppSnapshot, DelayTestTarget, DelayTestTimeoutMs } from '../../../shared/ipc';
import type { ActionMessage, OperationKind } from '../../actionMessages';
import { SettingsSegmented, SettingsSwitch } from '../../desktop/SettingsControls';
import { buildTerminalProxyCommand, copyTextToClipboard, formatCopyAnnouncement } from '../../utils/dialogLightDismiss';
import { AdvancedNetworkDialog } from './AdvancedNetworkDialog';
import { KernelToolsDialog } from './KernelToolsDialog';

type NetworkTabProps = {
  snapshot: AppSnapshot;
  busy: boolean;
  operationKind?: OperationKind;
  message: ActionMessage;
  onSave: (settings: AppSettingsInput) => void;
  onRepair: () => void;
  onExportDiagnostics: () => void;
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

export function NetworkTab({
  snapshot,
  busy,
  operationKind,
  message,
  onSave,
  onRepair,
  onExportDiagnostics
}: NetworkTabProps) {
  const savedPort = snapshot.features.customMixedPort ?? 0;
  const savedPortMode: PortMode = savedPort > 0 ? 'custom' : 'auto';
  const [portMode, setPortMode] = useState<PortMode>(savedPortMode);
  const [portDraft, setPortDraft] = useState(savedPort > 0 ? String(savedPort) : '17890');
  const [portDirty, setPortDirty] = useState(false);
  const [portError, setPortError] = useState('');
  const [copiedEndpoint, setCopiedEndpoint] = useState('');
  const [terminalCopyText, setTerminalCopyText] = useState('');
  const [advancedOpen, setAdvancedOpen] = useState(false);
  const [toolsOpen, setToolsOpen] = useState(false);
  const copyTimerRef = useRef<number | undefined>(undefined);
  const terminalCopyTimerRef = useRef<number | undefined>(undefined);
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

  useEffect(() => {
    return () => {
      window.clearTimeout(copyTimerRef.current);
      window.clearTimeout(terminalCopyTimerRef.current);
    };
  }, []);

  const repairing = busy && operationKind === 'repair';
  const exporting = busy && operationKind === 'export-diagnostics';
  const diagnosticIssue = getDiagnosticIssueCopy(snapshot.diagnostics.issueKind);
  const actionMessageIsError = message.tone === 'error' && Boolean(message.text);
  const actionStatus = actionMessageIsError ? message.text : diagnosticIssue || message.text;
  const actionStatusIsError = actionMessageIsError || Boolean(diagnosticIssue);

  const running = snapshot.status === 'running';
  const mixedPort = snapshot.network?.mixedPort;
  const lanAddresses = snapshot.network?.lanAddresses ?? [];
  const lanEndpoints =
    snapshot.features.allowLan && running && mixedPort ? lanAddresses.map((ip) => `${ip}:${mixedPort}`) : [];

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

  async function copyEndpoint(endpoint: string) {
    const ok = await copyTextToClipboard(endpoint);
    if (!ok) return;
    setCopiedEndpoint(endpoint);
    window.clearTimeout(copyTimerRef.current);
    copyTimerRef.current = window.setTimeout(() => setCopiedEndpoint(''), 1600);
  }

  async function copyTerminalCommand(port: number) {
    const cmd = buildTerminalProxyCommand(port);
    const ok = await copyTextToClipboard(cmd);
    setTerminalCopyText(formatCopyAnnouncement(ok, '已复制命令', '复制失败'));
    window.clearTimeout(terminalCopyTimerRef.current);
    terminalCopyTimerRef.current = window.setTimeout(() => setTerminalCopyText(''), 2000);
  }

  const commandPort = running && mixedPort ? mixedPort : savedPort > 0 ? savedPort : 0;

  const primaryLanEndpoint = lanEndpoints[0];
  const systemProxyEnabled = snapshot.features.systemProxyEnabled;
  const tunEnabled = snapshot.features.tunEnabled;
  const adBlockEnabled = snapshot.features.adBlockEnabled ?? true;
  const delayTestTarget = snapshot.features.delayTestTarget ?? 'auto';
  const delayTestTimeoutMs = snapshot.features.delayTestTimeoutMs ?? 2000;
  const systemProxyHint = systemProxyEnabled
    ? '自动写入系统代理，关闭后可仅用 TUN 或本地端口'
    : tunEnabled
      ? '已关闭，当前仅通过 TUN 接管流量'
      : '已关闭，当前仅监听本地端口供手动配置';
  const adBlockHint = snapshot.ruleProfile === 'subscription' ? '仅智能规则模式生效' : '拦截常见广告与追踪域名';

  return (
    <div className="settings-tab-stack settings-network-tab">
      <div className="settings-group">
        <div className="settings-item-row">
          <div className="settings-item-copy">
            <strong>系统代理</strong>
            <span>{systemProxyHint}</span>
          </div>
          <div className="settings-item-control">
            <SettingsSwitch
              label="系统代理"
              checked={systemProxyEnabled}
              disabled={busy}
              onChange={(next) => onSave({ systemProxyEnabled: next })}
            />
          </div>
        </div>

        <div className="settings-item-row">
          <div className="settings-item-copy">
            <strong>TUN 模式</strong>
            <span>通过虚拟网卡接管流量，Mac 首次使用需授权安装服务</span>
          </div>
          <div className="settings-item-control">
            <SettingsSwitch
              label="TUN 模式"
              checked={tunEnabled}
              disabled={busy}
              onChange={(next) => onSave({ tunEnabled: next })}
            />
          </div>
        </div>

        <div className="settings-item-row">
          <div className="settings-item-copy">
            <strong>广告与追踪拦截</strong>
            <span>{adBlockHint}</span>
          </div>
          <div className="settings-item-control">
            <SettingsSwitch
              label="广告与追踪拦截"
              checked={adBlockEnabled}
              disabled={busy}
              onChange={(next) => onSave({ adBlockEnabled: next })}
            />
          </div>
        </div>

        <div className="settings-item-row">
          <div className="settings-item-copy">
            <strong>局域网共享</strong>
            {primaryLanEndpoint ? (
              <span className="settings-lan-inline">
                <code title={lanEndpoints.join(', ')}>{primaryLanEndpoint}</code>
                {lanEndpoints.length > 1 && <em className="settings-lan-extra">+{lanEndpoints.length - 1}</em>}
                <button
                  type="button"
                  className="settings-inline-copy"
                  onClick={() => void copyEndpoint(primaryLanEndpoint)}
                >
                  {copiedEndpoint === primaryLanEndpoint ? '已复制' : '复制'}
                </button>
              </span>
            ) : (
              <span>
                {snapshot.features.allowLan
                  ? running
                    ? '未检测到可用局域网地址'
                    : '启动代理后显示局域网地址'
                  : '允许局域网内其他设备使用本机代理'}
              </span>
            )}
          </div>
          <div className="settings-item-control">
            <SettingsSwitch
              label="局域网共享"
              checked={snapshot.features.allowLan}
              disabled={busy}
              onChange={(next) => onSave({ allowLan: next })}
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
                      ? `当前 :${mixedPort}`
                      : savedPort > 0
                        ? `固定 :${savedPort}`
                        : '推荐 10240–32000'
                    : running && mixedPort
                      ? `当前 :${mixedPort}`
                      : '优先在 10240–32000 自动分配'}
                </span>
                {commandPort > 0 && (
                  <>
                    <button
                      type="button"
                      className="settings-inline-copy settings-inline-terminal-copy"
                      title={`复制终端代理环境变量命令（端口 ${commandPort}）`}
                      onClick={() => void copyTerminalCommand(commandPort)}
                    >
                      {terminalCopyText ? terminalCopyText.trim() : '复制终端命令'}
                    </button>
                    <span className="visually-hidden" role="status" aria-live="polite">
                      {terminalCopyText}
                    </span>
                  </>
                )}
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

        <div className="settings-item-row">
          <div className="settings-item-copy">
            <strong>切节点断开旧连接</strong>
            <span>避免长连接滞留旧节点</span>
          </div>
          <div className="settings-item-control">
            <SettingsSwitch
              label="切节点断开旧连接"
              checked={snapshot.features.closeConnectionsOnNodeSwitch ?? true}
              disabled={busy}
              onChange={(next) => onSave({ closeConnectionsOnNodeSwitch: next })}
            />
          </div>
        </div>

        <div className="settings-item-row">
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
              disabled={busy}
              onChange={(next) => onSave({ delayTestTarget: next })}
            />
          </div>
        </div>

        <div className="settings-item-row">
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
              disabled={busy}
              onChange={(next) => onSave({ delayTestTimeoutMs: next })}
            />
          </div>
        </div>
      </div>

      <div className="settings-diagnostics-bar">
        <div
          className="settings-diagnostics-summary"
          title={message.detail || undefined}
          role="status"
          aria-live="polite"
          aria-atomic="true"
        >
          {actionStatus ? (
            <span className={`settings-action-status${actionStatusIsError ? ' is-error' : ''}`}>{actionStatus}</span>
          ) : (
            <span className="settings-diagnostics-title">维护与诊断</span>
          )}
          <span className="diagnostic-error-count">
            {snapshot.diagnostics.lastError ? '错误' : '历史错误'} {snapshot.diagnostics.errorCount ?? 0} 条
          </span>
        </div>
        <div className="settings-diagnostics-actions">
          <button
            type="button"
            className="secondary-button settings-footer-action settings-action-advanced"
            disabled={busy}
            onClick={() => setAdvancedOpen(true)}
          >
            高级网络
          </button>
          <button
            type="button"
            className="secondary-button settings-footer-action settings-action-tools"
            disabled={busy}
            onClick={() => setToolsOpen(true)}
          >
            日志与规则
          </button>
          <button
            type="button"
            className="secondary-button settings-footer-action settings-action-repair"
            disabled={busy}
            onClick={onRepair}
          >
            {repairing ? '修复中' : '修复'}
          </button>
          <button
            type="button"
            className="secondary-button settings-footer-action settings-diagnostics-export settings-action-export"
            disabled={busy}
            onClick={onExportDiagnostics}
          >
            {exporting ? '导出中' : '导出日志'}
          </button>
        </div>
      </div>

      <AdvancedNetworkDialog
        open={advancedOpen}
        snapshot={snapshot}
        busy={busy}
        onSave={onSave}
        onClose={() => setAdvancedOpen(false)}
      />
      <KernelToolsDialog open={toolsOpen} initialTab="logs" snapshot={snapshot} onClose={() => setToolsOpen(false)} />
    </div>
  );
}

export function getDiagnosticIssueCopy(issueKind: AppSnapshot['diagnostics']['issueKind']): string {
  switch (issueKind) {
    case 'system-proxy':
      return '系统代理异常，点击修复';
    case 'dns':
      return 'DNS 异常，点击修复';
    case 'kernel':
      return '内核异常，点击修复';
    case 'network':
      return '网络连接异常，点击修复';
    case 'subscription':
      return '订阅异常，检查后保存';
    case 'permission':
      return '权限不足，请重试';
    case 'backend':
      return '后台异常，稍后同步';
    case 'registration':
      return '登记异常，重新登记';
    case 'unknown':
      return '运行异常，导出日志';
    default:
      return '';
  }
}
