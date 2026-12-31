package biz

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func isPrivateIPv4(ip net.IP) bool {
	return ip[0] == 10 || (ip[0] == 172 && ip[1] >= 16 && ip[1] <= 31) || (ip[0] == 192 && ip[1] == 168)
}

func isVirtualLANInterface(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return false
	}
	if tunnelIfaceRe.MatchString(lower) {
		return true
	}
	for _, token := range []string{
		"vethernet", "vmnet", "vmware", "virtualbox", "vboxnet",
		"docker", "wsl", "hyper-v", "tailscale", "zerotier", "hamachi", "radmin",
	} {
		if strings.Contains(lower, token) {
			return true
		}
	}
	return false
}

func listLANIPv4Addresses() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	seen := make(map[string]bool)
	var privateIPs, otherIPs []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagPointToPoint != 0 {
			continue
		}
		if isVirtualLANInterface(iface.Name) {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			var ip net.IP
			switch v := addr.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			ip4 := ip.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() || ip4.IsLinkLocalMulticast() || ip4.IsMulticast() || ip4.IsUnspecified() {
				continue
			}
			// Exclude Clash fake-ip pool (198.18.0.0/15).
			if ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19) {
				continue
			}
			text := ip4.String()
			if seen[text] {
				continue
			}
			seen[text] = true
			if isPrivateIPv4(ip4) {
				privateIPs = append(privateIPs, text)
			} else {
				otherIPs = append(otherIPs, text)
			}
		}
	}
	slices.Sort(privateIPs)
	slices.Sort(otherIPs)
	out := append(privateIPs, otherIPs...)
	if len(out) == 0 {
		return nil
	}
	return out
}

func parseNetworkEvent(line string) (uplink string, disconnected bool) {
	if line == "[]" {
		return "", true
	}
	var obj struct {
		Services []string `json:"services"`
		Uplink   string   `json:"uplink"`
	}
	if json.Unmarshal([]byte(line), &obj) == nil && (obj.Services != nil || obj.Uplink != "") {
		uplink = strings.TrimSpace(obj.Uplink)
		return uplink, len(obj.Services) == 0 && uplink == ""
	}
	return "", false
}

const tunnelHealthCheckInterval = 5 * time.Second

func (s *Service) signalUpdateReady() {
	if s.opts.OnUpdateReady != nil {
		s.opts.OnUpdateReady()
	}
}

// When a direct check fails with the core stopped, temporarily subscribe to
// the same OS notifications. Restart on session transitions because macOS
// supplies a proxy ownership journal only to the active session watcher.
func (s *Service) WatchUpdateRecovery(on bool) {
	s.opsMu.Lock()
	defer s.opsMu.Unlock()
	if s.updateWatch == on {
		return
	}
	s.updateWatch = on
	if !s.sessionWatch {
		s.resetNetworkWatchLocked()
	}
}

func (s *Service) startNetworkWatch() {
	s.opsMu.Lock()
	if !s.sessionWatch {
		s.sessionWatch = true
		s.resetNetworkWatchLocked()
	}
	s.opsMu.Unlock()
	s.signalUpdateReady()
}

func (s *Service) resetNetworkWatchLocked() {
	if s.watchStop != nil {
		s.watchStop()
		s.watchStop = nil
	}
	if s.closing.Load() || !s.sessionWatch && !s.updateWatch {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	var journal string
	if s.sessionWatch {
		// The proxy may be enabled before the watcher's first network event.
		journal = s.proxyRec
	}
	s.watchStop = cancel
	go s.watchNetwork(ctx, journal)
}

func (s *Service) watchNetwork(ctx context.Context, journal string) {
	emit := s.networkEvents(ctx)
	delay := time.Second
	for ctx.Err() == nil {
		started := time.Now()
		err := s.platform.WatchNetwork(ctx, journal, emit)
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
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
			delay = min(delay*4, time.Minute)
		}
	}
}

func (s *Service) networkEvents(ctx context.Context) func(string) {
	applied := ""
	pending := false
	return func(line string) {
		if line == "" || ctx.Err() != nil {
			return
		}
		uplink, disconnected := parseNetworkEvent(line)
		if disconnected {
			pending = true
			return
		}
		s.lifecycleMu.Lock()
		defer s.lifecycleMu.Unlock()
		if ctx.Err() != nil || s.closing.Load() {
			return
		}
		// Authorization, repair or passive recovery can change the binding
		// without a matching notification. Check it even on duplicate events.
		running := s.isRunning()
		var bound string
		if running {
			bound = s.mihomo.LoadedInterface()
		}
		stable := !pending && s.networkFailure == 0 && (bound == "" || uplink == "" || bound == uplink)
		if stable && (applied == "" || line == applied) {
			applied = line
			return
		}
		if !running {
			applied, pending = line, false
			s.signalUpdateReady()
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
		if stable && changedDNSOnly(applied, line) {
			s.invalidateNetwork(true)
			flushCtx, done := s.withOperation(ctx, nil)
			err = s.mihomo.FlushDNSCache(flushCtx)
			done()
			if err != nil && ctx.Err() == nil && !errors.Is(err, context.Canceled) {
				s.recordBackgroundLog("刷新系统 DNS", err)
			}
		} else if line == applied {
			healthCtx, done := s.withOperation(ctx, nil)
			err = s.checkNetworkHealthLocked(healthCtx, true)
			done()
			s.notifyDesktop()
		} else {
			err = s.rebindLocked(ctx)
			if err == nil {
				s.logs.Append("网络已切换，代理与路由已恢复")
			} else {
				applied = ""
			}
		}
		pending = err != nil
		if ctx.Err() != nil || pending {
			return
		}
		applied = line
		s.signalUpdateReady()
	}
}

func (s *Service) networkRecoveredLocked() {
	if s.networkFailure == 0 {
		return
	}
	s.stateMu.Lock()
	if s.errorCount == s.networkFailure {
		s.lastError = ""
	}
	s.stateMu.Unlock()
	s.networkFailure = 0
}

func (s *Service) rebindProxy(ctx context.Context) error {
	if !s.systemProxyEnabled() {
		return nil
	}
	if p, ok := s.platform.(interface {
		RebindSystemProxy(context.Context, string, int) error
	}); ok {
		return p.RebindSystemProxy(ctx, s.proxyRec, s.mihomo.Ports().MixedPort)
	}
	return nil
}

// A healthy relay can outlive its physical uplink. Reload only when the
// accepted configuration is still bound to another interface.
func (s *Service) reconcileTunnelUplinkLocked(ctx context.Context) (bool, error) {
	current, err := s.mihomo.readPhysicalUplink(ctx)
	if err != nil {
		return false, err
	}
	if current == "" {
		return false, errors.New("请先连接可用的物理网络")
	}
	if current == s.mihomo.LoadedInterface() {
		return false, nil
	}
	if err := s.rebindLocked(ctx); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Service) rebindLocked(ctx context.Context) error {
	opCtx, done := s.withOperation(ctx, nil)
	defer done()
	s.cancelAutomatic()
	s.mihomo.resetNodes()
	s.invalidateNetwork(true)
	defer s.notifyDesktop()
	settings, err := s.settings.Read()
	if err == nil && settings.TUNEnabled {
		if settings.EffectiveSourceKey() != s.mihomo.LoadedSubscriptionURL() {
			err = errors.New("订阅已变化，请先刷新")
		} else {
			err = s.reloadSubscription(opCtx, settings, currentSubscription, nil, nil)
		}
	}
	if err == nil && settings.SystemProxyEnabled {
		err = s.rebindProxy(opCtx)
	}
	if err != nil {
		if opCtx.Err() == nil && !errors.Is(err, context.Canceled) {
			s.networkFailure = s.recordError(err)
		}
		return err
	}
	// Existing TCP streams may still work when a second interface comes up.
	// Let the kernel retain them; new dials use the refreshed resolver.
	if err = s.mihomo.FlushDNSCache(opCtx); err != nil && opCtx.Err() == nil {
		s.recordBackgroundLog("网络切换后刷新域名缓存", err)
	}
	if opCtx.Err() == nil {
		s.networkRecoveredLocked()
	}
	return opCtx.Err()
}

func (s *Service) stopNetworkWatch() {
	s.opsMu.Lock()
	defer s.opsMu.Unlock()
	if s.sessionWatch || s.closing.Load() {
		s.sessionWatch = false
		s.resetNetworkWatchLocked()
	}
}

func (s *Service) prepareSleep(ctx context.Context) {
	s.cancelPendingOps()
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	s.stateMu.Lock()
	s.sleeping = true
	s.stateMu.Unlock()
	s.refreshTunnelMonitor()
	s.invalidateNetwork(true)
	s.cancelDelayTests()
	s.mihomo.cacheMu.Lock()
	s.mihomo.cancelMeasurementsLocked()
	s.mihomo.cacheMu.Unlock()
	s.triggerScheduleResetLocked()
	if s.isRunning() {
		if err := errors.Join(s.tracker.Flush(ctx), s.flushTraffic()); err != nil {
			s.recordError(errors.New("休眠前无法保存流量记录"))
			return
		}
		s.logs.Append("系统即将进入睡眠，已保存流量基线")
	}
}

func (s *Service) OnTunnelExit() {
	if !s.closing.Load() {
		ctx, done := s.withOperation(context.Background(), nil)
		defer done()
		s.checkNetworkHealth(ctx, false)
	}
}

// Called with lifecycleMu. The monitor belongs to an active macOS tunnel,
// independent of the renderer, and does not wake an idle or sleeping client.
func (s *Service) refreshTunnelMonitor() {
	s.stateMu.Lock()
	active := s.tunnelActive && s.status == "running" && !s.sleeping && !s.installing && !s.recoveryNeeded && !s.closing.Load() && s.platform.PlatformName() == "darwin"
	s.stateMu.Unlock()
	if !active {
		if s.tunWatchStop != nil {
			s.tunWatchStop()
			s.tunWatchStop = nil
		}
		return
	}
	if s.tunWatchStop != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.tunWatchStop = cancel
	go func() {
		ticker := time.NewTicker(tunnelHealthCheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.tryCheckTunnelHealth(ctx)
			}
		}
	}()
}

func (s *Service) tryCheckTunnelHealth(ctx context.Context) {
	if ctx.Err() != nil || !s.lifecycleMu.TryLock() {
		return
	}
	defer s.lifecycleMu.Unlock()
	opCtx, done := s.withOperation(ctx, nil)
	defer done()
	_ = s.checkNetworkHealthLocked(opCtx, false)
}

func (s *Service) checkNetworkHealth(ctx context.Context, afterWake bool) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	s.checkNetworkHealthLocked(ctx, afterWake)
}

// A failed cache operation alone cannot establish that the controller is down.
// Manual repair also needs a confirmed flush before reporting success.
func (m *MihomoProcess) flushDNSAndCheck(ctx context.Context, retry bool) (flushed bool, healthErr error) {
	if err := m.FlushDNSCache(ctx); err == nil || ctx.Err() != nil {
		return err == nil, err
	}
	if retry {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
	}
	if _, err := m.readStats(ctx, false); err != nil || !retry {
		return false, err
	}
	return m.FlushDNSCache(ctx) == nil, nil
}

func (s *Service) checkNetworkHealthLocked(ctx context.Context, afterWake bool) error {
	s.stateMu.Lock()
	installing, recovering := s.installing, s.recoveryNeeded
	tunActive := s.tunnelActive
	sleeping := s.sleeping
	if afterWake {
		s.sleeping = false
	}
	s.stateMu.Unlock()
	if afterWake && sleeping {
		s.triggerScheduleResetLocked()
		s.refreshTunnelMonitor()
	}
	if ctx.Err() != nil || recovering || installing || sleeping && !afterWake || s.closing.Load() || !s.isRunning() {
		return nil
	}
	var err error
	if afterWake {
		s.cancelAutomatic()
		s.mihomo.resetNodes()
		s.invalidateNetwork(true)
		_, err = s.mihomo.flushDNSAndCheck(ctx, false)
	}
	if err == nil && tunActive {
		err = s.opts.TunnelCall(ctx, "status", s.mihomo.tunnelTarget())
		if err != nil && s.platform.PlatformName() == "darwin" && ctx.Err() == nil && !errors.Is(err, context.Canceled) {
			ctx = context.WithValue(ctx, eventContextKey{}, randomHex(8))
			id, _ := ctx.Value(eventContextKey{}).(string)
			s.logs.journal.record(RuntimeEvent{ID: id, Category: "TUN", Stage: "后台检查", Level: "error", Message: "隧道异常", Reason: "状态查询失败", Error: err.Error()})
			s.recordBackgroundLog("系统隧道异常，尝试恢复", err)
			if err = s.changeTunnel(ctx, true); err == nil {
				err = s.opts.TunnelCall(ctx, "status", s.mihomo.tunnelTarget())
			}
			if err == nil {
				s.logs.journal.record(RuntimeEvent{ID: id, Category: "TUN", Stage: "复查", Message: "隧道已恢复", Attempt: 1, Outcome: "成功"})
				s.logs.Append("系统隧道已恢复")
				s.notifyDesktop()
			} else if ctx.Err() != nil || errors.Is(err, context.Canceled) {
				// A canceled helper request may already have stopped the tunnel.
				return errors.Join(err, s.stopLocked(context.Background()))
			}
		}
	}
	if err != nil {
		if ctx.Err() == nil && !errors.Is(err, context.Canceled) {
			s.recordError(err)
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
				if ctx.Err() == nil && !errors.Is(e, context.Canceled) {
					s.networkFailure = s.recordError(e)
				}
				return e
			}
			if current != prev {
				return s.rebindLocked(ctx)
			}
		}
	}
	if e := s.rebindProxy(ctx); e != nil {
		if ctx.Err() == nil && !errors.Is(e, context.Canceled) {
			s.networkFailure = s.recordError(e)
		}
		return e
	}
	s.networkRecoveredLocked()
	return nil
}

func (s *Service) needsLaunchNetwork(st AppSettings) bool {
	if st.TUNEnabled {
		return true
	}
	if st.ManualNodeLinks() != "" || st.LocalYAMLID() != "" {
		return false
	}
	_, err := os.Lstat(filepath.Join(s.mihomo.workDir(), subscriptionCacheName(st.EffectiveSourceKey())))
	return errors.Is(err, os.ErrNotExist)
}

// Login can precede DHCP. Leave time for the normal launch even if the
// physical adapter cannot be identified (for example a VPN-only profile).
func (s *Service) waitForLaunchNetwork(ctx context.Context) {
	wait, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	for delay := 250 * time.Millisecond; wait.Err() == nil && !s.stopRequested.Load() && !s.closing.Load(); delay = min(2*delay, 2*time.Second) {
		if name, err := s.platform.ResolvePhysicalUplink(wait); err == nil && name != "" {
			return
		}
		select {
		case <-wait.Done():
			return
		case <-time.After(delay):
		}
	}
}

func changedDNSOnly(before, after string) bool {
	var a, b struct {
		Services           []string
		Uplink, Route, DNS string
	}
	if before == "" || json.Unmarshal([]byte(before), &a) != nil || json.Unmarshal([]byte(after), &b) != nil {
		return false
	}
	return a.Uplink != "" && a.Uplink == b.Uplink && slices.Equal(a.Services, b.Services) &&
		a.Route != "" && a.Route == b.Route && a.DNS != b.DNS && b.DNS != ""
}
