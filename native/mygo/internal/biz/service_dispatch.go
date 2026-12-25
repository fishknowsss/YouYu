package biz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"slices"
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

func rememberedCurrentNode(settings AppSettings) string {
	if settings.Strategy == "manual" {
		if selected := strings.TrimSpace(settings.SelectedNode); selected != "" {
			return selected
		}
		return StrategyTargets["auto"]
	}
	if t, ok := StrategyTargets[settings.Strategy]; ok {
		return t
	}
	return StrategyTargets["auto"]
}

func (s *Service) snapshotFor(ctx context.Context, read catalogRead, groups map[string]mihomoProxyItem) (AppSnapshot, error) {
	changeRevision := s.ChangeRevision()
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
		order := s.mihomo.usageSequence.Add(1)
		view, proxyErr := s.mihomo.nodeView(ctx, read, groups, true, s.opts.OnNodeTests != nil)
		if proxyErr == errCatalogChanged {
			return AppSnapshot{}, proxyErr
		}
		nodes, strategies, currentNode = view.nodes, view.strategies, view.current
		nodesRevision = view.revision
		if proxyErr != nil {
			nodes = []ProxyNode{}
			nodeListUnavailable = true
			strategies = DefaultStrategies(settings.Strategy)
			currentNode = rememberedCurrentNode(settings)
		}
		if view.usage != nil {
			rtStats = *view.usage
			s.tracker.observeUsage(order, rtStats, view.usageNode)
		} else if totals, err := s.mihomo.readStats(ctx, false); err == nil {
			rtStats = totals.RuntimeStats
			s.tracker.observeUsage(order, rtStats, "")
		}
		s.stateMu.Lock()
		if s.lastRuntime.SampledAt > 0 {
			durMs := rtStats.SampledAt - s.lastRuntime.SampledAt
			if durMs >= 0 && durMs <= 15000 {
				upDelta := rtStats.UploadTotal - s.lastRuntime.UploadTotal
				downDelta := rtStats.DownloadTotal - s.lastRuntime.DownloadTotal
				if durMs >= 200 {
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
		currentNode = rememberedCurrentNode(settings)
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
		ports := s.mihomo.Ports()
		if ports.DNSPort > 0 {
			network.DNSEndpoint = fmt.Sprintf("127.0.0.1:%d", ports.DNSPort)
		}
		if ports.MixedPort > 0 {
			network.MixedPort = ports.MixedPort
		}
		if settings.AllowLan {
			network.LANAddresses = listLANIPv4Addresses()
		}
	}
	if len(nodes) > 0 && len(settings.FavoriteNodes) > 0 {
		favSet := make(map[string]bool, len(settings.FavoriteNodes))
		for _, name := range settings.FavoriteNodes {
			favSet[name] = true
		}
		nodes = slices.Clone(nodes)
		for i := range nodes {
			nodes[i].Favorite = favSet[nodes[i].Name]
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
	var openAtLogin *bool
	if s.opts.GetOpenAtLogin != nil {
		enabled := s.opts.GetOpenAtLogin()
		openAtLogin = &enabled
	}
	subscriptions := settings.Subscriptions
	var subscriptionUserinfo *SubscriptionUserinfo
	for i, p := range subscriptions {
		if p.Kind != "url" {
			continue
		}
		if cached := s.userinfoCache.Get(p.URL); cached != nil {
			subscriptions[i].Userinfo = cached
		}
		if p.ID == settings.ActiveSubscriptionID {
			subscriptionUserinfo = cloneUserinfo(subscriptions[i].Userinfo)
		}
	}
	if settings.RemoteSubscriptionURL != "" || settings.ActiveSubscriptionID == "" {
		subscriptionUserinfo = s.userinfoCache.Get(settings.SubscriptionURL)
	}
	favoriteNodes := slices.Clone(settings.FavoriteNodes)
	if favoriteNodes == nil {
		favoriteNodes = []string{}
	}
	userRules := cloneUserRules(settings.UserRules)
	logLines, logCount, dropped := s.logs.snapshot(DiagnosticSnapshotLogLimit, false)
	return AppSnapshot{
		Status:                status,
		CloudEnabled:          c != nil,
		CloudRuleProfile:      cloudRuleProfile,
		NodeListUnavailable:   nodeListUnavailable,
		CurrentNode:           currentNode,
		Nodes:                 nodes,
		ChangeRevision:        changeRevision,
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
		Subscriptions:         subscriptions,
		ActiveSubscriptionID:  settings.ActiveSubscriptionID,
		SubscriptionUserinfo:  subscriptionUserinfo,
		FavoriteNodes:         favoriteNodes,
		UserRules:             userRules,
		OpenAtLogin:           openAtLogin,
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
	if expires, ok := s.earlyCancels[id]; ok {
		delete(s.earlyCancels, id)
		if time.Now().Before(expires) {
			cancel()
			s.opsMu.Unlock()
			return ctx, cancel
		}
	}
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
	if s.watchStop != nil {
		s.watchStop()
		s.watchStop = nil
	}
	for id, cancel := range s.activeOps {
		(*cancel)()
		delete(s.activeOps, id)
	}
	s.opsMu.Unlock()
}

func (s *Service) CancelOperation(requestID string) bool {
	requestID = strings.TrimSpace(requestID)
	s.opsMu.Lock()
	cancel, ok := s.activeOps[requestID]
	if ok {
		delete(s.activeOps, requestID)
	} else if requestID != "" && len(requestID) <= 128 {
		// MyGo dispatches calls on separate goroutines. A cancel may arrive before registration.
		now := time.Now()
		if s.earlyCancels == nil {
			s.earlyCancels = make(map[string]time.Time)
		}
		oldest := ""
		for id, expires := range s.earlyCancels {
			if !now.Before(expires) {
				delete(s.earlyCancels, id)
			} else if oldest == "" || expires.Before(s.earlyCancels[oldest]) {
				oldest = id
			}
		}
		if len(s.earlyCancels) >= 64 {
			delete(s.earlyCancels, oldest)
		}
		s.earlyCancels[requestID] = now.Add(30 * time.Second)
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
	installing, recovering := s.installing, s.recoveryNeeded
	if method == "stop" && !installing {
		// Publish before an update can take ownership of the next launch.
		s.pendingStops++
		s.stopRequested.Store(true)
	}
	s.stateMu.Unlock()
	if installing && method != "getSnapshot" && method != "cancelUpdate" && method != "resumeNetwork" {
		return nil, errors.New("应用正在更新")
	}

	if recovering && !(method == "setCloudEnabled" && len(args) == 1 && string(args[0]) == "false") {
		switch method {
		case "stop", "repair", "toggleFavoriteNode", "setOpenAtLogin", "getSnapshot", "getThroughput", "exportDiagnostics", "prepareSleep", "resumeNetwork", "cancelOperation", "cancelNodeTests", "cancelUpdate":
		default:
			return nil, errors.New("请先重试恢复系统网络")
		}
	}

	var result any
	var err error
	switch method {
	case "prepareSleep":
		s.prepareSleep(ctx)
		return nil, nil

	case "resumeNetwork":
		opCtx, done := s.withOperation(ctx, nil)
		defer done()
		s.checkNetworkHealth(opCtx, true)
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
		s.tryCheckTunnelHealth(ctx)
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
		err = s.stopByUserLocked(opCtx)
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

	case "resetSettings":
		opCtx, done := s.withOperation(ctx, parseReq(0))
		defer done()
		result, err = s.resetSettings(opCtx)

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
		if len(args) == 0 || json.Unmarshal(args[0], &name) != nil || strings.TrimSpace(name) == "" {
			return nil, errors.New("节点名称无效")
		}
		return s.testNode(ctx, name, parseReq(1))

	case "testAllNodes":
		if err = s.runNodeTests(ctx, parseReq(0)); err != nil && !errors.Is(err, context.Canceled) {
			return nil, err
		}
		result, err = s.ReadSnapshot(ctx)

	case "cancelNodeTests":
		s.opMu.Lock()
		if batch := s.nodeTests[""]; batch != nil {
			batch.cancel()
		}
		s.opMu.Unlock()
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
		opCtx, done := s.withOperation(ctx, parseReq(2))
		defer done()
		if !s.isRunning() {
			return NodeBandwidthResult{NodeName: name, Error: "先启动代理"}, nil
		}
		result = s.mihomo.TestNodeBandwidth(opCtx, name, duration)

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

	case "getThroughput":
		if !s.isRunning() {
			return []RateSample{}, nil
		}
		order := s.mihomo.usageSequence.Add(1)
		stats, readErr := s.mihomo.readSummary(ctx, "?sample=rates")
		if readErr != nil {
			return nil, readErr
		}
		s.tracker.observeUsage(order, stats.RuntimeStats, "")
		if stats.Rates == nil {
			return []RateSample{}, nil
		}
		return stats.Rates, nil

	case "getConnections":
		result, err = s.mihomo.readConnections(ctx, len(args) == 1 && stringArg(args[0]) == "preview")

	case "closeConnection":
		var id string
		if len(args) != 1 || json.Unmarshal(args[0], &id) != nil {
			return nil, errors.New("连接标识无效")
		}
		id = strings.TrimSpace(id)
		if !connectionIDPattern.MatchString(id) {
			return nil, errors.New("连接标识无效")
		}
		if !s.isRunning() {
			result = false
		} else {
			err = s.mihomo.CloseConnection(ctx, id)
			if err == nil {
				result = true
			}
		}

	case "toggleFavoriteNode":
		var name string
		if len(args) != 1 || json.Unmarshal(args[0], &name) != nil {
			return nil, errors.New("节点名称无效")
		}
		result, err = s.toggleFavoriteNode(ctx, name)

	case "saveSubscriptionProfile":
		if len(args) < 1 {
			return nil, errors.New("缺少订阅参数")
		}
		var in SubscriptionProfileInput
		if err = json.Unmarshal(args[0], &in); err != nil {
			return nil, errors.New("订阅参数无效")
		}
		opCtx, done := s.withOperation(ctx, parseReq(1))
		defer done()
		result, err = s.saveSubscriptionProfile(opCtx, in)

	case "selectSubscriptionProfile":
		var id string
		if len(args) < 1 || json.Unmarshal(args[0], &id) != nil {
			return nil, errors.New("订阅标识无效")
		}
		opCtx, done := s.withOperation(ctx, parseReq(1))
		defer done()
		result, err = s.selectSubscriptionProfile(opCtx, id)

	case "deleteSubscriptionProfile":
		var id string
		if len(args) != 1 || json.Unmarshal(args[0], &id) != nil {
			return nil, errors.New("订阅标识无效")
		}
		opCtx, done := s.withOperation(ctx, nil)
		defer done()
		result, err = s.deleteSubscriptionProfile(opCtx, id)

	case "addUserRule":
		if len(args) != 1 {
			return nil, errors.New("缺少规则参数")
		}
		var in UserRuleInput
		if err = json.Unmarshal(args[0], &in); err != nil {
			return nil, errors.New("规则参数无效")
		}
		opCtx, done := s.withOperation(ctx, nil)
		defer done()
		result, err = s.addUserRule(opCtx, in)

	case "removeUserRule":
		var id string
		if len(args) != 1 || json.Unmarshal(args[0], &id) != nil {
			return nil, errors.New("规则标识无效")
		}
		opCtx, done := s.withOperation(ctx, nil)
		defer done()
		result, err = s.removeUserRule(opCtx, id)

	case "setOpenAtLogin":
		if len(args) != 1 || (string(args[0]) != "true" && string(args[0]) != "false") {
			return nil, errors.New("开机自启动参数无效")
		}
		result, err = s.setOpenAtLogin(ctx, string(args[0]) == "true")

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
		if !errors.Is(err, context.Canceled) && !errors.Is(err, errDelayBusy) {
			s.recordError(err)
		}
		return nil, err
	}
	if snapshot, ok := result.(AppSnapshot); ok && s.opts.OnSnapshot != nil {
		s.opts.OnSnapshot(snapshot)
	}
	return result, nil
}

func (s *Service) toggleFavoriteNode(ctx context.Context, name string) (AppSnapshot, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return AppSnapshot{}, errors.New("节点名称无效")
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.closing.Load() {
		return AppSnapshot{}, errors.New("应用正在退出")
	}
	st, err := s.settings.Read()
	if err != nil {
		return AppSnapshot{}, err
	}
	next := cloneSettings(st)
	idx := slices.Index(next.FavoriteNodes, name)
	if idx >= 0 {
		next.FavoriteNodes = append(next.FavoriteNodes[:idx], next.FavoriteNodes[idx+1:]...)
	} else {
		if len(next.FavoriteNodes) >= maxFavoriteNodes {
			return AppSnapshot{}, errors.New("收藏节点数量已达上限")
		}
		next.FavoriteNodes = append(next.FavoriteNodes, name)
	}
	if err := s.settings.save(next); err != nil {
		return AppSnapshot{}, err
	}
	s.mihomo.bumpNodeRevision()
	s.notifyDesktop()
	s.notifySettingsChanged(next)
	return s.ReadSnapshot(ctx)
}

func (s *Service) setOpenAtLogin(ctx context.Context, enabled bool) (AppSnapshot, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.closing.Load() {
		return AppSnapshot{}, errors.New("应用正在退出")
	}
	if s.opts.SetOpenAtLogin == nil {
		return AppSnapshot{}, errors.New("当前环境不支持开机自启动设置")
	}
	if err := s.opts.SetOpenAtLogin(enabled); err != nil {
		return AppSnapshot{}, err
	}
	s.notifyDesktop()
	return s.ReadSnapshot(ctx)
}

func (s *Service) selectNode(ctx context.Context, name string) (AppSnapshot, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.cancelAutomaticLocked()
	if err := s.startCandidateLocked(ctx, startupSubscription, nil, true); err != nil {
		return AppSnapshot{}, err
	}
	s.stateMu.Lock()
	prevNode := s.lastNode
	s.stateMu.Unlock()
	var updatedSettings AppSettings
	groups, changed, err := s.mihomo.selectNode(ctx, name, s.tracker.beforeNodeChange(name), func() error {
		strat := "manual"
		st, err := s.settings.Update(AppSettingsInput{
			SelectedNode: NullableString{Set: true, Valid: true, Value: name},
			Strategy:     &strat,
		})
		if err == nil {
			updatedSettings = st
		}
		return err
	})
	if err != nil {
		return AppSnapshot{}, err
	}
	if changed {
		s.clearNetworkOverview()
		if updatedSettings.CloseConnectionsOnNodeSwitch {
			_ = s.mihomo.CloseGroupConnections(ctx, s.switchCloseTargets(groups, prevNode)...)
			_ = s.mihomo.FlushDNSCache(ctx)
		}
	}
	s.notifySettingsChanged(updatedSettings)
	return s.readSnapshot(ctx, groups)
}

func (s *Service) saveSettings(ctx context.Context, in AppSettingsInput, intent string) (AppSnapshot, error) {
	return s.applySettingsMutation(ctx, in, intent, false)
}

func (s *Service) resetSettings(ctx context.Context) (AppSnapshot, error) {
	return s.applySettingsMutation(ctx, AppSettingsInput{}, "", true)
}

func (s *Service) applySettingsMutation(ctx context.Context, in AppSettingsInput, intent string, reset bool) (AppSnapshot, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.cancelAutomaticLocked()

	if err := s.checkMutation(); err != nil {
		return AppSnapshot{}, err
	}
	if intent == "easy-start" {
		// Older compact windows sent their default route along with the address.
		in.Mode, in.Strategy, in.SelectedNode = nil, nil, NullableString{}
	}
	if !reset && in.RemoteSubscriptionURL.Set {
		return AppSnapshot{}, errors.New("请在云服务中同步订阅")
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
		effectiveInput := in
		if reset {
			preserveRuleProfile := snap.Config != nil && snap.Config.RuleProfile != ""
			effectiveInput = resetPreferenceInput(preserveRuleProfile)
		} else if cfg := snap.Config; cfg != nil && ((cfg.SubscriptionURL != "" && in.SubscriptionURL != nil) || (cfg.RuleProfile != "" && in.RuleProfile != nil)) {
			return errors.New("请在云服务中修改云端配置")
		}
		if next, err = applySettings(before, effectiveInput); err != nil {
			return err
		}
		prev, updated = withCloudConfig(before, snap), withCloudConfig(next, snap)
		return ctx.Err()
	}
	if err := plan(); err != nil {
		return AppSnapshot{}, err
	}
	if intent == "easy-start" && !updated.HasActiveSource() {
		return AppSnapshot{}, errors.New("请先配置订阅地址")
	}
	wasRunning := s.isRunning()
	subChanged := prev.EffectiveSourceFingerprint() != updated.EffectiveSourceFingerprint()
	tunChanged := prev.TUNEnabled != updated.TUNEnabled
	ruleChanged := prev.RuleProfile != updated.RuleProfile
	adBlockChanged := prev.AdBlockEnabled != updated.AdBlockEnabled && (prev.RuleProfile == "ruleset" || updated.RuleProfile == "ruleset")
	sysProxyChanged := prev.SystemProxyEnabled != updated.SystemProxyEnabled
	allowLanChanged := prev.AllowLan != updated.AllowLan
	customPortChanged := prev.CustomMixedPort != updated.CustomMixedPort
	if updated.CustomMixedPort > 0 && (!wasRunning && (customPortChanged || allowLanChanged || intent == "easy-start") || wasRunning && customPortChanged && updated.CustomMixedPort != s.mihomo.Ports().MixedPort) {
		if err := checkMixedPortAvailable(updated.CustomMixedPort, updated.AllowLan); err != nil {
			return AppSnapshot{}, err
		}
	}
	var response *subscriptionResponse
	var err error
	if wasRunning && !customPortChanged && subChanged && updated.ManualNodeLinks() == "" && updated.SubscriptionURL != "" {
		first, address := prev.EffectiveSourceFingerprint(), updated.SubscriptionURL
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
		if prev.EffectiveSourceFingerprint() != first || updated.SubscriptionURL != address {
			return AppSnapshot{}, context.Canceled
		}
		s.cancelAutomaticLocked()
		subChanged = prev.EffectiveSourceFingerprint() != updated.EffectiveSourceFingerprint()
		tunChanged = prev.TUNEnabled != updated.TUNEnabled
		ruleChanged = prev.RuleProfile != updated.RuleProfile
		adBlockChanged = prev.AdBlockEnabled != updated.AdBlockEnabled && (prev.RuleProfile == "ruleset" || updated.RuleProfile == "ruleset")
		sysProxyChanged = prev.SystemProxyEnabled != updated.SystemProxyEnabled
		allowLanChanged = prev.AllowLan != updated.AllowLan
		customPortChanged = prev.CustomMixedPort != updated.CustomMixedPort
	}
	if response == nil && (in.SubscriptionURL != nil || tunChanged || ruleChanged || adBlockChanged || allowLanChanged || customPortChanged) {
		s.cancelSubscriptionLocked()
	}
	commit := func() error { return s.settings.save(next) }
	switch {
	case wasRunning && !updated.HasActiveSource():
		if err = s.stopLocked(ctx); err == nil {
			err = commit()
		}
		if err != nil && !s.isRunning() && ctx.Err() == nil && s.checkMutation() == nil {
			err = errors.Join(err, s.startLocked(ctx))
		}
	case wasRunning && customPortChanged:
		if prev.SystemProxyEnabled && updated.SystemProxyEnabled {
			if err := s.verifyOwnedProxy(ctx); err != nil {
				return AppSnapshot{}, err
			}
		}
		source := currentSubscription
		if subChanged && updated.ManualNodeLinks() == "" {
			source = refreshSubscription
		}
		if err = s.stopLocked(ctx); err == nil {
			if prev.SystemProxyEnabled {
				if ctx, err = s.guardProxy(ctx); err != nil {
					return AppSnapshot{}, err
				}
			}
			err = s.startCandidateLocked(ctx, source, &next, true)
		}
		if err != nil && !s.isRunning() && ctx.Err() == nil && s.checkMutation() == nil {
			rollbackCtx, done := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer done()
			err = errors.Join(err, s.startFromLocked(rollbackCtx, currentSubscription))
		}
	case wasRunning && (subChanged || ruleChanged || adBlockChanged || tunChanged || allowLanChanged):
		var cancel context.CancelFunc
		ctx, cancel = c.bind(ctx)
		defer cancel()
		source := currentSubscription
		if subChanged && updated.ManualNodeLinks() == "" {
			source = refreshSubscription
		}
		if tunChanged {
			if updated.TUNEnabled {
				err = s.opts.TunnelCall(ctx, "authorize", TunnelTarget{})
			} else {
				err = s.changeTunnel(ctx, false)
			}
			if err != nil {
				return AppSnapshot{}, err
			}
		}
		err = s.reloadSubscription(ctx, updated, snap.Config, source, func() error {
			if tunChanged && updated.TUNEnabled {
				if e := s.changeTunnel(ctx, true); e != nil {
					return e
				}
			}
			if sysProxyChanged {
				var e error
				if updated.SystemProxyEnabled {
					e = s.enableSystemProxy(ctx, s.mihomo.Ports().MixedPort, true)
				} else {
					e = s.disableSystemProxy(ctx)
				}
				if e != nil {
					if tunChanged && updated.TUNEnabled {
						return errors.Join(e, s.changeTunnel(context.Background(), false))
					}
					return e
				}
			}
			if e := commit(); e != nil {
				var rb error
				if sysProxyChanged {
					if updated.SystemProxyEnabled {
						rb = errors.Join(rb, s.disableSystemProxy(context.Background()))
					} else {
						rb = s.restorePreviousProxy()
					}
				}
				if tunChanged && updated.TUNEnabled {
					rb = errors.Join(rb, s.changeTunnel(context.Background(), false))
				}
				return errors.Join(e, rb)
			}
			return nil
		}, response)
		if err == nil {
			s.recordAcceptedSubscriptionMetadata(updated)
		} else if tunChanged && !updated.TUNEnabled && s.isRunning() {
			err = errors.Join(err, s.stopLocked(context.Background()))
		}
	case wasRunning:
		modeChanged := prev.Mode != updated.Mode
		selectionChanged := prev.Strategy != updated.Strategy || prev.SelectedNode != updated.SelectedNode
		s.stateMu.Lock()
		prevNode := s.lastNode
		s.stateMu.Unlock()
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
		proxyApplied := false
		if err == nil && sysProxyChanged {
			if updated.SystemProxyEnabled {
				err = s.enableSystemProxy(ctx, s.mihomo.Ports().MixedPort, true)
			} else {
				err = s.disableSystemProxy(ctx)
			}
			proxyApplied = err == nil
		}
		if err == nil {
			err = commit()
		}
		if err == nil && selectionChanged && updated.CloseConnectionsOnNodeSwitch {
			_ = s.mihomo.CloseGroupConnections(ctx, s.switchCloseTargets(nil, prevNode)...)
			_ = s.mihomo.FlushDNSCache(ctx)
		}
		if err != nil {
			rollback, done := context.WithTimeout(context.Background(), 5*time.Second)
			defer done()
			if proxyApplied {
				if prev.SystemProxyEnabled {
					err = errors.Join(err, s.restorePreviousProxy())
				} else {
					err = errors.Join(err, s.disableSystemProxy(rollback))
				}
			}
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
	if prev.DelayTestTarget != next.DelayTestTarget || prev.DelayTestTimeoutMs != next.DelayTestTimeoutMs {
		s.cancelDelayTestsLocked()
		s.mihomo.ConfigureDelayTest(next.DelayTestTarget, next.DelayTestTimeoutMs)
	}
	if subChanged || in.SubscriptionURL != nil {
		s.reconcileSubscriptionFiles(prev, updated)
		s.reconcileUserinfoCacheLocked(next, snap)
	}
	if wasRunning && (subChanged || ruleChanged || tunChanged || allowLanChanged || customPortChanged || prev.Mode != updated.Mode || prev.Strategy != updated.Strategy || prev.SelectedNode != updated.SelectedNode) {
		s.clearNetworkOverview()
	}
	if subChanged {
		s.bumpSubscriptionRevision()
	} else if prev.SubscriptionRefreshIntervalHours != updated.SubscriptionRefreshIntervalHours {
		s.triggerScheduleReset()
	}
	if prev.MenuBarDisplay != next.MenuBarDisplay || prev.ThemePreference != next.ThemePreference ||
		prev.CloseBehavior != next.CloseBehavior || prev.DesktopPetEnabled != next.DesktopPetEnabled ||
		allowLanChanged || customPortChanged || sysProxyChanged || adBlockChanged {
		s.notifyDesktop()
	}
	s.notifySettingsChanged(next)
	return s.ReadSnapshot(ctx)
}

func (s *Service) stopByUserLocked(ctx context.Context) error {
	s.stateMu.Lock()
	s.pendingStops--
	installing := s.installing
	s.stateMu.Unlock()
	// prepareUpdate already stopped the core and recorded StayStopped.
	if installing {
		return nil
	}
	if s.updateResume != nil {
		s.updateResume.StayStopped = true
	}
	s.discardRestart = s.restartPending || s.updateResume != nil
	return s.stopLocked(ctx)
}

func (s *Service) prepareUpdate(ctx context.Context, targetVersion string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.checkMutation(); err != nil {
		return err
	}
	s.cancelAllOps()
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if err := s.checkMutation(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	resume := s.canResume(ctx)
	if err := ctx.Err(); err != nil {
		return err
	}
	s.stateMu.Lock()
	s.installing = true
	s.stateMu.Unlock()
	if err := s.stopLocked(ctx); err != nil {
		s.setInstallingDone()
		s.recordError(err)
		return err
	}
	r := s.restartDecision(ctx, targetVersion, false, resume)
	// A stopped update also needs a record to suppress launch autoconnect.
	if err := writeJSONAtomic(s.resumeFile, r); err != nil {
		s.setInstallingDone()
		return errors.Join(errors.New("无法保存更新前的连接状态"), s.resumeLocked(ctx, &r))
	}
	s.updateResume = &r
	s.mihomo.releaseCore()
	return nil
}

func (s *Service) setInstallingDone() {
	s.stateMu.Lock()
	s.installing = false
	s.stateMu.Unlock()
}

func (s *Service) cancelUpdate(ctx context.Context) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	r := s.updateResume
	if r == nil {
		return nil
	}
	s.setInstallingDone()
	if err := s.clearRestartRecord(); err != nil {
		return err
	}
	if err := s.resumeLocked(ctx, r); err != nil {
		s.recordError(err)
		s.notifyDesktop()
		return err
	}
	return nil
}

func (s *Service) clearRestartRecord() error {
	if err := os.Remove(s.resumeFile); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("无法清除更新前的连接状态")
	}
	s.updateResume = nil
	s.discardRestart = false
	return nil
}
