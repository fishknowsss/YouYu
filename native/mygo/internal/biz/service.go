package biz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// TunnelTarget is produced by the managed, authenticated core, never by a
// renderer or an imported profile.
type TunnelTarget struct {
	ProcessID uint32
	MixedPort int
	DNSPort   int
}
type TunnelFunc func(context.Context, string, TunnelTarget) error

type Options struct {
	DeviceKey      func() string
	ResourcesDir   string
	MihomoSHA256   string
	DataDir        string
	AppVersion     string
	Update         func() AppUpdateSnapshot
	OnSnapshot     func(AppSnapshot)
	OnConnectivity func(context.Context, ConnectivityProgress)
	OnNodeTests    func(context.Context, NodeTestProgress)
	Endpoint       string
	TunnelCall     TunnelFunc
	Platform       PlatformAdapter
}

type Service struct {
	opts       Options
	platform   PlatformAdapter
	proxyRec   string
	resumeFile string

	settings *SettingsStore
	traffic  *TrafficStore
	cloud    atomic.Pointer[cloudSession]
	// A failed local write must never resurrect a revoked cloud session.
	optOutPending  bool          // guarded by opMu
	unsavedAccount *TrafficStore // local retry only, guarded by opMu
	health         *NodeHealthStore
	logs           *DiagnosticLogBuffer
	mihomo         *MihomoProcess
	tracker        *TrafficTracker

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
	lastRuntime     RuntimeStats
	lastRuntimeAt   time.Time
	lastNetwork     NetworkOverview

	opsMu       sync.Mutex
	startCancel context.CancelFunc
	optInCancel context.CancelFunc // cancels only an unpublished session transition
	activeOps   map[string]*context.CancelFunc
	nodeTestMu  sync.Mutex
	nodeCancel  *context.CancelFunc

	subscriptionCancel *context.CancelFunc // only while fetching outside opMu
	autoCancel         *context.CancelFunc // guarded by opMu
	selectionNoticeID  int
	watchStop          context.CancelFunc // protected by opMu
	closeMu            sync.Mutex

	changes    chan struct{}
	samples    chan RuntimeStats
	lastNode   string // protected by stateMu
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
		opts.TunnelCall = func(context.Context, string, TunnelTarget) error { return errors.New("TUN 服务不可用") }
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
		activeOps:  map[string]*context.CancelFunc{},
		changes:    make(chan struct{}, 1),
		samples:    make(chan RuntimeStats, 1),
		schedStop:  make(chan struct{}),
		schedReset: make(chan struct{}, 1),
	}
	binary := "mihomo"
	if runtime.GOOS == "windows" {
		binary = "mihomo.exe"
		s.proxyRec = filepath.Join(opts.DataDir, "system-proxy-ownership.json")
	}
	// The previous process may have died with the OS still pointing at
	// its listener. Restore that endpoint before any unrelated data can
	// fail to load, including a large or damaged traffic ledger.
	recoveryErr := s.restoreNetwork(context.Background())
	if err := s.traffic.loadLocal(); err != nil {
		if recoveryErr != nil {
			return nil, fmt.Errorf("系统代理尚未恢复。%w", err)
		}
		return nil, err
	}
	if s.traffic.localRestored {
		s.logs.Append("已从备份恢复本机流量")
	}
	if recoveryErr != nil {
		s.recoveryNeeded = true
		s.recordError(recoveryErr)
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
	s.tracker.onSample = s.publishSample

	s.loadCloudPreference()
	go s.runSubscriptionScheduler()

	return s, nil
}

// An unsuccessful replacement must leave the resume record for the previous
// build. Run only after the desktop has acknowledged a usable main window.
func (s *Service) ResumeAfterRestart(ctx context.Context) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.closing.Load() {
		return nil
	}
	raw, err := regularFile(s.resumeFile, 4096)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	var r struct {
		Version  string `json:"version"`
		Previous string `json:"previous"`
		Repair   bool   `json:"repair"`
	}
	if json.Unmarshal(raw, &r) != nil || r.Version == "" || r.Version != s.opts.AppVersion && r.Previous != s.opts.AppVersion {
		return nil
	}
	if err = os.Remove(s.resumeFile); err != nil {
		return err
	}
	if s.isRunning() {
		return nil
	}
	defer s.notifyDesktop()
	st, err := s.settings.Read()
	if err == nil && st.TUNEnabled {
		err = errors.New("请手动连接，以确认 TUN 权限")
	}
	if err == nil {
		if r.Repair {
			err = s.startFromLocked(ctx, currentSubscription)
		} else {
			err = s.startLocked(ctx)
		}
	}
	if err != nil {
		s.recordError(err)
	}
	return err
}

// Collapse state changes while the desktop is busy. The native shell reads
// the current account when consuming the event, never a stale renderer payload.
func (s *Service) DesktopChanges() <-chan struct{} { return s.changes }
func (s *Service) Samples() <-chan RuntimeStats    { return s.samples }

// The tracker already reads counters and the active selector. Reuse that
// sample, dropping connection metadata before it can reach a window.
func (s *Service) publishSample(stats controllerStats, node string) {
	s.stateMu.Lock()
	s.lastRuntime = stats.RuntimeStats
	s.lastRuntimeAt = time.Now()
	changed := node != "" && node != s.lastNode
	if changed {
		s.lastNode = node
		s.lastNetwork = NetworkOverview{}
	}
	s.stateMu.Unlock()
	if changed {
		s.notifyDesktop()
	}
	if stats.FailedAt != 0 && stats.FailedGroup == releaseGroup {
		go s.recoverReleaseDial(stats, node)
	} else if stats.FailedAt != 0 && stats.failedRoute(node) {
		go s.recoverFailedRoute(node, stats.FailedAt)
	} else if x := stats.Release; x != nil && s.mihomo.slowRelease(*x, time.Now()) {
		go s.recoverRelease(*x, 0)
	}
	select {
	case s.samples <- stats.RuntimeStats:
	default:
	}
}

func networkOverviewFrom(result ConnectivityResult) (NetworkOverview, bool) {
	if result.Status != "available" || (len(result.Chains) > 0 && strings.EqualFold(strings.TrimSpace(result.Chains[0]), "DIRECT")) {
		return NetworkOverview{}, false
	}
	next := NetworkOverview{
		PublicIP: strings.TrimSpace(result.IP),
		Region:   strings.TrimSpace(result.Region),
		Colo:     strings.TrimSpace(result.Colo),
	}
	if next.PublicIP == "" && next.Region == "" {
		return NetworkOverview{}, false
	}
	return next, true
}

func (s *Service) clearNetworkOverview() {
	s.stateMu.Lock()
	s.lastNetwork = NetworkOverview{}
	s.stateMu.Unlock()
}

func (s *Service) rememberConnectivity(result ConnectivityResult) bool {
	next, ok := networkOverviewFrom(result)
	if !ok {
		return false
	}
	s.stateMu.Lock()
	changed := s.lastNetwork != next
	s.lastNetwork = next
	s.stateMu.Unlock()
	return changed
}

func (s *Service) Usage() (*TrafficIdentity, PersistentTrafficStats) {
	id, stats, _ := s.usage(s.cloud.Load(), true)
	return id, stats
}
func (s *Service) TodayUsage() (int64, int64) {
	_, stats, _ := s.usage(s.cloud.Load(), false)
	return stats.TodayUpload, stats.TodayDownload
}
func (s *Service) usage(c *cloudSession, includeNodes bool) (*TrafficIdentity, PersistentTrafficStats, *RegistrationDraft) {
	now := time.Now()
	var draft *RegistrationDraft
	if c != nil {
		if id, stats := c.account.snapshot(now, includeNodes); id != nil {
			if id.VerificationStatus != "pending" {
				return id, stats, nil
			}
			if includeNodes && id.Name != "" {
				draft = &RegistrationDraft{Name: id.Name, DeviceName: id.DeviceName}
			}
		}
	}
	_, local := s.traffic.snapshot(now, includeNodes)
	return nil, local, draft
}

func (s *Service) notifyDesktop() {
	select {
	case s.changes <- struct{}{}:
	default:
	}
}
func (s *Service) ActiveNotice() *UserNotice {
	if c := s.cloud.Load(); c != nil && c.ctx.Err() == nil && !s.closing.Load() {
		return c.remote.ActiveNotice(time.Now())
	}
	return nil
}

func (s *Service) flushTraffic() error {
	err := errors.Join(s.traffic.Flush(), s.saveOptOutLocked())
	if c := s.cloud.Load(); c != nil {
		err = errors.Join(err, c.account.Flush())
	}
	if err != nil {
		return errors.New("流量记录暂未保存")
	}
	return nil
}

func (s *Service) Close() error { return s.closeService(false) }

func (s *Service) closeService(repair bool) error {
	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	if s.closing.Swap(true) {
		return nil
	}
	s.cancelAllOps()
	s.opMu.Lock()
	defer s.opMu.Unlock()
	resume := repair && s.repairCanResume()
	err := s.stopLocked(context.Background())
	if err == nil {
		err = s.flushTraffic()
	}
	if err == nil && resume {
		if writeJSONAtomic(s.resumeFile, map[string]any{"version": s.opts.AppVersion, "repair": true}) != nil {
			err = errors.New("无法保存连接状态，已停止代理")
		}
	}
	if err != nil {
		s.closing.Store(false)
		s.recordError(err)
		return err
	}
	if platform, ok := s.platform.(interface{ closeProxySession() }); ok {
		platform.closeProxySession()
	}
	s.mihomo.releaseCore()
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

// MixedPort is used by the native tray. The controller port and credentials
// are deliberately absent from the renderer's snapshot.
func (s *Service) MixedPort() int {
	if !s.isRunning() {
		return 0
	}
	return s.mihomo.Ports().MixedPort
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
		tunnelErr = s.opts.TunnelCall(ctx, "stop", TunnelTarget{})
		if tunnelErr == nil {
			s.stateMu.Lock()
			s.tunnelActive = false
			s.stateMu.Unlock()
		}
	}
	return errors.Join(tunnelErr, s.platform.RestoreSystemProxy(ctx, s.proxyRec))
}

func (s *Service) startLocked(ctx context.Context) error {
	return s.startFromLocked(ctx, startupSubscription)
}

func (s *Service) startFromLocked(ctx context.Context, source subscriptionSource) error {
	return s.startCandidateLocked(ctx, source, nil, false)
}

// Easy start proposes a URL, mode and strategy together. Keep that draft out
// of both the settings cache and the profile until the listener, tunnel and
// system proxy have all accepted it.
func (s *Service) startCandidateLocked(ctx context.Context, source subscriptionSource, draft *AppSettings, interactive bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.opsMu.Lock()
	ctx, abort := context.WithCancel(ctx)
	s.startCancel = abort
	s.opsMu.Unlock()
	defer func() {
		abort()
		s.opsMu.Lock()
		s.startCancel = nil
		s.opsMu.Unlock()
	}()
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
	ctx, cancel := c.bind(ctx)
	defer cancel()
	remoteSnap := c.active()
	if remoteSnap.Binding != "" && !remoteSnap.Ready {
		if err := s.syncCloudLocked(ctx, c, cloudTransition); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errors.Join(errCloudNeedsChoice, err)
		}
		remoteSnap = c.active()
		if !remoteSnap.Ready {
			return errCloudNeedsChoice
		}
	}
	if s.isRunning() {
		return nil
	}
	// A rollback can put v1 back in control after the one-time import.
	// Check once per connection, never while browsing or changing nodes.
	if filepath.Base(s.opts.DataDir) == "v2" {
		old := filepath.Join(filepath.Dir(s.opts.DataDir), filepath.Base(s.proxyRec))
		if _, err := os.Lstat(old); !errors.Is(err, os.ErrNotExist) {
			return errLegacyProxy
		}
	}
	// Only an actual start invalidates the desktop. A node switch on an
	// already running core returns its own updated snapshot.
	defer s.notifyDesktop()
	var settings AppSettings
	if draft != nil {
		settings = *draft
	} else {
		current, err := s.settings.Read()
		if err != nil {
			return err
		}
		settings = current
	}
	settings = withCloudConfig(settings, remoteSnap)
	// Only a foreground connection may renew the boot-scoped Mac grant.
	// Repair, wake and update recovery must never display a password dialog.
	if interactive && settings.TUNEnabled && s.platform.PlatformName() == "darwin" {
		if err := s.opts.TunnelCall(ctx, "authorize", TunnelTarget{}); err != nil {
			return err
		}
	}
	ports, err := s.mihomo.start(ctx, settings, remoteSnap.Config, source)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return errors.Join(err, s.stopLocked(context.Background()))
	}
	if settings.TUNEnabled {
		if err := s.changeTunnel(ctx, true); err != nil {
			return errors.Join(err, s.stopLocked(context.Background()))
		}
	}
	if err = ctx.Err(); err != nil {
		return errors.Join(err, s.stopLocked(context.Background()))
	}
	enable := s.platform.EnableSystemProxy
	if p, ok := s.platform.(interface {
		resumeSystemProxy(context.Context, string, int) error
	}); ok && !interactive {
		enable = p.resumeSystemProxy
	}
	if err = enable(ctx, s.proxyRec, ports.MixedPort); err == nil {
		err = ctx.Err()
	}
	if err == nil && draft != nil {
		err = s.settings.save(*draft)
	}
	if err != nil {
		return errors.Join(err, s.stopLocked(context.Background()))
	}
	s.stateMu.Lock()
	s.status = "running"
	s.lastError = ""
	s.stateMu.Unlock()
	s.startNetworkWatch()
	s.tracker.Start()
	if source == refreshSubscription {
		s.bumpSubscriptionRevision()
	} else {
		s.triggerScheduleReset()
	}
	return nil
}

// Only an explicit start or settings change may ask for authorization.
func (s *Service) changeTunnel(ctx context.Context, enable bool) error {
	op := "stop"
	if enable {
		op = "start"
	}
	if err := s.opts.TunnelCall(ctx, op, s.mihomo.tunnelTarget()); err != nil {
		return err
	}
	s.stateMu.Lock()
	s.tunnelActive = enable
	s.stateMu.Unlock()
	return nil
}

func (s *Service) stopLocked(ctx context.Context) error {
	s.cancelAutomaticLocked()
	defer s.notifyDesktop()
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
	if err := s.flushTraffic(); err != nil {
		s.recordError(err)
	}
	err := s.mihomo.Stop()
	s.stateMu.Lock()
	s.recoveryNeeded = err != nil
	if err == nil {
		s.status = "stopped"
		s.lastRuntime = RuntimeStats{}
		s.lastRuntimeAt = time.Time{}
		s.lastNetwork = NetworkOverview{}
	}
	s.stateMu.Unlock()
	s.triggerScheduleReset()
	return err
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
	go s.watchNetwork(ctx)
}

// A macOS watcher may exit cleanly on a closed pipe. Windows can fail to
// register during interface changes. Keep the last observed route across
// registrations so the next initial sample can detect a switch in the gap.
func (s *Service) watchNetwork(ctx context.Context) {
	emit := s.networkEvents(ctx)
	delay := time.Second
	for ctx.Err() == nil {
		started := time.Now()
		err := s.platform.WatchNetwork(ctx, emit)
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) >= time.Minute {
			delay = time.Second
		}
		if delay == time.Second {
			if err == nil {
				err = errors.New("监听进程已退出")
			}
			s.recordBackgroundLog("监听网络变化", err)
		}
		// A healthy listener stays blocked in the OS with no retry timer.
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
			delay = min(delay*4, time.Minute)
		}
	}
}

// Each native watcher delivers its coalesced events in order.
func (s *Service) networkEvents(ctx context.Context) func(string) {
	applied, failure := "", ""
	pending := false
	return func(line string) {
		if line == "" || ctx.Err() != nil || line == applied && !pending {
			return
		}
		if isDisconnectedNetworkEvent(line) {
			pending = true
			return
		}
		if applied == "" && !pending {
			// The initial route belongs to the already running core.
			applied = line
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
			pending = true
			return
		}
		var err error
		if line == applied {
			// Reconnecting to the same route must not drop healthy streams.
			err = s.checkNetworkHealthLocked(ctx, true)
			s.notifyDesktop()
		} else {
			err = s.rebindLocked(ctx)
			if err == nil {
				s.logs.Append("网络已切换，代理与路由已恢复")
			} else {
				// A partial switch may have changed the tunnel interface.
				applied = ""
			}
		}
		// Never spin on a failure. The next independent OS notification
		// can retry, even if its signature is identical to the failed one.
		pending = err != nil
		if pending {
			failure = RedactDiagnosticText(err.Error())
			return
		}
		applied = line
		if failure != "" {
			s.stateMu.Lock()
			if s.lastError == failure {
				s.lastError = ""
			}
			s.stateMu.Unlock()
			failure = ""
			s.notifyDesktop()
		}
	}
}

func (s *Service) rebindProxy(ctx context.Context) error {
	if p, ok := s.platform.(interface {
		RebindSystemProxy(context.Context, string, int) error
	}); ok {
		return p.RebindSystemProxy(ctx, s.proxyRec, s.mihomo.Ports().MixedPort)
	}
	return nil
}

// Keep the active listener, proxy ownership and any authorized relay across
// a physical interface change. Do not prompt or redownload the subscription.
func (s *Service) rebindLocked(ctx context.Context) error {
	s.cancelAutomaticLocked()
	s.mihomo.resetNodes()
	s.clearNetworkOverview()
	defer s.notifyDesktop()
	settings, err := s.settings.Read()
	if err == nil && settings.TUNEnabled {
		snap := s.cloud.Load().active()
		target := withCloudConfig(settings, snap)
		if target.SubscriptionURL != s.mihomo.LoadedSubscriptionURL() {
			err = errors.New("订阅已变化，请先刷新")
		} else {
			err = s.mihomo.reload(ctx, target, snap.Config, currentSubscription, nil)
		}
	}
	if err == nil {
		err = s.rebindProxy(ctx)
	}
	if err != nil {
		s.recordError(err)
		return err
	}
	_ = s.mihomo.FlushDNSCache(ctx)
	_ = s.mihomo.CloseConnections(ctx)
	return nil
}

func (s *Service) stopNetworkWatch() {
	if s.watchStop != nil {
		s.watchStop()
		s.watchStop = nil
	}
}

func (s *Service) cancelSubscriptionLocked() {
	if cancel := s.subscriptionCancel; cancel != nil {
		s.subscriptionCancel = nil
		(*cancel)()
	}
}

func (s *Service) triggerScheduleReset() {
	s.cancelSubscriptionLocked()
	select {
	case s.schedReset <- struct{}{}:
	default:
	}
}

func (s *Service) canScheduleRefresh() bool {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.status == "running" && !s.sleeping && !s.installing && !s.closing.Load() && s.mihomo.IsRunning()
}

func (s *Service) refreshScheduled() {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	// The previous timer could have fired while the user was changing
	// the interval, disabling refresh or replacing the source.
	select {
	case <-s.schedReset:
		return
	default:
	}
	if s.subscriptionCancel != nil || !s.canScheduleRefresh() {
		return
	}
	ctx, cancel := s.withOperation(context.Background(), nil)
	defer cancel()
	err := s.refreshLoadedSubscriptionLocked(ctx)
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		return
	}
	if err != nil {
		s.recordError(err)
	}
	s.notifyDesktop()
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
			s.refreshScheduled()
		}
		if alarm != nil {
			alarm.Stop()
		}
		due = nil
		if s.canScheduleRefresh() {
			if st, err := s.settings.Read(); err == nil && st.SubscriptionRefreshIntervalHours > 0 {
				delay := s.mihomo.untilRefresh(st.SubscriptionRefreshIntervalHours)
				if alarm == nil {
					alarm = time.NewTimer(delay)
				} else {
					alarm.Reset(delay)
				}
				due = alarm.C
			}
		}
	}
}

// Fetch either an active source or a validated replacement without blocking
// local controls. Only the matching cache can supply a conditional request.
// A new fetch, stop or lifecycle change cancels this one before it can commit.
func (s *Service) fetchSubscriptionLocked(parent context.Context, address string) (*subscriptionResponse, error) {
	s.cancelSubscriptionLocked()
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	s.subscriptionCancel = &cancel
	receipt := s.mihomo.lastAcceptedConfig(nil, false)
	if receipt != nil && receipt.cachePath != filepath.Join(s.mihomo.workDir(), subscriptionCacheName(address)) {
		receipt = nil
	}
	s.opMu.Unlock()
	proxyURL := ""
	if reader, ok := s.platform.(systemProxyReader); ok {
		proxyURL, _ = reader.SystemProxyURL(ctx)
	}
	response, err := fetchSubscription(ctx, address, receipt, proxyURL)
	s.opMu.Lock()
	if s.subscriptionCancel == &cancel {
		s.subscriptionCancel = nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return response, err
}

func (s *Service) refreshLoadedSubscriptionLocked(ctx context.Context) error {
	settings, err := s.settings.Read()
	if err != nil {
		return err
	}
	c := s.cloud.Load()
	ctx, cancel := c.bind(ctx)
	defer cancel()
	snap := c.active()
	settings = withCloudConfig(settings, snap)
	var response *subscriptionResponse
	if s.isRunning() {
		address := s.mihomo.LoadedSubscriptionURL()
		if address == "" || settings.SubscriptionURL != address {
			return errors.New("订阅已变化，请先刷新")
		}
		response, err = s.fetchSubscriptionLocked(ctx, address)
		if err != nil {
			return err
		}
		if !s.isRunning() || s.cloud.Load() != c || s.closing.Load() {
			return context.Canceled
		}
		// The user can change mode, selection and other local preferences
		// while the GET is running. Render only from the current settings.
		settings, err = s.settings.Read()
		if err != nil {
			return err
		}
		snap = c.active()
		settings = withCloudConfig(settings, snap)
		if settings.SubscriptionURL != address {
			return context.Canceled
		}
	}
	if err = s.mihomo.reloadWithResponse(ctx, settings, snap.Config, refreshSubscription, nil, response); err != nil {
		return err
	}
	s.bumpSubscriptionRevision()
	return nil
}

func (s *Service) prepareSleep(ctx context.Context) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.stateMu.Lock()
	s.sleeping = true
	s.stateMu.Unlock()
	s.triggerScheduleReset()
	if s.isRunning() {
		if err := errors.Join(s.tracker.Flush(ctx), s.flushTraffic()); err != nil {
			s.recordError(errors.New("休眠前无法保存流量记录"))
			return
		}
		s.logs.Append("系统即将进入睡眠，已保存流量基线")
	}
}

// Re-check current ownership under the lifecycle lock. An old helper exiting
// after reconnect must not stop a replacement relay.
func (s *Service) OnTunnelExit() {
	if !s.closing.Load() {
		s.checkNetworkHealth(context.Background(), false)
	}
}

func (s *Service) checkNetworkHealth(ctx context.Context, afterWake bool) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.checkNetworkHealthLocked(ctx, afterWake)
}

func (s *Service) checkNetworkHealthLocked(ctx context.Context, afterWake bool) error {
	s.stateMu.Lock()
	installing := s.installing
	tunActive := s.tunnelActive
	sleeping := s.sleeping
	if afterWake {
		s.sleeping = false
	}
	s.stateMu.Unlock()
	if afterWake && sleeping {
		s.triggerScheduleReset()
	}
	if installing || sleeping && !afterWake || s.closing.Load() || !s.isRunning() {
		return nil
	}
	var err error
	if afterWake {
		s.cancelAutomaticLocked()
		s.mihomo.resetNodes()
		// Flushing the cache is itself a controller round trip. No need to
		// download every live connection just to check that the core answers.
		if err = s.mihomo.FlushDNSCache(ctx); err != nil {
			_, err = s.mihomo.readStats(ctx, false)
		}
	}
	if err == nil && tunActive {
		err = s.opts.TunnelCall(ctx, "status", s.mihomo.tunnelTarget())
		if err != nil && s.platform.PlatformName() == "darwin" && ctx.Err() == nil {
			// Restart only the previously authorized relay. "start" cannot
			// register a new service or request user authorization.
			err = s.changeTunnel(ctx, true)
			if err == nil {
				s.logs.Append("系统隧道已恢复")
			}
		}
	}
	if err != nil {
		s.recordError(err)
		// Do not silently replace ownership or request privileges on wake.
		if ctx.Err() == nil {
			if stopErr := s.stopLocked(context.Background()); stopErr != nil {
				s.recordError(stopErr)
			}
		}
		return err
	}
	if !afterWake {
		return nil
	}
	if tunActive {
		if prev := s.mihomo.LoadedInterface(); prev != "" {
			current, e := s.mihomo.ReadPhysicalUplink(ctx)
			if e != nil {
				s.recordError(e)
				return e
			}
			if current != prev {
				return s.rebindLocked(ctx)
			}
		}
	}
	if e := s.rebindProxy(ctx); e != nil {
		s.recordError(e)
		return e
	}
	return nil
}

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
		// A different config won the race. Re-read its settings and groups.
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
		// Native calls and scheduled work have no renderer request id, but
		// still participate in stop, quit and update cancellation.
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

// Dispatch serializes responses for clients using the JSON protocol.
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

// Execute keeps native results in Go. Only a reply crossing the WebView
// boundary needs encoding, never a tray action, power event or local export.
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
		// The nodes page explicitly offers to connect when stopped. Start
		// from the fresh response once. A plain refresh never takes ownership
		// of the system proxy, even if a concurrent stop wins.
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
		// Export is also offered when the first snapshot could not load.
		// Do not depend on the controller, cloud session or valid settings.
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
		// Keep mode, selected node and other edits made from the tray during
		// the GET. Only the original source can be replaced by this response.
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
		// Reverting to the original source or changing network policy must
		// also supersede a pending replacement, even without a new GET.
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
			// Do not leave an unprotected running connection after a failed
			// transition or silently ask the user for elevation again.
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
		// An explicit save must also work offline.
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
