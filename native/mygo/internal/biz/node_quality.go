package biz

import (
	"cmp"
	"encoding/hex"
	"maps"
	"math"
	"slices"
	"time"
)

// Cumulative counters from the authenticated controller. Repeated reads do
// not consume activity needed by the tracker or other readers.
type dialTotals struct {
	Success, Failed, Timeout, ElapsedMS, SquaredMS, At int64
}

type routeQuality struct {
	DialAt    int64   `json:"dialAt,omitempty"`
	Dials     int     `json:"dials,omitempty"`
	Failures  float64 `json:"failures,omitempty"`
	Timeouts  float64 `json:"timeouts,omitempty"`
	Connect   float64 `json:"connect,omitempty"`
	Variation float64 `json:"variation,omitempty"`
	TestAt    int64   `json:"testAt,omitempty"`
	Tests     int     `json:"tests,omitempty"`
	Misses    float64 `json:"misses,omitempty"`
	RTT       float64 `json:"rtt,omitempty"`
	Jitter    float64 `json:"jitter,omitempty"`
}

func (q routeQuality) observe(now, prev dialTotals) routeQuality {
	if now.At < prev.At || now.Success < prev.Success || now.Failed < prev.Failed || now.Timeout < prev.Timeout || now.ElapsedMS < prev.ElapsedMS || now.SquaredMS < prev.SquaredMS {
		prev = dialTotals{}
	}
	passed, failed := now.Success-prev.Success, now.Failed-prev.Failed
	n := float64(passed + failed)
	if n <= 0 {
		return q
	}
	if now.At-q.DialAt > int64(24*time.Hour/time.Millisecond) {
		q.Dials = 0
	}
	weight := n / (n + float64(min(q.Dials, 24)))
	q.Failures += (float64(failed)/n - q.Failures) * weight
	q.Timeouts += (float64(now.Timeout-prev.Timeout)/n - q.Timeouts) * weight
	if passed > 0 {
		mean := float64(now.ElapsedMS-prev.ElapsedMS) / float64(passed)
		spread := math.Sqrt(max(0, float64(now.SquaredMS-prev.SquaredMS)/float64(passed)-mean*mean))
		if q.Connect > 0 && q.Dials > 0 {
			spread = max(spread, math.Abs(mean-q.Connect))
		}
		q.Connect += (mean - q.Connect) * weight
		q.Variation += (spread - q.Variation) * weight
	}
	q.Dials = min(64, q.Dials+int(n))
	q.DialAt = now.At
	return q
}

func (q routeQuality) test(result NodeDelayResult, now int64) routeQuality {
	if now-q.TestAt > int64(24*time.Hour/time.Millisecond) {
		q.Tests = 0
	}
	weight := 1 / float64(1+min(q.Tests, 7))
	var miss float64
	if result.Delay <= 0 {
		miss = 1
	} else {
		if result.Unstable {
			miss = 0.5
		}
		rtt := float64(result.Delay)
		if q.RTT == 0 || q.Tests == 0 {
			q.RTT = rtt
			q.Jitter = 0
		}
		q.Jitter += (math.Abs(rtt-q.RTT) - q.Jitter) * weight
		q.RTT += (rtt - q.RTT) * weight
	}
	q.Misses += (miss - q.Misses) * weight
	q.Tests = min(16, q.Tests+1)
	q.TestAt = now
	return q
}

type selectionHistory struct {
	quality routeQuality
	mbps    float64
}

// The source document alone cannot identify externally refreshed providers.
func (m *MihomoProcess) providerIdentity() (string, bool) {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	if !m.hasProviders {
		return "", true
	}
	if m.catalog == nil || m.catalog.providerIdentity == "" {
		return "", false
	}
	return m.catalog.providerIdentity, true
}

func (s *Service) observeDials(stats controllerStats) {
	if len(stats.Dials) == 0 {
		return
	}
	m := s.mihomo
	m.cacheMu.Lock()
	if m.generation != stats.generation || m.replacing {
		m.cacheMu.Unlock()
		return
	}
	previous := m.lastDials
	m.lastDials = stats.Dials
	since := m.networkSince
	m.cacheMu.Unlock()
	identity, known := m.providerIdentity()
	if !known {
		return
	}
	s.history.mu.Lock()
	defer s.history.mu.Unlock()
	h := s.history.active
	if h == nil || h.Current.Hash == "" || h.Current.Provider != identity || !s.sameQualitySource(h) {
		return
	}
	for name, total := range stats.Dials {
		if total.At <= since || total == previous[name] {
			continue
		}
		if h.Current.Quality == nil {
			h.Current.Quality = make(map[string]routeQuality)
		}
		h.Current.Quality[name] = h.Current.Quality[name].observe(total, previous[name])
		s.history.dirty = h
	}
}

func (s *Service) checkpointQuality(force bool) {
	s.history.lockWriter()
	defer s.history.unlockWriter()
	if force || time.Since(s.history.saved) >= 2*time.Minute {
		s.flushQualityLocked()
	}
}

func (s *Service) sameQualitySource(h *subscriptionHistory) bool {
	m := s.mihomo
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.acceptedConfig != nil && m.loadedProfileID != "" && h.Current.Hash == hex.EncodeToString(m.acceptedConfig.content[:]) && h.id == m.loadedProfileID
}

func (s *Service) flushQualityLocked() {
	h := s.history.dirty
	s.history.dirty = nil
	if h == nil || s.history.active != h || !s.sameQualitySource(h) {
		return
	}
	if s.writeQualityLocked(h) != nil {
		if s.history.dirty == nil {
			s.history.dirty = h
		}
		s.logs.Append("近期线路统计暂未保存")
		return
	}
	s.history.saved = time.Now()
}

// The writer excludes changes to nodes, metadata and files. Only dial samples
// may still update the current quality map while this snapshot is saved.
func (s *Service) writeQualityLocked(h *subscriptionHistory) error {
	snapshot := *h
	snapshot.Current.Quality = maps.Clone(h.Current.Quality)
	s.history.mu.Unlock()
	defer s.history.mu.Lock()
	return writeJSONAtomic(historyPath(s.opts.DataDir, h.id), &snapshot)
}

func (s *Service) selectionPolicy(st AppSettings) NodeSelectionPolicy {
	policy := NodeSelectionPolicy{PreferredRegion: st.AutoRegion, RegionFallback: "global", history: make(map[string]selectionHistory)}
	if st.AutoFavoritesOnly {
		policy.favorites = make(map[string]bool, len(st.FavoriteNodes))
		for _, name := range st.FavoriteNodes {
			policy.favorites[name] = true
		}
	}
	m := s.mihomo
	m.cacheMu.Lock()
	policy.since = m.networkSince
	for name, until := range m.failover.avoidUntil {
		if time.Now().Before(until) {
			if policy.excluded == nil {
				policy.excluded = make(map[string]bool)
			}
			policy.excluded[name] = true
		}
	}
	m.cacheMu.Unlock()
	identity, known := m.providerIdentity()
	if !known {
		return policy
	}
	p := st.ActiveSubscription()
	if p == nil {
		return policy
	}
	s.history.mu.Lock()
	defer s.history.mu.Unlock()
	h := s.historyLocked(*p, false)
	if !s.sameQualitySource(h) || h.Current.Provider != identity {
		return policy
	}
	for name, q := range h.Current.Quality {
		policy.history[name] = selectionHistory{quality: q}
	}
	now := time.Now()
	for _, n := range h.Current.Nodes {
		if n.BandwidthMbps <= 0 {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, n.BandwidthCheckedAt)
		if err != nil || at.UnixMilli() <= policy.since || now.Before(at) || now.Sub(at) > 24*time.Hour {
			continue
		}
		e := policy.history[n.Name]
		e.mbps = n.BandwidthMbps
		policy.history[n.Name] = e
	}
	return policy
}

func (p NodeSelectionPolicy) adjustment(name string, now time.Time) float64 {
	e := p.history[name]
	q := e.quality
	confidence := func(count int, at int64) float64 {
		age := now.Sub(time.UnixMilli(at))
		if count == 0 || age < 0 || age >= 24*time.Hour {
			return 0
		}
		weight := min(1, float64(count)/5) * (1 - float64(age)/float64(24*time.Hour))
		if at <= p.since {
			weight *= 0.2
		}
		return weight
	}
	// Latency remains in milliseconds. Cap historical and throughput effects
	// so one unusually fast transfer cannot hide repeated timeouts.
	dial := q.Failures*220 + q.Timeouts*180 + min(80, q.Variation*0.35) + min(40, q.Connect*0.08)
	test := q.Misses*130 + min(50, q.Jitter*0.45)
	return dial*confidence(q.Dials, q.DialAt) + test*confidence(q.Tests, q.TestAt) - min(12, math.Log2(1+max(0, e.mbps))*1.5)
}

func (p NodeSelectionPolicy) order(nodes []ProxyNode) {
	now := time.Now()
	type candidate struct {
		node ProxyNode
		cost float64
	}
	items := make([]candidate, len(nodes))
	for i, node := range nodes {
		ms := float64(node.Delay)
		if ms == 0 {
			q := p.history[node.Name].quality
			ms = 500
			if q.RTT > 0 && q.TestAt > p.since && now.Sub(time.UnixMilli(q.TestAt)) < 24*time.Hour {
				ms = q.RTT
			}
		}
		items[i] = candidate{node, ms + p.adjustment(node.Name, now)}
	}
	slices.SortStableFunc(items, func(a, b candidate) int { return cmp.Compare(a.cost, b.cost) })
	for i, c := range items {
		nodes[i] = c.node
	}
}
