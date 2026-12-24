package biz

import (
	"context"
	"encoding/json"
	"errors"
	"net"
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

const tunnelHealthCheckInterval = 5 * time.Second

func (s *Service) startNetworkWatch() {
	s.opsMu.Lock()
	if s.watchStop != nil {
		s.opsMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.watchStop = cancel
	s.opsMu.Unlock()
	go s.watchNetwork(ctx)
}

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
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
			delay = min(delay*4, time.Minute)
		}
	}
}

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
			err = s.checkNetworkHealthLocked(ctx, true)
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
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return
		}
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

func (s *Service) rebindLocked(ctx context.Context) error {
	opCtx, done := s.withOperation(ctx, nil)
	defer done()
	s.cancelAutomaticLocked()
	s.mihomo.resetNodes()
	s.clearNetworkOverview()
	defer s.notifyDesktop()
	settings, err := s.settings.Read()
	if err == nil && settings.TUNEnabled {
		snap := s.cloud.Load().active()
		target := withCloudConfig(settings, snap)
		if target.EffectiveSourceKey() != s.mihomo.LoadedSubscriptionURL() {
			err = errors.New("订阅已变化，请先刷新")
		} else {
			err = s.reloadSubscription(opCtx, target, snap.Config, currentSubscription, nil, nil)
		}
	}
	if err == nil && settings.SystemProxyEnabled {
		err = s.rebindProxy(opCtx)
	}
	if err != nil {
		if opCtx.Err() == nil && !errors.Is(err, context.Canceled) {
			s.recordError(err)
		}
		return err
	}
	_ = s.mihomo.FlushDNSCache(opCtx)
	_ = s.mihomo.CloseConnections(opCtx)
	return nil
}

func (s *Service) stopNetworkWatch() {
	s.opsMu.Lock()
	cancel := s.watchStop
	s.watchStop = nil
	s.opsMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Service) prepareSleep(ctx context.Context) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.stateMu.Lock()
	s.sleeping = true
	s.stateMu.Unlock()
	s.cancelDelayTestsLocked()
	s.mihomo.cacheMu.Lock()
	s.mihomo.cancelMeasurementsLocked()
	s.mihomo.cacheMu.Unlock()
	s.triggerScheduleReset()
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
		s.checkNetworkHealth(context.Background(), false)
	}
}

func (s *Service) tryCheckTunnelHealth(ctx context.Context) {
	now := time.Now()
	s.stateMu.Lock()
	due := s.tunnelActive && !s.installing && !s.sleeping &&
		s.platform.PlatformName() != "win32" &&
		(s.lastTunHealthAt.IsZero() || now.Sub(s.lastTunHealthAt) >= tunnelHealthCheckInterval)
	s.stateMu.Unlock()
	if !due || !s.isRunning() {
		return
	}
	if !s.opMu.TryLock() {
		return
	}
	defer s.opMu.Unlock()
	s.stateMu.Lock()
	if !s.lastTunHealthAt.IsZero() && time.Since(s.lastTunHealthAt) < tunnelHealthCheckInterval {
		s.stateMu.Unlock()
		return
	}
	s.lastTunHealthAt = time.Now()
	s.stateMu.Unlock()
	opCtx, done := s.withOperation(ctx, nil)
	defer done()
	_ = s.checkNetworkHealthLocked(opCtx, false)
}

func (s *Service) checkNetworkHealth(ctx context.Context, afterWake bool) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	s.checkNetworkHealthLocked(ctx, afterWake)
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
		s.triggerScheduleReset()
	}
	if recovering || installing || sleeping && !afterWake || s.closing.Load() || !s.isRunning() {
		return nil
	}
	var err error
	if afterWake {
		s.cancelAutomaticLocked()
		s.mihomo.resetNodes()
		if err = s.mihomo.FlushDNSCache(ctx); err != nil && ctx.Err() == nil {
			_, err = s.mihomo.readStats(ctx, false)
		}
	}
	if err == nil && tunActive {
		err = s.opts.TunnelCall(ctx, "status", s.mihomo.tunnelTarget())
		if err != nil && s.platform.PlatformName() == "darwin" && ctx.Err() == nil && !errors.Is(err, context.Canceled) {
			err = s.changeTunnel(ctx, true)
			if err == nil {
				s.logs.Append("系统隧道已恢复")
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
					s.recordError(e)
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
			s.recordError(e)
		}
		return e
	}
	return nil
}
