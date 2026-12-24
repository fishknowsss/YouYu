package biz

import (
	"context"
	"errors"
)

// A repair is serialized with settings changes, sleep, stop and update. An
// unfinished stop always wins over the earlier intent to be connected.
func (s *Service) repair(ctx context.Context) (AppSnapshot, error) {
	s.opMu.Lock()
	defer s.opMu.Unlock()
	if err := ctx.Err(); err != nil {
		return AppSnapshot{}, err
	}
	s.stateMu.Lock()
	recovering, running, tunnel := s.recoveryNeeded, s.status == "running", s.tunnelActive
	busy := s.installing || s.sleeping
	previous := s.lastError
	s.stateMu.Unlock()
	if busy || s.closing.Load() {
		return AppSnapshot{}, errors.New("稍后再试")
	}

	issue := ClassifyDiagnosticIssue(previous)
	var err error
	switch {
	case recovering || running && !s.mihomo.IsRunning():
		err = s.stopLocked(ctx)
	case issue == "subscription":
		// Stage while stopped or update in place. The previous subscription
		// and running session survive a rejected or cancelled response.
		err = s.refreshLoadedSubscriptionLocked(ctx)
	case !running:
		err = s.restoreNetwork(ctx)
		if err == nil && issue == "kernel" {
			err = s.mihomo.verifyBinary()
		}
	default:
		err = s.repairSession(ctx, issue, tunnel)
	}
	if err != nil {
		return AppSnapshot{}, err
	}
	if err = ctx.Err(); err != nil {
		return AppSnapshot{}, err
	}
	// A network repair cannot clear a concurrent fault or fix an account.
	if recovering || issue == "subscription" || issue == "system-proxy" || issue == "network" || issue == "dns" || issue == "kernel" {
		s.stateMu.Lock()
		if previous == s.lastError {
			s.lastError = ""
		}
		s.stateMu.Unlock()
	}
	return s.ReadSnapshot(ctx)
}

func (s *Service) repairSession(ctx context.Context, issue string, tunnel bool) error {
	if issue != "dns" {
		if err := s.refreshOwnedProxy(ctx); err != nil {
			return err
		}
	}
	if tunnel {
		if err := s.opts.TunnelCall(ctx, "status", s.mihomo.tunnelTarget()); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return errors.Join(errors.New("系统隧道异常，请重新连接"), s.stopLocked(ctx))
		}
	}
	// This one controller request also tells us whether the core is alive.
	if err := s.mihomo.FlushDNSCache(ctx); err == nil {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// A DNS-only refresh normally touches no OS settings. Before any
	// fallback restart, make sure the active endpoint is still ours.
	if issue == "dns" && !tunnel {
		if err := s.refreshOwnedProxy(ctx); err != nil {
			return err
		}
	}
	if err := s.stopLocked(ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if tunnel {
		return errors.New("系统隧道已停止，请重新连接")
	}
	s.logs.Append("代理内核无法响应，正在从本机订阅恢复")
	return s.startFromLocked(ctx, currentSubscription)
}

// Only explicit repairs ask WinINET to refresh. Uplink notifications and
// ordinary startup do not need a registry audit.
func (s *Service) refreshOwnedProxy(ctx context.Context) error {
	if !s.systemProxyEnabled() {
		return nil
	}
	if platform, ok := s.platform.(interface {
		verifyOwnedProxy(context.Context, string, int) error
	}); ok {
		return platform.verifyOwnedProxy(ctx, s.proxyRec, s.mihomo.Ports().MixedPort)
	}
	if platform, ok := s.platform.(interface {
		RefreshSystemProxy(context.Context, int) error
	}); ok {
		return platform.RefreshSystemProxy(ctx, s.mihomo.Ports().MixedPort)
	}
	return s.rebindProxy(ctx)
}

// Called only by the native tray. A normal quit never creates a resume file.
// A pending stop, a changed system proxy or a privileged tunnel require a
// fresh user decision after the app restarts.
func (s *Service) CloseForRepair() error { return s.closeService(true) }

func (s *Service) repairCanResume() bool {
	s.stateMu.Lock()
	blocked := s.recoveryNeeded || s.installing || s.tunnelActive || s.sleeping
	s.stateMu.Unlock()
	return !blocked && s.isRunning() && s.refreshOwnedProxy(context.Background()) == nil
}
