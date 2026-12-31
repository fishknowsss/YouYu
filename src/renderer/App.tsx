import { scrollViewport } from './desktop/scrollbar';
import { useEffect, useRef, useState, type ComponentType } from 'react';
import type { PortChange } from '../shared/ipc';
import { AppShell, type PageKey, type UsageMode } from './components/AppShell';
import { BandwidthResults } from './desktop/NodeBandwidth';
import { DesktopTitlebar } from './desktop/shell';
import { useAppController } from './hooks/useAppController';
import { TrafficPage } from './pages/TrafficPage';
import { Connections } from './pages/Connections';
import { Home } from './pages/Home';
import { NodeSelect } from './pages/NodeSelect';
import { Settings } from './pages/Settings';
import { TestPage, useConnectivityCacheLifecycle } from './pages/TestPage';
import { PetPreviewPage } from './pages/PetPreviewPage';

type TitlebarProps = {
  usageMode: UsageMode;
  inert?: boolean;
  onModeChange: (mode: UsageMode) => void;
  onPageChange: (page: PageKey) => void;
};

export function App({
  Titlebar = DesktopTitlebar,
  demo = false
}: { Titlebar?: ComponentType<TitlebarProps>; demo?: boolean } = {}) {
  const controller = useAppController({ demo });
  const [allUsage, setAllUsage] = useState(false);
  useConnectivityCacheLifecycle(controller.snapshot);

  if (controller.snapshotState === 'loading') {
    return <RendererSnapshotState title="正在读取状态" />;
  }

  if (controller.snapshotState === 'error') {
    return (
      <RendererSnapshotState
        title="状态读取失败"
        message={controller.busy ? controller.busyLabel : controller.settingsMessage.text}
        actions={
          <>
            <button type="button" className="wide-button" disabled={controller.busy} onClick={controller.retrySnapshot}>
              重试
            </button>
            <button
              type="button"
              className="secondary-button"
              disabled={controller.busy}
              onClick={() => void controller.exportDiagnostics()}
            >
              导出诊断
            </button>
          </>
        }
      />
    );
  }

  const { portChange, mixedPort } = controller.snapshot.network ?? {};
  return (
    <>
      <Titlebar
        usageMode={controller.usageMode}
        inert={controller.blockingOverlay}
        onModeChange={controller.blockingOverlay ? () => undefined : controller.changeUsageMode}
        onPageChange={controller.blockingOverlay ? () => undefined : controller.setPage}
      />
      <AppShell
        page={controller.page}
        usageMode={controller.usageMode}
        inert={controller.blockingOverlay}
        onPageChange={controller.setPage}
        onAdvancedUnlock={controller.handleAdvancedUnlockClick}
      >
        <BandwidthResults snapshot={controller.snapshot}>
          {controller.page === 'home' && (
            <Home
              compact={controller.usageMode === 'easy' ? controller : undefined}
              pendingMode={controller.pendingPreferences?.mode}
              usageMode={controller.usageMode}
              snapshot={controller.snapshot}
              busy={controller.busy}
              operationKind={controller.operationKind}
              busyLabel={controller.busyLabel}
              message={controller.message}
              onQuickStart={controller.quickStart}
              onStart={controller.start}
              onStop={controller.stop}
              onRepair={controller.repair}
              onModeChange={controller.setMode}
              onOpenNodes={controller.openNodes}
              onOpenConnections={controller.openConnections}
              onOpenUsage={() => controller.setPage('traffic')}
              allUsage={allUsage}
              onAllUsage={setAllUsage}
              onOpenSubscription={controller.openSubscription}
              onUsageModeChange={controller.changeUsageMode}
              onCheckUpdate={controller.checkForUpdates}
              onInstallUpdate={controller.installUpdate}
            />
          )}
          {controller.page === 'nodes' && (
            <NodeSelect
              key={controller.snapshot.activeSubscriptionId}
              snapshot={controller.snapshot}
              busy={controller.busy}
              message={controller.message.text}
              testingAll={controller.testingAllNodes}
              switchingNode={controller.switchingNode}
              selectingAuto={controller.operationKind === 'switch-strategy'}
              onSelect={controller.selectNode}
              onStrategyChange={controller.selectStrategy}
              onToggleFavorite={controller.toggleFavoriteNode}
              onTestNode={controller.testNode}
              onTestAll={controller.testAllNodes}
              onCancelTestAll={controller.cancelNodeTests}
              onRefresh={controller.updateSubscription}
              onCancelStart={controller.operationKind === 'start' ? controller.stop : undefined}
              onCancelRefresh={controller.cancelRefresh}
            />
          )}
          {controller.page === 'traffic' && (
            <TrafficPage snapshot={controller.snapshot} all={allUsage} onAll={setAllUsage} />
          )}
          {controller.page === 'connections' && (
            <Connections
              snapshot={controller.snapshot}
              onAddUserRule={controller.addUserRule}
              onRemoveUserRule={controller.removeUserRule}
            />
          )}
          {controller.page === 'test' && <TestPage snapshot={controller.snapshot} />}
        </BandwidthResults>
        {controller.page === 'petPreview' && <PetPreviewPage />}
        {controller.page === 'settings' && (
          <Settings
            pending={controller.pendingPreferences}
            snapshot={controller.snapshot}
            busy={controller.busy}
            operationKind={controller.operationKind}
            busyLabel={controller.busyLabel}
            message={controller.settingsMessage}
            activeTab={controller.settingsTab}
            takeNodeDraft={controller.takeNodeDraft}
            subscriptionFocusNonce={controller.subscriptionFocusNonce}
            subscriptionFocusKind={controller.subscriptionFocusKind}
            onTabChange={controller.setSettingsTab}
            onRepair={controller.repair}
            onSave={controller.saveSettings}
            onResetSettings={controller.resetSettings}
            onCancelSave={controller.cancelSave}
            onCheckUpdate={controller.checkForUpdates}
            onInstallUpdate={controller.installSettingsUpdate}
            onExportDiagnostics={controller.exportDiagnostics}
            onSetOpenAtLogin={controller.setOpenAtLogin}
            onSaveSubscriptionProfile={controller.saveSubscriptionProfile}
            onRestoreSubscription={controller.restoreSubscription}
            onSelectSubscriptionProfile={controller.selectSubscriptionProfile}
            onDeleteSubscriptionProfile={controller.deleteSubscriptionProfile}
          />
        )}
      </AppShell>
      {controller.snapshot.status === 'running' && portChange && mixedPort ? (
        <PortChangeNotice
          key={portChange.id}
          change={portChange}
          current={mixedPort}
          hidden={controller.blockingOverlay}
        />
      ) : null}
      {controller.blockingOverlay && <RepairDialog controller={controller} />}
    </>
  );
}

const acknowledgedPortChange = 'youyu:acknowledged-port-change';

function PortChangeNotice({ change, current, hidden }: { change: PortChange; current: number; hidden: boolean }) {
  const [dismissed, setDismissed] = useState(() => {
    try {
      return localStorage.getItem(acknowledgedPortChange) === String(change.id);
    } catch {
      return false;
    }
  });
  if (dismissed || hidden) return null;
  function dismiss() {
    setDismissed(true);
    try {
      localStorage.setItem(acknowledgedPortChange, String(change.id));
    } catch {
      // The current window can still dismiss the notice with storage disabled.
    }
  }
  return (
    <div className="port-change-notice" role="status">
      <span>
        端口 {change.previous} 被占用，已改用 {current}。请同步更新手动设置代理的应用。
      </span>
      <button className="secondary-button" type="button" onClick={dismiss}>
        知道了
      </button>
    </div>
  );
}

function RepairDialog({ controller }: { controller: ReturnType<typeof useAppController> }) {
  const ref = useRef<HTMLDialogElement>(null);
  const { repairing, canceling, report, dismissRepair } = controller;
  const title = repairing ? (canceling ? '正在取消' : report?.stage || '修复中') : report?.summary;
  useEffect(() => {
    const dialog = ref.current!;
    const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    dialog.showModal?.();
    dialog.focus();
    return () => {
      dialog.close?.();
      if (previous?.isConnected) previous.focus();
    };
  }, []);
  return (
    <dialog
      ref={ref}
      className={`settings-modal-dialog repair-dialog ${repairing ? 'busy-overlay' : 'repair-result'}`}
      role="dialog"
      aria-modal="true"
      aria-labelledby="repair-title"
      tabIndex={-1}
      onCancel={(e) => {
        e.preventDefault();
        dismissRepair();
      }}
    >
      <div className="repair-heading" role="status">
        {repairing && <div className="busy-spinner" aria-hidden="true" />}
        <h1 id="repair-title" className="settings-confirm-title">
          {title}
        </h1>
      </div>
      <ul ref={scrollViewport} className="repair-checks">
        {report?.checks.map((text, i) => (
          <li key={i}>{text}</li>
        ))}
      </ul>
      <div className="settings-confirm-actions">
        <button type="button" className="secondary-button" disabled={repairing && canceling} onClick={dismissRepair}>
          {repairing ? '取消' : '完成'}
        </button>
      </div>
    </dialog>
  );
}

function RendererSnapshotState({
  title,
  actions,
  message
}: {
  title: string;
  actions?: React.ReactNode;
  message?: string;
}) {
  return (
    <main className="renderer-snapshot-state" aria-live="polite">
      <h1>{title}</h1>
      {actions && <div className="renderer-snapshot-actions">{actions}</div>}
      {actions && <p role="status">{message}</p>}
    </main>
  );
}
