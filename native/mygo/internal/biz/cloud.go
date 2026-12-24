package biz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

var errCloudNeedsChoice = errors.New("云端配置不可用，请重试同步或停用云服务后连接")

// The only authority for opting in is a separate, explicitly written preference.
// Neither a migrated identity nor a previously managed subscription implies consent.
type cloudPreference struct {
	Version int  `json:"version"`
	Enabled bool `json:"enabled"`
}

type cloudSession struct {
	ctx         context.Context
	cancel      context.CancelFunc
	account     *TrafficStore
	remote      *RemoteConfigClient
	reporter    *TrafficReporter
	started     bool                // protected by Service.opMu
	lastRefresh time.Time           // protected by Service.opMu
	transfer    *context.CancelFunc // protected by Service.opMu
	switching   bool                // protected by TrafficTracker.flushMu
}

func (s *Service) loadCloudPreference() bool {
	data, err := os.ReadFile(filepath.Join(s.opts.DataDir, "cloud.json"))
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	var pref cloudPreference
	if err != nil || json.Unmarshal(data, &pref) != nil || pref.Version != 1 {
		s.logs.Append("云服务偏好无法读取，已使用本机设置")
		return false
	}
	if pref.Enabled {
		session, err := s.newCloudSession()
		if err != nil {
			s.recordBackgroundLog("恢复云服务", err)
			return false
		}
		s.cloud.Store(session)
	}
	return true
}

func validateSubscription(raw *string) error {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil
	}
	return validateExternalURL(*raw)
}

func (s *Service) newCloudSession() (*cloudSession, error) {
	endpoint := strings.TrimSpace(s.opts.Endpoint)
	if endpoint == "" {
		raw, err := os.ReadFile(filepath.Join(s.opts.ResourcesDir, "traffic-api-url.txt"))
		if err == nil {
			endpoint = strings.TrimSpace(string(raw))
		}
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Scheme != "https" && !(allowLoopbackInTests && u.Scheme == "http" && isTestLoopbackHost(u.Hostname()))) {
		return nil, errors.New("云服务地址不可用")
	}
	dir := filepath.Join(s.opts.DataDir, "cloud")
	store, err := openTrafficAccount(dir, s.platform)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	transport := newCloudTransport()
	session := &cloudSession{
		account: store, ctx: ctx, cancel: func() { cancel(); transport.CloseIdleConnections() },
		remote:   NewRemoteConfigClient(dir, endpoint, s.opts.AppVersion, store, transport),
		reporter: &TrafficReporter{transport: transport, store: store, endpoint: strings.TrimRight(endpoint, "/"), appVersion: s.opts.AppVersion, getProxyURL: s.proxyURL, deviceKey: s.opts.DeviceKey},
	}
	return session, nil
}

// There is nothing to sync before a device is registered.
func (s *Service) startCloudTasks(c *cloudSession) {
	if c.started || c.ctx.Err() != nil || c.remote.currentIdentity() == nil {
		return
	}
	c.started = true
	go s.runCloudTasks(c)
}

// Serialize commits with local actions, but release the lock for background I/O.
// A session owns its timers and cancels in-flight I/O on disable or exit.
func (s *Service) runCloudTasks(c *cloudSession) {
	config := time.NewTicker(3 * time.Minute)
	usage := time.NewTicker(10 * time.Minute)
	defer config.Stop()
	defer usage.Stop()
	for {
		report := false
		select {
		case <-c.ctx.Done():
			return
		case <-config.C:
		case <-usage.C:
			report = true
		}
		s.opMu.Lock()
		if c.ctx.Err() != nil || s.cloud.Load() != c || s.closing.Load() {
			s.opMu.Unlock()
			return
		}
		if !report || c.account.hasPendingUsage() {
			ctx, cancel := s.withOperation(c.ctx, nil)
			if report {
				s.reportCloudLocked(ctx, c)
			} else {
				s.refreshCloudLocked(ctx, c)
			}
			cancel()
		}
		s.opMu.Unlock()
	}
}

// Called under opMu on revocation and at normal local checkpoints. Retain
// only a dirty ledger on failure, never a reporter, timer or network context.
func (s *Service) saveOptOutLocked() error {
	var failed error
	if s.optOutPending {
		if err := writeJSONAtomic(filepath.Join(s.opts.DataDir, "cloud.json"), cloudPreference{Version: 1}); err != nil {
			failed = errors.New("本次已停用云服务，重启前请检查存储权限")
		} else {
			s.optOutPending = false
		}
	}
	if account := s.unsavedAccount; account != nil {
		if err := account.Flush(); err != nil {
			failed = errors.Join(failed, errors.New("云服务已停用，用量记录暂未保存"))
		} else {
			s.unsavedAccount = nil
		}
	}
	return failed
}

func (s *Service) setCloudEnabled(ctx context.Context, enabled bool) error {
	if !enabled {
		// Interrupt an in-flight network call before waiting for its operation lock.
		s.opsMu.Lock()
		if s.optInCancel != nil {
			s.optInCancel()
		}
		s.opsMu.Unlock()
		if c := s.cloud.Load(); c != nil {
			c.cancel()
		}
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.closing.Load() && enabled {
		return errors.New("应用正在退出")
	}
	old := s.cloud.Load()
	if (old != nil) == enabled {
		return s.saveOptOutLocked()
	}

	if enabled {
		return s.enableCloudLocked(ctx)
	}
	before := old.active()
	old.cancelTransferLocked()
	old.cancel()
	// Opting out is unconditional, even on a controller or disk error.
	s.tracker.flushMu.Lock()
	if before.Binding != "" {
		if err := s.tracker.sample(ctx); err != nil {
			s.logs.Append("关闭云服务时无法读取最后一次流量，本机计数会在恢复后继续")
		}
	}
	s.cloud.Store(nil)
	s.tracker.flushMu.Unlock()
	s.optOutPending = true
	s.unsavedAccount = old.account
	saveErr := s.saveOptOutLocked()
	s.clearLastError()
	if local, err := s.settings.Read(); err == nil {
		s.reconcileUserinfoCacheLocked(local, ActiveRemoteConfigSnapshot{})
		defer s.reconcileSubscriptionFiles(withCloudConfig(local, before), local)
	}
	s.bumpSubscriptionRevision()
	// Never keep managed routes after consent is revoked.
	if err := s.routeCloudLocked(ctx, before, ActiveRemoteConfigSnapshot{}, cloudTransition, nil); err != nil {
		if s.isRunning() {
			err = errors.Join(err, s.stopLocked(context.Background()))
		}
		return errors.Join(saveErr, fmt.Errorf("云服务已停用，本机连接恢复失败。%w", err))
	}
	return saveErr
}

// Keep the proposed account private. Neither preference, snapshots, usage
// reporting nor timers may observe it until the running core accepts its routes.
func (s *Service) enableCloudLocked(ctx context.Context) error {
	if err := s.saveOptOutLocked(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	s.opsMu.Lock()
	s.optInCancel = cancel
	s.opsMu.Unlock()
	defer func() {
		cancel()
		s.opsMu.Lock()
		s.optInCancel = nil
		s.opsMu.Unlock()
	}()
	next, err := s.newCloudSession()
	if err != nil {
		return err
	}
	defer func() {
		if s.cloud.Load() != next {
			next.cancel()
		}
	}()
	after := next.active()
	var fresh *remoteConfigCache
	if s.isRunning() && after.Binding != "" && !after.Ready {
		// A previously registered device must not continue on unapproved
		// local rules just because its matching cache is missing.
		fresh, err = next.remote.Sync(ctx, s.proxyURL())
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil || fresh == nil {
			return errors.New("云端配置不可用，未启用云服务")
		}
		after = fresh.snapshot()
	}
	save := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if fresh != nil {
			if err := next.remote.commit(fresh); err != nil {
				return err
			}
		}
		if err := writeJSONAtomic(filepath.Join(s.opts.DataDir, "cloud.json"), cloudPreference{Version: 1, Enabled: true}); err != nil {
			return errors.New("无法保存云服务偏好")
		}
		s.cloud.Store(next)
		return nil
	}
	commit := func() error {
		if after.Binding != "" {
			return s.tracker.cutover(ctx, save)
		}
		return save()
	}
	if err = s.routeCloudLocked(ctx, ActiveRemoteConfigSnapshot{}, after, cloudTransition, commit); err != nil {
		if errors.Is(err, context.Canceled) {
			return err
		}
		return fmt.Errorf("云服务启用失败。%w", err)
	}
	s.clearLastError()
	s.bumpSubscriptionRevision()
	s.startCloudTasks(next)
	return nil
}

func (c *cloudSession) active() ActiveRemoteConfigSnapshot {
	if c == nil {
		return ActiveRemoteConfigSnapshot{}
	}
	return c.remote.ActiveSnapshot()
}

// Never persist the remote URL or rule back into a local settings field.
func withCloudConfig(local AppSettings, snap ActiveRemoteConfigSnapshot) AppSettings {
	local.SubscriptionURL = local.LocalSubscriptionURL
	local.RemoteSubscriptionURL = ""
	if cfg := snap.Config; cfg != nil {
		if sub := strings.TrimSpace(cfg.SubscriptionURL); sub != "" {
			local.SubscriptionURL = sub
			local.RemoteSubscriptionURL = sub
		}
		if cfg.RuleProfile == "ruleset" || cfg.RuleProfile == "subscription" {
			local.RuleProfile = cfg.RuleProfile
		}
	}
	return local
}

func (s *Service) bumpSubscriptionRevision() {
	s.triggerScheduleReset()
	s.stateMu.Lock()
	s.subRevision++
	s.stateMu.Unlock()
}

// The local ledger has no device seed, report IDs or pending bytes. Account
// samples only ever contain deltas measured with a verified session active.
func (s *Service) recordTraffic(up, down int64, node string, ms int64, now time.Time) {
	if err := s.traffic.AddTraffic(up, down, node, ms, now); err != nil {
		s.recordError(errors.New("本机流量暂未保存"))
	}
	if c := s.cloud.Load(); c != nil && !c.switching && !s.tracker.skipAccount {
		if err := c.account.AddTraffic(up, down, node, ms, now); err != nil {
			s.recordError(errors.New("云端用量暂未保存"))
		}
	}
}

func (s *Service) registerLocked(ctx context.Context, c *cloudSession, in TrafficRegistrationInput) error {
	if strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Passphrase) == "" {
		return errors.New("请填写姓名和口令")
	}
	previous := c.active()
	// Activation can rebind the same device to another account on the server.
	// Drain the old account first. Until the binding is settled, any traffic
	// belongs in the local ledger only, never in either user's pending batch.
	if err := s.tracker.cutover(ctx, func() error { c.switching = true; return nil }); err != nil {
		return err
	}
	defer func() {
		end, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		s.tracker.flushMu.Lock()
		defer s.tracker.flushMu.Unlock()
		if err := s.tracker.sample(end); err != nil {
			// Preserve the local delta on the next successful sample, even if
			// the controller was temporarily unavailable at this boundary.
			s.tracker.skipAccount = true
		}
		c.switching = false
	}()
	if previous.Binding != "" {
		if err := c.reporter.ReportPending(ctx); err != nil {
			if isLegacyUsageError(err) {
				return err
			}
			return errors.New("当前用户用量尚未同步")
		}
		if c.account.hasPendingUsage() {
			return errors.New("当前用户用量尚未同步")
		}
	}
	if _, err := c.reporter.Register(ctx, in); err != nil {
		return err
	}
	s.startCloudTasks(c)
	s.clearLastError()
	s.bumpSubscriptionRevision()
	change, err := c.remote.Sync(ctx, s.proxyURL())
	if err == nil {
		err = s.acceptCloudLocked(ctx, c, previous, change, cloudTransition)
	}
	if err != nil {
		if local, readErr := s.settings.Read(); readErr == nil {
			s.reconcileUserinfoCacheLocked(local, c.active())
			defer s.reconcileSubscriptionFiles(withCloudConfig(local, previous), withCloudConfig(local, c.active()))
		}
		s.recordBackgroundLog("后台远程配置同步", err)
		current := c.active()
		if current.Binding != "" && !current.Ready {
			// Registration has already succeeded remotely. Without this
			// account's rules, neither the old route nor an implicit local
			// fallback is authorized. Leave the choice to the user.
			if s.isRunning() {
				err = errors.Join(err, s.stopLocked(context.Background()))
			}
			return errors.Join(errCloudNeedsChoice, err)
		}
		if previous.Binding != current.Binding && previous.Config != nil && s.isRunning() {
			// A switched account may never continue with the former user's routes.
			if e := s.routeCloudLocked(ctx, previous, current, cloudTransition, nil); e != nil {
				s.recordError(e)
				return s.stopLocked(context.Background())
			}
		}
	}
	return nil
}

func (c *cloudSession) cancelTransferLocked() {
	if c.transfer != nil {
		(*c.transfer)()
		c.transfer = nil
	}
}

// Timed tasks yield to explicit actions. The owner keeps the slot until
// the whole transfer ends, including any dependent subscription download.
func (c *cloudSession) beginTransferLocked(parent context.Context) (context.Context, func()) {
	c.cancelTransferLocked()
	ctx, cancel := context.WithCancel(parent)
	c.transfer = &cancel
	return ctx, func() {
		if c.transfer == &cancel {
			c.transfer = nil
		}
		cancel()
	}
}

func (s *Service) deliverUsageLocked(ctx context.Context, c *cloudSession) error {
	return c.reporter.drainPending(ctx, func(ctx context.Context, report *pendingTrafficReport, id *TrafficIdentity, seed string) (*ActivationTotals, error) {
		s.opMu.Unlock()
		defer s.opMu.Lock()
		return c.reporter.sendReport(ctx, report, id, seed)
	})
}

func (s *Service) reportCloudLocked(parent context.Context, c *cloudSession) {
	if c.transfer != nil || parent.Err() != nil || c.remote.currentIdentity() == nil {
		return
	}
	ctx, finish := c.beginTransferLocked(parent)
	defer finish()
	err := s.deliverUsageLocked(ctx, c)
	if ctx.Err() != nil || s.closing.Load() {
		return
	}
	if err != nil {
		s.recordBackgroundLog("后台流量补偿上报", err)
	}
	s.notifyDesktop()
}

type cloudSyncMode uint8

const (
	// Account changes and session initialization are atomic. They must
	// never let local operations use another account's credentials.
	cloudTransition cloudSyncMode = iota
	cloudScheduled
	cloudManual
)

func (s *Service) refreshCloudLocked(ctx context.Context, c *cloudSession) {
	if c.transfer != nil || time.Since(c.lastRefresh) < 12*time.Second || ctx.Err() != nil || c.remote.currentIdentity() == nil {
		return
	}
	previous := c.remote.updates
	c.lastRefresh = time.Now()
	if err := s.syncCloudLocked(ctx, c, cloudScheduled); err != nil && ctx.Err() == nil && !errors.Is(err, context.Canceled) {
		s.recordBackgroundLog("后台远程配置同步", err)
	}
	if previous != c.remote.updates {
		s.notifyDesktop()
	}
}

func (s *Service) syncCloudLocked(ctx context.Context, c *cloudSession, mode cloudSyncMode) error {
	id := c.remote.currentIdentity()
	if id == nil {
		return errors.New("请先登记")
	}
	if mode == cloudTransition {
		c.cancelTransferLocked()
		change, err := c.remote.Sync(ctx, s.proxyURL())
		if err != nil {
			return err
		}
		return s.acceptCloudLocked(ctx, c, c.active(), change, mode)
	}
	ctx, finish := c.beginTransferLocked(ctx)
	defer finish()
	if mode == cloudManual {
		if err := s.tracker.Flush(ctx); err != nil {
			return err
		}
		if err := s.deliverUsageLocked(ctx, c); err != nil {
			return err
		}
	}
	// Bind before yielding. A newer action cancels this transfer even if
	// the replacement device or subscription has the identical name.
	proxy, seed := s.proxyURL(), c.account.GetDeviceSeed()
	s.opMu.Unlock()
	data, err := c.remote.fetchConfig(ctx, proxy, *id, seed)
	s.opMu.Lock()
	if ctx.Err() != nil || c.ctx.Err() != nil || s.cloud.Load() != c || s.closing.Load() {
		return context.Canceled
	}
	if err != nil {
		return err
	}
	if current := c.remote.currentIdentity(); current == nil || *current != *id {
		return context.Canceled
	}
	change, err := c.remote.parseResponse(data, *id)
	if err != nil {
		return err
	}
	return s.acceptCloudLocked(ctx, c, c.active(), change, mode)
}

func (s *Service) acceptCloudLocked(ctx context.Context, c *cloudSession, before ActiveRemoteConfigSnapshot, change *remoteConfigCache, mode cloudSyncMode) error {
	if change == nil {
		return errors.New("请先登记")
	}
	after := change.snapshot()
	if err := s.routeCloudLocked(ctx, before, after, mode, func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return c.remote.commit(change)
	}); err != nil {
		return err
	}
	c.lastRefresh = time.Now()
	beforeSub := ""
	if before.Config != nil {
		beforeSub = strings.TrimSpace(before.Config.SubscriptionURL)
	}
	afterSub := ""
	if after.Config != nil {
		afterSub = strings.TrimSpace(after.Config.SubscriptionURL)
	}
	if beforeSub != afterSub {
		if local, readErr := s.settings.Read(); readErr == nil {
			s.reconcileUserinfoCacheLocked(local, after)
			s.reconcileSubscriptionFiles(withCloudConfig(local, before), withCloudConfig(local, after))
		}
	}
	if mode == cloudManual || !sameRoutes(before.Config, after.Config) {
		s.bumpSubscriptionRevision()
	}
	if ResolveNodeSelectionPolicy(before.Config) != ResolveNodeSelectionPolicy(after.Config) && s.isRunning() && !s.closing.Load() {
		if st, err := s.settings.Read(); err == nil && st.Strategy == "auto" {
			s.cancelAutomaticLocked()
			go s.reselectAutoForCloudPolicy(c)
		}
	}
	return nil
}

func (s *Service) reselectAutoForCloudPolicy(c *cloudSession) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.closing.Load() || !s.isRunning() || s.cloud.Load() != c || c.ctx.Err() != nil {
		return
	}
	st, err := s.settings.Read()
	if err != nil || st.Strategy != "auto" {
		return
	}
	s.cancelAutomaticLocked()
	opCtx, done := s.withOperation(c.ctx, nil)
	defer done()
	ctx, cancel := context.WithTimeout(opCtx, 15*time.Second)
	defer cancel()
	if _, err := s.runAutomaticLocked(ctx, automaticChoice{}); err != nil {
		if ctx.Err() == nil && !errors.Is(err, context.Canceled) {
			s.recordBackgroundLog("云端地区策略重选节点", err)
		}
		return
	}
	s.notifyDesktop()
}

func sameRoutes(a, b *RemoteControlConfig) bool {
	if a == nil {
		a = &RemoteControlConfig{}
	}
	if b == nil {
		b = &RemoteControlConfig{}
	}
	return a.SubscriptionURL == b.SubscriptionURL && a.RuleProfile == b.RuleProfile &&
		slices.Equal(a.DirectRules, b.DirectRules) && slices.Equal(a.ProxyRules, b.ProxyRules)
}

// Only rule changes and subscriptions affect the running configuration.
// Notice text, account labels and permissions do not require a new core.
func (s *Service) routeCloudLocked(ctx context.Context, before, after ActiveRemoteConfigSnapshot, mode cloudSyncMode, commit func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.isRunning() && (mode == cloudManual || !sameRoutes(before.Config, after.Config)) {
		local, err := s.settings.Read()
		if err != nil {
			return err
		}
		target := withCloudConfig(local, after)
		switch {
		case !target.HasActiveSource():
			if err = s.stopLocked(ctx); err != nil {
				return err
			}
		default:
			source := currentSubscription
			if mode == cloudManual {
				source = refreshSubscription
			} else if target.EffectiveSourceKey() != s.mihomo.LoadedSubscriptionURL() {
				source = refreshSubscription
				if target.RemoteSubscriptionURL == "" {
					source = preferSavedSubscription
				}
			}
			var response *subscriptionResponse
			if source == refreshSubscription && mode != cloudTransition && target.ManualNodeLinks() == "" {
				if mode == cloudScheduled && s.subscriptionCancel != nil {
					return context.Canceled
				}
				address := target.SubscriptionURL
				response, err = s.fetchSubscriptionLocked(ctx, address)
				if err != nil {
					return err
				}
				local, err = s.settings.Read()
				if err != nil {
					return err
				}
				target = withCloudConfig(local, after)
				if !s.isRunning() || s.closing.Load() || target.SubscriptionURL != address {
					return context.Canceled
				}
			}
			if err = s.reloadSubscription(ctx, target, after.Config, source, commit, response); err != nil {
				return err
			}
			s.recordAcceptedSubscriptionMetadata(target)
			return nil
		}
	}
	if commit != nil {
		return commit()
	}
	return nil
}

func (c *cloudSession) bind(ctx context.Context) (context.Context, func()) {
	if c == nil {
		return ctx, func() {}
	}
	bound, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(c.ctx, cancel)
	if c.ctx.Err() != nil {
		cancel()
	}
	return bound, func() { stop(); cancel() }
}

func (s *Service) cloudAction(ctx context.Context, method string, args []json.RawMessage) error {
	if method != "wakeRemoteConfig" {
		defer s.notifyDesktop()
	}
	if method == "setCloudEnabled" {
		if len(args) != 1 || (string(args[0]) != "true" && string(args[0]) != "false") {
			return errors.New("云服务开关无效")
		}
		return s.setCloudEnabled(ctx, string(args[0]) == "true")
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	c := s.cloud.Load()
	if c == nil || c.ctx.Err() != nil || s.closing.Load() {
		if method == "wakeRemoteConfig" {
			return nil
		}
		return errors.New("云服务未启用")
	}
	ctx, cancel := c.bind(ctx)
	defer cancel()
	if method != "wakeRemoteConfig" && method != "syncRemoteConfig" {
		c.cancelTransferLocked()
	}
	switch method {
	case "saveCloudConfig":
		var in struct {
			SubscriptionURL *string `json:"subscriptionUrl"`
			RuleProfile     *string `json:"ruleProfile"`
		}
		if len(args) < 1 || json.Unmarshal(args[0], &in) != nil || in.SubscriptionURL == nil && in.RuleProfile == nil {
			return errors.New("请先修改配置")
		}
		if err := validateSubscription(in.SubscriptionURL); err != nil {
			return err
		}
		if in.RuleProfile != nil && *in.RuleProfile != "subscription" && *in.RuleProfile != "ruleset" {
			return errors.New("请选择规则来源")
		}
		active := c.active()
		if !active.Ready || !active.CanEditManagedConfig {
			return errors.New("当前云端配置只读")
		}
		change, err := c.remote.UpdateUserConfig(ctx, in.SubscriptionURL, in.RuleProfile, s.proxyURL())
		if err != nil {
			return err
		}
		return s.acceptCloudLocked(ctx, c, c.active(), change, cloudTransition)
	case "registerTrafficIdentity":
		var in TrafficRegistrationInput
		if len(args) != 1 || json.Unmarshal(args[0], &in) != nil {
			return errors.New("登记参数无效")
		}
		return s.registerLocked(ctx, c, in)
	case "acknowledgeUserNotice":
		var rev int64
		if len(args) != 1 || json.Unmarshal(args[0], &rev) != nil {
			return errors.New("通知版本无效")
		}
		_, err := c.remote.AcknowledgeNotice(ctx, rev, s.proxyURL())
		return err
	case "wakeRemoteConfig":
		s.refreshCloudLocked(ctx, c)
		return nil
	case "syncRemoteConfig":
		err := s.syncCloudLocked(ctx, c, cloudManual)
		if err != nil && ctx.Err() == nil && c.remote.currentIdentity() != nil && !c.active().Ready {
			return errors.Join(errCloudNeedsChoice, err)
		}
		if err == nil {
			s.clearLastError()
		}
		return err
	}
	return errors.New("此操作不可用")
}
