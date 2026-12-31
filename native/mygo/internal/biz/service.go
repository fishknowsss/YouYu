package biz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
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
	ApplicationIcon      func(string) string
	ResourcesDir         string
	MihomoSHA256         string
	DataDir              string
	AppVersion           string
	Update               func() AppUpdateSnapshot
	OnSnapshot           func(AppSnapshot)
	OnUpdateReady        func()
	OnConnectivity       func(context.Context, ConnectivityProgress)
	OnNodeTests          func(context.Context, NodeTestProgress)
	GetOpenAtLogin       func() bool
	SetOpenAtLogin       func(bool) error
	OnSettingsChanged    func(AppSettings)
	TunnelCall           TunnelFunc
	Platform             PlatformAdapter
	ProbeExit            bool
	DeferSettingsUpgrade bool
}

type Service struct {
	repairTrace    string
	backup         backupSession
	opts           Options
	platform       PlatformAdapter
	proxyRec       string
	resumeFile     string
	restartPending bool

	history             historyStore
	settings            *SettingsStore
	traffic             *TrafficStore
	proxyUsage          *proxyLedger
	health              *NodeHealthStore
	recording           diagnosticSession
	logs                *DiagnosticLogBuffer
	kernelLogs          *KernelLogBuffer
	mihomo              *MihomoProcess
	tracker             *TrafficTracker
	tests               sessionTests
	pendingCloudMarker  bool
	pendingCloudCopied  bool
	cleanupAfterInstall bool

	lifecycleMu       sync.Mutex // serializes core, proxy, network, subscription, routing, repair, start/stop & reload
	prefsMu           sync.Mutex // serializes pure local preference writes; lock order: lifecycleMu -> prefsMu
	stateMu           sync.Mutex
	status            string // "stopped" | "running" | "failed"
	recoveryNeeded    bool
	tunnelActive      bool
	systemProxyActive bool
	installing        bool
	updateResume      *restartRecord // guarded by lifecycleMu
	discardRestart    bool           // retry journal removal under lifecycleMu
	stopRequested     atomic.Bool
	pendingStops      int // protected by stateMu while stop waits for lifecycleMu
	closing           atomic.Bool
	lastError         string
	errorCount        int
	networkFailure    int // error sequence awaiting a successful rebind, guarded by lifecycleMu
	repairState       RepairProgress
	repairActive      atomic.Bool
	subRevision       int
	sleeping          bool
	lastRuntime       RuntimeStats
	tunWatchStop      context.CancelFunc // lifecycleMu
	lastNetwork       NetworkOverview
	portChange        *PortChange
	exitNode          string
	exitCancel        context.CancelFunc
	exitContext       context.Context
	routeWarningNode  string
	routeWarningText  string
	userinfoCache     *subscriptionUserinfoStore

	opsMu        sync.Mutex
	startCancel  context.CancelFunc
	activeOps    map[string]*context.CancelFunc
	earlyCancels map[string]time.Time
	nodeTests    map[string]*nodeTestRun // guarded by opsMu; empty key denotes the batch

	subscriptionCancel        *context.CancelFunc // only while fetching outside lifecycleMu
	autoCancel                *context.CancelFunc // guarded by opsMu
	selectionNoticeID         int
	watchStop                 context.CancelFunc // protected by opsMu
	sessionWatch, updateWatch bool               // protected by opsMu
	closeMu                   sync.Mutex

	changeRevision atomic.Uint64
	changes        chan struct{}
	samples        chan RuntimeStats
	lastNode       string // protected by stateMu
	routeOrder     uint64
	routeSyncing   atomic.Bool
	schedStop      chan struct{}
	schedReset     chan struct{}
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
		opts:          opts,
		platform:      platform,
		proxyRec:      filepath.Join(opts.DataDir, "proxy-ownership.plist"),
		resumeFile:    filepath.Join(opts.DataDir, "resume-update.json"),
		settings:      settingsStore,
		proxyUsage:    &proxyLedger{path: filepath.Join(opts.DataDir, "proxy-usage.db")},
		traffic:       &TrafficStore{filePath: filepath.Join(opts.DataDir, "local-usage.json"), localOnly: true},
		health:        NewNodeHealthStore(opts.DataDir),
		userinfoCache: newSubscriptionUserinfoStore(opts.DataDir),
		logs:          NewDiagnosticLogBuffer(),
		kernelLogs:    NewKernelLogBuffer(),
		status:        "stopped",
		activeOps:     map[string]*context.CancelFunc{},
		changes:       make(chan struct{}, 1),
		samples:       make(chan RuntimeStats, 1),
		schedStop:     make(chan struct{}),
		schedReset:    make(chan struct{}, 1),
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
	s.logs.journal = newEventJournal(opts.DataDir)
	if s.traffic.localRestored {
		s.logs.Append("已从备份恢复本机流量")
	}
	if recoveryErr != nil {
		s.systemProxyActive = true
		s.recoveryNeeded = true
		s.stopRequested.Store(true)
		s.recordError(recoveryErr)
	}
	s.mihomo = NewMihomoProcess(
		filepath.Join(opts.ResourcesDir, binary),
		opts.DataDir,
		platform,
		func(line string) {
			s.logs.Append(line)
			s.kernelLogs.Append(line)
		},
		func(reason string) {
			go func() {
				s.lifecycleMu.Lock()
				defer s.lifecycleMu.Unlock()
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
		if !opts.DeferSettingsUpgrade {
			s.recoverBackupPoint(st)
		}
		st, _ = s.migrateLegacyCloudSubscription(st)
		s.mihomo.ConfigureDelayTest(st.DelayTestTarget, st.DelayTestTimeoutMs)
		if s.userinfoCache.restoreProfiles(st.Subscriptions) {
			if err := s.settings.storeUpgrade(st, false); err != nil {
				s.logs.Append("订阅信息暂未保存")
			}
		}
		if opts.DeferSettingsUpgrade {
			s.cleanupAfterInstall = true
		} else {
			s.recoverSubscriptionStorage(st)
		}
	}
	s.tracker = NewTrafficTracker(s.recordTraffic, s.mihomo)
	s.tracker.ledger = s.proxyUsage
	s.tracker.onUsageError = func() { s.logs.Append("代理流量暂未保存，将在下次统计时重试") }
	s.tracker.onSample = s.publishSample
	s.tracker.onDials = s.observeDials
	s.tracker.onCheckpoint = func() { s.checkpointQuality(false) }
	s.tracker.onBoundaryFlush = func() {
		if err := s.flushUsage(); err != nil {
			s.recordError(err)
		}
	}
	s.mihomo.beforeReload = s.tracker.beforeNodeChange("")
	s.mihomo.beforeModeChange = s.tracker.beforeModeChange
	s.mihomo.onProviderChange = s.providerChanged

	go s.runSubscriptionScheduler()

	return s, nil
}

// ConfirmInstallation persists any deferred settings schema upgrade once the
// replacement build has mounted and confirmed installation.
func (s *Service) ConfirmInstallation() error {
	if s == nil || s.settings == nil {
		return nil
	}
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	s.prefsMu.Lock()
	err := s.settings.ConfirmUpgrade()
	s.prefsMu.Unlock()
	if err != nil {
		return err
	}
	if s.pendingCloudMarker {
		s.pendingCloudMarker = false
		s.writeCloudMigrationMarker(s.pendingCloudCopied)
		s.pendingCloudCopied = false
	}
	if s.cleanupAfterInstall {
		s.cleanupAfterInstall = false
		if st, err := s.settings.Read(); err == nil {
			s.recoverBackupPoint(st)
			s.recoverSubscriptionStorage(st)
		}
	}
	return nil
}

type proxyFingerprintKey struct{}

type restartRecord struct {
	ProxyFingerprint string `json:"proxyFingerprint,omitempty"`
	Version          string `json:"version"`
	Previous         string `json:"previous"`
	Repair           bool   `json:"repair"`
	StayStopped      bool   `json:"stayStopped"`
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
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	// A late mount must never consume the outgoing installer's handoff.
	if s.closing.Load() || !s.restartPending || s.updateResume != nil || s.discardRestart {
		return nil
	}
	r, err := s.readRestartRecord()
	if err != nil || r == nil {
		return err
	}
	if err = os.Remove(s.resumeFile); err != nil {
		s.discardRestart = true
		s.recordError(errors.New("无法清除更新前的连接状态"))
		s.notifyDesktop()
		return err
	}
	defer s.notifyDesktop()
	if err = s.resumeLocked(ctx, r); err != nil {
		s.recordError(err)
	}
	return err
}

func (s *Service) resumeLocked(ctx context.Context, r *restartRecord) error {
	if r == nil || r.StayStopped || s.stopRequested.Load() || s.isRunning() {
		return nil
	}
	if err := s.checkMutation(); err != nil {
		return err
	}
	st, err := s.settings.Read()
	if err != nil {
		return err
	}
	if st.TUNEnabled {
		return errors.New("请手动连接，以确认 TUN 权限")
	}
	if st.SystemProxyEnabled {
		ctx = context.WithValue(ctx, proxyFingerprintKey{}, r.ProxyFingerprint)
	}
	if r.Repair {
		return s.startFromLocked(ctx, currentSubscription)
	}
	return s.startLocked(ctx)
}

type proxyFingerprintReader interface {
	proxyFingerprint(context.Context) (string, error)
}

func (s *Service) guardProxy(ctx context.Context) (context.Context, error) {
	reader, ok := s.platform.(proxyFingerprintReader)
	if !ok {
		return ctx, nil
	}
	current, err := reader.proxyFingerprint(ctx)
	expected, guarded := ctx.Value(proxyFingerprintKey{}).(string)
	if err != nil || current == "" || guarded && current != expected {
		return ctx, errors.New("系统代理已变化或无法核实，请手动连接")
	}
	return context.WithValue(ctx, proxyFingerprintKey{}, current), nil
}

func (s *Service) restartDecision(ctx context.Context, version string, repair, resume bool) restartRecord {
	r := restartRecord{Version: version, Previous: s.opts.AppVersion, Repair: repair, StayStopped: !resume || s.stopRequested.Load()}
	if reader, ok := s.platform.(proxyFingerprintReader); ok && !r.StayStopped && s.systemProxyEnabled() {
		var err error
		r.ProxyFingerprint, err = reader.proxyFingerprint(ctx)
		if err != nil || r.ProxyFingerprint == "" {
			r.StayStopped = true
			s.logs.Append("无法核实原代理，重启后请手动连接")
		}
	}
	return r
}

// Collapse state changes while the desktop is busy. The native shell reads
// the current account when consuming the event, never a stale renderer payload.
func (s *Service) DesktopChanges() <-chan struct{} { return s.changes }
func (s *Service) Samples() <-chan RuntimeStats    { return s.samples }

const routeJitterWarningText = "当前线路抖动/超时偏高"

// Both live catalog observations and background samples commit a transition
// here. The dispatch order fences late replies, including A -> B -> A.
func (s *Service) observeRouteLocked(order uint64, node string, direct bool) bool {
	if order != 0 {
		if order < s.routeOrder {
			return false
		}
		s.routeOrder = order
	}
	if s.status != "running" || s.recoveryNeeded || s.installing || s.sleeping || s.closing.Load() {
		return false
	}
	if direct {
		node = "DIRECT"
	}
	if node == "" {
		return false
	}
	changed := s.lastNode != "" && s.lastNode != node
	s.lastNode = node
	if changed {
		s.tests.reset(false)
		s.routeWarningNode, s.routeWarningText = "", ""
	}
	if changed || direct {
		s.resetExitLocked()
	}
	if !direct {
		s.observeExitLocked(node)
	}
	return changed
}

// The tracker already reads counters and the active selector. Reuse that
// sample, dropping connection metadata before it can reach a window.
func (s *Service) publishSample(stats controllerStats, node string) {
	routeIssue := stats.FailedAt != 0 && stats.FailedGroup != releaseGroup && stats.failedRoute(node)
	// The tracker has already recorded the bytes. Never wait for a route
	// change under its flush lock or publish an intermediate selection.
	read := catalogRead{order: stats.routeOrder, generation: stats.generation}
	s.stateMu.Lock()
	stale := read.order != 0 && (read.order < s.routeOrder && node != s.lastNode || !s.mihomo.catalogCurrent(read))
	if s.status != "running" || s.sleeping || s.recoveryNeeded || stale {
		s.stateMu.Unlock()
		return
	}
	s.lastRuntime = stats.RuntimeStats
	changed := s.observeRouteLocked(stats.routeOrder, node, node == "DIRECT")
	nextWarnNode, nextWarnText := "", ""
	if routeIssue {
		nextWarnNode, nextWarnText = node, routeJitterWarningText
	}
	warnChanged := s.routeWarningNode != nextWarnNode || s.routeWarningText != nextWarnText
	s.routeWarningNode, s.routeWarningText = nextWarnNode, nextWarnText
	s.stateMu.Unlock()
	if changed || warnChanged {
		s.notifyDesktop()
	}
	// Drift may persist after a timed-out PUT. Verify it on every existing
	// sample rather than only the first sample observing a new node.
	if s.settings.favoriteDrift(node) || node != "DIRECT" && s.needsServiceSync(stats.Selected, node) {
		s.queueServiceRoutes()
	}
	if stats.FailedAt != 0 && stats.FailedGroup == releaseGroup {
		go s.recoverReleaseDial(stats, node)
	} else if routeIssue {
		go s.recoverFailedRoute(node, stats.FailedAt, !stats.FailedBurst)
	} else if x := stats.Release; x != nil && s.mihomo.slowRelease(*x, time.Now()) {
		go s.recoverRelease(*x, 0)
	}
	select {
	case s.samples <- stats.RuntimeStats:
	default:
	}
}

func networkOverviewFrom(result ConnectivityResult) (NetworkOverview, bool) {
	// An AI site's route can intentionally differ from the main exit.
	if (result.Key != "cloudflare" && result.Key != "ip") || result.Status != "available" || len(result.Chains) == 0 {
		return NetworkOverview{}, false
	}
	if result.Chains[0] == "DIRECT" {
		return NetworkOverview{}, false
	}
	ip, err := netip.ParseAddr(strings.TrimSpace(result.IP))
	if err != nil || ip.Zone() != "" || isNonPublicAddr(ip) {
		return NetworkOverview{}, false
	}
	next := NetworkOverview{
		PublicIP: ip.Unmap().String(),
		Region:   strings.TrimSpace(result.Region),
		Colo:     strings.TrimSpace(result.Colo),
	}
	return next, true
}

func (s *Service) clearNetworkOverview() { s.invalidateNetwork(false) }

func (s *Service) invalidateNetwork(all bool) {
	if all {
		s.mihomo.cacheMu.Lock()
		s.mihomo.networkSince = time.Now().UnixMilli()
		s.mihomo.cacheMu.Unlock()
	}
	s.stateMu.Lock()
	s.resetRouteLocked(all)
	s.stateMu.Unlock()
}

func (s *Service) resetRouteLocked(all bool) {
	s.tests.reset(all)
	s.routeOrder = s.mihomo.usageSequence.Add(1)
	s.lastNode = ""
	s.resetExitLocked()
	s.routeWarningNode = ""
	s.routeWarningText = ""
}

func (s *Service) queueServiceRoutes() {
	if !s.routeSyncing.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer s.routeSyncing.Store(false)
		s.lifecycleMu.Lock()
		defer s.lifecycleMu.Unlock()
		if s.checkMutation() != nil || !s.isRunning() || s.stopRequested.Load() {
			return
		}
		st, err := s.settings.Read()
		if err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		ctx, done := s.withOperation(ctx, nil)
		defer done()
		// Resolve again under lifecycleMu. A queued observation must never
		// write the old node into a newer subscription or manual selection.
		var groups map[string]mihomoProxyItem
		if st.automaticFavorites() {
			var moved bool
			s.mihomo.beginSwitch(false)
			groups, moved, err = s.mihomo.restoreFavorite(ctx, st, true, nil, nil)
			if err == nil && moved {
				s.clearNetworkOverview()
			}
			s.mihomo.endSwitch()
			if errors.Is(err, errNoFavorite) {
				s.recordError(errors.Join(err, s.stopLocked(context.Background())))
				return
			}
			if err != nil {
				if ctx.Err() == nil {
					s.recordBackgroundLog("恢复收藏节点", err)
				}
				return
			}
			if moved {
				s.notifyDesktop()
			}
		}
		changed, err := s.mihomo.syncServiceRoutes(ctx, groups, "", st)
		if err != nil && !errors.Is(err, context.Canceled) {
			s.recordBackgroundLog("同步分流出口", err)
		}
		if changed {
			s.tests.reset(false)
			s.notifyDesktop()
		}
	}()
}

func (s *Service) CurrentSettings() (AppSettings, error) {
	return s.settings.Read()
}

// A completed refresh updates the UI and timer even if the active route is unchanged.
func (s *Service) subscriptionUpdated(changed bool) {
	s.triggerScheduleResetLocked()
	s.stateMu.Lock()
	if changed {
		s.resetRouteLocked(true)
	}
	s.subRevision++
	s.stateMu.Unlock()
}

// Callers must recheck ownership after the remote operation, even on success.
func (s *Service) withoutLifecycleLock(run func()) {
	s.lifecycleMu.Unlock()
	defer s.lifecycleMu.Lock()
	run()
}

// commitLocalSettings serializes settings read-modify-write under prefsMu.
// Callers holding lifecycleMu must always keep lock order lifecycleMu -> prefsMu.
func (s *Service) commitLocalSettings(mutate func(AppSettings) (AppSettings, error), afterSave func(before, after AppSettings)) (AppSettings, AppSettings, error) {
	s.prefsMu.Lock()
	defer s.prefsMu.Unlock()
	before, err := s.settings.Read()
	if err != nil {
		return AppSettings{}, AppSettings{}, err
	}
	after, err := mutate(before)
	if err != nil {
		return AppSettings{}, AppSettings{}, err
	}
	if err := s.settings.save(after); err != nil {
		return AppSettings{}, AppSettings{}, err
	}
	if afterSave != nil {
		afterSave(before, after)
	}
	return before, after, nil
}

func (s *Service) applyDelayTestConfigIfChanged(before, after AppSettings) {
	if before.DelayTestTarget != after.DelayTestTarget || before.DelayTestTimeoutMs != after.DelayTestTimeoutMs {
		s.cancelDelayTests()
		s.mihomo.ConfigureDelayTest(after.DelayTestTarget, after.DelayTestTimeoutMs)
	}
}

func (s *Service) UsageBySubscription() (PersistentTrafficStats, *PersistentTrafficStats, string) {
	id := s.settings.usageOwner()
	total, scoped := s.traffic.profileSnapshot(time.Now(), id)
	s.proxyUsage.annotate(time.Now(), id, &total, scoped)
	return total, scoped, id
}

func (s *Service) recordTraffic(up, down int64, node string, ms int64, now time.Time) {
	if err := s.traffic.addSubscriptionTraffic(s.settings.usageOwner(), up, down, node, ms, now); err != nil {
		s.recordError(errors.New("本机流量暂未保存"))
	}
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
	// The core and source have committed. The history index and profile
	// metadata are independent, and must both finish before the next change.
	var history sync.WaitGroup
	history.Go(func() {
		if err := s.rememberSubscription(effective, meta); err != nil {
			s.logs.Append("订阅已生效，历史版本暂未保存")
		}
	})
	s.saveAcceptedProfile(effective.ActiveSubscriptionID, meta)
	history.Wait()
	if meta.fetched {
		s.reconcileSubscriptionFiles(effective, effective)
	}
}

func (s *Service) saveAcceptedProfile(activeID string, meta *subscriptionAcceptedMeta) {
	info := meta.userinfo
	stamp, err := s.userinfoCache.Set(meta.sourceKey, info, meta.at)
	if err != nil {
		s.logs.Append("套餐信息暂未保存，将重试")
	}
	if info == nil {
		info = s.userinfoCache.Get(meta.sourceKey)
	}
	s.prefsMu.Lock()
	defer s.prefsMu.Unlock()
	st, err := s.settings.Read()
	if err != nil {
		return
	}
	changed := false
	for i := range st.Subscriptions {
		p := &st.Subscriptions[i]
		matched := (p.Kind == "manual" && "manual:"+p.ID == meta.sourceKey) ||
			(p.Kind == "yaml" && "yaml:"+p.ID == meta.sourceKey) ||
			(p.Kind == "url" && p.URL == meta.sourceKey)
		if !matched {
			continue
		}
		if info != nil && !userinfoEqual(p.Userinfo, info) {
			p.Userinfo = cloneUserinfo(info)
			changed = true
		}
		// Profiles share quota by URL, but a restored version owns its own catalog.
		if p.ID != activeID && (p.ContentHash != "" || !meta.fetched) {
			continue
		}
		if p.Kind == "url" && p.ContentHash != "" && meta.fetched && meta.hash != "" && p.ContentHash != meta.hash {
			p.ContentHash = ""
			changed = true
		}
		if meta.nodeCount > 0 && p.NodeCount != meta.nodeCount {
			p.NodeCount = meta.nodeCount
			changed = true
		}
		if (meta.fetched || p.UpdatedAt == "") && p.UpdatedAt != stamp {
			p.UpdatedAt = stamp
			changed = true
		}
	}
	if changed && s.settings.save(st) != nil {
		s.logs.Append("订阅信息暂未保存")
	}
}

func (s *Service) reconcileUserinfoCacheLocked(local AppSettings) {
	sources := make([]string, 0, len(local.Subscriptions)+1)
	for _, p := range local.Subscriptions {
		if p.Kind == "url" && strings.TrimSpace(p.URL) != "" {
			sources = append(sources, p.URL)
		}
	}
	if u := strings.TrimSpace(local.LocalSubscriptionURL); u != "" {
		sources = append(sources, u)
	}
	if s.userinfoCache.RetainOnly(sources...) != nil {
		s.logs.Append("套餐缓存暂未清理，将重试")
	}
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

func (s *Service) Usage() PersistentTrafficStats {
	return s.traffic.snapshot(time.Now(), true)
}

func (s *Service) TodayUsage() (int64, int64) {
	stats := s.traffic.snapshot(time.Now(), false)
	return stats.TodayUpload, stats.TodayDownload
}

func (s *Service) ChangeRevision() uint64 { return s.changeRevision.Load() }

func (s *Service) notifyDesktop() {
	s.changeRevision.Add(1)
	select {
	case s.changes <- struct{}{}:
	default:
	}
}

func (s *Service) flushTraffic() error {
	s.checkpointQuality(true)
	return s.flushUsage()
}

func (s *Service) flushUsage() error {
	err := s.traffic.Flush()
	if err != nil {
		err = errors.New("流量记录暂未保存")
	}
	if s.userinfoCache.Flush() != nil {
		s.logs.Append("套餐信息暂未保存，将在下次刷新时重试")
	}
	return err
}

type closeReason uint8

const (
	normalExit closeReason = iota
	repairExit
	endSessionExit
)

func (s *Service) Close() error              { return s.closeService(normalExit) }
func (s *Service) CloseForEndSession() error { return s.closeService(endSessionExit) }

func (s *Service) closeService(reason closeReason) error {
	s.closeMu.Lock()
	defer s.closeMu.Unlock()
	if s.closing.Swap(true) {
		return nil
	}
	s.cancelAllOps()
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	// Drain any pure-local preference write that entered before closing was observed.
	s.prefsMu.Lock()
	s.prefsMu.Unlock()
	repair := reason == repairExit
	resume := repair && s.canResume(context.Background())
	err := s.stopInOrderLocked(context.Background(), reason == endSessionExit)
	if err == nil {
		err = s.flushTraffic()
	}
	s.stateMu.Lock()
	installing := s.installing
	s.stateMu.Unlock()
	if err == nil && !installing && s.updateResume != nil {
		err = s.clearRestartRecord()
	}
	if err == nil && repair {
		if writeJSONAtomic(s.resumeFile, s.restartDecision(context.Background(), s.opts.AppVersion, true, resume)) != nil {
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
	s.backup.forget()
	s.endDiagnosticSession()
	s.logs.journal.close()
	s.proxyUsage.close()
	s.mihomo.releaseCore()
	close(s.schedStop)
	return nil
}

func (s *Service) recordError(err error) int {
	if err == nil {
		return 0
	}
	msg := RedactDiagnosticText(err.Error())
	s.stateMu.Lock()
	s.lastError = msg
	s.errorCount++
	sequence := s.errorCount
	s.stateMu.Unlock()
	s.logs.Append(msg)
	return sequence
}

// recordBackgroundLog appends a concise redacted entry for silent background tasks
// (wake config sync, pending traffic flush) without tripping s.lastError ("操作失败").
func (s *Service) recordBackgroundLog(task string, err error) {
	if err == nil {
		return
	}
	s.logs.Append(formatBackgroundNetworkError(task, err))
}

func (s *Service) isRunning() bool {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	return s.status == "running" && !s.recoveryNeeded && s.mihomo.IsRunning()
}

func (s *Service) checkMutation() error {
	s.stateMu.Lock()
	defer s.stateMu.Unlock()
	switch {
	case s.closing.Load():
		return errors.New("应用正在退出")
	case s.installing:
		return errors.New("应用正在更新")
	case s.sleeping:
		return errors.New("系统正在休眠")
	case s.recoveryNeeded:
		return errors.New("请先重试恢复系统网络")
	}
	return nil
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

func (s *Service) enableSystemProxy(ctx context.Context, port int, interactive bool) (retErr error) {
	defer s.eventStep(ctx, "系统代理", "接管", time.Now(), &retErr)
	if !interactive && ctx.Value(proxyFingerprintKey{}) == nil {
		var err error
		if ctx, err = s.guardProxy(ctx); err != nil {
			return err
		}
	}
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
	s.stopRequested.Store(true)
	s.stateMu.Lock()
	s.recoveryNeeded = true
	s.stateMu.Unlock()
	s.notifyDesktop()
}

func (s *Service) disableSystemProxy(ctx context.Context) (retErr error) {
	defer s.eventStep(ctx, "系统代理", "恢复", time.Now(), &retErr)
	if err := s.platform.RestoreSystemProxy(ctx, s.proxyRec); err != nil {
		s.stateMu.Lock()
		s.systemProxyActive = true
		s.stateMu.Unlock()
		s.requireRecovery()
		return err
	}
	s.stateMu.Lock()
	s.systemProxyActive = false
	s.stateMu.Unlock()
	return nil
}

func (s *Service) restoreNetwork(ctx context.Context) error {
	return s.restoreNetworkState(ctx, true, false)
}

func (s *Service) restoreNetworkState(ctx context.Context, forceProxyRestore, proxyFirst bool) error {
	s.stateMu.Lock()
	active := s.tunnelActive
	proxyActive := s.systemProxyActive
	s.stateMu.Unlock()
	var proxyErr, tunnelErr error
	restoreProxy := func() {
		if forceProxyRestore || proxyActive || s.hasProxyOwnershipRecord() {
			restoreCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
			proxyErr = s.platform.RestoreSystemProxy(restoreCtx, s.proxyRec)
			cancel()
			if proxyErr == nil {
				s.stateMu.Lock()
				s.systemProxyActive = false
				s.stateMu.Unlock()
			}
		}
	}
	// WM_ENDSESSION may return before a stalled tunnel helper replies.
	if proxyFirst {
		restoreProxy()
	}
	if active {
		stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		tunnelErr = s.opts.TunnelCall(stopCtx, "stop", TunnelTarget{})
		cancel()
		if tunnelErr == nil {
			s.stateMu.Lock()
			s.tunnelActive = false
			s.stateMu.Unlock()
		}
	}
	if !proxyFirst {
		restoreProxy()
	}
	return errors.Join(tunnelErr, proxyErr)
}

// AutoConnect runs once per ordinary launch. Repair and update own their restart decision.
func (s *Service) AutoConnect(ctx context.Context) error {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if s.restartPending || s.stopRequested.Load() || s.checkMutation() != nil || s.isRunning() {
		return nil
	}
	st, err := s.CurrentSettings()
	if err != nil || !st.AutoConnectOnLaunch || !st.HasActiveSource() {
		return err
	}
	if s.platform.PlatformName() == "win32" && s.needsLaunchNetwork(st) {
		if st.SystemProxyEnabled {
			ctx, err = s.guardProxy(ctx)
		}
		if err == nil {
			wait, done := s.withOperation(ctx, nil)
			defer done()
			s.withoutLifecycleLock(func() { s.waitForLaunchNetwork(wait) })
			if wait.Err() != nil || s.restartPending || s.stopRequested.Load() || s.checkMutation() != nil || s.isRunning() {
				return wait.Err()
			}
			current, readErr := s.CurrentSettings()
			if readErr != nil || !settingsEqual(current, st) {
				return readErr
			}
		}
	}
	if err == nil {
		err = s.startLocked(ctx)
	}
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

func (s *Service) startCandidateLocked(ctx context.Context, source subscriptionSource, draft *AppSettings, interactive bool) error {
	return s.startCandidateWithCommitLocked(ctx, source, draft, nil, interactive)
}

// Commit the draft only after the listener, tunnel and system proxy accept it.
func (s *Service) startCandidateWithCommitLocked(ctx context.Context, source subscriptionSource, draft *AppSettings, commit func() error, interactive bool) (retErr error) {
	defer s.eventStep(ctx, "内核", "启动", time.Now(), &retErr)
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
	if err := s.checkMutation(); err != nil {
		return err
	}
	s.stateMu.Lock()
	stale := s.status == "running" && !s.mihomo.IsRunning()
	s.stateMu.Unlock()
	if stale {
		if err := s.stopLocked(ctx); err != nil {
			return err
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
	if settings.automaticFavorites() && len(settings.FavoriteNodes) == 0 {
		return errNoFavorite
	}
	if !interactive && settings.SystemProxyEnabled {
		var err error
		if ctx, err = s.guardProxy(ctx); err != nil {
			return err
		}
	}
	candidate, err := s.mihomo.start(ctx, settings, source)
	if err != nil {
		s.discardSubscriptionCandidate(settings, preserveRollback)
		return err
	}
	admitted := false
	defer func() {
		if !admitted {
			// A first fetch for an already saved source can serve a retry, but
			// a failed takeover must never replace a working offline copy.
			if candidate.fetched {
				if _, e := os.Lstat(candidate.cachePath); errors.Is(e, os.ErrNotExist) {
					if saved, e := s.CurrentSettings(); e == nil && saved.EffectiveSourceKey() == candidate.sourceKey {
						s.mihomo.rememberStart(candidate)
					}
				}
			}
			s.discardSubscriptionCandidate(settings, cleanupCommitted)
		}
	}()
	if err = ctx.Err(); err != nil {
		return errors.Join(err, s.stopLocked(context.Background()))
	}
	if settings.TUNEnabled {
		// No permission prompt for a rejected subscription or failed listener.
		if interactive && s.platform.PlatformName() == "darwin" {
			if err := s.opts.TunnelCall(ctx, "authorize", TunnelTarget{}); err != nil {
				return errors.Join(err, s.stopLocked(context.Background()))
			}
		}
		if err := s.startTunnel(ctx, interactive); err != nil {
			return errors.Join(err, s.stopLocked(context.Background()))
		}
	}
	if err = ctx.Err(); err != nil {
		return errors.Join(err, s.stopLocked(context.Background()))
	}
	if !s.mihomo.IsRunning() {
		return errors.Join(errors.New("代理内核意外退出"), s.stopLocked(context.Background()))
	}
	if settings.SystemProxyEnabled {
		if err = s.enableSystemProxy(ctx, candidate.ports.MixedPort, interactive && ctx.Value(proxyFingerprintKey{}) == nil); err == nil {
			err = ctx.Err()
		}
	} else if s.hasProxyOwnershipRecord() {
		if err = s.disableSystemProxy(ctx); err == nil {
			err = ctx.Err()
		}
	} else {
		err = ctx.Err()
	}
	// The listener can disappear while the OS is acknowledging proxy changes.
	if err == nil && !s.mihomo.IsRunning() {
		err = errors.New("代理内核意外退出")
	}
	if err == nil && draft != nil {
		if commit != nil {
			err = commit()
		} else {
			s.prefsMu.Lock()
			err = s.settings.save(*draft)
			s.prefsMu.Unlock()
		}
	}
	if err != nil {
		return errors.Join(err, s.stopLocked(context.Background()))
	}
	var portChange *PortChange
	if settings.CustomMixedPort == 0 {
		if previousPort := s.mihomo.rememberAutoPort(candidate.ports.MixedPort); previousPort != 0 {
			portChange = &PortChange{Previous: previousPort, ID: time.Now().UnixMilli()}
			s.logs.Append(fmt.Sprintf("原端口 %d 不可用，代理已改用 %d，请更新手动配置的应用", previousPort, candidate.ports.MixedPort))
		}
	}
	s.stateMu.Lock()
	s.portChange = portChange
	s.status = "running"
	if interactive && s.pendingStops == 0 {
		s.stopRequested.Store(false)
	}
	s.lastError = ""
	s.stateMu.Unlock()
	admitted = true
	s.mihomo.rememberStart(candidate)
	s.recordAcceptedSubscriptionMetadata(settings)
	if draft != nil && commit == nil {
		s.notifySettingsChanged(*draft)
	}
	s.startNetworkWatch()
	s.refreshTunnelMonitor()
	s.tracker.Start()
	if commit == nil && source == refreshSubscription {
		s.subscriptionUpdated(true)
	} else {
		s.triggerScheduleResetLocked()
	}
	return nil
}

// UninstallTunnel is only exposed by the native macOS menu.
func (s *Service) UninstallTunnel(ctx context.Context) error {
	if !s.lifecycleMu.TryLock() {
		return errors.New("请等待当前操作结束")
	}
	defer s.lifecycleMu.Unlock()
	if err := s.checkMutation(); err != nil {
		return err
	}
	if s.platform.PlatformName() != "darwin" || s.isRunning() || s.mihomo.IsRunning() {
		return errors.New("请先断开代理")
	}
	return s.opts.TunnelCall(ctx, "uninstall", TunnelTarget{})
}

// reloadSubscription has already stopped an indeterminate configuration.
func (s *Service) restoreTunnelAfterReload(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if ctx.Err() != nil || s.stopRequested.Load() || s.closing.Load() || !s.canResume(ctx) {
		return s.stopLocked(context.Background())
	}
	iface, err := s.mihomo.readPhysicalUplink(ctx)
	if err != nil || iface != s.mihomo.LoadedInterface() {
		return errors.Join(err, s.stopLocked(context.Background()))
	}
	if err = s.resumeTunnel(ctx); err != nil {
		return errors.Join(err, s.stopLocked(context.Background()))
	}
	return nil
}

func (s *Service) resumeTunnel(ctx context.Context) error {
	if err := s.startTunnel(ctx, false); err != nil {
		return err
	}
	return s.opts.TunnelCall(ctx, "status", s.mihomo.tunnelTarget())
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

var ErrTunnelDiscovery = errors.New("已连接，局域网发现可能受限，请尝试用设备 IP 连接")

func (s *Service) applyTunnel(ctx context.Context, op string, enable bool) (retErr error) {
	defer s.eventStep(ctx, "TUN", op, time.Now(), &retErr)
	if err := s.opts.TunnelCall(ctx, op, s.mihomo.tunnelTarget()); enable && err == ErrTunnelDiscovery {
		s.logs.Append(err.Error())
	} else if err != nil {
		if enable {
			// The helper may have applied the request before the acknowledgement was lost.
			rollback, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if undo := s.opts.TunnelCall(rollback, "stop", TunnelTarget{}); undo == nil {
				s.stateMu.Lock()
				s.tunnelActive = false
				s.stateMu.Unlock()
				return err
			} else {
				err = errors.Join(err, undo)
			}
		}
		s.stateMu.Lock()
		s.tunnelActive = true
		s.stateMu.Unlock()
		s.requireRecovery()
		return err
	}
	s.stateMu.Lock()
	s.tunnelActive = enable
	s.stateMu.Unlock()
	s.refreshTunnelMonitor()
	return nil
}

func (s *Service) stopLocked(ctx context.Context) error { return s.stopInOrderLocked(ctx, false) }

func (s *Service) stopInOrderLocked(ctx context.Context, proxyFirst bool) error {
	s.networkFailure = 0
	s.tests.reset(true)
	s.cancelDelayTests()
	s.stopNetworkWatch()
	defer s.notifyDesktop()
	s.stateMu.Lock()
	retry, previous := s.recoveryNeeded, s.lastError
	s.status = "stopped"
	s.resetExitLocked()
	s.routeWarningNode = ""
	s.routeWarningText = ""
	s.stateMu.Unlock()
	s.refreshTunnelMonitor()
	s.triggerScheduleResetLocked()
	var journalErr error
	if s.discardRestart {
		journalErr = s.clearRestartRecord()
	}
	if err := s.restoreNetworkState(ctx, false, proxyFirst); err != nil {
		s.requireRecovery()
		return errors.Join(err, journalErr)
	}
	if err := s.tracker.finalSample(); err != nil {
		if s.mihomo.IsRunning() {
			s.recordError(errors.New("停止前未能读取最后一段流量，本次统计可能不完整"))
		} else {
			s.logs.Append("代理内核已退出，流量仅统计到最后一次读数")
		}
	}
	s.tracker.Stop()
	if err := s.flushTraffic(); err != nil {
		s.recordError(err)
	}
	err := s.mihomo.Stop()
	if err == nil {
		s.retrySubscriptionCleanup()
	}
	s.stateMu.Lock()
	s.recoveryNeeded = err != nil || journalErr != nil
	if s.recoveryNeeded {
		s.stopRequested.Store(true)
	}
	if err == nil {
		if retry && journalErr == nil && previous == s.lastError {
			s.lastError = ""
		}
		s.lastNode = ""
		s.lastRuntime = RuntimeStats{}
		s.routeOrder = s.mihomo.usageSequence.Add(1)
		s.resetExitLocked()
	}
	s.stateMu.Unlock()
	return errors.Join(err, journalErr)
}
