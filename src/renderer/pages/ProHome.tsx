import type { AppSnapshot, MihomoMode } from '../../shared/ipc';
import { NodeNameWithFlag } from '../components/FlagIcon';
import { HomeNetworkOverview, type RoutePhase } from '../components/HomeNetworkOverview';
import { WorkspaceHeader } from '../components/WorkspaceHeader';
import { ProUtilityPopovers } from '../components/home/ProUtilityPopovers';
import { RuntimePanel } from '../components/home/RuntimePanel';
import { DesktopMaterial } from '../desktop/Material';
import { connectionLabel, isDirectMode, PowerButton } from '../desktop/PowerButton';
import type { ConnectionPhase, HomeProps } from './Home';

export type ProHomeProps = HomeProps & {
  onOpenConnections?: () => void;
};

const modeOptions: Array<{ key: MihomoMode; label: string }> = [
  { key: 'rule', label: '规则' },
  { key: 'global', label: '全局' },
  { key: 'direct', label: '直连' }
];

export function ProHome(props: ProHomeProps) {
  const selectedMode = props.pendingMode ?? props.snapshot.mode;
  const modeLocked = props.busy && props.operationKind !== 'switch-mode' && props.operationKind !== 'apply-preference';
  const running = props.snapshot.status === 'running';
  const failed = props.snapshot.status === 'failed';
  const advancedPhase = getAdvancedConnectionPhase(props, running, failed);
  const routePhase: RoutePhase =
    running &&
    props.busy &&
    (props.operationKind === 'switch-strategy' || props.operationKind === 'switch-subscription')
      ? 'switching'
      : advancedPhase;
  const currentNode = isDirectMode(props.snapshot) ? '直连' : props.snapshot.currentNode;
  const statusLabel =
    running && connectionLabel(props.snapshot) === '仅本地端口' ? '仅本地端口' : getStatusLabel(props.snapshot.status);

  return (
    <div className="workspace advanced-workspace home-workspace">
      <WorkspaceHeader
        title="控制台"
        description="代理状态与节点"
        actions={
          <>
            <button className="secondary-button original-mode-return" onClick={() => props.onUsageModeChange('easy')}>
              返回简洁视图
            </button>
            <span
              className={`status-badge ${props.snapshot.status}`}
              role="status"
              aria-live="polite"
              aria-atomic="true"
            >
              {statusLabel}
            </span>
          </>
        }
      />

      <section
        className={`home-board advanced-board ${running ? 'is-running' : ''} ${failed ? 'is-failed' : ''}`}
        data-connection-phase={advancedPhase}
      >
        <div className="connection-card pro-control-bar" data-connection-phase={advancedPhase}>
          <DesktopMaterial kind="panel" />
          <div className="connection-identity">
            <button
              type="button"
              className="pro-node-trigger"
              title={currentNode}
              aria-label={`当前节点 ${currentNode}，切换节点`}
              onClick={props.onOpenNodes}
            >
              <NodeNameWithFlag name={currentNode} size="md" className="pro-current-node-flag" showFallback />
              <svg className="pro-node-trigger-chevron" viewBox="0 0 12 12" width="12" height="12" aria-hidden="true">
                <path
                  d="M4.4 2.6L7.8 6L4.4 9.4"
                  fill="none"
                  stroke="currentColor"
                  strokeWidth="1.55"
                  strokeLinecap="round"
                  strokeLinejoin="round"
                />
              </svg>
            </button>
          </div>

          <div className="connection-actions">
            <div className="mode-strip" role="group" aria-label="代理模式" aria-busy={!!props.pendingMode || undefined}>
              <DesktopMaterial kind="selection" />
              {modeOptions.map((mode) => (
                <button
                  key={mode.key}
                  type="button"
                  className={selectedMode === mode.key ? 'active' : ''}
                  aria-pressed={selectedMode === mode.key}
                  aria-disabled={modeLocked || undefined}
                  onClick={() => {
                    if (!modeLocked && selectedMode !== mode.key) props.onModeChange(mode.key);
                  }}
                >
                  {mode.label}
                </button>
              ))}
            </div>

            <PowerButton
              runningLabel={connectionLabel(props.snapshot)}
              operationKind={props.operationKind}
              status={props.snapshot.status}
              busy={props.busy}
              onStart={props.onStart}
              onStop={props.onStop}
            />
          </div>
        </div>

        <HomeNetworkOverview snapshot={props.snapshot} phase={routePhase} />

        <RuntimePanel
          snapshot={props.snapshot}
          all={props.allUsage}
          onAll={props.onAllUsage}
          onOpenUsage={props.onOpenUsage}
        />

        <ProUtilityPopovers
          snapshot={props.snapshot}
          busy={props.busy}
          message={props.message}
          onRepair={props.onRepair}
          onOpenConnections={props.onOpenConnections}
        />
      </section>
    </div>
  );
}

function getAdvancedConnectionPhase(props: HomeProps, running: boolean, failed: boolean): ConnectionPhase {
  if (props.busy && props.operationKind === 'start' && !running) return 'starting';
  if (props.busy && props.operationKind === 'stop' && running) return 'stopping';
  if (running) return 'running';
  if (failed) return 'failed';
  return 'stopped';
}

function getStatusLabel(status: AppSnapshot['status']): string {
  if (status === 'running') return '运行中';
  if (status === 'failed') return '待恢复网络';
  return '已停止';
}
