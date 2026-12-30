package biz

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

type subscriptionVersion struct {
	Provider string                  `json:"provider,omitempty"`
	Quality  map[string]routeQuality `json:"quality,omitempty"`
	Hash     string                  `json:"hash"`
	Selected string                  `json:"selected,omitempty"`
	Nodes    []ProxyNode             `json:"nodes,omitempty"`
}
type subscriptionHistory struct {
	id       string
	Version  int                 `json:"version"`
	Scope    string              `json:"scope"`
	Current  subscriptionVersion `json:"current"`
	Previous subscriptionVersion `json:"previous"`
	Pending  bool                `json:"pending,omitempty"`
	Diff     *SubscriptionDiff   `json:"diff,omitempty"`
}
type historyStore struct {
	writer sync.Mutex
	saved  time.Time
	dirty  *subscriptionHistory
	mu     sync.Mutex
	active *subscriptionHistory
}

func (h *historyStore) lockWriter() {
	h.writer.Lock()
	h.mu.Lock()
}

func (h *historyStore) unlockWriter() {
	h.mu.Unlock()
	h.writer.Unlock()
}

func subscriptionScope(p SubscriptionProfile) string {
	return subscriptionDigest([]byte(p.ID + "\x00" + p.Kind + "\x00" + p.URL))
}
func historyPath(dir, id string) string {
	return filepath.Join(dir, "subscriptions", subscriptionPrefix(id)+".json")
}
func loadHistory(path, scope string) (*subscriptionHistory, error) {
	raw, err := regularFile(path, 32<<20)
	fresh := &subscriptionHistory{Version: 1, Scope: scope}
	if errors.Is(err, os.ErrNotExist) {
		return fresh, nil
	}
	var h subscriptionHistory
	if err != nil || json.Unmarshal(raw, &h) != nil || h.Version != 1 {
		return fresh, errors.New("无法读取订阅历史，已保留原件")
	}
	if h.Scope != scope {
		return fresh, nil
	}
	return &h, nil
}

func (s *Service) historyLocked(p SubscriptionProfile, activate bool) *subscriptionHistory {
	scope := subscriptionScope(p)
	if h := s.history.active; h != nil && h.Scope == scope {
		return h
	}
	h, err := loadHistory(historyPath(s.opts.DataDir, p.ID), scope)
	if err != nil {
		s.logs.Append(err.Error())
		h.Version = 0
	}
	h.id = p.ID
	// A late reader must not evict the live profile during a write.
	if activate || s.history.active == nil {
		s.history.active = h
	}
	return h
}

func (h *subscriptionHistory) pendingSource(p SubscriptionProfile) bool {
	if h.Current.Hash == "" {
		return false
	}
	switch p.Kind {
	case "url":
		return h.Pending
	case "yaml":
		return p.ContentHash != h.Current.Hash
	case "manual":
		if subscriptionDigest([]byte(p.NodeLinks)) == h.Current.Hash {
			return false
		}
		// Earlier settings and imports may still contain encoded link lists.
		normalized, _, err := NormalizeNodeLinks(p.NodeLinks)
		return err != nil || subscriptionDigest([]byte(normalized)) != h.Current.Hash
	}
	return false
}

func (s *Service) subscriptionView(st AppSettings, offline bool) ([]ProxyNode, *SubscriptionDiff) {
	p := st.ActiveSubscription()
	if p == nil {
		return nil, nil
	}
	s.history.mu.Lock()
	defer s.history.mu.Unlock()
	h := s.historyLocked(*p, false)
	var nodes []ProxyNode
	if offline {
		nodes = slices.Clone(h.Current.Nodes)
		for i := range nodes {
			nodes[i].Active = st.Strategy == "manual" && nodes[i].Name == st.SelectedNode
		}
		if h.pendingSource(*p) {
			return nodes, &SubscriptionDiff{Added: []string{}, Removed: []string{}, Pending: true, CanRestore: true, UpdatedAt: p.UpdatedAt}
		}
	}
	if h.Diff == nil {
		return nodes, nil
	}
	diff := *h.Diff
	diff.Added = slices.Clone(diff.Added)
	diff.Removed = slices.Clone(diff.Removed)
	return nodes, &diff
}

func nodeChanges(before, after []ProxyNode) []string {
	existing := make(map[string]bool, len(before))
	for _, n := range before {
		existing[n.Name] = true
	}
	diff := []string{}
	for _, n := range after {
		if !existing[n.Name] {
			diff = append(diff, n.Name)
		}
	}
	return diff
}

// Only a successful controller admission or stopped validation advances the
// index. Connection tests and window polling never validate a new document.
func (s *Service) rememberSubscription(st AppSettings, meta *subscriptionAcceptedMeta) error {
	p := st.ActiveSubscription()
	if p == nil || len(meta.body) == 0 || st.EffectiveSourceKey() != meta.sourceKey {
		return nil
	}
	running := s.isRunning()
	s.history.lockWriter()
	h := s.historyLocked(*p, true)
	if h.Version == 0 {
		s.history.unlockWriter()
		return errors.New("订阅历史版本无法读取")
	}
	unchanged := h.Current.Hash == meta.hash && len(h.Current.Nodes) > 0
	// The offline validator cannot enumerate providers. Keep the last complete
	// catalog until the core can compare both versions, including after restart.
	knownPrevious := h.Previous.Hash == meta.hash && len(h.Previous.Nodes) > 0
	pending := !running && meta.hasProviders && !unchanged && !knownPrevious && len(h.Current.Nodes) > 0
	if p.Kind == "url" && (pending || unchanged) && h.Pending != pending {
		updated := *h
		updated.Pending = pending
		if err := writeJSONAtomic(historyPath(s.opts.DataDir, p.ID), &updated); err != nil {
			s.history.unlockWriter()
			return err
		}
		h.Pending = pending
	}
	s.history.unlockWriter()
	if pending || unchanged && (!running || !meta.hasProviders) {
		return nil
	}
	next := subscriptionVersion{Hash: meta.hash}
	if running {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		read, err := s.mihomo.readableCatalog(ctx)
		if err != nil {
			return err
		}
		view, err := s.mihomo.nodeView(ctx, read, nil, false, false)
		if err != nil {
			return err
		}
		next.Provider, _ = s.mihomo.providerIdentity()
		next.Selected = view.current
		for _, n := range view.nodes {
			next.Nodes = append(next.Nodes, ProxyNode{Name: n.Name})
		}
	} else if !knownPrevious {
		for _, name := range extractInlineProxyNames(parseSubscription(meta.body)) {
			next.Nodes = append(next.Nodes, ProxyNode{Name: name})
		}
	}
	if unchanged {
		s.history.mu.Lock()
		sameNodes := next.Provider == h.Current.Provider && (len(next.Nodes) == 0 || slices.EqualFunc(next.Nodes, h.Current.Nodes, func(a, b ProxyNode) bool { return a.Name == b.Name }))
		s.history.mu.Unlock()
		if sameNodes {
			return nil
		}
	}
	p.ContentHash = meta.hash
	if err := saveSubscriptionYAML(s.opts.DataDir, *p, meta.body); err != nil {
		return err
	}
	s.history.lockWriter()
	defer s.history.unlockWriter()
	h = s.historyLocked(*p, true)
	result := *h
	result.Pending = false
	if knownPrevious && h.Current.Hash != next.Hash && (!running || h.Previous.Provider == next.Provider) {
		next.Provider, next.Nodes, next.Quality = h.Previous.Provider, h.Previous.Nodes, h.Previous.Quality
	}
	if !running && slices.ContainsFunc(next.Nodes, func(n ProxyNode) bool { return n.Name == st.SelectedNode }) {
		next.Selected = st.SelectedNode
	}
	if h.Current.Hash != "" && (h.Current.Hash != next.Hash || len(h.Current.Nodes) > 0) {
		prev := h.Current
		if st.Strategy == "manual" && slices.ContainsFunc(prev.Nodes, func(n ProxyNode) bool { return n.Name == st.SelectedNode }) {
			prev.Selected = st.SelectedNode
		}
		if prev.Hash != next.Hash {
			result.Previous = prev
		}
		result.Diff = &SubscriptionDiff{Added: nodeChanges(prev.Nodes, next.Nodes), Removed: nodeChanges(next.Nodes, prev.Nodes), PreviousNode: prev.Selected, CurrentNode: next.Selected, UpdatedAt: formatISOMillis(meta.at), CanRestore: result.Previous.Hash != "" && result.Previous.Hash != next.Hash}
	}
	result.Current = next
	if err := writeJSONAtomic(historyPath(s.opts.DataDir, p.ID), &result); err != nil {
		return err
	}
	s.history.active = &result
	if h.Previous.Hash != "" && h.Previous.Hash != result.Current.Hash && h.Previous.Hash != result.Previous.Hash {
		p.ContentHash = h.Previous.Hash
		if err := os.Remove(subscriptionSourcePath(s.opts.DataDir, *p)); err != nil && !errors.Is(err, os.ErrNotExist) {
			s.logs.Append("旧订阅版本暂未清理")
		}
	}
	return nil
}

func (s *Service) providerChanged(identity, selected string, nodes []ProxyNode) {
	current, known := s.mihomo.providerIdentity()
	if !known || current != identity {
		return
	}
	s.invalidateNetwork(true)
	s.queueServiceRoutes()
	defer s.notifyDesktop()
	s.history.lockWriter()
	defer s.history.unlockWriter()
	if current, known := s.mihomo.providerIdentity(); !known || current != identity {
		return
	}
	h := s.history.active
	if h == nil || h.Current.Provider == identity || !s.sameQualitySource(h) {
		return
	}
	before := h.Current
	next := subscriptionVersion{Hash: before.Hash, Provider: identity, Selected: selected, Nodes: make([]ProxyNode, len(nodes))}
	for i, n := range nodes {
		next.Nodes[i].Name = n.Name
	}
	h.Current = next
	h.Diff = &SubscriptionDiff{Added: nodeChanges(before.Nodes, next.Nodes), Removed: nodeChanges(next.Nodes, before.Nodes), PreviousNode: before.Selected, CurrentNode: selected, UpdatedAt: formatISOMillis(time.Now()), CanRestore: h.Previous.Hash != "" && h.Previous.Hash != next.Hash}
	s.history.dirty = h
	s.flushQualityLocked()
}

func (s *Service) rememberMeasurements(ctx context.Context, delays []NodeDelayResult, bandwidth *NodeBandwidthResult) {
	if ctx.Err() != nil || len(delays) == 0 && bandwidth == nil {
		return
	}
	st, err := s.settings.Read()
	if err != nil {
		return
	}
	p := st.ActiveSubscription()
	if p == nil {
		return
	}
	s.history.lockWriter()
	defer s.history.unlockWriter()
	if ctx.Err() != nil || !s.isRunning() || s.mihomo.profileChanged(p.ID) || s.mihomo.LoadedSubscriptionURL() != st.EffectiveSourceKey() {
		return
	}
	h := s.historyLocked(*p, true)
	if h.Current.Hash == "" {
		return
	}
	if identity, known := s.mihomo.providerIdentity(); !known || identity != h.Current.Provider || !s.sameQualitySource(h) {
		return
	}
	results := make(map[string]NodeDelayResult, len(delays))
	for _, d := range delays {
		if d.TestState == "tested" || d.TestState == "failed" {
			results[d.Name] = d
		}
	}
	stamp := formatISOMillis(time.Now())
	changed := false
	for i := range h.Current.Nodes {
		n := &h.Current.Nodes[i]
		if d, ok := results[n.Name]; ok {
			if h.Current.Quality == nil {
				h.Current.Quality = make(map[string]routeQuality)
			}
			h.Current.Quality[n.Name] = h.Current.Quality[n.Name].test(d, time.Now().UnixMilli())
			n.Delay, n.TestState, n.Unstable, n.DelayCheckedAt = d.Delay, d.TestState, d.Unstable, stamp
			changed = true
		}
		if bandwidth != nil && bandwidth.NodeName == n.Name && bandwidth.Error == "" && bandwidth.Mbps > 0 {
			n.BandwidthMbps, n.BandwidthCheckedAt = bandwidth.Mbps, stamp
			changed = true
		}
	}
	if changed && s.writeQualityLocked(h) != nil {
		s.logs.Append("历史测速成绩暂未保存")
	}
}

func (s *Service) preselectNode(ctx context.Context, name string) (AppSnapshot, error) {
	if err := s.checkMutation(); err != nil {
		return AppSnapshot{}, err
	}
	st, err := s.settings.Read()
	if err != nil {
		return AppSnapshot{}, err
	}
	nodes, _ := s.subscriptionView(st, true)
	if !slices.ContainsFunc(nodes, func(n ProxyNode) bool { return n.Name == name }) {
		return AppSnapshot{}, errors.New("节点已变化，请刷新订阅")
	}
	if err := ctx.Err(); err != nil {
		return AppSnapshot{}, err
	}
	strategy := "manual"
	s.prefsMu.Lock()
	updated, err := s.settings.Update(AppSettingsInput{SelectedNode: NullableString{Set: true, Valid: true, Value: name}, Strategy: &strategy})
	s.prefsMu.Unlock()
	if err != nil {
		return AppSnapshot{}, err
	}
	s.notifySettingsChanged(updated)
	s.notifyDesktop()
	return s.ReadSnapshot(ctx)
}

func (s *Service) restoreSubscription(ctx context.Context, id string) (AppSnapshot, error) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	st, err := s.settings.Read()
	if err != nil {
		return AppSnapshot{}, err
	}
	i := st.subscriptionIndex(id)
	if i < 0 || id != st.ActiveSubscriptionID {
		return AppSnapshot{}, errors.New("订阅已切换，请重新查看变更")
	}
	p := st.Subscriptions[i]
	offline := !s.isRunning()
	s.history.mu.Lock()
	h := s.historyLocked(p, false)
	target := h.Previous
	if offline && h.pendingSource(p) {
		target = h.Current
	} else if h.Diff == nil || !h.Diff.CanRestore {
		target = subscriptionVersion{}
	}
	s.history.mu.Unlock()
	if target.Hash == "" {
		return AppSnapshot{}, errors.New("暂无可恢复的版本")
	}
	p.ContentHash = target.Hash
	body, err := regularFile(subscriptionSourcePath(s.opts.DataDir, p), maxSubscriptionBody)
	if err != nil || subscriptionDigest(body) != target.Hash {
		return AppSnapshot{}, errors.New("上一个订阅版本缺失或损坏")
	}
	return s.mutateSubscription(ctx, func(next *AppSettings) error {
		profile := &next.Subscriptions[i]
		if profile.Kind == "manual" {
			profile.NodeLinks = string(body)
		} else {
			profile.ContentHash = target.Hash
		}
		profile.NodeCount = len(target.Nodes)
		profile.UpdatedAt = formatISOMillis(time.Now())
		return nil
	}, profileRestore, &subscriptionResponse{body: body})
}
