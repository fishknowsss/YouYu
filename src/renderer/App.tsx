import { lazy, Suspense, useEffect, useMemo, useRef, type ComponentType } from 'react';
import { getEffectiveSubscriptionSourceKey } from '../shared/subscription';
import { AppShell, type PageKey, type UsageMode } from './components/AppShell';
import { UserNoticeBanner } from './components/UserNoticeBanner';
import { BandwidthResults } from './desktop/NodeBandwidth';
import { DesktopTitlebar } from './desktop/shell';
import type { RateSample } from './components/HomeNetworkOverview';
import { useAppController } from './hooks/useAppController';
import { Connections } from './pages/Connections';
import { Home } from './pages/Home';
import { NodeSelect } from './pages/NodeSelect';
import { Settings } from './pages/Settings';
import { TestPage } from './pages/TestPage';

const PetPreviewPage = lazy(async () => {
  const module = await import('./pages/PetPreviewPage');
  return { default: module.PetPreviewPage };
});

type TitlebarProps = {
  usageMode: UsageMode;
  inert?: boolean;
  onModeChange: (mode: UsageMode) => void;
  onPageChange: (page: PageKey) => void;
};

export function App({
  Titlebar = DesktopTitlebar,
  demo = false,
  initialThroughput
}: { Titlebar?: ComponentType<TitlebarProps>; demo?: boolean; initialThroughput?: RateSample[] } = {}) {
  const controller = useAppController({ demo });
  const running = controller.snapshot.status === 'running';
  const throughput = useMemo(
    () => (running ? { samples: demo ? (initialThroughput ?? []) : [] } : undefined),
    [running, demo, initialThroughput]
  );
  const cloudActive = Boolean(controller.snapshot.cloudEnabled && controller.snapshot.trafficIdentity);

  useEffect(() => {
    if (!cloudActive) return;
    const wakeRemoteConfig = () => {
      const api = window.youyu;
      if (api) void api.wakeRemoteConfig().catch(() => undefined);
    };
    window.addEventListener('online', wakeRemoteConfig);
    window.addEventListener('focus', wakeRemoteConfig);
    return () => {
      window.removeEventListener('online', wakeRemoteConfig);
      window.removeEventListener('focus', wakeRemoteConfig);
    };
  }, [cloudActive]);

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
        onCloudRequest={demo || controller.busy ? undefined : controller.openCloud}
      >
        {controller.page === 'home' && (
          <Home
            throughput={throughput}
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
            onStrategyChange={controller.selectStrategy}
            onOpenNodes={controller.openNodes}
            onOpenConnections={controller.openConnections}
            onOpenSubscription={controller.openSubscription}
            onUsageModeChange={controller.changeUsageMode}
            onCheckUpdate={controller.checkForUpdates}
            onInstallUpdate={controller.installUpdate}
          />
        )}
        <BandwidthResults
          revision={controller.snapshot.subscriptionRevision}
          source={getEffectiveSubscriptionSourceKey(controller.snapshot)}
        >
          {controller.page === 'nodes' && (
            <NodeSelect
              snapshot={controller.snapshot}
              busy={controller.busy}
              message={controller.message.text}
              testingAll={controller.testingAllNodes}
              switchingNode={controller.switchingNode}
              onSelect={controller.selectNode}
              onStrategyChange={controller.selectStrategy}
              onToggleFavorite={controller.toggleFavoriteNode}
              onTestNode={controller.testNode}
              onTestAll={controller.testAllNodes}
              onCancelTestAll={controller.cancelNodeTests}
              onRefresh={controller.updateSubscription}
              onCancelRefresh={controller.cancelRefresh}
            />
          )}
        </BandwidthResults>
        {controller.page === 'connections' && (
          <Connections
            snapshot={controller.snapshot}
            onAddUserRule={controller.addUserRule}
            onRemoveUserRule={controller.removeUserRule}
          />
        )}
        {controller.page === 'test' && <TestPage snapshot={controller.snapshot} />}
        {controller.page === 'petPreview' && (
          <Suspense
            fallback={
              <div className="page-loading" role="status">
                加载中
              </div>
            }
          >
            <PetPreviewPage />
          </Suspense>
        )}
        {controller.page === 'settings' && (
          <Settings
            snapshot={controller.snapshot}
            busy={controller.busy}
            operationKind={controller.operationKind}
            busyLabel={controller.busyLabel}
            message={controller.settingsMessage}
            cloudMessage={controller.cloudMessage}
            activeTab={controller.settingsTab}
            showCloudTab={controller.showCloudTab}
            subscriptionFocusNonce={controller.subscriptionFocusNonce}
            subscriptionFocusKind={controller.subscriptionFocusKind}
            onTabChange={controller.setSettingsTab}
            onRepair={controller.settingsRepair}
            onSave={controller.saveSettings}
            onResetSettings={controller.resetSettings}
            onCancelSave={controller.cancelSave}
            onCheckUpdate={controller.checkForUpdates}
            onInstallUpdate={controller.installSettingsUpdate}
            onExportDiagnostics={controller.exportDiagnostics}
            onSetOpenAtLogin={controller.setOpenAtLogin}
            onSaveSubscriptionProfile={controller.saveSubscriptionProfile}
            onSelectSubscriptionProfile={controller.selectSubscriptionProfile}
            onDeleteSubscriptionProfile={controller.deleteSubscriptionProfile}
            onRemoveUserRule={controller.removeSettingsUserRule}
            onEnableCloud={controller.setCloudEnabled}
            onUseLocalCloud={controller.connectLocally}
            onRegisterCloud={controller.registerTrafficIdentity}
            onSaveCloudConfig={controller.saveCloudConfig}
            onSyncCloud={controller.syncRemoteConfig}
            onCancelCloud={controller.cancelCloud}
          />
        )}
      </AppShell>
      <UserNoticeBanner
        notice={controller.snapshot.userNotice}
        onAcknowledge={controller.acknowledgeUserNotice}
        variant="main"
      />
      {controller.blockingOverlay && <BusyOverlay label="修复中" />}
    </>
  );
}

function BusyOverlay({ label }: { label: string }) {
  const overlayRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    const previous = document.activeElement instanceof HTMLElement ? document.activeElement : null;
    overlayRef.current?.focus();
    return () => {
      if (previous?.isConnected) previous.focus();
    };
  }, []);

  return (
    <div
      ref={overlayRef}
      className="busy-overlay"
      role="dialog"
      aria-modal="true"
      aria-live="polite"
      aria-label={label}
      tabIndex={-1}
    >
      <div className="busy-spinner" aria-hidden="true" />
      <span>{label}</span>
    </div>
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
