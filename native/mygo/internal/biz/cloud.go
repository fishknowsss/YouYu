package biz

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The only authority for opting in is a separate, explicitly written preference.
// Neither a migrated identity nor a previously managed subscription implies consent.
type cloudPreference struct {
	Version int  `json:"version"`
	Enabled bool `json:"enabled"`
}

type cloudSession struct {
	ctx      context.Context
	cancel   context.CancelFunc
	account  *TrafficStore
	remote   *RemoteConfigClient
	reporter *TrafficReporter
	lastWake time.Time // protected by Service.opMu
}

func (s *Service) loadCloudPreference() {
	data, err := os.ReadFile(filepath.Join(s.opts.DataDir, "cloud.json"))
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	var pref cloudPreference
	if err != nil || json.Unmarshal(data, &pref) != nil || pref.Version != 1 {
		s.logs.Append("云服务偏好无法读取，已使用本机设置")
		return
	}
	if pref.Enabled {
		session, err := s.newCloudSession()
		if err != nil {
			s.recordBackgroundLog("恢复云服务", err)
			return
		}
		s.cloud.Store(session)
		go s.runCloudTasks(session)
	}
}

func validateSubscription(raw *string) error {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil
	}
	address := strings.TrimSpace(*raw)
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || len(address) > 8192 ||
		(u.Scheme != "https" && !(u.Scheme == "http" && isLoopbackURL(address))) {
		return errors.New("请填写有效的 HTTPS 订阅地址")
	}
	return nil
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
		(u.Scheme != "https" && !(u.Scheme == "http" && isLoopbackURL(endpoint))) {
		return nil, errors.New("云服务地址不可用")
	}
	dir := filepath.Join(s.opts.DataDir, "cloud")
	store := NewTrafficStore(dir, s.platform)
	if err := store.loadAccount(); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	session := &cloudSession{
		account: store, ctx: ctx, cancel: cancel,
		remote:   NewRemoteConfigClient(dir, endpoint, s.opts.AppVersion, store),
		reporter: &TrafficReporter{store: store, endpoint: strings.TrimRight(endpoint, "/"), appVersion: s.opts.AppVersion, getProxyURL: s.proxyURL, deviceKey: s.opts.DeviceKey},
	}
	return session, nil
}

// All network operations are serialized with settings, stop and identity changes.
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
		if c.remote.currentIdentity() != nil {
			ctx, cancel := s.withOperation(c.ctx, nil)
			if report {
				if err := c.reporter.ReportPending(ctx); err != nil && ctx.Err() == nil {
					s.recordBackgroundLog("后台流量补偿上报", err)
				}
			} else if err := s.syncCloudLocked(ctx, c, false); err != nil && ctx.Err() == nil {
				s.recordBackgroundLog("后台远程配置同步", err)
			}
			cancel()
			s.notifyDesktop()
		}
		s.opMu.Unlock()
	}
}

func (s *Service) setCloudEnabled(ctx context.Context, enabled bool) error {
	if !enabled {
		if c := s.cloud.Load(); c != nil {
			c.cancel()
		}
	}
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if s.closing.Load() {
		return errors.New("应用正在退出")
	}
	old := s.cloud.Load()
	if (old != nil) == enabled {
		return nil
	}
	var next *cloudSession
	var err error
	if enabled {
		next, err = s.newCloudSession()
		if err != nil {
			return err
		}
	}
	success := false
	defer func() {
		if success {
			return
		}
		if next != nil {
			next.cancel()
		}
		if old != nil {
			// A failed persistence/cleanup must not leave a canceled session enabled.
			resumed := *old
			resumed.ctx, resumed.cancel = context.WithCancel(context.Background())
			s.cloud.Store(&resumed)
			go s.runCloudTasks(&resumed)
		}
	}()
	restart := s.isRunning() && (old.active().Binding != "" || next.active().Binding != "")
	if restart {
		if err = s.stopLocked(ctx); err != nil {
			return err
		}
	}
	if old != nil {
		if err = old.account.Flush(); err != nil {
			return errors.New("请先保存当前用户的流量记录")
		}
	}
	if err = writeJSONAtomic(filepath.Join(s.opts.DataDir, "cloud.json"), cloudPreference{Version: 1, Enabled: enabled}); err != nil {
		if restart {
			_ = s.startLocked(ctx)
		}
		return errors.New("无法保存云服务偏好")
	}
	s.cloud.Store(next)
	success = true
	if next != nil {
		go s.runCloudTasks(next)
	}
	s.clearLastError()
	s.bumpSubscriptionRevision()
	if restart {
		settings, err := s.settings.Read()
		if err != nil {
			return err
		}
		if withCloudConfig(settings, next.active()).SubscriptionURL != "" {
			if err = s.startLocked(ctx); err != nil {
				s.recordError(err)
			}
		}
	}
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
	if c := s.cloud.Load(); c != nil {
		if err := c.account.AddTraffic(up, down, node, ms, now); err != nil {
			s.recordError(errors.New("云端用量暂未保存"))
		}
	}
}

func (s *Service) registerLocked(ctx context.Context, c *cloudSession, in TrafficRegistrationInput) error {
	if strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Passphrase) == "" {
		return errors.New("请填写姓名和口令")
	}
	wasRunning := s.isRunning()
	if wasRunning {
		if err := s.stopLocked(ctx); err != nil {
			return err
		}
		defer func() {
			if !s.closing.Load() && ctx.Err() == nil {
				if err := s.startLocked(ctx); err != nil {
					s.recordError(err)
				}
			}
		}()
	}
	if prev, _ := c.account.Snapshot(time.Now()); prev != nil && prev.VerificationStatus != "pending" {
		if err := c.reporter.ReportPending(ctx); err != nil {
			return errors.New("当前用户用量尚未同步")
		}
		_, st := c.account.Snapshot(time.Now())
		if st.PendingUpload > 0 || st.PendingDownload > 0 {
			return errors.New("当前用户用量尚未同步")
		}
	}
	if _, err := c.reporter.Register(ctx, in); err != nil {
		return err
	}
	s.clearLastError()
	s.bumpSubscriptionRevision()
	if _, _, err := c.remote.Sync(ctx, s.proxyURL()); err != nil {
		s.recordBackgroundLog("后台远程配置同步", err)
	}
	return nil
}

func (s *Service) syncCloudLocked(ctx context.Context, c *cloudSession, manual bool) error {
	if c.remote.currentIdentity() == nil {
		return errors.New("请先登记")
	}
	if manual {
		if err := s.tracker.Flush(ctx); err != nil {
			return err
		}
		if err := c.reporter.ReportPending(ctx); err != nil {
			return err
		}
	}
	changed, _, err := c.remote.Sync(ctx, s.proxyURL())
	if err != nil {
		return err
	}
	if changed {
		s.bumpSubscriptionRevision()
		if s.isRunning() {
			return s.restartLocked(ctx)
		}
	} else if manual && s.isRunning() {
		return s.refreshLoadedSubscriptionLocked(ctx)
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
	defer s.notifyDesktop()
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
		changed, _, err := c.remote.UpdateUserConfig(ctx, in.SubscriptionURL, in.RuleProfile, s.proxyURL())
		if err != nil {
			return err
		}
		if changed {
			s.bumpSubscriptionRevision()
			if s.isRunning() {
				return s.restartLocked(ctx)
			}
		}
		return nil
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
		if time.Since(c.lastWake) >= 12*time.Second && c.remote.currentIdentity() != nil {
			c.lastWake = time.Now()
			if err := s.syncCloudLocked(ctx, c, false); err != nil && ctx.Err() == nil {
				s.recordBackgroundLog("后台远程配置同步", err)
			}
		}
		return nil
	case "syncRemoteConfig":
		err := s.syncCloudLocked(ctx, c, true)
		if err == nil {
			s.clearLastError()
		}
		return err
	}
	return errors.New("此操作不可用")
}
