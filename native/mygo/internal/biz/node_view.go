package biz

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"
)

// Keep display order, group names and delay history, never a controller
// response or a cached selection. Static membership changes only at reload.
// External membership is reused only after the core confirms the version.
type nodeCatalog struct {
	providerVersion uint64
	selector, root  string
	measured        time.Time
	names           []string
	routes          map[string]mihomoProxyItem
	delays          map[string]int
}

// Reading a config while its replacement is in the controller can combine a
// new selection with old membership or expose a payload that later rolls back.
// Only the actual swap is exclusive. Preparing/downloading is still concurrent.
type catalogRead struct {
	generation uint64
	catalog    *nodeCatalog
}

var errCatalogChanged = errors.New("节点列表已更新")

func (m *MihomoProcess) readableCatalog(ctx context.Context) (catalogRead, error) {
	for {
		m.cacheMu.Lock()
		wait := m.replacing
		if wait == nil {
			read := catalogRead{m.generation, m.catalog}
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

// Service.opMu serializes writers. Cancel old probes before touching the
// live route but retain the last committed measurements if the swap fails.
func (m *MihomoProcess) beginReplacement() {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	m.replacing = make(chan struct{})
	// Reapplying the previous payload after a failed swap also creates
	// new providers. Their counters restart even though the URL is the same.
	if m.hasProviders {
		m.catalog = nil
	}
	m.cancelMeasurementsLocked()
}

func (m *MihomoProcess) endReplacement() {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	close(m.replacing)
	m.replacing = nil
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
}

func (m *MihomoProcess) ListNodes(ctx context.Context) ([]ProxyNode, error) {
	read, err := m.readableCatalog(ctx)
	if err != nil {
		return nil, err
	}
	view, err := m.nodeView(ctx, read, nil, false)
	if err == errCatalogChanged {
		return nil, context.Canceled
	}
	return view.nodes, err
}

type nodeSnapshot struct {
	revision   uint64
	nodes      []ProxyNode
	strategies []StrategyGroup
	current    string
	usage      *RuntimeStats
}

func (m *MihomoProcess) readDesktopCatalog(ctx context.Context, query string, withUsage bool) (desktopCatalog, error) {
	path := "/proxies?view=youyu&maxDelay=" + strconv.Itoa(delayTestTimeoutMs) + query
	if withUsage {
		path += "&runtime=1"
	}
	var live desktopCatalog
	err := m.ctrlRequest(ctx, http.MethodGet, path, nil, &live)
	if err == nil && live.Groups == nil {
		err = errors.New("无法读取节点清单")
	}
	return live, err
}

// Unchanged profiles need only the live chain of selected children. If a
// group has no single active child (e.g. load balancing), resolve from
// full membership just as for a traffic sample.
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

// After a switch, selection and delay are live. Reuse only the topology
// read at the start of this operation, never previous choices or pins.
func (m *MihomoProcess) selectedGroups(ctx context.Context, previous map[string]mihomoProxyItem) (map[string]mihomoProxyItem, error) {
	m.cacheMu.Lock()
	dynamic := m.hasProviders || m.replacing != nil
	m.cacheMu.Unlock()
	if dynamic {
		return m.readGroups(ctx)
	}
	live, err := m.readDesktopCatalog(ctx, "&state=1", false)
	if err != nil {
		return nil, err
	}
	for name, state := range live.Groups {
		config := previous[name]
		state.Type, state.All = config.Type, config.All
		live.Groups[name] = state
	}
	return live.Groups, nil
}

// A successful manual selection already has fresh groups. All other
// snapshots read live group choices and traffic totals in one request.
func (m *MihomoProcess) nodeView(ctx context.Context, read catalogRead, groups map[string]mihomoProxyItem, withUsage bool) (nodeSnapshot, error) {
	generation, catalog := read.generation, read.catalog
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
	if view.current == "" {
		view.current = resolveCurrentNode(groups, groups[catalog.root])
	}
	view.strategies = strategiesFromProxies(groups, groups[catalog.selector])
	nodes := make([]ProxyNode, len(catalog.names))
	m.cacheMu.Lock()
	// A slow, older response must not replace membership published by a
	// concurrent reader. Compare versions only inside the same generation.
	if generation != m.generation || (m.catalog != nil && m.catalog != read.catalog && m.catalog.providerVersion > catalog.providerVersion) {
		m.cacheMu.Unlock()
		return nodeSnapshot{}, errCatalogChanged
	}
	if refreshed != nil {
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
	// The revision covers names, order, delays and test results. Selection
	// is always live. Do not reuse a transient or superseded list.
	if len(m.pendingDelays) == 0 && m.catalog == catalog {
		view.revision = m.nodeRevision
	}
	for i, name := range catalog.names {
		node := &nodes[i]
		node.Name, node.Active = name, name == view.current
		var delay int
		if measured, ok := m.delayCache[name]; ok {
			delay = measured.ms
			node.checkedAt = measured.checkedAt
			node.TestState = "tested"
			if delay == 0 {
				node.TestState = "failed"
			}
		} else {
			delay = catalog.delays[name]
		}
		if active := m.pendingDelays[name]; active != nil && active.Err() == nil {
			node.TestState = "testing"
		}
		if delay > 0 {
			node.Delay = delay
		}
	}
	m.cacheMu.Unlock()
	view.nodes = nodes
	return view, nil
}

// Keep the controller response private to the native process. It contains no
// provider URL, configuration or per-probe history for individual nodes.
type desktopCatalog struct {
	ProviderVersion uint64
	Runtime         *RuntimeStats
	Groups          map[string]mihomoProxyItem
	Delays          map[string]int
	Providers       []struct {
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
		if name != selector && len(item.All) > 0 {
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
	// Reuse the decoded links on ordinary static subscriptions. Bound the
	// number retained even when each group lists every node independently.
	var routes map[string]mihomoProxyItem
	if live.ProviderVersion == 0 && selector != "" && entries <= 32<<10 && len(live.Groups) <= 1024 {
		routes = make(map[string]mihomoProxyItem, len(live.Groups))
		for name, item := range live.Groups {
			routes[name] = mihomoProxyItem{Type: item.Type, All: item.All}
		}
	}
	return &nodeCatalog{
		routes:          routes,
		providerVersion: live.ProviderVersion, selector: selector, root: root,
		names: names, measured: time.Now(), delays: live.Delays,
	}
}
