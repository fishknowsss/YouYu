package biz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

func (s *Service) ReadSnapshot(ctx context.Context) (AppSnapshot, error) {
	return s.readSnapshot(ctx, nil)
}

func (s *Service) readSnapshot(ctx context.Context, groups map[string]mihomoProxyItem) (AppSnapshot, error) {
	// Share the window's read budget across waits and superseded catalogs.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	for {
		read, err := s.mihomo.readableCatalog(ctx)
		if err != nil {
			return AppSnapshot{}, err
		}
		snap, err := s.snapshotFor(ctx, read, groups)
		if err != errCatalogChanged && (err != nil || s.mihomo.catalogCurrent(read)) {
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
		if selected := nodeIdentity(settings.SelectedNode); selected != "" {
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
		exits         []ServiceExit
	)
	offlineNodes, subscriptionDiff := s.subscriptionView(settings, !running)
	nodeListUnavailable := false
	if running {
		view, proxyErr := s.mihomo.nodeView(ctx, read, groups, true, s.opts.OnNodeTests != nil)
		if proxyErr == errCatalogChanged {
			return AppSnapshot{}, proxyErr
		}
		nodes, strategies, currentNode = view.nodes, view.strategies, view.current
		nodesRevision = view.revision
		if settings.Mode == "rule" && settings.RuleProfile == "ruleset" {
			exits = view.exits
		}
		if proxyErr != nil {
			nodes = s.mihomo.unavailableRows(read)
			nodeListUnavailable = true
			strategies = DefaultStrategies(settings.Strategy)
			currentNode = rememberedCurrentNode(settings)
		}
		if view.usage != nil {
			rtStats = *view.usage
			s.tracker.observeUsage(read.order, rtStats, view.usageNode)
		} else if totals, err := s.mihomo.readStats(ctx, false); err == nil {
			rtStats = totals.RuntimeStats
			s.tracker.observeUsage(read.order, rtStats, "")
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
		nodes = offlineNodes
		if nodes == nil {
			nodes = []ProxyNode{}
		}
		strategies = DefaultStrategies(settings.Strategy)
		rtStats = RuntimeStats{}
		currentNode = rememberedCurrentNode(settings)
	}
	activeStrategy := settings.Strategy
	for i, st := range strategies {
		if !st.Active {
			continue
		}
		// A manual pin can sit inside an automatic group.
		if settings.Strategy == "manual" && settings.SelectedNode != "" && settings.SelectedNode == currentNode {
			strategies[i].Active = false
		} else {
			activeStrategy = st.Key
		}
		break
	}
	var network NetworkOverview
	if running {
		s.stateMu.Lock()
		direct := settings.Mode == "direct" || activeStrategy == "direct" || currentNode == "DIRECT"
		order := read.order
		if !s.mihomo.catalogCurrent(read) || order < s.routeOrder && currentNode != s.lastNode && !nodeListUnavailable {
			s.stateMu.Unlock()
			return AppSnapshot{}, errCatalogChanged
		}
		changed := !nodeListUnavailable && s.observeRouteLocked(order, currentNode, direct)
		if !nodeListUnavailable && order == s.routeOrder {
			manual := ""
			if !direct && activeStrategy == "manual" {
				manual = currentNode
			}
			s.tests.setManualNode(manual)
		}
		if !direct {
			network = s.lastNetwork
			network.Exits = exits
			network.CheckingExit = s.exitCancel != nil && network.PublicIP == ""
		}
		network.PortChange = s.portChange
		s.stateMu.Unlock()
		if changed {
			if !direct {
				s.queueServiceRoutes()
			}
			s.notifyDesktop()
		}
	}
	if settings.FeatureSettings.DNSEnhanced {
		network.DNSMode = "增强 DNS"
	} else {
		network.DNSMode = "真实 IP"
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
	s.stateMu.Lock()
	routeWarnNode, routeWarnText := s.routeWarningNode, s.routeWarningText
	s.stateMu.Unlock()
	nodeHealth := s.health.Snapshot(s.mihomo.availabilityScope(settings.ActiveSubscriptionID), currentNode, running && settings.Mode != "direct" && activeStrategy != "direct" && currentNode != "DIRECT", nodes)
	if running && settings.Mode != "direct" && activeStrategy != "direct" && routeWarnNode == currentNode && routeWarnText != "" {
		nodeHealth.RouteWarning = routeWarnText
	}
	trafficStats, subscriptionTraffic := s.traffic.profileSnapshot(time.Now(), settings.ActiveSubscriptionID)
	update := AppUpdateSnapshot{CurrentVersion: s.opts.AppVersion, BuildChannel: "standard", UpdateChannel: UpdateChannel(), Status: "idle"}
	if s.opts.Update != nil {
		update = s.opts.Update()
	}
	s.proxyUsage.annotate(time.Now(), settings.ActiveSubscriptionID, &trafficStats, subscriptionTraffic)
	var openAtLogin *bool
	if s.opts.GetOpenAtLogin != nil {
		enabled := s.opts.GetOpenAtLogin()
		openAtLogin = &enabled
	}
	subscriptions := settings.Subscriptions
	var subscriptionUserinfo *SubscriptionUserinfo
	var subscriptionPace *SubscriptionPace
	for i, p := range subscriptions {
		if p.Kind != "url" {
			continue
		}
		cached, pace := s.userinfoCache.snapshot(p.URL)
		if cached != nil {
			subscriptions[i].Userinfo = cached
		}
		if p.ID == settings.ActiveSubscriptionID {
			subscriptionUserinfo = cloneUserinfo(subscriptions[i].Userinfo)
			subscriptionPace = pace
		}
	}
	if settings.ActiveSubscriptionID == "" {
		subscriptionUserinfo, subscriptionPace = s.userinfoCache.snapshot(settings.SubscriptionURL)
	}
	testEpoch, routeEpoch, batchID := s.tests.snapshot()
	logLines, logCount, dropped := s.logs.snapshot(DiagnosticSnapshotLogLimit, false)
	return AppSnapshot{
		Status:               status,
		NodeListUnavailable:  nodeListUnavailable,
		CurrentNode:          currentNode,
		Nodes:                nodes,
		ChangeRevision:       changeRevision,
		TestEpoch:            testEpoch,
		RouteEpoch:           routeEpoch,
		DelayBatchID:         batchID,
		NodesRevision:        nodesRevision,
		NodeHealth:           nodeHealth,
		Strategies:           strategies,
		Mode:                 settings.Mode,
		Strategy:             activeStrategy,
		RuleProfile:          settings.RuleProfile,
		Features:             settings.FeatureSettings,
		Runtime:              rtStats,
		Network:              network,
		Traffic:              trafficStats,
		SubscriptionTraffic:  subscriptionTraffic,
		SubscriptionDiff:     subscriptionDiff,
		SubscriptionURL:      settings.SubscriptionURL,
		SubscriptionRevision: subRev,
		Subscriptions:        subscriptions,
		ActiveSubscriptionID: settings.ActiveSubscriptionID,
		SubscriptionUserinfo: subscriptionUserinfo,
		SubscriptionPace:     subscriptionPace,
		FavoriteNodes:        settings.FavoriteNodes,
		UserRules:            settings.UserRules,
		OpenAtLogin:          openAtLogin,
		Update:               update,
		Diagnostics: AppDiagnostics{
			RecordingUntil:  s.recording.until.Load(),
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
	s.stopNetworkWatch()
	s.cancelPendingOps()
}

func (s *Service) cancelPendingOps() {
	s.opsMu.Lock()
	if s.startCancel != nil {
		s.startCancel()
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
	s.tests.cancel(requestID)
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

func (s *Service) Execute(ctx context.Context, method string, args []json.RawMessage) (value any, retErr error) {
	ctx, finish := s.traceOperation(ctx, method)
	if finish != nil {
		defer func() { finish(retErr) }()
	}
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

	testRequest := func(idx int) *OperationRequest {
		if req := parseReq(idx); req != nil {
			return req
		}
		return &OperationRequest{RequestID: newUUID()}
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

	if recovering {
		switch method {
		case "stop", "getRepairProgress", "repair", "toggleFavoriteNode", "setOpenAtLogin", "getSnapshot", "getThroughput", "getProxyUsage", "getTrafficHistory", "getRuntimeLogs", "getKernelLogs", "setKernelLogLevel", "recordDiagnostics", "exportDiagnostics", "prepareSleep", "resumeNetwork", "cancelOperation", "cancelNodeTests", "cancelUpdate":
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
		result, err = s.ReadSnapshot(ctx)

	case "start", "stop", "updateSubscription":
		if method == "stop" {
			s.cancelAllOps()
		}
		opCtx, done := s.withOperation(ctx, parseReq(0))
		defer done()
		s.lifecycleMu.Lock()
		switch method {
		case "stop":
			err = s.stopByUserLocked(opCtx)
		case "start":
			err = s.startCandidateLocked(opCtx, startupSubscription, nil, true)
		case "updateSubscription":
			if err = opCtx.Err(); err == nil {
				if len(args) == 2 && stringArg(args[1]) == "start" && !s.isRunning() {
					err = s.startCandidateLocked(opCtx, refreshSubscription, nil, true)
				} else {
					err = s.refreshLoadedSubscriptionLocked(opCtx)
				}
			}
		}
		s.lifecycleMu.Unlock()
		if err == nil {
			result, err = s.ReadSnapshot(opCtx)
		}

	case "getRepairProgress":
		result = s.repairProgress()
	case "repair":
		req := parseReq(0)
		opCtx, done := s.withOperation(ctx, req)
		defer done()
		result, err = s.repair(opCtx, req)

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
		opCtx, done := s.withOperation(ctx, nil)
		defer done()
		result, err = s.saveSettings(opCtx, AppSettingsInput{Strategy: &strat}, "")

	case "setMode":
		if len(args) < 1 {
			return nil, errors.New("缺少模式参数")
		}
		var mode string
		if err = json.Unmarshal(args[0], &mode); err != nil {
			return nil, errors.New("模式参数无效")
		}
		opCtx, done := s.withOperation(ctx, nil)
		defer done()
		result, err = s.saveSettings(opCtx, AppSettingsInput{Mode: &mode}, "")

	case "getTestSession":
		if len(args) != 1 {
			return nil, errWindowArgs
		}
		return s.testSession(stringArg(args[0])), nil

	case "testNode":
		var name string
		if len(args) == 0 || json.Unmarshal(args[0], &name) != nil || strings.TrimSpace(name) == "" {
			return nil, errors.New("节点名称无效")
		}
		req := testRequest(1)
		taskCtx, finish, e := s.tests.start(ctx, "delays", name, req)
		if e != nil {
			return nil, e
		}
		defer finish()
		return s.testNode(taskCtx, name, req)

	case "testAllNodes":
		req := testRequest(0)
		var targets []string
		if len(args) > 1 && (json.Unmarshal(args[1], &targets) != nil || len(targets) == 0) {
			return nil, errWindowArgs
		}
		taskCtx, finish, e := s.tests.start(ctx, "delays", "", req, targets...)
		if e != nil {
			return nil, e
		}
		s.notifyDesktop()
		err = s.runNodeTests(taskCtx, req, targets...)
		finish()
		s.notifyDesktop()
		if err != nil && !errors.Is(err, context.Canceled) {
			return nil, err
		}
		result, err = s.ReadSnapshot(ctx)

	case "cancelNodeTests":
		s.opsMu.Lock()
		var cancelBatch func()
		if batch := s.nodeTests[""]; batch != nil {
			cancelBatch = batch.cancel
		}
		s.opsMu.Unlock()
		if cancelBatch != nil {
			cancelBatch()
		}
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
		req := testRequest(2)
		taskCtx, finish, e := s.tests.start(ctx, "bandwidth", name, req)
		if e != nil {
			return nil, e
		}
		defer finish()
		opCtx, done := s.withOperation(taskCtx, req)
		defer done()
		if !s.isRunning() {
			return NodeBandwidthResult{NodeName: name, Error: "先启动代理"}, nil
		}
		reading := s.mihomo.TestNodeBandwidth(opCtx, name, duration)
		s.tests.save(opCtx, req, reading)
		if reading.Error == "" && reading.NodeName != "" && reading.NodeName != "DIRECT" {
			s.rememberMeasurements(opCtx, nil, &reading)
		}
		result = reading

	case "testConnectivity", "testAllConnectivity":
		key, reqIndex := "", 0
		if method == "testConnectivity" {
			reqIndex = 1
			if len(args) > 0 {
				key = stringArg(args[0])
			}
		}
		req := testRequest(reqIndex)
		taskCtx, finish, e := s.tests.start(ctx, "sites", key, req)
		if e != nil {
			return nil, e
		}
		defer finish()
		opCtx, done := s.withOperation(taskCtx, req)
		defer done()
		if method == "testAllConnectivity" {
			result, err = s.connectivityBatch(opCtx, req)
		} else {
			result, err = s.testConnectivity(opCtx, key)
			if err == nil {
				s.tests.save(opCtx, req, result)
			}
		}

	case "closeConnections":
		if s.isRunning() {
			err = s.mihomo.CloseConnections(ctx)
		}
		if err == nil {
			result, err = s.ReadSnapshot(ctx)
		}

	case "getProxyUsage":
		if validateWindowArgs(method, args) != nil {
			return nil, errWindowArgs
		}
		var q UsageQuery
		if json.Unmarshal(args[0], &q) != nil {
			return nil, errWindowArgs
		}
		id := ""
		if q.Scope == "current" {
			id = s.settings.usageOwner()
			if id == "" {
				return nil, errors.New("未选择订阅")
			}
		}
		report, e := s.proxyUsage.query(ctx, q, id, time.Now())
		if e != nil {
			return nil, e
		}
		if s.opts.ApplicationIcon != nil {
			for i := range min(48, len(report.Apps)) {
				if ctx.Err() != nil {
					return nil, ctx.Err()
				}
				report.Apps[i].Icon = s.opts.ApplicationIcon(report.Apps[i].Label)
			}
		}
		return report, nil
	case "getTrafficHistory":
		if len(args) != 1 {
			return nil, errWindowArgs
		}
		switch stringArg(args[0]) {
		case "all":
			return s.traffic.history(time.Now(), ""), nil
		case "current":
			id := s.settings.usageOwner()
			if id == "" {
				return nil, errors.New("未选择订阅")
			}
			return s.traffic.history(time.Now(), id), nil
		default:
			return nil, errWindowArgs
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

	case "getRuleDomain":
		if len(args) != 1 {
			return nil, errWindowArgs
		}
		host := strings.ToLower(stringArg(args[0]))
		if !isValidRuleDomain(host) {
			return "", nil
		}
		root, _ := publicsuffix.EffectiveTLDPlusOne(host)
		return root, nil
	case "getConnections":
		var cursor string
		if len(args) == 1 {
			cursor = stringArg(args[0])
		}
		preview := cursor == "preview"
		if preview {
			cursor = ""
		}
		readCtx, cancel := context.WithTimeout(ctx, 3200*time.Millisecond)
		defer cancel()
		var frame ConnectionsSnapshot
		frame, err = s.mihomo.connectionFrame(readCtx, preview, cursor)
		if err == nil && !preview && s.opts.ApplicationIcon != nil {
			// Return each thumbnail at most once, even in a large connection table.
			icons := make(map[string]string)
			for i := range frame.Connections {
				name := frame.Connections[i].Process
				if name == "" {
					continue
				}
				if _, ok := icons[name]; ok {
					continue
				}
				if len(icons) >= 24 || readCtx.Err() != nil {
					break
				}
				icons[name] = s.opts.ApplicationIcon(name)
			}
			frame.AppIcons = icons
		}
		result = frame

	case "closeConnection":
		var id string
		if len(args) != 1 || json.Unmarshal(args[0], &id) != nil {
			return nil, errors.New("连接标识无效")
		}
		id = strings.TrimSpace(id)
		if !connectionIDPattern.MatchString(id) || id == "." || id == ".." {
			return nil, errors.New("连接标识无效")
		}
		if !s.isRunning() {
			result = false
		} else {
			err = s.mihomo.CloseConnection(ctx, id)
			if errors.Is(err, controllerStatus(http.StatusNotFound)) {
				result, err = false, nil
			} else if err == nil {
				result = true
			}
		}

	case "toggleFavoriteNode":
		var name string
		if len(args) != 1 || json.Unmarshal(args[0], &name) != nil {
			return nil, errors.New("节点名称无效")
		}
		opCtx, done := s.withOperation(ctx, nil)
		defer done()
		result, err = s.toggleFavoriteNode(opCtx, name)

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

	case "selectSubscriptionProfile", "restoreSubscription", "deleteSubscriptionProfile":
		var id string
		if len(args) < 1 || len(args) > 2 || (method == "deleteSubscriptionProfile" && len(args) != 1) || json.Unmarshal(args[0], &id) != nil {
			return nil, errors.New("订阅标识无效")
		}
		opCtx, done := s.withOperation(ctx, parseReq(1))
		defer done()
		switch method {
		case "selectSubscriptionProfile":
			result, err = s.selectSubscriptionProfile(opCtx, id)
		case "restoreSubscription":
			result, err = s.restoreSubscription(opCtx, id)
		default:
			result, err = s.deleteSubscriptionProfile(opCtx, id)
		}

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

	case "restoreBackup":
		if len(args) != 1 {
			return nil, errWindowArgs
		}
		result, err = s.restoreBackup(ctx, stringArg(args[0]))
	case "getRuntimeLogs":
		result = s.logs.journal.list()
	case "recordDiagnostics":
		if len(args) != 1 || !oneOf(string(args[0]), "true", "false") {
			return nil, errWindowArgs
		}
		result, err = s.captureDiagnostics(ctx, string(args[0]) == "true")
	case "getKernelLogs":
		var afterSeq uint64
		if len(args) == 1 && len(args[0]) > 0 && string(args[0]) != "null" {
			if err = json.Unmarshal(args[0], &afterSeq); err != nil {
				return nil, errors.New("日志序号无效")
			}
		}
		result = s.kernelLogs.Snapshot(afterSeq)

	case "setKernelLogLevel":
		var level string
		if len(args) != 1 || json.Unmarshal(args[0], &level) != nil {
			return nil, errors.New("日志级别无效")
		}
		result, err = s.changeLogLevel(ctx, level)
	case "testRuleMatch":
		if len(args) != 1 {
			return nil, errors.New("缺少规则测试参数")
		}
		var in RuleMatchInput
		if err = json.Unmarshal(args[0], &in); err != nil {
			return nil, errors.New("规则测试参数无效")
		}
		opCtx, done := s.withOperation(ctx, nil)
		defer done()
		result, err = s.testRuleMatch(opCtx, in)

	case "setOpenAtLogin":
		if len(args) != 1 || (string(args[0]) != "true" && string(args[0]) != "false") {
			return nil, errors.New("开机自启动参数无效")
		}
		result, err = s.setOpenAtLogin(ctx, string(args[0]) == "true")

	case "cancelOperation":
		var id string
		if len(args) > 0 {
			_ = json.Unmarshal(args[0], &id)
		}
		result = s.CancelOperation(id)

	case "exportDiagnostics":
		includeConnections := len(args) == 1 && stringArg(args[0]) == "connections"
		status, lastErr, _, _ := s.snapshotStatus()
		var features *FeatureSettings
		settings, readErr := s.settings.Read()
		if readErr == nil {
			features = &settings.FeatureSettings
		}
		logs, count, dropped := s.logs.report(includeConnections)
		text := BuildDiagnosticReport(DiagnosticReportInput{
			IncludeConnections: includeConnections,
			ExportedAt:         time.Now(),
			AppVersion:         s.opts.AppVersion,
			BuildChannel:       "standard",
			Status:             status,
			Platform:           s.platform.PlatformName(),
			Architecture:       runtime.GOARCH,
			OSRelease:          s.platform.OSRelease(),
			Features:           features,
			Mode:               settings.Mode,
			Strategy:           settings.Strategy,
			Ports:              s.mihomo.Ports(),
			LastError:          lastErr,
			Logs:               logs,
			LogCapacity:        s.logs.Capacity(),
			DroppedLogCount:    dropped,
		})
		result = DiagnosticExportPayload{Text: text + s.diagnosticDetails(ctx, features, includeConnections), Count: count}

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
	if strings.TrimSpace(name) == "" {
		return AppSnapshot{}, errors.New("节点名称无效")
	}
	s.prefsMu.Lock()
	if s.closing.Load() {
		s.prefsMu.Unlock()
		return AppSnapshot{}, errors.New("应用正在退出")
	}
	st, err := s.settings.Read()
	if err != nil {
		s.prefsMu.Unlock()
		return AppSnapshot{}, err
	}
	if st.AutoFavoritesOnly {
		// Removing the active favorite can change the route. Serialize this
		// with starts and policy changes, keeping pure preferences independent.
		s.prefsMu.Unlock()
		s.lifecycleMu.Lock()
		defer s.lifecycleMu.Unlock()
		s.prefsMu.Lock()
		before := st
		st, err = s.settings.Read()
		if err == nil && (s.closing.Load() || subscriptionChanged(before, st)) {
			err = context.Canceled
		}
		if err != nil {
			s.prefsMu.Unlock()
			return AppSnapshot{}, err
		}
	}
	next := cloneSettings(st)
	idx := slices.Index(next.FavoriteNodes, name)
	if idx >= 0 {
		next.FavoriteNodes = append(next.FavoriteNodes[:idx], next.FavoriteNodes[idx+1:]...)
	} else {
		if len(next.FavoriteNodes) >= maxFavoriteNodes {
			s.prefsMu.Unlock()
			return AppSnapshot{}, errors.New("收藏节点数量已达上限")
		}
		next.FavoriteNodes = append(next.FavoriteNodes, name)
	}
	if next.automaticFavorites() && s.isRunning() {
		s.prefsMu.Unlock()
		if err := s.checkMutation(); err != nil {
			return AppSnapshot{}, err
		}
		s.cancelAutomatic()
		if len(next.FavoriteNodes) == 0 {
			return AppSnapshot{}, errNoFavorite
		}
		if !slices.Contains(next.FavoriteNodes, next.SelectedNode) {
			next.SelectedNode = ""
		}
		err = s.replaceFavoritePolicyLocked(ctx, st, next, func(leaf string) error {
			_, updated, err := s.commitLocalSettings(func(current AppSettings) (AppSettings, error) {
				current.FavoriteNodes = next.FavoriteNodes
				current.SelectedNode = leaf
				return current, ctx.Err()
			}, nil)
			if err == nil {
				next = updated
			}
			return err
		})
		if err == nil {
			s.clearNetworkOverview()
		}
	} else {
		err = s.settings.save(next)
		s.prefsMu.Unlock()
	}
	if err != nil {
		return AppSnapshot{}, err
	}
	s.mihomo.bumpNodeRevision()
	s.notifyDesktop()
	s.notifySettingsChanged(next)
	return s.ReadSnapshot(ctx)
}

func (s *Service) setOpenAtLogin(ctx context.Context, enabled bool) (AppSnapshot, error) {
	s.prefsMu.Lock()
	if s.closing.Load() {
		s.prefsMu.Unlock()
		return AppSnapshot{}, errors.New("应用正在退出")
	}
	if s.opts.SetOpenAtLogin == nil {
		s.prefsMu.Unlock()
		return AppSnapshot{}, errors.New("当前环境不支持开机自启动设置")
	}
	if err := s.opts.SetOpenAtLogin(enabled); err != nil {
		s.prefsMu.Unlock()
		return AppSnapshot{}, err
	}
	s.notifyDesktop()
	s.prefsMu.Unlock()
	return s.ReadSnapshot(ctx)
}

func (s *Service) selectNode(ctx context.Context, name string) (AppSnapshot, error) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	s.cancelAutomatic()
	if !s.isRunning() {
		return s.preselectNode(ctx, name)
	}
	settings, err := s.settings.Read()
	if err != nil {
		return AppSnapshot{}, err
	}
	groups, _, err := s.switchNodeLocked(ctx, &settings, name, "manual", "")
	if err != nil {
		return AppSnapshot{}, err
	}
	s.notifySettingsChanged(settings)
	return s.readSnapshot(ctx, groups)
}

func (s *Service) saveSettings(ctx context.Context, in AppSettingsInput, intent string) (AppSnapshot, error) {
	return s.applySettingsMutation(ctx, in, intent, false)
}

func (s *Service) resetSettings(ctx context.Context) (AppSnapshot, error) {
	return s.applySettingsMutation(ctx, AppSettingsInput{}, "", true)
}

type settingsDiff struct {
	source          bool
	subURLInput     bool
	tunnel          bool
	rules           bool
	adBlock         bool
	networkCore     bool
	proxy           bool
	lan             bool
	port            bool
	mode            bool
	selection       bool
	favoritePolicy  bool
	aiRoute         bool
	refreshInterval bool
	desktopUI       bool
}

// Subscription fetches release lifecycleMu. Compute all mutation flags once
// per plan from the latest effective settings.
func compareSettings(before, after *AppSettings, subURLInput bool) settingsDiff {
	return settingsDiff{
		source:      subscriptionChanged(*before, *after),
		subURLInput: subURLInput,
		tunnel:      before.TUNEnabled != after.TUNEnabled,
		rules:       before.RuleProfile != after.RuleProfile,
		adBlock:     before.AdBlockEnabled != after.AdBlockEnabled && (before.RuleProfile == "ruleset" || after.RuleProfile == "ruleset"),
		networkCore: before.DNSEnhanced != after.DNSEnhanced ||
			before.DNSSystemFallback != after.DNSSystemFallback ||
			before.SnifferEnabled != after.SnifferEnabled ||
			before.IPv6Enabled != after.IPv6Enabled,
		proxy:     before.SystemProxyEnabled != after.SystemProxyEnabled,
		lan:       before.AllowLan != after.AllowLan,
		port:      before.CustomMixedPort != after.CustomMixedPort,
		mode:      before.Mode != after.Mode,
		aiRoute:   before.AIExit != after.AIExit || before.AINode != after.AINode,
		selection: before.Strategy != after.Strategy || before.SelectedNode != after.SelectedNode,
		favoritePolicy: before.automaticFavorites() != after.automaticFavorites() ||
			after.automaticFavorites() && !slices.Equal(before.FavoriteNodes, after.FavoriteNodes) ||
			before.AutoFavoritesOnly && !after.AutoFavoritesOnly,
		refreshInterval: before.SubscriptionRefreshIntervalHours != after.SubscriptionRefreshIntervalHours,
		desktopUI: before.MenuBarDisplay != after.MenuBarDisplay ||
			before.ThemePreference != after.ThemePreference ||
			before.CloseBehavior != after.CloseBehavior ||
			before.DesktopPetEnabled != after.DesktopPetEnabled,
	}
}

func (d settingsDiff) needsReload() bool {
	return d.source || d.rules || d.adBlock || d.networkCore || d.tunnel || d.lan || d.favoritePolicy
}

func (d settingsDiff) networkChanged() bool {
	return d.needsReload() || d.port || d.proxy || d.mode || d.selection || d.aiRoute
}

func (d settingsDiff) shouldNotifyDesktop() bool {
	return d.desktopUI || d.lan || d.port || d.proxy || d.aiRoute || d.adBlock || d.networkCore
}

func (d settingsDiff) shouldCancelSubscription() bool {
	return d.subURLInput || d.needsReload() || d.port
}

type settingsAction uint8

const (
	settingsActionCommitOnly settingsAction = iota
	settingsActionEasyStart
	settingsActionStopNoSource
	settingsActionRestartPort
	settingsActionReload
	settingsActionHotUpdate
)

type settingsPlan struct {
	prev       AppSettings
	next       AppSettings
	diff       settingsDiff
	action     settingsAction
	wasRunning bool
	source     subscriptionSource
}

func buildSettingsPlan(prev, next AppSettings, in AppSettingsInput, intent string, wasRunning bool, activePort int) settingsPlan {
	diff := compareSettings(&prev, &next, in.SubscriptionURL != nil)
	if diff.port && wasRunning && activePort > 0 && (next.CustomMixedPort == activePort || next.CustomMixedPort == 0) {
		diff.port = false
		diff.desktopUI = true
	}
	source := currentSubscription
	if diff.source && next.ManualNodeLinks() == "" {
		source = refreshSubscription
	}
	action := settingsActionCommitOnly
	switch {
	case wasRunning && !next.HasActiveSource():
		action = settingsActionStopNoSource
	case wasRunning && diff.port:
		action = settingsActionRestartPort
	case wasRunning && diff.needsReload():
		action = settingsActionReload
	case wasRunning:
		action = settingsActionHotUpdate
	case intent == "easy-start":
		action = settingsActionEasyStart
	}
	return settingsPlan{
		prev:       prev,
		next:       next,
		diff:       diff,
		action:     action,
		wasRunning: wasRunning,
		source:     source,
	}
}

func isPureLocalPreferenceInput(in AppSettingsInput, intent string) bool {
	if intent == "easy-start" {
		return false
	}
	return in.SubscriptionURL == nil &&
		in.AIExit == nil && in.AINode == nil && in.AutoRegion == nil && in.AutoFailover == nil && in.AutoFavoritesOnly == nil &&
		in.Mode == nil &&
		in.Strategy == nil &&
		!in.SelectedNode.Set &&
		in.RuleProfile == nil &&
		in.SystemProxyEnabled == nil &&
		in.AdBlockEnabled == nil &&
		in.DNSEnhanced == nil &&
		in.DNSSystemFallback == nil &&
		in.SnifferEnabled == nil &&
		in.IPv6Enabled == nil &&
		in.TUNEnabled == nil &&
		in.AllowLan == nil &&
		in.CustomMixedPort == nil
}

type rollbackStack struct {
	steps []func(context.Context) error
}

func (r *rollbackStack) push(fn func(context.Context) error) {
	r.steps = append(r.steps, fn)
}

func (r *rollbackStack) revert(cause error, timeout time.Duration) error {
	if len(r.steps) == 0 {
		return cause
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return errors.Join(cause, r.run(ctx))
}

func (r *rollbackStack) run(ctx context.Context) error {
	var err error
	for i := len(r.steps) - 1; i >= 0; i-- {
		err = errors.Join(err, r.steps[i](ctx))
	}
	return err
}

func (s *Service) changeProxyLocked(ctx context.Context, enable bool, undo *rollbackStack) error {
	if enable {
		if err := s.enableSystemProxy(ctx, s.mihomo.Ports().MixedPort, true); err != nil {
			return err
		}
		undo.push(s.disableSystemProxy)
		return nil
	}
	owned := s.verifyOwnedProxy(ctx) == nil
	if err := s.disableSystemProxy(ctx); err != nil {
		return err
	}
	if owned {
		undo.push(func(context.Context) error { return s.restorePreviousProxy() })
	} else {
		undo.push(func(context.Context) error {
			s.requireRecovery()
			return errors.New("系统代理归属已变化，已保留当前设置")
		})
	}
	return nil
}

func (s *Service) publishSettings(next AppSettings, diff settingsDiff) {
	if diff.shouldNotifyDesktop() {
		s.notifyDesktop()
	}
	s.notifySettingsChanged(next)
}

func (s *Service) applyPureLocalPreferences(ctx context.Context, in AppSettingsInput) (AppSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return AppSnapshot{}, err
	}
	_, _, err := s.commitLocalSettings(func(prev AppSettings) (AppSettings, error) {
		if err := s.checkMutation(); err != nil {
			return prev, err
		}
		next, err := applySettings(prev, in)
		if err != nil {
			return prev, err
		}
		return next, ctx.Err()
	}, func(prev, next AppSettings) {
		s.applyDelayTestConfigIfChanged(prev, next)
		diff := compareSettings(&prev, &next, false)
		if diff.refreshInterval {
			s.signalScheduleReset()
		}
		s.publishSettings(next, diff)
	})
	if err != nil {
		return AppSnapshot{}, err
	}
	return s.ReadSnapshot(ctx)
}

func (s *Service) applySettingsMutation(ctx context.Context, in AppSettingsInput, intent string, reset bool) (AppSnapshot, error) {
	if !reset && isPureLocalPreferenceInput(in, intent) {
		return s.applyPureLocalPreferences(ctx, in)
	}

	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if err := ctx.Err(); err != nil {
		return AppSnapshot{}, err
	}
	s.cancelAutomatic()

	if err := s.checkMutation(); err != nil {
		return AppSnapshot{}, err
	}
	if intent == "easy-start" {
		// Older compact windows sent their default route along with the address.
		in.Mode, in.Strategy, in.SelectedNode = nil, nil, NullableString{}
	}
	effectiveInput := in
	if reset {
		effectiveInput = resetPreferenceInput()
	}

	var plan settingsPlan
	recomputePlan := func() error {
		before, err := s.settings.Read()
		if err != nil {
			return err
		}
		after, err := applySettings(before, effectiveInput)
		if err != nil {
			return err
		}
		plan = buildSettingsPlan(before, after, in, intent, s.isRunning(), s.mihomo.Ports().MixedPort)
		return ctx.Err()
	}
	if err := recomputePlan(); err != nil {
		return AppSnapshot{}, err
	}
	if intent == "easy-start" && !plan.next.HasActiveSource() {
		return AppSnapshot{}, errors.New("请先配置订阅地址")
	}
	if plan.next.CustomMixedPort > 0 && (!plan.wasRunning && (plan.diff.port || plan.diff.lan || intent == "easy-start") || plan.wasRunning && plan.diff.port && plan.next.CustomMixedPort != s.mihomo.Ports().MixedPort) {
		if err := checkMixedPortAvailable(plan.next.CustomMixedPort, plan.next.AllowLan); err != nil {
			return AppSnapshot{}, err
		}
	}

	var response *subscriptionResponse
	var err error
	if plan.wasRunning && !plan.diff.port && plan.diff.source && plan.next.ManualNodeLinks() == "" && plan.next.LocalYAMLID() == "" && plan.next.SubscriptionURL != "" {
		first, address := plan.prev.EffectiveSourceFingerprint(), plan.next.SubscriptionURL
		response, err = s.fetchSubscriptionLocked(ctx, address, plan.next.ActiveAllowLocal())
		if err != nil {
			return AppSnapshot{}, err
		}
		if !s.isRunning() || s.closing.Load() {
			return AppSnapshot{}, context.Canceled
		}
		if err = recomputePlan(); err != nil {
			return AppSnapshot{}, err
		}
		if plan.prev.EffectiveSourceFingerprint() != first || plan.next.SubscriptionURL != address {
			return AppSnapshot{}, context.Canceled
		}
		s.cancelAutomatic()
	}
	if response == nil && plan.diff.shouldCancelSubscription() {
		s.cancelSubscriptionLocked()
	}

	commit := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		_, updated, err := s.commitLocalSettings(
			func(cur AppSettings) (AppSettings, error) {
				if plan.next.automaticFavorites() && !slices.Equal(cur.FavoriteNodes, plan.prev.FavoriteNodes) {
					return AppSettings{}, context.Canceled
				}
				return applySettings(cur, effectiveInput)
			},
			s.applyDelayTestConfigIfChanged,
		)
		if err == nil {
			plan.next = updated
		}
		return err
	}

	if err = s.executeSettingsPlanLocked(ctx, &plan, response, commit); err != nil {
		return AppSnapshot{}, err
	}
	if !plan.diff.port && plan.prev.CustomMixedPort != plan.next.CustomMixedPort {
		if plan.next.CustomMixedPort == 0 {
			s.mihomo.rememberAutoPort(plan.prev.CustomMixedPort)
		}
		s.stateMu.Lock()
		s.portChange = nil
		s.stateMu.Unlock()
	}

	if plan.diff.source || plan.diff.subURLInput {
		s.finishProfileEdit(plan.prev, plan.next, plan.diff.source)
	}
	if !plan.diff.source && plan.diff.refreshInterval {
		s.triggerScheduleResetLocked()
	}
	if plan.wasRunning && plan.diff.networkChanged() {
		if !plan.diff.source && plan.action != settingsActionHotUpdate {
			s.invalidateNetwork(plan.diff.networkCore || plan.diff.tunnel || plan.diff.lan)
		}
		s.signalUpdateReady()
	}
	s.publishSettings(plan.next, plan.diff)
	return s.ReadSnapshot(ctx)
}

func (s *Service) executeSettingsPlanLocked(ctx context.Context, plan *settingsPlan, response *subscriptionResponse, commit func() error) error {
	switch plan.action {
	case settingsActionStopNoSource:
		err := s.stopLocked(ctx)
		if err == nil {
			err = commit()
		}
		if err != nil && !s.isRunning() && ctx.Err() == nil && s.checkMutation() == nil {
			err = errors.Join(err, s.startLocked(ctx))
		}
		return err

	case settingsActionRestartPort:
		if plan.prev.SystemProxyEnabled && plan.next.SystemProxyEnabled {
			if err := s.verifyOwnedProxy(ctx); err != nil {
				return err
			}
		}
		err := s.stopLocked(ctx)
		if err == nil {
			if plan.prev.SystemProxyEnabled {
				if ctx, err = s.guardProxy(ctx); err != nil {
					return err
				}
			}
			err = s.startCandidateWithCommitLocked(ctx, plan.source, &plan.next, commit, true)
		}
		if err != nil && !s.isRunning() && ctx.Err() == nil && s.checkMutation() == nil {
			rollbackCtx, done := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			defer done()
			err = errors.Join(err, s.startFromLocked(rollbackCtx, currentSubscription))
		}
		return err

	case settingsActionReload:
		var change *routeSwitch
		if plan.diff.favoritePolicy && !plan.diff.source && plan.next.CloseConnectionsOnNodeSwitch {
			// Reload already samples the old selector before its first PUT.
			// Reuse that read to freeze affected IDs under lifecycleMu.
			before := s.mihomo.beforeReload
			change, s.mihomo.beforeReload = s.beforeSwitch(ctx, "", true)
			defer func() { s.mihomo.beforeReload = before }()
		}
		if plan.diff.tunnel {
			var err error
			if plan.next.TUNEnabled {
				err = s.opts.TunnelCall(ctx, "authorize", TunnelTarget{})
			} else {
				err = s.changeTunnel(ctx, false)
			}
			if err != nil {
				return err
			}
		}
		err := s.reloadSubscription(ctx, plan.next, plan.source, func() error {
			var undo rollbackStack
			if plan.diff.tunnel && plan.next.TUNEnabled {
				if e := s.changeTunnel(ctx, true); e != nil {
					return e
				}
				undo.push(func(rbCtx context.Context) error { return s.changeTunnel(rbCtx, false) })
			}
			if plan.diff.proxy {
				if e := s.changeProxyLocked(ctx, plan.next.SystemProxyEnabled, &undo); e != nil {
					return errors.Join(e, undo.run(context.Background()))
				}
			}
			if e := commit(); e != nil {
				return errors.Join(e, undo.run(context.Background()))
			}
			return nil
		}, response)
		if err == nil {
			if change != nil && change.before != nil {
				if groups, e := s.mihomo.readGroups(ctx); e == nil {
					s.finishSwitchConnections(ctx, change, groups, false)
				} else {
					s.recordBackgroundLog("核实新线路", e)
				}
			}
			s.recordAcceptedSubscriptionMetadata(plan.next)
		} else if plan.diff.tunnel && !plan.next.TUNEnabled && s.isRunning() {
			err = errors.Join(err, s.restoreTunnelAfterReload(ctx))
		}
		return err

	case settingsActionHotUpdate:
		if plan.diff.selection || plan.diff.mode || plan.diff.aiRoute {
			s.mihomo.beginSwitch(false)
			defer s.mihomo.endSwitch()
		}
		var change *routeSwitch
		var undo rollbackStack
		var err error
		if plan.diff.mode {
			undo.push(func(rbCtx context.Context) error { return s.mihomo.SetMode(rbCtx, plan.prev.Mode) })
			err = s.mihomo.SetMode(ctx, plan.next.Mode)
		}
		if err == nil && plan.diff.selection {
			target := StrategyTargets[plan.next.Strategy]
			if plan.next.Strategy == "manual" {
				target = plan.next.SelectedNode
			}
			var sample selectionSample
			change, sample = s.beforeSwitch(ctx, target, plan.next.CloseConnectionsOnNodeSwitch)
			_, err = s.mihomo.applySelection(ctx, plan.next, sample, &undo)
		}
		if err == nil && plan.diff.aiRoute {
			err = s.changeAIExitLocked(ctx, plan.next, &undo)
		}
		if err == nil && plan.diff.proxy {
			err = s.changeProxyLocked(ctx, plan.next.SystemProxyEnabled, &undo)
		}
		if err == nil {
			err = commit()
		}
		if err != nil {
			return undo.revert(err, 5*time.Second)
		}
		if plan.diff.selection {
			s.finishSwitch(ctx, change, nil, "", true, false, plan.next)
		} else if plan.diff.networkChanged() {
			s.clearNetworkOverview()
		}
		return nil

	case settingsActionEasyStart:
		return s.startCandidateWithCommitLocked(ctx, startupSubscription, &plan.next, commit, true)

	default:
		return commit()
	}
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
	s.cancelPendingOps()
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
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
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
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
