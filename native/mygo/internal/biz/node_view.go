package biz

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"
)

// Membership and measurements belong to the catalog. Every snapshot
// resolves its current selection from live groups, never from cached rows.
// Only access rows and their render key under cacheMu after publication.
type nodeCatalog struct {
	providerVersion  uint64
	providerIdentity string
	selector, root   string
	aiSelector       string
	release          bool
	measured         time.Time
	routes           map[string]mihomoProxyItem
	rows             []ProxyNode
	rowsRevision     uint64
	activeName       string
}

// Reading a config while its replacement is in the controller can combine a
// new selection with old membership or expose a payload that later rolls back.
// Only the actual swap is exclusive. Preparing/downloading is still concurrent.
type catalogRead struct {
	order      uint64
	generation uint64
	catalog    *nodeCatalog
}

var errCatalogChanged = errors.New("节点列表已更新")

func (m *MihomoProcess) readableCatalog(ctx context.Context) (catalogRead, error) {
	for {
		m.cacheMu.Lock()
		wait := m.switching
		if wait == nil {
			read := catalogRead{m.usageSequence.Add(1), m.generation, m.catalog}
			m.cacheMu.Unlock()
			return read, nil
		}
		m.cacheMu.Unlock()
		select {
		case <-ctx.Done():
			return catalogRead{}, ctx.Err()
		case <-wait:
		}
	}
}

// lifecycleMu serializes writers. Readers must not see a selector until
// its settings commit. Only replacing the payload retires node probes.
func (m *MihomoProcess) beginSwitch(replace bool) {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	m.switching = make(chan struct{})
	m.replacing = replace
	if !replace {
		return
	}
	m.lastProvider = ""
	m.lastDials = nil
	// Reapplying the previous payload also restarts provider counters.
	if m.hasProviders {
		m.catalog = nil
	}
	m.cancelMeasurementsLocked()
}

func (m *MihomoProcess) endSwitch() {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	m.routeSince = m.usageSequence.Add(1)
	close(m.switching)
	m.switching = nil
	m.replacing = false
}

func (m *MihomoProcess) catalogCurrentLocked(read catalogRead) bool {
	return m.switching == nil && read.order >= m.routeSince && read.generation == m.generation
}

func (m *MihomoProcess) catalogCurrent(read catalogRead) bool {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	return m.catalogCurrentLocked(read)
}

func (m *MihomoProcess) resetNodes() {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	m.cancelMeasurementsLocked()
	m.clearCatalogLocked()
}

func (m *MihomoProcess) clearCatalogLocked() {
	m.failover = routeRecovery{since: time.Now().UnixMilli()}
	m.catalog = nil
	clear(m.delayCache)
	clear(m.providerCache)
}

func (m *MihomoProcess) cancelMeasurementsLocked() {
	m.generation++

	if m.cancelProbes != nil {
		m.cancelProbes()
		m.cancelProbes = nil
		m.probeContext = nil
	}
	if m.cancelDownload != nil {
		m.cancelDownload()
		m.cancelDownload = nil
	}
	clear(m.pendingDelays)
	m.batch = nil
}

// ListNodes returns an immutable view, shared with the desktop and tray.
// Callers that reorder nodes must first build their own slice.
func (m *MihomoProcess) ListNodes(ctx context.Context) ([]ProxyNode, error) {
	read, err := m.readableCatalog(ctx)
	if err != nil {
		return nil, err
	}
	view, err := m.nodeView(ctx, read, nil, false, false)
	if err == errCatalogChanged {
		return nil, context.Canceled
	}
	return view.nodes, err
}

// Never publish a live selection or a reusable revision for stale rows.
func (m *MihomoProcess) unavailableRows(read catalogRead) []ProxyNode {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	if !m.catalogCurrentLocked(read) || m.catalog == nil || m.catalog != read.catalog {
		return []ProxyNode{}
	}
	rows := slices.Clone(m.catalog.rows)
	for i := range rows {
		rows[i].Active = false
	}
	return rows
}

type nodeSnapshot struct {
	exits      []ServiceExit
	revision   uint64
	nodes      []ProxyNode
	strategies []StrategyGroup
	current    string
	usage      *RuntimeStats
	usageNode  string
}

func (m *MihomoProcess) readDesktopCatalog(ctx context.Context, query string, withUsage bool) (desktopCatalog, error) {
	_, timeoutMs := m.delayTestConfig()
	path := "/proxies?view=youyu&maxDelay=" + strconv.Itoa(timeoutMs) + query
	var live desktopCatalog
	if withUsage {
		path += "&runtime=1"
		live.Runtime = &RuntimeStats{UploadTotal: -1, DownloadTotal: -1}
	}
	started := time.Now()
	err := m.ctrlRequest(ctx, http.MethodGet, path, nil, &live)
	if live.Runtime != nil && !live.Runtime.finishRead(started) {
		live.Runtime = nil
	}
	if err == nil && live.Groups == nil {
		err = errors.New("无法读取节点清单")
	}
	return live, err
}

// Unchanged profiles need only the live chain of selected children. If a
// group has no single active child (e.g. load balancing), resolve from
// full membership for display only.
func (m *MihomoProcess) readGroupState(ctx context.Context, catalog *nodeCatalog, withUsage bool) (desktopCatalog, string, error) {
	query := "&state=1"
	if catalog.providerVersion != 0 {
		query = "&ifProviders=" + strconv.FormatUint(catalog.providerVersion, 10)
	}
	live, err := m.readDesktopCatalog(ctx, query, withUsage)
	if err != nil {
		return desktopCatalog{}, "", err
	}
	if live.ProviderVersion != catalog.providerVersion {
		// An external update returns full membership in this same response.
		// Its best root may differ from the one in the caller's catalog.
		return live, "", nil
	}
	current := followSelection(catalog.root, len(live.Groups), func(name string) (string, bool) {
		g, ok := live.Groups[name]
		return g.Now, ok
	})
	if current == "" {
		live.Groups, err = m.readGroups(ctx)
		if err != nil {
			return live, "", err
		}
		sel, _ := findCurrentSelector(live.Groups)
		current = resolveCurrentNode(live.Groups, sel)
	}
	return live, current, nil
}

type selectionSample func(uint64, map[string]mihomoProxyItem, *RuntimeStats)

// At startup the complete static catalog also contains the live groups
// and pins needed for selection. Keep only membership for later reads.
func (m *MihomoProcess) initialGroups(ctx context.Context) (map[string]mihomoProxyItem, error) {
	m.cacheMu.Lock()
	cold := m.catalog == nil && !m.hasProviders && !m.replacing
	generation, revision := m.generation, m.nodeRevision
	m.cacheMu.Unlock()
	if !cold {
		return m.readGroups(ctx)
	}
	live, err := m.readDesktopCatalog(ctx, "", false)
	if err != nil {
		return nil, err
	}
	if live.ProviderVersion == 0 {
		catalog := buildCatalog(live)
		m.cacheMu.Lock()
		if generation == m.generation && revision == m.nodeRevision {
			m.catalog = catalog
			m.nodeRevision++
		}
		m.cacheMu.Unlock()
	}
	return live.Groups, nil
}

// Read membership and pins only when the previous topology cannot be
// reused. The read before a switch can also carry the current byte counts.
func (m *MihomoProcess) selectedGroups(ctx context.Context, previous map[string]mihomoProxyItem, sample selectionSample) (map[string]mihomoProxyItem, error) {
	compact := previous != nil
	if compact {
		m.cacheMu.Lock()
		compact = !m.hasProviders && !m.replacing
		m.cacheMu.Unlock()
	}
	query := "&groups=1"
	if compact {
		query = "&state=1"
	} else if sample == nil {
		return m.initialGroups(ctx)
	}
	order := m.usageSequence.Add(1)
	live, err := m.readDesktopCatalog(ctx, query, sample != nil)
	if err != nil {
		return nil, err
	}
	if compact {
		for name, state := range live.Groups {
			config := previous[name]
			state.Type, state.All, state.Hidden = config.Type, config.All, config.Hidden
			live.Groups[name] = state
		}
	}
	if sample != nil {
		sample(order, live.Groups, live.Runtime)
	}
	return live.Groups, nil
}

// A successful manual selection already has fresh groups. All other
// snapshots read live group choices and traffic totals in one request.
func (m *MihomoProcess) nodeView(ctx context.Context, read catalogRead, groups map[string]mihomoProxyItem, withUsage, streamed bool) (nodeSnapshot, error) {
	catalog := read.catalog
	var view nodeSnapshot
	var refreshed *desktopCatalog
	if catalog == nil || time.Since(catalog.measured) >= 10*time.Second {
		live, err := m.readDesktopCatalog(ctx, "", withUsage)
		if err != nil {
			return view, err
		}
		groups, view.usage = live.Groups, live.Runtime
		refreshed = &live
	} else if groups == nil || catalog.providerVersion != 0 {
		live, current, err := m.readGroupState(ctx, catalog, withUsage)
		if err != nil {
			return view, err
		}
		groups, view.usage, view.current = live.Groups, live.Runtime, current
		if live.ProviderVersion != catalog.providerVersion {
			refreshed = &live
		}
	}
	if refreshed != nil {
		catalog = buildCatalog(*refreshed)
	}
	if view.usage != nil {
		view.usageNode = m.groupUsageNode(groups)
	}
	if view.current == "" {
		view.current = resolveCurrentNode(groups, groups[catalog.root])
	}
	_, timeoutMs := m.delayTestConfig()
	view.exits = serviceExits(groups, catalog, view.current)
	view.strategies = strategiesFromProxies(groups, groups[catalog.selector], timeoutMs)
	m.cacheMu.Lock()
	// A slow, older response must not replace membership published by a
	// concurrent reader. Compare versions only inside the same generation.
	if !m.catalogCurrentLocked(read) || (m.catalog != nil && m.catalog != read.catalog && m.catalog.providerVersion > catalog.providerVersion) {
		m.cacheMu.Unlock()
		return nodeSnapshot{}, errCatalogChanged
	}
	var providerChanged bool
	if refreshed != nil {
		providerChanged = m.lastProvider != "" && m.lastProvider != catalog.providerIdentity
		m.lastProvider = catalog.providerIdentity
		if providerChanged || m.catalog != nil && m.catalog.providerVersion != catalog.providerVersion {
			m.cancelMeasurementsLocked()
			m.clearCatalogLocked()
		}
		m.nodeRevision++
		if m.hasProviders {
			clear(m.providerCache)
			for _, provider := range refreshed.Providers {
				for _, name := range provider.Nodes {
					m.providerCache[name] = provider.Name
				}
			}
		}
		if !m.hasProviders || catalog.providerVersion != 0 {
			m.catalog = catalog
		} else {
			m.catalog = nil
		}
	}
	// Streamed progress belongs to one request. A simultaneous selection
	// or favorite change must not commit it into the window's base snapshot.
	revision := m.nodeRevision
	if !streamed && (m.batch != nil || len(m.pendingDelays) != 0) {
		revision = 0
	}
	if m.catalog == catalog {
		view.revision = revision
	}
	view.nodes = m.catalogRows(catalog, revision, view.current)
	m.cacheMu.Unlock()
	if providerChanged && m.onProviderChange != nil {
		m.onProviderChange(catalog.providerIdentity, view.current, view.nodes)
	}
	return view, nil
}

// Called under cacheMu. Published slices can still be in use by the
// renderer, probes and tray. Reuse a stable view, copy before changes,
// and never publish a transient "testing" row into the catalog.
func (m *MihomoProcess) catalogRows(c *nodeCatalog, revision uint64, current string) []ProxyNode {
	same := revision != 0 && revision == c.rowsRevision
	if same && current == c.activeName {
		return c.rows
	}
	rows := c.rows
	if c.rowsRevision != 0 || revision == 0 {
		rows = slices.Clone(rows)
	}
	measurements := m.delayCache
	inBatch := revision == 0 && m.batch != nil && m.batch.ctx.Err() == nil
	if inBatch {
		measurements = m.batch.results
	}
	for i := range rows {
		node := &rows[i]
		node.Active = node.Name == current
		if same {
			continue
		}
		values := measurements
		if inBatch {
			if m.batch.selected == nil || m.batch.selected[node.Name] {
				node.Delay, node.checkedAt, node.Unstable, node.TestState = 0, 0, false, ""
			} else {
				values = m.delayCache
			}
		}
		if measured, ok := values[node.Name]; ok {
			node.Delay = measured.ms
			node.checkedAt = measured.checkedAt
			node.Unstable = measured.unstable()
			node.TestState = "tested"
			if measured.ms == 0 {
				node.TestState = "failed"
				node.Unstable = false
			}
		}
		if revision == 0 {
			if active := m.pendingDelays[node.Name]; active != nil && active.Err() == nil {
				node.TestState = "testing"
			}
		}
	}
	if revision != 0 {
		c.rows, c.rowsRevision, c.activeName = rows, revision, current
	}
	return rows
}

// Keep the controller response private to the native process. It contains no
// provider URL, configuration or per-probe history for individual nodes.
type desktopCatalog struct {
	ProviderVersion  uint64
	ProviderIdentity string
	Runtime          *RuntimeStats
	Groups           map[string]mihomoProxyItem
	Delays           map[string]int
	Providers        []struct {
		Name  string
		Nodes []string
	}
}

func buildCatalog(live desktopCatalog) *nodeCatalog {
	members := groupMembers{groups: live.Groups}
	selector, sel, _ := members.selector()
	root := selector
	if root != SelectorName {
		for _, name := range effectiveCurrentGroups {
			if len(live.Groups[name].All) > 0 {
				root = name
				break
			}
		}
	}
	// Preserve selector order, other groups alphabetically, then provider order.
	keys := make([]string, 0, len(live.Groups))
	entries := 0
	for name, item := range live.Groups {
		entries += len(item.All)
		if name != selector && len(item.All) > 0 && !item.releaseSelector(name) {
			keys = append(keys, name)
		}
	}
	slices.Sort(keys)
	others := make([][]string, 0, len(keys)+len(live.Providers))
	for _, name := range keys {
		others = append(others, live.Groups[name].All)
	}
	for _, provider := range live.Providers {
		others = append(others, provider.Nodes)
	}
	names := members.collect(sel.All, others...)
	rows := make([]ProxyNode, len(names))
	for i, name := range names {
		rows[i] = ProxyNode{Name: name, Delay: max(0, live.Delays[name])}
	}
	// Reuse the decoded links on ordinary static subscriptions. Bound the
	// number retained even when each group lists every node independently.
	var routes map[string]mihomoProxyItem
	if live.ProviderVersion == 0 && selector != "" && entries <= 32<<10 && len(live.Groups) <= 1024 {
		routes = make(map[string]mihomoProxyItem, len(live.Groups))
		for name, item := range live.Groups {
			routes[name] = mihomoProxyItem{Type: item.Type, All: item.All, Hidden: item.Hidden}
		}
	}
	ai, _ := managedAI(live.Groups)
	return &nodeCatalog{aiSelector: ai, release: live.Groups[releaseGroup].releaseSelector(releaseGroup),
		routes:           routes,
		providerIdentity: live.ProviderIdentity, providerVersion: live.ProviderVersion, selector: selector, root: root,
		rows: rows, measured: time.Now(),
	}
}
