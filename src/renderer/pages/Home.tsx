import type { AppSnapshot, MihomoMode } from '../../shared/ipc';
import type { ActionMessage, OperationKind } from '../actionMessages';
import type { UsageMode } from '../components/AppShell';
import type { AppController } from '../hooks/useAppController';
import { EasyHome } from './EasyHome';
import { ProHome } from './ProHome';

export type EasyActions = Pick<
  AppController,
  | 'pendingPreferences'
  | 'setOpenAtLogin'
  | 'saveSettings'
  | 'updateSubscription'
  | 'cancelRefresh'
  | 'testingAllNodes'
  | 'switchingNode'
  | 'selectNode'
  | 'selectStrategy'
  | 'testNode'
  | 'testAllNodes'
  | 'cancelNodeTests'
  | 'changeUsageMode'
  | 'setSettingsTab'
>;

export type HomeProps = {
  compact?: EasyActions;
  usageMode: UsageMode;
  snapshot: AppSnapshot;
  busy: boolean;
  pendingMode?: MihomoMode;
  operationKind?: OperationKind;
  busyLabel?: string;
  message: ActionMessage;
  onQuickStart: (subscriptionUrl: string) => void;
  onStart: () => void;
  onStop: () => void;
  onRepair: () => void;
  onModeChange: (mode: MihomoMode) => void;
  onOpenNodes: () => void;
  onOpenConnections?: () => void;
  onOpenUsage?: () => void;
  allUsage?: boolean;
  onAllUsage?: (all: boolean) => void;
  onOpenSubscription?: (kind?: 'url' | 'manual', links?: string) => void;
  onUsageModeChange: (mode: UsageMode) => void;
  onCheckUpdate?: () => void;
  onInstallUpdate: () => void;
};

export type ConnectionPhase = 'starting' | 'running' | 'stopping' | 'stopped' | 'failed';

export function Home(props: HomeProps) {
  return props.usageMode === 'easy' ? <EasyHome {...props} /> : <ProHome {...props} />;
}
