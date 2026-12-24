package biz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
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
	DeviceKey            func() string
	ResourcesDir         string
	MihomoSHA256         string
	DataDir              string
	AppVersion           string
	Update               func() AppUpdateSnapshot
	OnSnapshot           func(AppSnapshot)
	OnConnectivity       func(context.Context, ConnectivityProgress)
	OnNodeTests          func(context.Context, NodeTestProgress)
	GetOpenAtLogin       func() bool
	SetOpenAtLogin       func(bool) error
	OnSettingsChanged    func(AppSettings)
	Endpoint             string
	TunnelCall           TunnelFunc
	Platform             PlatformAdapter
	DeferSettingsUpgrade bool
}

type Service struct {
	opts           Options
	platform       PlatformAdapter
	proxyRec       string
	resumeFile     string
	restartPending bool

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

	opMu                sync.Mutex // serializes lifecycle, settings, switch & wake mutations
	stateMu             sync.Mutex
	status              string // "stopped" | "running" | "failed"
	recoveryNeeded      bool
	tunnelActive        bool
	systemProxyActive   bool
	installing          bool
	resumeOnFailure     bool
	closing             atomic.Bool
	lastError           string
	errorCount          int
	subRevision         int
	sleeping            bool
	lastRuntime     RuntimeStats
	lastRuntimeAt   time.Time
	lastTunHealthAt time.Time
	lastNetwork     NetworkOverview
	userinfoCache   *subscriptionUserinfoStore

	opsMu       sync.Mutex
	startCancel context.CancelFunc
	optInCancel context.CancelFunc // cancels only an unpublished session transition
	activeOps   map[string]*context.CancelFunc
	nodeTestMu  sync.Mutex
	nodeCancel  *context.CancelFunc

	subscriptionCancel *context.CancelFunc // only while fetching outside opMu
	autoCancel         *context.CancelFunc // guarded by opMu
	selectionNoticeID  int
	watchStop          context.CancelFunc // protected by opsMu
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
	settingsStore := NewSettingsStore(opts.DataDir)
	if opts.DeferSettingsUpgrade {
		settingsStore.SetDeferUpgrade(true)
	}
	s := &Service{
		opts:       opts,
		platform:   platform,
		proxyRec:   filepath.Join(opts.DataDir, "proxy-ownership.plist"),
		resumeFile: filepath.Join(opts.DataDir, "resume-update.json"),
		settings:   settingsStore,
		traffic:    &TrafficStore{filePath: filepath.Join(opts.DataDir, "local-usage.json"), localOnly: true},
		health:        NewNodeHealthStore(opts.DataDir),
		userinfoCache: newSubscriptionUserinfoStore(opts.DataDir),
		logs:          NewDiagnosticLogBuffer(),
		status:     "stopped",
		activeOps:  map[string]*context.CancelFunc{},
		changes:    make(chan struct{}, 1),
		samples:    make(chan RuntimeStats, 1),
		schedStop:  make(chan struct{}),
		schedReset: make(chan struct{}, 1),
	}
	record, resumeErr := s.readRestartRecord()
	s.restartPending = record != nil || resumeErr != nil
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
	if st, err := s.settings.Read(); err == nil {
		s.mihomo.ConfigureDelayTest(st.DelayTestTarget, st.DelayTestTimeoutMs)
	}
	s.tracker = NewTrafficTracker(s.recordTraffic, s.mihomo, func(line string) { s.logs.Append(line) })
	s.tracker.onSample = s.publishSample

	s.loadCloudPreference()
	go s.runSubscriptionScheduler()

	return s, nil
}

// ConfirmInstallation persists any deferred settings schema upgrade once the
// replacement build has mounted and confirmed installation.
func (s *Service) ConfirmInstallation() error {
	if s == nil || s.settings == nil {
		return nil
	}
	return s.settings.ConfirmUpgrade()
}

type restartRecord struct {
	Version     string `json:"version"`
	Previous    string `json:"previous"`
	Repair      bool   `json:"repair"`
	StayStopped bool   `json:"stayStopped"`
}

func (s *Service) readRestartRecord() (*restartRecord, error) {
	raw, err := regularFile(s.resumeFile, 4096)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r restartRecord
	if json.Unmarshal(raw, &r) != nil || r.Version == "" || r.Version != s.opts.AppVersion && r.Previous != s.opts.AppVersion {
		return nil, nil
	}
	return &r, nil
}

// An unsuccessful replacement must leave the resume record for the previous
// build. Run only after the desktop has acknowledged a usable main window.
func (s *Service) ResumeAfterRestart(ctx context.Context) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.closing.Load() {
		return nil
	}
	r, err := s.readRestartRecord()
	if err != nil || r == nil {
		return err
	}
	if err = os.Remove(s.resumeFile); err != nil {
		return err
	}
	if r.StayStopped || s.isRunning() {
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

func (s *Service) CurrentSettings() (AppSettings, error) {
	st, err := s.settings.Read()
	if err != nil {
		return AppSettings{}, err
	}
	return withCloudConfig(st, s.cloud.Load().active()), nil
}

func (s *Service) notifySettingsChanged(st AppSettings) {
	if s.opts.OnSettingsChanged != nil {
		s.opts.OnSettingsChanged(cloneSettings(st))
	}
}

func (s *Service) recordAcceptedSubscriptionMetadata(effective AppSettings) {
	meta := s.mihomo.consumeAcceptedMeta()
	if meta == nil || meta.sourceKey == "" {
		return
	}
	if err := s.userinfoCache.Set(meta.sourceKey, meta.userinfo); err != nil {
		s.logs.Append("套餐信息暂未保存，将重试")
	}
	if remote := strings.TrimSpace(effective.RemoteSubscriptionURL); remote != "" && meta.sourceKey == remote {
		return
	}
	st, err := s.settings.Read()
	if err != nil {
		return
	}
	changed := false
	for i := range st.Subscriptions {
		p := st.Subscriptions[i]
		matched := (p.Kind == "manual" && "manual:"+p.ID == meta.sourceKey) ||
			(p.Kind == "url" && p.URL == meta.sourceKey)
		if !matched {
			continue
		}
		if meta.userinfo != nil && !userinfoEqual(st.Subscriptions[i].Userinfo, meta.userinfo) {
			st.Subscriptions[i].Userinfo = cloneUserinfo(meta.userinfo)
			changed = true
		}
		if meta.nodeCount > 0 && st.Subscriptions[i].NodeCount != meta.nodeCount {
			st.Subscriptions[i].NodeCount = meta.nodeCount
			changed = true
		}
		if meta.fetched || st.Subscriptions[i].UpdatedAt == "" {
			ts := formatISOMillis(meta.at)
			if st.Subscriptions[i].UpdatedAt != ts {
				st.Subscriptions[i].UpdatedAt = ts
				changed = true
			}
		}
	}
	if changed && s.settings.save(st) != nil {
		s.logs.Append("订阅信息暂未保存")
	}
}

func (s *Service) reconcileUserinfoCacheLocked(local AppSettings, cloudSnap ActiveRemoteConfigSnapshot) {
	sources := make([]string, 0, len(local.Subscriptions)+2)
	for _, p := range local.Subscriptions {
		if p.Kind == "url" && strings.TrimSpace(p.URL) != "" {
			sources = append(sources, p.URL)
		}
	}
	if u := strings.TrimSpace(local.LocalSubscriptionURL); u != "" {
		sources = append(sources, u)
	}
	if cloudSnap.Config != nil {
		if u := strings.TrimSpace(cloudSnap.Config.SubscriptionURL); u != "" {
			sources = append(sources, u)
		}
	}
	if s.userinfoCache.RetainOnly(sources...) != nil {
		s.logs.Append("套餐缓存暂未清理，将重试")
	}
}

func (s *Service) switchCloseTargets(groups map[string]mihomoProxyItem, prevNode string) []string {
	targets := []string{
		SelectorName,
		"GLOBAL",
		StrategyTargets["auto"],
		legacyAutoTarget,
		StrategyTargets["fallback"],
		StrategyTargets["load-balance"],
	}
	if len(groups) > 0 {
		if root, _, ok := findSelector(groups); ok && root != "" {
			targets = append(targets, root)
		}
	}
	if prev := strings.TrimSpace(prevNode); prev != "" && !strings.EqualFold(prev, "DIRECT") && !builtInProxyNames[prev] {
		targets = append(targets, prev)
	}
	return dedupeStrings(targets)
}

func sameNetworkOverview(a, b NetworkOverview) bool {
	return a.PublicIP == b.PublicIP &&
		a.Region == b.Region &&
		a.Colo == b.Colo &&
		a.DNSMode == b.DNSMode &&
		a.DNSEndpoint == b.DNSEndpoint &&
		a.MixedPort == b.MixedPort &&
		slices.Equal(a.LANAddresses, b.LANAddresses)
}

func (s *Service) rememberConnectivity(result ConnectivityResult) bool {
	next, ok := networkOverviewFrom(result)
	if !ok {
		return false
	}
	s.stateMu.Lock()
	changed := !sameNetworkOverview(s.lastNetwork, next)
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
		err = errors.New("流量记录暂未保存")
	}
	if s.userinfoCache.Flush() != nil {
		err = errors.Join(err, errors.New("套餐信息暂未保存"))
	}
	return err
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
	if err == nil && repair {
		if writeJSONAtomic(s.resumeFile, restartRecord{Version: s.opts.AppVersion, Repair: true, StayStopped: !resume}) != nil {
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

func (s *Service) systemProxyEnabled() bool {
	st, err := s.settings.Read()
	if err != nil {
		return true
	}
	return st.SystemProxyEnabled
}

func (s *Service) hasProxyOwnershipRecord() bool {
	_, err := os.Lstat(s.proxyRec)
	return !errors.Is(err, os.ErrNotExist)
}

func (s *Service) enableSystemProxy(ctx context.Context, port int, interactive bool) error {
	enable := s.platform.EnableSystemProxy
	if p, ok := s.platform.(interface {
		resumeSystemProxy(context.Context, string, int) error
	}); ok && !interactive {
		enable = p.resumeSystemProxy
	}
	if err := enable(ctx, s.proxyRec, port); err != nil {
		if !s.hasProxyOwnershipRecord() {
			return err
		}
		restore, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		return errors.Join(err, s.disableSystemProxy(restore))
	}
	s.stateMu.Lock()
	s.systemProxyActive = true
	s.stateMu.Unlock()
	return nil
}

func (s *Service) restorePreviousProxy() error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	err := s.enableSystemProxy(ctx, s.mihomo.Ports().MixedPort, false)
	if err != nil {
		s.requireRecovery()
	}
	return err
}

func (s *Service) requireRecovery() {
	s.stateMu.Lock()
	s.recoveryNeeded = true
	s.stateMu.Unlock()
	s.notifyDesktop()
}

func (s *Service) disableSystemProxy(ctx context.Context) error {
	if err := s.platform.RestoreSystemProxy(ctx, s.proxyRec); err != nil {
		s.requireRecovery()
		return err
	}
	s.stateMu.Lock()
	s.systemProxyActive = false
	s.stateMu.Unlock()
	return nil
}

func (s *Service) restoreNetwork(ctx context.Context) error {
	return s.restoreNetworkState(ctx, true)
}

func (s *Service) restoreSessionNetwork(ctx context.Context) error {
	return s.restoreNetworkState(ctx, false)
}

func (s *Service) restoreNetworkState(ctx context.Context, forceProxyRestore bool) error {
	s.stateMu.Lock()
	active := s.tunnelActive
	proxyActive := s.systemProxyActive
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
	var proxyErr error
	if forceProxyRestore || proxyActive || s.hasProxyOwnershipRecord() {
		proxyErr = s.platform.RestoreSystemProxy(ctx, s.proxyRec)
		if proxyErr == nil {
			s.stateMu.Lock()
			s.systemProxyActive = false
			s.stateMu.Unlock()
		}
	}
	return errors.Join(tunnelErr, proxyErr)
}

// AutoConnect runs once per ordinary launch. Repair and update own their restart decision.
func (s *Service) AutoConnect(ctx context.Context) error {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.restartPending || s.closing.Load() || s.isRunning() {
		return nil
	}
	st, err := s.CurrentSettings()
	if err != nil || !st.AutoConnectOnLaunch || !st.HasActiveSource() {
		return err
	}
	err = s.startLocked(ctx)
	if err != nil && !errors.Is(err, context.Canceled) {
		s.recordError(err)
		s.notifyDesktop()
	}
	return err
}

func (s *Service) startLocked(ctx context.Context) error {
	return s.startFromLocked(ctx, startupSubscription)
}

func (s *Service) startFromLocked(ctx context.Context, source subscriptionSource) error {
	return s.startCandidateLocked(ctx, source, nil, false)
}

// Commit the draft only after the listener, tunnel and system proxy accept it.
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
		return errors.New("请先重试恢复系统网络")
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
		if err := s.startTunnel(ctx, interactive); err != nil {
			return errors.Join(err, s.stopLocked(context.Background()))
		}
	}
	if err = ctx.Err(); err != nil {
		return errors.Join(err, s.stopLocked(context.Background()))
	}
	if settings.SystemProxyEnabled {
		if err = s.enableSystemProxy(ctx, ports.MixedPort, interactive); err == nil {
			err = ctx.Err()
		}
	} else if s.hasProxyOwnershipRecord() {
		if err = s.disableSystemProxy(ctx); err == nil {
			err = ctx.Err()
		}
	} else {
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
	s.recordAcceptedSubscriptionMetadata(settings)
	if draft != nil {
		s.notifySettingsChanged(*draft)
	}
	s.startNetworkWatch()
	s.tracker.Start()
	if source == refreshSubscription {
		s.bumpSubscriptionRevision()
	} else {
		s.triggerScheduleReset()
	}
	return nil
}

func (s *Service) startTunnel(ctx context.Context, interactive bool) error {
	if !interactive && s.platform.PlatformName() == "win32" {
		return s.applyTunnel(ctx, "resume", true)
	}
	return s.changeTunnel(ctx, true)
}

func (s *Service) changeTunnel(ctx context.Context, enable bool) error {
	op := "stop"
	if enable {
		op = "start"
	}
	return s.applyTunnel(ctx, op, enable)
}

func (s *Service) applyTunnel(ctx context.Context, op string, enable bool) error {
	if err := s.opts.TunnelCall(ctx, op, s.mihomo.tunnelTarget()); err != nil {
		return err
	}
	s.stateMu.Lock()
	s.tunnelActive = enable
	s.lastTunHealthAt = time.Time{}
	s.stateMu.Unlock()
	return nil
}

func (s *Service) stopLocked(ctx context.Context) error {
	s.cancelAutomaticLocked()
	defer s.notifyDesktop()
	if err := s.restoreSessionNetwork(ctx); err != nil {
		s.stateMu.Lock()
		s.recoveryNeeded = true
		s.stateMu.Unlock()
		return err
	}
	s.stopNetworkWatch()
	s.tracker.CancelInFlight()
	if s.mihomo.IsRunning() {
		if err := s.tracker.finalSample(); err != nil {
			s.recordError(errors.New("停止前未能读取最后一段流量，本次统计可能不完整"))
		}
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
		s.lastTunHealthAt = time.Time{}
		s.lastNetwork = NetworkOverview{}
	}
	s.stateMu.Unlock()
	s.triggerScheduleReset()
	return err
}
