package biz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"
)

func (s *Service) ReadSnapshot(ctx context.Context) (AppSnapshot, error) {
	return s.readSnapshot(ctx, nil)
}

func (s *Service) readSnapshot(ctx context.Context, groups map[string]mihomoProxyItem) (AppSnapshot, error) {
	for {
		read, err := s.mihomo.readableCatalog(ctx)
		if err != nil {
			return AppSnapshot{}, err
		}
		snap, err := s.snapshotFor(ctx, read, groups)
		if err != errCatalogChanged {
			return snap, err
		}
		if err = ctx.Err(); err != nil {
			return AppSnapshot{}, err
		}
		groups = nil
	}
}

func (s *Service) snapshotStatus() (status, lastErr string, errorCount, revision int) {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	status = s.status
	if s.recoveryNeeded {
		status = "failed"
	}
	return status, s.lastError, s.errorCount, s.subRevision
}

func (s *Service) snapshotFor(ctx context.Context, read catalogRead, groups map[string]mihomoProxyItem) (AppSnapshot, error) {
	settings, err := s.settings.Read()
	if err != nil {
		return AppSnapshot{}, err
	}
	status, lastErr, errCount, subRev := s.snapshotStatus()

	running := status == "running" && s.mihomo.IsRunning()
	var (
		nodes         []ProxyNode
		nodesRevision uint64
		strategies    []StrategyGroup
		rtStats       RuntimeStats
		currentNode   string
	)
	nodeListUnavailable := false
	if running {
		view, proxyErr := s.mihomo.nodeView(ctx, read, groups, true)
		if proxyErr == errCatalogChanged {
			return AppSnapshot{}, proxyErr
		}
		nodes, strategies, currentNode = view.nodes, view.strategies, view.current
		nodesRevision = view.revision
		if proxyErr != nil {
			nodes = []ProxyNode{}
			nodeListUnavailable = true
			strategies = DefaultStrategies(settings.Strategy)
			currentNode = StrategyTargets["auto"]
		}
		if view.usage != nil {
			rtStats = *view.usage
		} else {
			totals, _ := s.mihomo.readStats(ctx, false)
			rtStats = totals.RuntimeStats
		}
		s.stateMu.Lock()
		if !s.lastRuntimeAt.IsZero() {
			if elapsed := time.Since(s.lastRuntimeAt); elapsed <= 15*time.Second {
				durMs := elapsed.Milliseconds()
				upDelta := rtStats.UploadTotal - s.lastRuntime.UploadTotal
				downDelta := rtStats.DownloadTotal - s.lastRuntime.DownloadTotal
				if durMs >= 200 && (upDelta > 0 || downDelta > 0) {
					if upDelta >= 0 {
						rtStats.UploadPerSecond = upDelta * 1000 / durMs
					}
					if downDelta >= 0 {
						rtStats.DownloadPerSecond = downDelta * 1000 / durMs
					}
				} else if upDelta >= 0 && downDelta >= 0 {
					rtStats.UploadPerSecond = s.lastRuntime.UploadPerSecond
					rtStats.DownloadPerSecond = s.lastRuntime.DownloadPerSecond
				}
			}
		}
		s.stateMu.Unlock()
	} else {
		nodes = []ProxyNode{}
		strategies = DefaultStrategies(settings.Strategy)
		rtStats = RuntimeStats{}
		if settings.Strategy == "manual" {
			currentNode = StrategyTargets["auto"]
		} else if t, ok := StrategyTargets[settings.Strategy]; ok {
			currentNode = t
		} else {
			currentNode = StrategyTargets["auto"]
		}
	}
	var network NetworkOverview
	if running {
		s.stateMu.Lock()
		network = s.lastNetwork
		s.stateMu.Unlock()
	}
	if settings.FeatureSettings.DNSEnhanced {
		network.DNSMode = "增强 DNS"
	} else {
		network.DNSMode = "系统 DNS"
	}
	if running {
		if ports := s.mihomo.Ports(); ports.DNSPort > 0 {
			network.DNSEndpoint = fmt.Sprintf("127.0.0.1:%d", ports.DNSPort)
		}
	}
	activeStrategy := settings.Strategy
	for _, st := range strategies {
		if st.Active {
			activeStrategy = st.Key
			break
		}
	}
	s.stateMu.Lock()
	s.lastNode = currentNode
	s.stateMu.Unlock()
	c := s.cloud.Load()
	id, trafficStats, draft := s.usage(c, true)
	var notice *UserNotice
	var remoteSnap ActiveRemoteConfigSnapshot
	if id != nil {
		var cache *remoteConfigCache
		remoteSnap, cache = c.remote.forIdentity(&remoteConfigIdentity{UserID: id.UserID, DeviceID: id.DeviceID})
		notice = cache.notice(time.Now())
	}
	update := AppUpdateSnapshot{CurrentVersion: s.opts.AppVersion, BuildChannel: "standard", UpdateChannel: UpdateChannel(), Status: "idle"}
	if s.opts.Update != nil {
		update = s.opts.Update()
	}
	settings = withCloudConfig(settings, remoteSnap)
	ruleProfile := settings.RuleProfile
	configSource := "local"
	var configUpdatedAt, cloudRuleProfile string
	if remoteSnap.Config != nil {
		cloudRuleProfile = remoteSnap.Config.RuleProfile
		if remoteSnap.Config.ConfigSource != "" {
			configSource = remoteSnap.Config.ConfigSource
		}
		configUpdatedAt = remoteSnap.Config.UpdatedAt
	}
	logLines, logCount, dropped := s.logs.snapshot(DiagnosticSnapshotLogLimit, false)
	return AppSnapshot{
		Status:                status,
		CloudEnabled:          c != nil,
		CloudRuleProfile:      cloudRuleProfile,
		NodeListUnavailable:   nodeListUnavailable,
		CurrentNode:           currentNode,
		Nodes:                 nodes,
		NodesRevision:         nodesRevision,
		NodeHealth:            s.health.Snapshot(s.mihomo.LoadedSubscriptionURL(), currentNode, running, nodes),
		Strategies:            strategies,
		Mode:                  settings.Mode,
		Strategy:              activeStrategy,
		RuleProfile:           ruleProfile,
		ConfigSource:          configSource,
		CanEditManagedConfig:  remoteSnap.CanEditManagedConfig,
		RemoteConfigReady:     remoteSnap.Ready,
		ConfigUpdatedAt:       configUpdatedAt,
		Features:              settings.FeatureSettings,
		Runtime:               rtStats,
		Network:               network,
		Traffic:               trafficStats,
		TrafficIdentity:       id,
		RegistrationDraft:     draft,
		UserNotice:            notice,
		SubscriptionURL:       settings.SubscriptionURL,
		RemoteSubscriptionURL: settings.RemoteSubscriptionURL,
		SubscriptionRevision:  subRev,
		Update:                update,
		Diagnostics: AppDiagnostics{
			LastError:       lastErr,
			ErrorCount:      errCount,
			Logs:            logLines,
			LogCount:        logCount,
			LogCapacity:     s.logs.Capacity(),
			DroppedLogCount: dropped,
			IssueKind:       ClassifyDiagnosticIssue(lastErr),
		},
	}, nil
}

func (s *Service) withOperation(parent context.Context, req *OperationRequest) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	id := ""
	if req != nil {
		id = strings.TrimSpace(req.RequestID)
	}
	if id == "" {
		id = newUUID()
	}
	s.opsMu.Lock()
	if prev, ok := s.activeOps[id]; ok {
		(*prev)()
	}
	s.activeOps[id] = &cancel
	s.opsMu.Unlock()
	return ctx, func() {
		cancel()
		s.opsMu.Lock()
		if s.activeOps[id] == &cancel {
			delete(s.activeOps, id)
		}
		s.opsMu.Unlock()
	}
}

func (s *Service) cancelAllOps() {
	s.opsMu.Lock()
	if s.startCancel != nil {
		s.startCancel()
	}
	if s.optInCancel != nil {
		s.optInCancel()
	}
	for id, cancel := range s.activeOps {
		(*cancel)()
		delete(s.activeOps, id)
	}
	s.opsMu.Unlock()
	s.cancelNodeTests()
}

func (s *Service) CancelOperation(requestID string) bool {
	s.opsMu.Lock()
	cancel, ok := s.activeOps[requestID]
	if ok {
		delete(s.activeOps, requestID)
	}
	s.opsMu.Unlock()
	if ok {
		(*cancel)()
	}
	return ok
}

func (s *Service) Dispatch(ctx context.Context, method string, rawArgs json.RawMessage) (json.RawMessage, error) {
	var args []json.RawMessage
	if len(rawArgs) > 0 && string(rawArgs) != "null" {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, errors.New("请求参数无效")
		}
	}
	value, err := s.Execute(ctx, method, args)
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func (s *Service) Execute(ctx context.Context, method string, args []json.RawMessage) (any, error) {
	if s.closing.Load() {
		return nil, errors.New("应用正在退出")
	}
	parseReq := func(idx int) *OperationRequest {
		if idx >= len(args) || len(args[idx]) == 0 || string(args[idx]) == "null" {
			return nil
		}
		var r OperationRequest
		if json.Unmarshal(args[idx], &r) == nil && r.RequestID != "" {
			return &r
		}
		return nil
	}

	s.stateMu.Lock()
	installing := s.installing
	s.stateMu.Unlock()
	if installing && method != "getSnapshot" && method != "cancelUpdate" && method != "resumeNetwork" {
		return nil, errors.New("应用正在更新")
	}

	var result any
	var err error
	switch method {
	case "prepareSleep":
		s.prepareSleep(ctx)
		return nil, nil

	case "resumeNetwork":
		s.checkNetworkHealth(ctx, true)
		s.notifyDesktop()
		return nil, nil

	case "prepareUpdate":
		var ver string
		if len(args) > 0 {
			_ = json.Unmarshal(args[0], &ver)
		}
		err = s.prepareUpdate(ctx, ver)
		return nil, err

	case "cancelUpdate":
		err = s.cancelUpdate(ctx)
		return nil, err

	case "getSnapshot":
		s.stateMu.Lock()
		checkTun := s.tunnelActive && !s.installing && s.platform.PlatformName() != "win32"
		s.stateMu.Unlock()
		if checkTun && s.isRunning() {
			s.checkNetworkHealth(ctx, false)
		}
		result, err = s.ReadSnapshot(ctx)

	case "start":
		opCtx, done := s.withOperation(ctx, parseReq(0))
		defer done()
		s.opMu.Lock()
		err = s.startCandidateLocked(opCtx, startupSubscription, nil, true)
		s.opMu.Unlock()
		if err == nil {
			result, err = s.ReadSnapshot(opCtx)
		}

	case "stop":
		s.cancelAllOps()
		opCtx, done := s.withOperation(ctx, parseReq(0))
		defer done()
		s.opMu.Lock()
		err = s.stopLocked(opCtx)
		s.opMu.Unlock()
		if err == nil {
			result, err = s.ReadSnapshot(opCtx)
		}

	case "repair":
		opCtx, done := s.withOperation(ctx, parseReq(0))
		defer done()
		result, err = s.repair(opCtx)

	case "setCloudEnabled", "saveCloudConfig", "registerTrafficIdentity", "acknowledgeUserNotice", "wakeRemoteConfig", "syncRemoteConfig":
		if method != "setCloudEnabled" {
			idx := 0
			if method == "saveCloudConfig" {
				idx = 1
			}
			opCtx, done := s.withOperation(ctx, parseReq(idx))
			defer done()
			ctx = opCtx
		}
		err = s.cloudAction(ctx, method, args)
		if method == "wakeRemoteConfig" {
			return nil, err
		}
		if err == nil {
			result, err = s.ReadSnapshot(ctx)
		}

	case "saveSettings":
		if len(args) < 1 {
			return nil, errors.New("缺少设置参数")
		}
		var in AppSettingsInput
		if err = json.Unmarshal(args[0], &in); err != nil {
			return nil, errors.New("设置参数无效")
		}
		var intent string
		if len(args) > 1 {
			_ = json.Unmarshal(args[1], &intent)
		}
		opCtx, done := s.withOperation(ctx, parseReq(2))
		defer done()
		result, err = s.saveSettings(opCtx, in, intent)

	case "selectNode":
		if len(args) < 1 {
			return nil, errors.New("缺少节点名称")
		}
		var name string
		if err = json.Unmarshal(args[0], &name); err != nil {
			return nil, errors.New("节点名称无效")
		}
		opCtx, done := s.withOperation(ctx, nil)
		defer done()
		result, err = s.selectNode(opCtx, name)

	case "selectBestAutoNode":
		opCtx, done := s.withOperation(ctx, parseReq(0))
		defer done()
		result, err = s.selectAutomatic(opCtx)

	case "selectStrategy":
		if len(args) < 1 {
			return nil, errors.New("缺少策略名称")
		}
		var strat string
		if err = json.Unmarshal(args[0], &strat); err != nil {
			return nil, errors.New("策略名称无效")
		}
		result, err = s.saveSettings(ctx, AppSettingsInput{Strategy: &strat}, "")

	case "setMode":
		if len(args) < 1 {
			return nil, errors.New("缺少模式参数")
		}
		var mode string
		if err = json.Unmarshal(args[0], &mode); err != nil {
			return nil, errors.New("模式参数无效")
		}
		result, err = s.saveSettings(ctx, AppSettingsInput{Mode: &mode}, "")

	case "testNode":
		var name string
		if len(args) > 0 {
			_ = json.Unmarshal(args[0], &name)
		}
		_, err = s.mihomo.TestNodeDelay(ctx, name, delayTestTimeoutMs)
		if err == nil {
			result, err = s.ReadSnapshot(ctx)
		}

	case "testAllNodes":
		err = s.runNodeTests(ctx, parseReq(0))
		if err == nil || errors.Is(err, context.Canceled) {
			result, err = s.ReadSnapshot(ctx)
		}

	case "cancelNodeTests":
		s.cancelNodeTests()
		result, err = s.ReadSnapshot(ctx)

	case "testNodeBandwidth":
		var name string
		var duration int
		if len(args) > 0 {
			_ = json.Unmarshal(args[0], &name)
		}
		if len(args) > 1 {
			_ = json.Unmarshal(args[1], &duration)
		}
		result = s.mihomo.TestNodeBandwidth(ctx, name, duration)

	case "testConnectivity":
		var key string
		if len(args) > 0 {
			_ = json.Unmarshal(args[0], &key)
		}
		opCtx, done := s.withOperation(ctx, parseReq(1))
		defer done()
		result, err = s.testConnectivity(opCtx, key)

	case "testAllConnectivity":
		req := parseReq(0)
		opCtx, done := s.withOperation(ctx, req)
		defer done()
		result, err = s.connectivityBatch(opCtx, req)

	case "closeConnections":
		if s.isRunning() {
			err = s.mihomo.CloseConnections(ctx)
		}
		if err == nil {
			result, err = s.ReadSnapshot(ctx)
		}

	case "updateSubscription":
		opCtx, done := s.withOperation(ctx, parseReq(0))
		defer done()
		s.opMu.Lock()
		switch {
		case opCtx.Err() != nil:
			err = opCtx.Err()
		case len(args) == 2 && stringArg(args[1]) == "start" && !s.isRunning():
			err = s.startCandidateLocked(opCtx, refreshSubscription, nil, true)
		default:
			err = s.refreshLoadedSubscriptionLocked(opCtx)
		}
		s.opMu.Unlock()
		if err == nil {
			result, err = s.ReadSnapshot(opCtx)
		}

	case "cancelOperation":
		var id string
		if len(args) > 0 {
			_ = json.Unmarshal(args[0], &id)
		}
		result = s.CancelOperation(id)

	case "exportDiagnostics":
		status, lastErr, _, _ := s.snapshotStatus()
		var features *FeatureSettings
		if settings, readErr := s.settings.Read(); readErr == nil {
			features = &settings.FeatureSettings
		}
		logs, count, dropped := s.logs.snapshot(s.logs.Capacity(), true)
		text := BuildDiagnosticReport(DiagnosticReportInput{
			ExportedAt:      time.Now(),
			AppVersion:      s.opts.AppVersion,
			BuildChannel:    "standard",
			Status:          status,
			Platform:        s.platform.PlatformName(),
			Architecture:    runtime.GOARCH,
			OSRelease:       s.platform.OSRelease(),
			Features:        features,
			Ports:           s.mihomo.Ports(),
			LastError:       lastErr,
			Logs:            logs,
			LogCapacity:     s.logs.Capacity(),
			DroppedLogCount: dropped,
		})
		result = DiagnosticExportPayload{Text: text, Count: count}

	default:
		return nil, errors.New("此操作不可用")
	}

	if err != nil {
		if !errors.Is(err, context.Canceled) {
			s.recordError(err)
		}
		return nil, err
	}
	if snapshot, ok := result.(AppSnapshot); ok && s.opts.OnSnapshot != nil {
		s.opts.OnSnapshot(snapshot)
	}
	return result, nil
}

func (s *Service) selectNode(ctx context.Context, name string) (AppSnapshot, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.cancelAutomaticLocked()
	if err := s.startCandidateLocked(ctx, startupSubscription, nil, true); err != nil {
		return AppSnapshot{}, err
	}
	groups, changed, err := s.mihomo.selectNode(ctx, name, s.tracker.beforeNodeChange(name), func() error {
		strat := "manual"
		_, err := s.settings.Update(AppSettingsInput{
			SelectedNode: NullableString{Set: true, Valid: true, Value: name},
			Strategy:     &strat,
		})
		return err
	})
	if err != nil {
		return AppSnapshot{}, err
	}
	if changed {
		s.clearNetworkOverview()
		_ = s.mihomo.CloseConnections(ctx)
		_ = s.mihomo.FlushDNSCache(ctx)
	}
	return s.readSnapshot(ctx, groups)
}

func (s *Service) saveSettings(ctx context.Context, in AppSettingsInput, intent string) (AppSnapshot, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.cancelAutomaticLocked()

	if in.RemoteSubscriptionURL.Set {
		return AppSnapshot{}, errors.New("请在云服务中同步订阅")
	}
	if s.closing.Load() {
		return AppSnapshot{}, errors.New("应用正在退出")
	}
	c := s.cloud.Load()
	var snap ActiveRemoteConfigSnapshot
	var prev, next, updated AppSettings
	plan := func() error {
		before, err := s.settings.Read()
		if err != nil {
			return err
		}
		snap = c.active()
		if cfg := snap.Config; cfg != nil && ((cfg.SubscriptionURL != "" && in.SubscriptionURL != nil) || (cfg.RuleProfile != "" && in.RuleProfile != nil)) {
			return errors.New("请在云服务中修改云端配置")
		}
		if next, err = applySettings(before, in); err != nil {
			return err
		}
		prev, updated = withCloudConfig(before, snap), withCloudConfig(next, snap)
		return ctx.Err()
	}
	if err := plan(); err != nil {
		return AppSnapshot{}, err
	}
	if intent == "easy-start" && updated.SubscriptionURL == "" {
		return AppSnapshot{}, errors.New("请先配置订阅地址")
	}
	wasRunning := s.isRunning()
	subChanged := prev.SubscriptionURL != updated.SubscriptionURL
	var response *subscriptionResponse
	var err error
	if wasRunning && subChanged && updated.SubscriptionURL != "" {
		first, address := prev.SubscriptionURL, updated.SubscriptionURL
		fetchCtx, done := c.bind(ctx)
		response, err = s.fetchSubscriptionLocked(fetchCtx, address)
		done()
		if err != nil {
			return AppSnapshot{}, err
		}
		if !s.isRunning() || s.cloud.Load() != c || s.closing.Load() {
			return AppSnapshot{}, context.Canceled
		}
		if err = plan(); err != nil {
			return AppSnapshot{}, err
		}
		if prev.SubscriptionURL != first || updated.SubscriptionURL != address {
			return AppSnapshot{}, context.Canceled
		}
		s.cancelAutomaticLocked()
	}
	tunChanged := prev.TUNEnabled != updated.TUNEnabled
	ruleChanged := prev.RuleProfile != updated.RuleProfile
	if response == nil && (in.SubscriptionURL != nil || tunChanged || ruleChanged) {
		s.cancelSubscriptionLocked()
	}
	commit := func() error { return s.settings.save(next) }
	if tunChanged && updated.TUNEnabled {
		if err = s.opts.TunnelCall(ctx, "authorize", TunnelTarget{}); err != nil {
			return AppSnapshot{}, err
		}
	}
	switch {
	case wasRunning && updated.SubscriptionURL == "":
		if err = s.stopLocked(ctx); err == nil {
			err = commit()
		}
		if err != nil && !s.isRunning() && ctx.Err() == nil && !s.closing.Load() {
			err = errors.Join(err, s.startLocked(ctx))
		}
	case wasRunning && (subChanged || ruleChanged || tunChanged):
		var cancel context.CancelFunc
		ctx, cancel = c.bind(ctx)
		defer cancel()
		source := currentSubscription
		if subChanged {
			source = refreshSubscription
		}
		if tunChanged && !updated.TUNEnabled {
			if err = s.changeTunnel(ctx, false); err != nil {
				return AppSnapshot{}, err
			}
		}
		err = s.mihomo.reloadWithResponse(ctx, updated, snap.Config, source, func() error {
			if tunChanged && updated.TUNEnabled {
				if e := s.changeTunnel(ctx, true); e != nil {
					return e
				}
				if e := commit(); e != nil {
					return errors.Join(e, s.changeTunnel(context.Background(), false))
				}
				return nil
			}
			return commit()
		}, response)
		if err != nil && tunChanged && !updated.TUNEnabled {
			err = errors.Join(err, s.stopLocked(context.Background()))
		}
	case wasRunning:
		modeChanged := prev.Mode != updated.Mode
		selectionChanged := prev.Strategy != updated.Strategy || prev.SelectedNode != updated.SelectedNode
		if modeChanged {
			err = s.mihomo.SetMode(ctx, updated.Mode)
		}
		if err == nil && selectionChanged {
			target := StrategyTargets[updated.Strategy]
			if updated.Strategy == "manual" {
				target = updated.SelectedNode
			}
			err = s.mihomo.applySelection(ctx, updated, s.tracker.beforeNodeChange(target))
		}
		if err == nil {
			err = commit()
		}
		if err != nil {
			rollback, done := context.WithTimeout(context.Background(), 5*time.Second)
			defer done()
			if modeChanged {
				err = errors.Join(err, s.mihomo.SetMode(rollback, prev.Mode))
			}
			if selectionChanged {
				err = errors.Join(err, s.mihomo.applySelection(rollback, prev, nil))
			}
		}
	case intent == "easy-start":
		err = s.startCandidateLocked(ctx, startupSubscription, &next, true)
	default:
		err = commit()
	}
	if err != nil {
		return AppSnapshot{}, err
	}
	if wasRunning && (subChanged || ruleChanged || tunChanged || prev.Mode != updated.Mode || prev.Strategy != updated.Strategy || prev.SelectedNode != updated.SelectedNode) {
		s.clearNetworkOverview()
	}
	if subChanged {
		s.bumpSubscriptionRevision()
	} else if prev.SubscriptionRefreshIntervalHours != updated.SubscriptionRefreshIntervalHours {
		s.triggerScheduleReset()
	}
	return s.ReadSnapshot(ctx)
}

func (s *Service) prepareUpdate(ctx context.Context, targetVersion string) error {
	s.stateMu.Lock()
	s.installing = true
	s.stateMu.Unlock()
	s.cancelAllOps()
	s.opMu.Lock()
	defer s.opMu.Unlock()

	wasRunning := s.isRunning()
	s.stateMu.Lock()
	s.resumeOnFailure = wasRunning
	s.stateMu.Unlock()
	if err := s.stopLocked(ctx); err != nil {
		s.stateMu.Lock()
		s.installing = false
		s.resumeOnFailure = false
		s.stateMu.Unlock()
		return err
	}
	if wasRunning {
		if err := writeJSONAtomic(s.resumeFile, map[string]string{"version": targetVersion, "previous": s.opts.AppVersion}); err != nil {
			s.stateMu.Lock()
			s.installing = false
			s.resumeOnFailure = false
			s.stateMu.Unlock()
			return errors.Join(errors.New("无法保存更新前的连接状态"), s.startLocked(ctx))
		}
	}
	s.mihomo.releaseCore()
	return nil
}

func (s *Service) cancelUpdate(ctx context.Context) error {
	_ = os.Remove(s.resumeFile)
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.stateMu.Lock()
	resume := s.resumeOnFailure
	s.installing = false
	s.resumeOnFailure = false
	s.stateMu.Unlock()
	if resume {
		return s.startLocked(ctx)
	}
	return nil
}
