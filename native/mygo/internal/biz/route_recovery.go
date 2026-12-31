package biz

import (
	"context"
	"slices"
	"time"
)

// A burst wakes the existing tracker between ten-second samples. Only
// three final TCP failures on a group using our current leaf merit a probe.
func (c controllerStats) failedRoute(node string) bool {
	if c.FailedLeaf != "" && c.FailedLeaf != node {
		return false
	}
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
	downloads  releaseRecovery
}

type releaseTransfer struct {
	Node    string `json:"node"`
	Started int64  `json:"started"`
	Bytes   int64  `json:"bytes"`
}

type releaseRecovery struct {
	since      int64
	last       releaseTransfer
	sampled    time.Time
	nextCheck  time.Time
	avoidUntil map[string]time.Time
}

// Two progressing samples of one real transfer distinguish a slow download
// from an idle keep-alive, a small completed file or a slow initial handshake.
// Match the release preflight's default speed without generating test traffic.
func (r *releaseRecovery) observe(x releaseTransfer, now time.Time) bool {
	const minRate = 64 << 10
	prev, gap := r.last, now.Sub(r.sampled)
	r.last, r.sampled = x, now
	age := now.Sub(time.UnixMilli(x.Started))
	return x.Node != "" && !builtInProxyNames[x.Node] && x.Node == prev.Node &&
		x.Started == prev.Started && gap >= 5*time.Second && gap <= 15*time.Second &&
		age >= 12*time.Second && age <= 35*time.Second && x.Bytes >= 32<<10 &&
		x.Bytes > prev.Bytes && x.Bytes < minRate*age.Milliseconds()/1000 &&
		x.Bytes-prev.Bytes < minRate*gap.Milliseconds()/1000 && !now.Before(r.nextCheck)
}

func (m *MihomoProcess) slowRelease(x releaseTransfer, now time.Time) bool {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	r := &m.failover.downloads
	return x.Started > max(m.failover.since, r.since) && r.observe(x, now)
}

// The default target is the original group. Only a temporary override
// points directly to a leaf. Keep normal recovery for a dead primary.
func (s *Service) recoverReleaseDial(stats controllerStats, node string) {
	target := stats.Selected[releaseGroup]
	if stats.FailedLeaf != "" && stats.FailedLeaf != target && stats.FailedLeaf != node {
		return
	}
	if _, followsGroup := stats.Selected[target]; !followsGroup {
		s.recoverRelease(releaseTransfer{Node: target}, stats.FailedAt)
		return
	}
	// An override's last failure can still be visible after falling back.
	m := s.mihomo
	m.cacheMu.Lock()
	since := m.failover.downloads.since
	m.cacheMu.Unlock()
	if stats.FailedAt > since && stats.failedRoute(node) {
		s.recoverFailedRoute(node, stats.FailedAt, !stats.FailedBurst)
	}
}

func (s *Service) recoverRelease(x releaseTransfer, failedAt int64) {
	if !s.lifecycleMu.TryLock() {
		return
	}
	defer s.lifecycleMu.Unlock()
	if s.hasAutoCancel() || s.closing.Load() || !s.isRunning() {
		return
	}
	s.stateMu.Lock()
	busy := s.installing || s.sleeping
	s.stateMu.Unlock()
	st, err := s.settings.Read()
	if busy || err != nil || st.Mode != "rule" || !st.AutoFailover || st.Strategy != "auto" || st.RuleProfile != "ruleset" {
		return
	}
	m, now := s.mihomo, time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	m.cacheMu.Lock()
	r := &m.failover.downloads
	// Three failed dials on an override restore the original route immediately,
	// even during cooldown. An old failure must not undo a newer selection.
	if failedAt != 0 {
		since := max(m.failover.since, r.since)
		m.cacheMu.Unlock()
		if failedAt > since && now.Sub(time.UnixMilli(failedAt)) <= 15*time.Second && m.switchRelease(ctx, x.Node, "") == nil {
			s.logs.Append("GitHub 下载节点连接失败，已恢复原线路")
			s.tests.reset(false)
			s.notifyDesktop()
		}
		return
	}
	if r.last != x || now.Before(r.nextCheck) || len(m.pendingDelays) != 0 {
		m.cacheMu.Unlock()
		return
	}
	r.nextCheck = now.Add(30 * time.Second)
	if r.avoidUntil == nil {
		r.avoidUntil = make(map[string]time.Time)
	}
	r.avoidUntil[x.Node] = now.Add(15 * time.Minute)
	avoid := make(map[string]bool)
	for name, expires := range r.avoidUntil {
		if expires.After(now) {
			avoid[name] = true
		} else {
			delete(r.avoidUntil, name)
		}
	}
	m.cacheMu.Unlock()
	if _, err := s.runAutomaticLocked(ctx, automaticChoice{download: x.Node, avoid: avoid}); err != nil && ctx.Err() == nil && err != context.Canceled {
		s.logs.Append("GitHub 下载持续较慢，未能切换下载线路")
	}
}

// A full subscription can expose other nodes for unrelated services.
// Only consider leaves reachable through the original GitHub selector.
func (m *MihomoProcess) limitReleaseCandidates(ctx context.Context, from string, avoid map[string]bool) error {
	groups, err := m.readGroups(ctx)
	if err != nil {
		return err
	}
	group := groups[releaseGroup]
	if !group.releaseSelector(releaseGroup) || resolveProxyNode(groups, releaseGroup, map[string]bool{}) != from {
		return context.Canceled
	}
	members := groupMembers{groups: groups}
	allowed := make(map[string]bool)
	for _, name := range members.collect(group.All[:1]) {
		allowed[name] = true
	}
	for _, name := range group.All[1:] {
		if !allowed[name] {
			avoid[name] = true
		}
	}
	return nil
}

func (m *MihomoProcess) switchRelease(ctx context.Context, from, to string) error {
	groups, err := m.readGroups(ctx)
	if err != nil {
		return err
	}
	group := groups[releaseGroup]
	if !group.releaseSelector(releaseGroup) || from == "" {
		return context.Canceled
	}
	if to == "" {
		if group.Now != from || group.Now == group.All[0] {
			return context.Canceled
		}
		to = group.All[0]
	} else {
		members := groupMembers{groups: groups}
		if to == from || !slices.Contains(group.All, to) || resolveProxyNode(groups, releaseGroup, map[string]bool{}) != from ||
			!slices.Contains(members.collect(group.All[:1]), to) {
			return context.Canceled
		}
	}
	if err := m.setGroup(ctx, releaseGroup, to); err != nil {
		return err
	}
	m.cacheMu.Lock()
	m.failover.downloads.since = time.Now().UnixMilli()
	m.cacheMu.Unlock()
	return nil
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
func (s *Service) recoverFailedRoute(node string, at int64, jitter ...bool) {
	if !s.lifecycleMu.TryLock() {
		return
	}
	defer s.lifecycleMu.Unlock()
	if s.hasAutoCancel() || s.closing.Load() || !s.isRunning() {
		return
	}
	s.stateMu.Lock()
	allowed := !s.installing && !s.sleeping && s.lastNode == node
	tunnel := s.tunnelActive
	s.stateMu.Unlock()
	if !allowed || s.stopRequested.Load() || time.Since(time.UnixMilli(at)) > 15*time.Second {
		return
	}
	st, err := s.settings.Read()
	if err != nil || st.Mode == "direct" {
		return
	}
	if tunnel && st.TUNEnabled && s.platform.PlatformName() == "win32" {
		ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
		defer cancel()
		changed, err := s.reconcileTunnelUplinkLocked(ctx)
		if changed {
			s.logs.Append("已更新隧道出口网卡，保留原节点")
		}
		if err != nil || changed {
			return
		}
	}
	if !st.AutoFailover || st.Strategy != "auto" {
		return
	}
	avoid := s.mihomo.recoveryCandidates(node, at, time.Now())
	if avoid == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	_, _ = s.runAutomaticLocked(ctx, automaticChoice{failed: node, jitter: len(jitter) > 0 && jitter[0], avoid: avoid})
}
