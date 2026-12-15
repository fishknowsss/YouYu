package biz

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type TunnelFunc func(op string, port int) error

type Options struct {
	ResourcesDir string
	MihomoSHA256 string
	DataDir      string
	AppVersion   string
	Endpoint     string
	TunnelCall   TunnelFunc
	Platform     PlatformAdapter
}

type Service struct {
	opts       Options
	platform   PlatformAdapter
	proxyRec   string
	resumeFile string

	settings *SettingsStore
	traffic  *TrafficStore
	cloud    atomic.Pointer[cloudSession]
	health   *NodeHealthStore
	logs     *DiagnosticLogBuffer
	mihomo   *MihomoProcess
	tracker  *TrafficTracker

	opMu            sync.Mutex // serializes lifecycle, settings, switch & wake mutations
	stateMu         sync.Mutex
	status          string // "stopped" | "running" | "failed"
	recoveryNeeded  bool
	tunnelActive    bool
	installing      bool
	resumeOnFailure bool
	closing         atomic.Bool
	lastError       string
	errorCount      int
	subRevision     int
	sleeping        bool
	sleepStartedAt  time.Time

	opsMu      sync.Mutex
	activeOps  map[string]context.CancelFunc
	nodeTestMu sync.Mutex
	nodeCancel context.CancelFunc

	watchStop context.CancelFunc // protected by opMu
	closeMu   sync.Mutex

	schedStop  chan struct{}
	schedReset chan struct{}
}

func UpdateChannel() string {
	if runtime.GOOS == "windows" {
		return "windows-x64"
	}
	return "mac-arm64"
}

func NewService(opts Options) (*Service, error) {
	if err := os.MkdirAll(opts.DataDir, 0700); err != nil {
		return nil, err
	}
	if opts.TunnelCall == nil {
		opts.TunnelCall = func(string, int) error { return errors.New("TUN 服务不可用") }
	}
	platform := opts.Platform
	if platform == nil {
		platform = NewDefaultPlatformAdapter(opts.ResourcesDir)
	}
	s := &Service{
		opts:       opts,
		platform:   platform,
		proxyRec:   filepath.Join(opts.DataDir, "proxy-ownership.plist"),
		resumeFile: filepath.Join(opts.DataDir, "resume-update.json"),
		settings:   NewSettingsStore(opts.DataDir),
		traffic:    &TrafficStore{filePath: filepath.Join(opts.DataDir, "local-usage.json"), localOnly: true},
		health:     NewNodeHealthStore(opts.DataDir),
		logs:       NewDiagnosticLogBuffer(),
		status:     "stopped",
		activeOps:  map[string]context.CancelFunc{},
		schedStop:  make(chan struct{}),
		schedReset: make(chan struct{}, 1),
	}
	binary := "mihomo"
	if runtime.GOOS == "windows" {
		binary = "mihomo.exe"
	}
	if runtime.GOOS == "windows" {
		s.proxyRec = filepath.Join(opts.DataDir, "system-proxy-ownership.json")
	}
	s.mihomo = NewMihomoProcess(
		filepath.Join(opts.ResourcesDir, binary),
		opts.DataDir,
		platform,
		func(line string) { s.logs.Append(line) },
		func(reason string) {
			go func() {
				s.opMu.Lock()
				defer s.opMu.Unlock()
				// A stale exit notification must not stop a replacement core.
				if s.closing.Load() || s.mihomo.IsRunning() {
					return
				}
				s.stateMu.Lock()
				active := s.status == "running"
				s.stateMu.Unlock()
				if !active {
					return
				}
				s.recordError(errors.New("代理内核意外退出"))
				if err := s.stopLocked(context.Background()); err != nil {
					s.recordError(err)
				}
			}()
		},
	)
	s.mihomo.expectedHash = opts.MihomoSHA256
	s.tracker = NewTrafficTracker(s.recordTraffic, s.mihomo, func(line string) { s.logs.Append(line) })

	if err := s.restoreNetwork(context.Background()); err != nil {
		s.stateMu.Lock()
		s.recoveryNeeded = true
		s.stateMu.Unlock()
		s.recordError(err)
	}
	s.loadCloudPreference()
	go s.runSubscriptionScheduler()

	// Resume proxy after an automated app upgrade if requested.
	if raw, err := os.ReadFile(s.resumeFile); err == nil {
		_ = os.Remove(s.resumeFile)
		var resume struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(raw, &resume) == nil && resume.Version == opts.AppVersion {
			s.opMu.Lock()
			_ = s.startLocked(context.Background())
			s.opMu.Unlock()
		}
	}
	return s, nil
}

func (s *Service) Close() error {
	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	if s.closing.Swap(true) {
		return nil
	}
	s.cancelAllOps()
	s.opMu.Lock()
	defer s.opMu.Unlock()
	err := s.stopLocked(context.Background())
	if err == nil {
		err = s.traffic.Flush()
	}
	if err != nil {
		s.closing.Store(false)
		s.recordError(err)
		return err
	}
	close(s.schedStop)
	if c := s.cloud.Load(); c != nil {
		c.cancel()
	}
	return nil
}

func (s *Service) recordError(err error) string {
	if err == nil {
		return ""
	}
	msg := RedactDiagnosticText(err.Error())
	s.stateMu.Lock()
	s.lastError = msg
	s.errorCount++
	s.stateMu.Unlock()
	s.logs.Append(msg)
	return msg
}

// recordBackgroundLog appends a concise redacted entry for silent background tasks
// (wake config sync, pending traffic flush) without tripping s.lastError ("操作失败").
func (s *Service) recordBackgroundLog(task string, err error) {
	if err == nil {
		return
	}
	s.logs.Append(formatBackgroundNetworkError(task, err))
}

func (s *Service) clearLastError() {
	s.stateMu.Lock()
	s.lastError = ""
	s.stateMu.Unlock()
}

func (s *Service) isRunning() bool {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.status == "running" && s.mihomo.IsRunning()
}

func (s *Service) proxyURL() string {
	if !s.isRunning() {
		return ""
	}
	ports := s.mihomo.Ports()
	if ports.MixedPort <= 0 {
		return ""
	}
	return fmt.Sprintf("http://127.0.0.1:%d", ports.MixedPort)
}

func (s *Service) restoreNetwork(ctx context.Context) error {
	s.stateMu.Lock()
	active := s.tunnelActive
	s.stateMu.Unlock()
	var tunnelErr error
	if active {
		tunnelErr = s.opts.TunnelCall("stop", 0)
		if tunnelErr == nil {
			s.stateMu.Lock()
			s.tunnelActive = false
			s.stateMu.Unlock()
		}
	}
	return errors.Join(tunnelErr, s.platform.RestoreSystemProxy(ctx, s.proxyRec))
}

func (s *Service) startLocked(ctx context.Context) error {
	if s.closing.Load() {
		return errors.New("应用正在退出")
	}
	s.stateMu.Lock()
	installing := s.installing
	recNeeded := s.recoveryNeeded
	s.stateMu.Unlock()
	if installing {
		return errors.New("应用正在更新")
	}
	if recNeeded {
		if err := s.stopLocked(ctx); err != nil {
			return err
		}
	}
	c := s.cloud.Load()
	remoteSnap := c.active()
	if remoteSnap.Binding != "" && !remoteSnap.Ready {
		if _, _, err := c.remote.Sync(ctx, s.proxyURL()); err != nil {
			return err
		}
		remoteSnap = c.active()
		if !remoteSnap.Ready {
			return errors.New("请先同步云端配置")
		}
	}
	if s.isRunning() {
		return nil
	}
	settings, err := s.settings.Read()
	if err != nil {
		return err
	}
	settings = withCloudConfig(settings, remoteSnap)
	ports, err := s.mihomo.Start(ctx, settings, remoteSnap.Config)
	if err != nil {
		return err
	}
	if err := s.platform.EnableSystemProxy(ctx, s.proxyRec, ports.MixedPort); err != nil {
		return errors.Join(err, s.stopLocked(context.Background()))
	}
	if settings.TUNEnabled {
		if err := s.opts.TunnelCall("start", ports.MixedPort); err != nil {
			return errors.Join(err, s.stopLocked(context.Background()))
		}
		s.stateMu.Lock()
		s.tunnelActive = true
		s.stateMu.Unlock()
	}
	s.stateMu.Lock()
	s.status = "running"
	s.lastError = ""
	s.stateMu.Unlock()
	s.startNetworkWatch()
	s.tracker.Start()
	s.triggerScheduleReset()
	return nil
}

func (s *Service) stopLocked(ctx context.Context) error {
	if err := s.restoreNetwork(ctx); err != nil {
		s.stateMu.Lock()
		s.recoveryNeeded = true
		s.stateMu.Unlock()
		return err
	}
	s.stopNetworkWatch()
	if s.mihomo.IsRunning() {
		_ = s.tracker.Flush(ctx)
	}
	s.tracker.Stop()
	err := s.mihomo.Stop()
	s.stateMu.Lock()
	s.recoveryNeeded = err != nil
	if err == nil {
		s.status = "stopped"
	}
	s.stateMu.Unlock()
	s.triggerScheduleReset()
	return err
}

func (s *Service) restartLocked(ctx context.Context) error {
	if err := s.stopLocked(ctx); err != nil {
		return err
	}
	return s.startLocked(ctx)
}

func isDisconnectedNetworkEvent(line string) bool {
	if line == "[]" {
		return true
	}
	var obj struct {
		Services []string `json:"services"`
		Uplink   string   `json:"uplink"`
	}
	if json.Unmarshal([]byte(line), &obj) == nil && (obj.Services != nil || obj.Uplink != "") {
		return len(obj.Services) == 0 && strings.TrimSpace(obj.Uplink) == ""
	}
	return false
}

func (s *Service) startNetworkWatch() {
	if s.watchStop != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.watchStop = cancel
	go func() {
		last := ""
		emit := func(line string) {
			if line == "" || line == last || ctx.Err() != nil {
				return
			}
			initial := last == ""
			last = line
			if initial || isDisconnectedNetworkEvent(line) {
				return
			}
			s.opMu.Lock()
			defer s.opMu.Unlock()
			if ctx.Err() != nil || s.closing.Load() || !s.isRunning() {
				return
			}
			s.stateMu.Lock()
			skip := s.installing || s.sleeping || s.recoveryNeeded
			s.stateMu.Unlock()
			if skip {
				return
			}
			if err := s.restartLocked(context.Background()); err != nil {
				s.recordError(err)
				return
			}
			s.logs.Append("网络已切换，代理与路由已恢复")
		}
		if err := s.platform.WatchNetwork(ctx, emit); err != nil && ctx.Err() == nil {
			s.recordBackgroundLog("监听网络变化", err)
		}
	}()
}

func (s *Service) stopNetworkWatch() {
	if s.watchStop != nil {
		s.watchStop()
		s.watchStop = nil
	}
}

func (s *Service) triggerScheduleReset() {
	select {
	case s.schedReset <- struct{}{}:
	default:
	}
}

func (s *Service) runSubscriptionScheduler() {
	var alarm *time.Timer
	var due <-chan time.Time
	for {
		select {
		case <-s.schedStop:
			if alarm != nil {
				alarm.Stop()
			}
			return
		case <-s.schedReset:
		case <-due:
			s.opMu.Lock()
			if s.isRunning() && !s.closing.Load() {
				if err := s.refreshLoadedSubscriptionLocked(context.Background()); err != nil {
					s.recordError(err)
				}
			}
			s.opMu.Unlock()
		}
		if alarm != nil {
			alarm.Stop()
		}
		due = nil
		if s.isRunning() {
			if st, err := s.settings.Read(); err == nil && st.SubscriptionRefreshIntervalHours > 0 {
				alarm = time.NewTimer(time.Duration(st.SubscriptionRefreshIntervalHours) * time.Hour)
				due = alarm.C
			}
		}
	}
}

func (s *Service) refreshLoadedSubscriptionLocked(ctx context.Context) error {
	settings, err := s.settings.Read()
	if err != nil {
		return err
	}
	settings = withCloudConfig(settings, s.cloud.Load().active())
	if s.isRunning() && settings.SubscriptionURL != s.mihomo.LoadedSubscriptionURL() {
		if err := s.restartLocked(ctx); err != nil {
			return err
		}
	} else if s.isRunning() {
		if err := s.mihomo.UpdateProviders(ctx); err != nil {
			return err
		}
	}
	s.stateMu.Lock()
	s.subRevision++
	s.stateMu.Unlock()
	return nil
}

func (s *Service) prepareSleep(ctx context.Context) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.stateMu.Lock()
	s.sleeping = true
	s.sleepStartedAt = time.Now()
	s.stateMu.Unlock()
	if s.isRunning() {
		_ = s.tracker.Flush(ctx)
		_ = s.traffic.Flush()
		s.logs.Append("系统即将进入睡眠，已保存流量基线")
	}
}

func (s *Service) checkNetworkHealth(ctx context.Context, afterWake bool) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.stateMu.Lock()
	installing := s.installing
	tunActive := s.tunnelActive
	wasSleeping := s.sleeping
	s.sleeping = false
	s.stateMu.Unlock()
	if installing || !s.isRunning() {
		return
	}
	var err error
	if afterWake {
		_ = s.mihomo.FlushDNSCache(ctx)
		_, err = s.mihomo.GetRuntimeStats(ctx, false)
	}
	if err == nil && tunActive {
		err = s.opts.TunnelCall("status", 0)
	}
	if err == nil && tunActive && (afterWake || wasSleeping) {
		if prevIface := s.mihomo.LoadedInterface(); prevIface != "" {
			if curIface, uErr := s.mihomo.ReadPhysicalUplink(ctx); uErr != nil {
				err = uErr
			} else if curIface != prevIface {
				err = fmt.Errorf("睡眠唤醒后物理网卡已切换: %s -> %s", prevIface, curIface)
			}
		}
	}
	if err != nil {
		s.recordError(err)
		_ = s.tracker.Flush(ctx)
		if rErr := s.restartLocked(ctx); rErr != nil {
			s.recordError(rErr)
		} else if wasSleeping {
			s.logs.Append("深睡眠唤醒自愈完成")
		}
	}
}

func (s *Service) ReadSnapshot(ctx context.Context) (AppSnapshot, error) {
	settings, err := s.settings.Read()
	if err != nil {
		return AppSnapshot{}, err
	}
	s.stateMu.Lock()
	status := s.status
	if s.recoveryNeeded {
		status = "failed"
	}
	lastErr := s.lastError
	errCount := s.errorCount
	subRev := s.subRevision
	s.stateMu.Unlock()

	running := status == "running" && s.mihomo.IsRunning()
	var (
		nodes       []ProxyNode
		strategies  []StrategyGroup
		rtStats     RuntimeStats
		currentNode string
	)
	if running {
		nodes, err = s.mihomo.ListNodes(ctx)
		if err != nil {
			nodes = []ProxyNode{}
		}
		strategies, err = s.mihomo.ListStrategies(ctx)
		if err != nil {
			strategies = DefaultStrategies(settings.Strategy)
		}
		rtStats, err = s.mihomo.GetRuntimeStats(ctx, false)
		if err != nil {
			rtStats = RuntimeStats{}
		}
		currentNode, err = s.mihomo.GetCurrentNode(ctx)
		if err != nil {
			currentNode = StrategyTargets["auto"]
		}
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
	activeStrategy := settings.Strategy
	for _, st := range strategies {
		if st.Active {
			activeStrategy = st.Key
			break
		}
	}
	_, trafficStats := s.traffic.Snapshot(time.Now())
	var id *TrafficIdentity
	var notice *UserNotice
	c := s.cloud.Load()
	remoteSnap := c.active()
	if c != nil {
		if account, stats := c.account.Snapshot(time.Now()); account != nil && account.VerificationStatus != "pending" {
			id = account
			trafficStats = stats
		}
		notice = c.remote.ActiveNotice(time.Now())
	}
	settings = withCloudConfig(settings, remoteSnap)
	ruleProfile := settings.RuleProfile
	configSource := "local"
	var configUpdatedAt string
	if remoteSnap.Config != nil {

		if remoteSnap.Config.ConfigSource != "" {
			configSource = remoteSnap.Config.ConfigSource
		}
		configUpdatedAt = remoteSnap.Config.UpdatedAt
	}
	return AppSnapshot{
		Status:                status,
		CloudEnabled:          c != nil,
		CurrentNode:           currentNode,
		Nodes:                 nodes,
		NodeHealth:            s.health.Snapshot(currentNode, running),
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
		Traffic:               trafficStats,
		TrafficIdentity:       id,
		UserNotice:            notice,
		SubscriptionURL:       settings.SubscriptionURL,
		RemoteSubscriptionURL: settings.RemoteSubscriptionURL,
		SubscriptionRevision:  subRev,
		Update: AppUpdateSnapshot{
			CurrentVersion: s.opts.AppVersion,
			BuildChannel:   "standard",
			UpdateChannel:  UpdateChannel(),
			Status:         "idle",
		},
		Diagnostics: AppDiagnostics{
			LastError:       lastErr,
			ErrorCount:      errCount,
			Logs:            s.logs.GetLogs(DiagnosticSnapshotLogLimit),
			LogCount:        s.logs.Size(),
			LogCapacity:     s.logs.Capacity(),
			DroppedLogCount: s.logs.DroppedCount(),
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
		return ctx, cancel
	}
	s.opsMu.Lock()
	if prev, ok := s.activeOps[id]; ok {
		prev()
	}
	s.activeOps[id] = cancel
	s.opsMu.Unlock()
	return ctx, func() {
		cancel()
		s.opsMu.Lock()
		delete(s.activeOps, id)
		s.opsMu.Unlock()
	}
}

func (s *Service) cancelAllOps() {
	s.opsMu.Lock()
	for id, cancel := range s.activeOps {
		cancel()
		delete(s.activeOps, id)
	}
	s.opsMu.Unlock()
	s.nodeTestMu.Lock()
	if s.nodeCancel != nil {
		s.nodeCancel()
		s.nodeCancel = nil
	}
	s.nodeTestMu.Unlock()
}

func (s *Service) CancelOperation(requestID string) bool {
	s.opsMu.Lock()
	cancel, ok := s.activeOps[requestID]
	if ok {
		delete(s.activeOps, requestID)
	}
	s.opsMu.Unlock()
	if ok {
		cancel()
	}
	return ok
}

// Dispatch invokes any YouYuApi / internal product method using JSON args array.
func (s *Service) Dispatch(ctx context.Context, method string, rawArgs json.RawMessage) (json.RawMessage, error) {
	if s.closing.Load() {
		return nil, errors.New("应用正在退出")
	}
	var args []json.RawMessage
	if len(rawArgs) > 0 && string(rawArgs) != "null" {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return nil, errors.New("请求参数无效")
		}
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
		return json.RawMessage("null"), nil

	case "resumeNetwork":
		s.checkNetworkHealth(ctx, true)
		return json.RawMessage("null"), nil

	case "prepareUpdate":
		var ver string
		if len(args) > 0 {
			_ = json.Unmarshal(args[0], &ver)
		}
		err = s.prepareUpdate(ctx, ver)
		return json.RawMessage("null"), err

	case "cancelUpdate":
		err = s.cancelUpdate(ctx)
		return json.RawMessage("null"), err

	case "getSnapshot":
		s.stateMu.Lock()
		checkTun := s.tunnelActive && !s.installing
		s.stateMu.Unlock()
		if checkTun && s.isRunning() {
			s.checkNetworkHealth(ctx, false)
		}
		result, err = s.ReadSnapshot(ctx)

	case "start":
		opCtx, done := s.withOperation(ctx, parseReq(0))
		defer done()
		s.opMu.Lock()
		err = s.startLocked(opCtx)
		s.opMu.Unlock()
		if err == nil {
			result, err = s.ReadSnapshot(opCtx)
		}

	case "stop":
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
		s.opMu.Lock()
		wasRunning := s.isRunning()
		err = s.stopLocked(opCtx)
		if err == nil {
			_ = os.Remove(filepath.Join(s.opts.DataDir, "mihomo", "cache.db"))
			s.stateMu.Lock()
			s.recoveryNeeded = false
			s.lastError = ""
			s.stateMu.Unlock()
			if wasRunning {
				err = s.startLocked(opCtx)
			}
		}
		s.opMu.Unlock()
		if err == nil {
			result, err = s.ReadSnapshot(opCtx)
		}

	case "setCloudEnabled", "registerTrafficIdentity", "acknowledgeUserNotice", "wakeRemoteConfig", "syncRemoteConfig":
		if method == "syncRemoteConfig" {
			opCtx, done := s.withOperation(ctx, parseReq(0))
			defer done()
			ctx = opCtx
		}
		err = s.cloudAction(ctx, method, args)
		if method == "wakeRemoteConfig" {
			return json.RawMessage("null"), err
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
		s.opMu.Lock()
		err = s.startLocked(ctx)
		if err == nil {
			err = s.mihomo.SelectNode(ctx, name)
		}
		if err == nil {
			strat := "manual"
			_, err = s.settings.Update(AppSettingsInput{
				SelectedNode: NullableString{Set: true, Valid: true, Value: name},
				Strategy:     &strat,
			})
			_ = s.mihomo.CloseConnections(ctx)
			_ = s.mihomo.FlushDNSCache(ctx)
		}
		s.opMu.Unlock()
		if err == nil {
			result, err = s.ReadSnapshot(ctx)
		}

	case "selectBestAutoNode":
		opCtx, done := s.withOperation(ctx, parseReq(0))
		defer done()
		s.opMu.Lock()
		err = s.startLocked(opCtx)
		if err == nil {
			policy := ResolveNodeSelectionPolicy(s.cloud.Load().active().Config)
			var selected string
			selected, err = s.mihomo.SelectBestUsableNode(opCtx, policy)
			if err == nil {
				strat := "manual"
				_, err = s.settings.Update(AppSettingsInput{
					SelectedNode: NullableString{Set: true, Valid: true, Value: selected},
					Strategy:     &strat,
				})
			}
		}
		s.opMu.Unlock()
		if err == nil {
			result, err = s.ReadSnapshot(opCtx)
		}

	case "selectStrategy":
		if len(args) < 1 {
			return nil, errors.New("缺少策略名称")
		}
		var strat string
		if err = json.Unmarshal(args[0], &strat); err != nil {
			return nil, errors.New("策略名称无效")
		}
		s.opMu.Lock()
		_, err = s.settings.Update(AppSettingsInput{Strategy: &strat})
		if err == nil && s.isRunning() && strat != "manual" {
			err = s.mihomo.SelectStrategy(ctx, strat)
		}
		s.opMu.Unlock()
		if err == nil {
			result, err = s.ReadSnapshot(ctx)
		}

	case "setMode":
		if len(args) < 1 {
			return nil, errors.New("缺少模式参数")
		}
		var mode string
		if err = json.Unmarshal(args[0], &mode); err != nil {
			return nil, errors.New("模式参数无效")
		}
		s.opMu.Lock()
		_, err = s.settings.Update(AppSettingsInput{Mode: &mode})
		if err == nil && s.isRunning() {
			err = s.mihomo.SetMode(ctx, mode)
		}
		s.opMu.Unlock()
		if err == nil {
			result, err = s.ReadSnapshot(ctx)
		}

	case "testNode":
		var name string
		if len(args) > 0 {
			_ = json.Unmarshal(args[0], &name)
		}
		var d *int
		d, err = s.mihomo.TestNodeDelay(ctx, name, delayTestTimeoutMs)
		if err == nil {
			s.health.RecordDelay(name, d)
			result, err = s.ReadSnapshot(ctx)
		}

	case "testAllNodes":
		s.nodeTestMu.Lock()
		if s.nodeCancel != nil {
			s.nodeCancel()
		}
		tCtx, cancel := context.WithCancel(ctx)
		s.nodeCancel = cancel
		s.nodeTestMu.Unlock()
		err = s.mihomo.TestAllNodes(tCtx, nil, func(n ProxyNode) {
			s.health.RecordDelay(n.Name, n.Delay)
		})
		cancel()
		if err == nil || errors.Is(err, context.Canceled) {
			result, err = s.ReadSnapshot(ctx)
		}

	case "cancelNodeTests":
		s.nodeTestMu.Lock()
		if s.nodeCancel != nil {
			s.nodeCancel()
			s.nodeCancel = nil
		}
		s.nodeTestMu.Unlock()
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
		result, err = TestConnectivityService(opCtx, s.mihomo, key)

	case "testAllConnectivity":
		var all []ConnectivityResult
		all, err = TestAllConnectivity(ctx, s.mihomo)
		if err == nil {
			if cur, cErr := s.mihomo.GetCurrentNode(ctx); cErr == nil && cur != "" {
				s.health.SaveAvailability(cur, all)
			}
			result = all
		}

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
		err = s.refreshLoadedSubscriptionLocked(opCtx)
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
		snap, sErr := s.ReadSnapshot(ctx)
		if sErr != nil {
			return nil, sErr
		}
		text := BuildDiagnosticReport(DiagnosticReportInput{
			ExportedAt:      time.Now(),
			AppVersion:      s.opts.AppVersion,
			BuildChannel:    "standard",
			Status:          snap.Status,
			Platform:        s.platform.PlatformName(),
			Architecture:    runtime.GOARCH,
			OSRelease:       s.platform.OSRelease(),
			Features:        snap.Features,
			Ports:           s.mihomo.Ports(),
			LastError:       snap.Diagnostics.LastError,
			Logs:            s.logs.GetExportLogs(s.logs.Capacity()),
			LogCapacity:     s.logs.Capacity(),
			DroppedLogCount: s.logs.DroppedCount(),
		})
		result = DiagnosticExportPayload{Text: text, Count: s.logs.Size()}

	default:
		return nil, errors.New("此操作不可用")
	}

	if err != nil {
		s.recordError(err)
		return nil, err
	}
	encoded, mErr := json.Marshal(result)
	if mErr != nil {
		return nil, mErr
	}
	return encoded, nil
}

func (s *Service) saveSettings(ctx context.Context, in AppSettingsInput, intent string) (AppSnapshot, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()

	if in.RemoteSubscriptionURL.Set {
		return AppSnapshot{}, errors.New("请在云服务中同步订阅")
	}
	if in.TUNEnabled != nil && *in.TUNEnabled {
		if err := s.opts.TunnelCall("authorize", 0); err != nil {
			return AppSnapshot{}, err
		}
	}
	prev, err := s.settings.Read()
	if err != nil {
		return AppSnapshot{}, err
	}
	wasRunning := s.isRunning()

	c := s.cloud.Load()
	remoteSnap := c.active()
	prev = withCloudConfig(prev, remoteSnap)
	if remoteSnap.Binding != "" && (in.SubscriptionURL != nil || in.RuleProfile != nil) {
		if !remoteSnap.Ready || !remoteSnap.CanEditManagedConfig {
			return AppSnapshot{}, errors.New("云端配置只读")
		}
		if _, _, err := c.remote.UpdateUserConfig(ctx, in.SubscriptionURL, in.RuleProfile, s.proxyURL()); err != nil {
			return AppSnapshot{}, err
		}
		in.SubscriptionURL, in.RuleProfile = nil, nil
	}
	updated, err := s.settings.Update(in)
	if err != nil {
		return AppSnapshot{}, err
	}

	updated = withCloudConfig(updated, c.active())
	subChanged := prev.SubscriptionURL != updated.SubscriptionURL
	tunChanged := prev.TUNEnabled != updated.TUNEnabled
	ruleChanged := prev.RuleProfile != updated.RuleProfile
	needRestart := wasRunning && (subChanged || tunChanged || ruleChanged)

	if needRestart {
		if err := s.restartLocked(ctx); err != nil {
			if tunChanged {
				origTun := prev.TUNEnabled
				_, _ = s.settings.Update(AppSettingsInput{TUNEnabled: &origTun})
				if wasRunning && !s.isRunning() && ctx.Err() == nil {
					_ = s.startLocked(ctx)
				}
			}
			return AppSnapshot{}, err
		}
	} else if wasRunning && in.Mode != nil && *in.Mode != prev.Mode {
		if err := s.mihomo.SetMode(ctx, updated.Mode); err != nil {
			return AppSnapshot{}, err
		}
	} else if !wasRunning && intent == "easy-start" {
		if err := s.startLocked(ctx); err != nil {
			return AppSnapshot{}, err
		}
	}

	if subChanged {
		s.stateMu.Lock()
		s.subRevision++
		s.stateMu.Unlock()
	}
	s.triggerScheduleReset()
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
		s.stateMu.Unlock()
		return err
	}
	if wasRunning {
		if err := writeJSONAtomic(s.resumeFile, map[string]string{"version": targetVersion}); err != nil {
			s.stateMu.Lock()
			s.installing = false
			s.resumeOnFailure = false
			s.stateMu.Unlock()
			return errors.Join(errors.New("无法保存更新前的连接状态"), s.startLocked(ctx))
		}
	}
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

// ServeStdio exposes the Go native Service over stdin/stdout JSON-RPC lines,
// enabling black-box end-to-end testing (product/check.mjs) with zero Node.js.
func ServeStdio(opts Options, in io.Reader, out io.Writer) error {
	var writeMu sync.Mutex
	sendJSON := func(v any) {
		data, err := json.Marshal(v)
		if err != nil {
			return
		}
		writeMu.Lock()
		_, _ = out.Write(append(data, '\n'))
		writeMu.Unlock()
	}

	var nativeMu sync.Mutex
	var nativeSeq uint64
	nativePending := map[uint64]chan error{}
	opts.TunnelCall = func(op string, port int) error {
		nativeMu.Lock()
		nativeSeq++
		id := nativeSeq
		ch := make(chan error, 1)
		nativePending[id] = ch
		nativeMu.Unlock()
		sendJSON(map[string]any{"native": op, "nativeID": id, "port": port})
		return <-ch
	}

	svc, err := NewService(opts)
	if err != nil {
		return err
	}

	var wg sync.WaitGroup
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64*1024), 16<<20)
	for sc.Scan() {
		var msg struct {
			ID       uint64          `json:"id"`
			Method   string          `json:"method"`
			Args     json.RawMessage `json:"args"`
			NativeID uint64          `json:"nativeID"`
			Error    string          `json:"error"`
		}
		if err := json.Unmarshal(sc.Bytes(), &msg); err != nil {
			continue
		}
		if msg.NativeID != 0 {
			nativeMu.Lock()
			ch := nativePending[msg.NativeID]
			delete(nativePending, msg.NativeID)
			nativeMu.Unlock()
			if ch != nil {
				if msg.Error != "" {
					ch <- errors.New(msg.Error)
				} else {
					ch <- nil
				}
			}
			continue
		}
		wg.Add(1)
		go func(id uint64, method string, args json.RawMessage) {
			defer wg.Done()
			val, err := svc.Dispatch(context.Background(), method, args)
			if err != nil {
				sendJSON(map[string]any{"id": id, "error": RedactDiagnosticText(err.Error())})
				return
			}
			sendJSON(map[string]any{"id": id, "value": val})
		}(msg.ID, msg.Method, msg.Args)
	}
	nativeMu.Lock()
	for id, ch := range nativePending {
		ch <- errors.New("应用正在退出")
		delete(nativePending, id)
	}
	nativeMu.Unlock()
	wg.Wait()
	return svc.Close()
}
