import type { AppSnapshot, MihomoMode, StrategyKey } from '../../shared/ipc';
import type { ActionMessage, OperationKind } from '../actionMessages';
import type { UsageMode } from '../components/AppShell';
import { EasyHome } from './EasyHome';
import { ProHome } from './ProHome';

export type HomeProps = {
  throughput?: import('../hooks/useThroughput').ThroughputBuffer;
  usageMode: UsageMode;
  snapshot: AppSnapshot;
  busy: boolean;
  operationKind?: OperationKind;
  busyLabel?: string;
  message: ActionMessage;
  onQuickStart: (subscriptionUrl: string) => void;
  onStart: () => void;
  onStop: () => void;
  onRepair: () => void;
  onModeChange: (mode: MihomoMode) => void;
  onStrategyChange: (strategy: StrategyKey) => void;
  onOpenNodes: () => void;
  onOpenConnections?: () => void;
  onOpenSubscription?: (kind?: 'url' | 'manual') => void;
  onUsageModeChange: (mode: UsageMode) => void;
  onCheckUpdate?: () => void;
  onInstallUpdate: () => void;
};

export type ConnectionPhase = 'starting' | 'running' | 'stopping' | 'stopped' | 'failed';

export function Home(props: HomeProps) {
  return props.usageMode === 'easy' ? <EasyHome {...props} /> : <ProHome {...props} />;
}
