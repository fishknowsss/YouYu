import { DiagnosticExport } from './DiagnosticExport';
import { useContext, useEffect, useRef, useState } from 'react';
import type { AppSettingsInput, AppSnapshot } from '../../../shared/ipc';
import type { ActionMessage, OperationKind } from '../../actionMessages';
import { SettingsControlState, SettingsSwitch, SettingsSegmented } from '../../desktop/SettingsControls';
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

export function NetworkTab({
  snapshot,
  busy,
  operationKind,
  message,
  onSave,
  onRepair,
  onExportDiagnostics
}: NetworkTabProps) {
  const { locked, pending } = useContext(SettingsControlState);
  const savedPort = snapshot.features.customMixedPort ?? 0;
  const [copiedEndpoint, setCopiedEndpoint] = useState('');
  const [terminalCopyText, setTerminalCopyText] = useState('');
  const [advancedOpen, setAdvancedOpen] = useState(false);
  const [toolsOpen, setToolsOpen] = useState(false);
  const copyTimerRef = useRef<number | undefined>(undefined);
  const terminalCopyTimerRef = useRef<number | undefined>(undefined);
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
  const ipv6Enabled = Boolean(snapshot.features.ipv6Enabled);
  const dnsEnhanced = snapshot.features.dnsEnhanced;
  const tunWarning = tunEnabled && !dnsEnhanced;
  const adBlockEnabled = snapshot.features.adBlockEnabled ?? true;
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
              field="systemProxyEnabled"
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
              field="tunEnabled"
              onChange={(next) => onSave({ tunEnabled: next })}
            />
          </div>
        </div>

        <div className="settings-item-row">
          <div className="settings-item-copy">
            <strong>IPv6 支持</strong>
            <span>解析并转发 IPv6 流量，适用于双栈网络</span>
          </div>
          <div className="settings-item-control">
            <SettingsSwitch
              label="IPv6 支持"
              checked={ipv6Enabled}
              field="ipv6Enabled"
              onChange={(next) => onSave({ ipv6Enabled: next })}
            />
          </div>
        </div>

        <div className="settings-item-row">
          <div className="settings-item-copy">
            <strong>增强 DNS</strong>
            <span>
              {tunWarning
                ? '已改用真实 IP，TUN 模式下部分域名分流可能受影响'
                : '与 VPN 或游戏冲突时，可关闭并改用真实 IP'}
            </span>
          </div>
          <div className="settings-item-control">
            <SettingsSwitch
              label="增强 DNS"
              checked={dnsEnhanced}
              field="dnsEnhanced"
              onChange={(next) => onSave({ dnsEnhanced: next })}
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
              field="adBlockEnabled"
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
              field="allowLan"
              onChange={(next) => onSave({ allowLan: next })}
            />
          </div>
        </div>

        <div className="settings-item-row">
          <div className="settings-item-copy">
            <strong>本地代理</strong>
            <span>
              {commandPort
                ? `${running ? '当前' : '固定'}端口 ${commandPort}`
                : '连接后自动分配端口，可在高级网络中修改'}
            </span>
          </div>
          <div className="settings-item-control">
            <button
              type="button"
              className="secondary-button is-compact settings-inline-terminal-copy"
              disabled={!commandPort}
              title={commandPort ? `复制终端代理环境变量命令（端口 ${commandPort}）` : '连接后可复制终端命令'}
              onClick={() => void copyTerminalCommand(commandPort)}
            >
              {terminalCopyText.trim() || '复制终端命令'}
            </button>
            <span className="visually-hidden" role="status" aria-live="polite">
              {terminalCopyText}
            </span>
          </div>
        </div>

        <div className="settings-item-row">
          <div className="settings-item-copy">
            <strong>节点切换</strong>
            <span>
              {snapshot.features.closeConnectionsOnNodeSwitch
                ? '断开受影响的旧连接，其他连接保持不变'
                : '已有连接保持原线路，新连接使用新节点'}
            </span>
          </div>
          <div className="settings-item-control">
            <SettingsSegmented
              label="节点切换"
              field="closeConnectionsOnNodeSwitch"
              inline
              toneOverride="neutral"
              value={snapshot.features.closeConnectionsOnNodeSwitch ? 'immediate' : 'smooth'}
              options={[
                { value: 'smooth', label: '平滑切换' },
                { value: 'immediate', label: '立即切换' }
              ]}
              onChange={(value) => onSave({ closeConnectionsOnNodeSwitch: value === 'immediate' })}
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
            disabled={locked}
            onClick={() => setAdvancedOpen(true)}
          >
            高级网络
          </button>
          <button
            type="button"
            className="secondary-button settings-footer-action settings-action-tools"
            disabled={locked}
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
          <DiagnosticExport
            busy={busy}
            exporting={exporting}
            until={snapshot.diagnostics.recordingUntil}
            onExport={onExportDiagnostics}
          />
        </div>
      </div>

      <AdvancedNetworkDialog
        open={advancedOpen}
        message={message}
        snapshot={snapshot}
        busy={locked || pending?.customMixedPort !== undefined}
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
