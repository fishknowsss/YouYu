package biz

import (
	"context"
	"time"
)

// The tracker already samples the selected path every ten seconds. Only
// three final TCP failures on a group using our current leaf merit a probe.
func (c controllerStats) failedRoute(node string) bool {
	if node == "" || builtInProxyNames[node] || node == "DIRECT" || c.FailedGroup == "" {
		return false
	}
	name := c.FailedGroup
	for range len(c.Selected) {
		next := c.Selected[name]
		if next == "" {
			return false
		}
		if next == node {
			return true
		}
		name = next
	}
	return false
}

// Scoped to one live configuration and network generation under cacheMu.
type routeRecovery struct {
	since      int64
	nextCheck  time.Time
	avoidUntil map[string]time.Time
}

func (m *MihomoProcess) recoveryCandidates(node string, at int64, now time.Time) map[string]bool {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	f := &m.failover
	if at <= f.since || now.Before(f.nextCheck) || now.Sub(time.UnixMilli(at)) > 15*time.Second || len(m.pendingDelays) > 0 {
		return nil
	}
	f.since = at
	f.nextCheck = now.Add(30 * time.Second)
	avoid := map[string]bool{node: true}
	for name, expires := range f.avoidUntil {
		if expires.After(now) {
			avoid[name] = true
		} else {
			delete(f.avoidUntil, name)
		}
	}
	return avoid
}

func (m *MihomoProcess) markFailed(generation uint64, node string) {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	if m.generation != generation {
		return
	}
	if m.failover.avoidUntil == nil {
		m.failover.avoidUntil = make(map[string]time.Time)
	}
	m.failover.avoidUntil[node] = time.Now().Add(15 * time.Minute)
}

// An explicit action always wins. A broken site must not move the user:
// first try the active proxy itself. Background failover changes new dials
// only, without persisting a manual choice or closing healthy streams.
func (s *Service) recoverFailedRoute(node string, at int64) {
	if !s.opMu.TryLock() {
		return
	}
	defer s.opMu.Unlock()
	if s.autoCancel != nil || s.closing.Load() || !s.isRunning() {
		return
	}
	s.stateMu.Lock()
	allowed := !s.installing && !s.sleeping && s.lastNode == node
	s.stateMu.Unlock()
	if !allowed {
		return
	}
	st, err := s.settings.Read()
	if err != nil || st.Strategy != "auto" || st.Mode == "direct" {
		return
	}
	avoid := s.mihomo.recoveryCandidates(node, at, time.Now())
	if avoid == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	_, _ = s.runAutomaticLocked(ctx, node, avoid)
}
