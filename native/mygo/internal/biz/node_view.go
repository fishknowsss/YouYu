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
// Provider-backed subscriptions resolve membership live on every read.
type nodeCatalog struct {
	selector, root string
	measured       time.Time
	names          []string
	delays         map[string]int
}

func (m *MihomoProcess) resetNodes() {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	m.generation++
	m.failover = routeRecovery{since: time.Now().UnixMilli()}
	if m.cancelProbes != nil {
		m.cancelProbes()
		m.cancelProbes = nil
		m.probeContext = nil
	}
	if m.cancelDownload != nil {
		m.cancelDownload()
		m.cancelDownload = nil
	}
	m.catalog = nil
	clear(m.pendingDelays)
	clear(m.delayCache)
	clear(m.providerCache)
}

func (m *MihomoProcess) ListNodes(ctx context.Context) ([]ProxyNode, error) {
	view, err := m.nodeView(ctx, nil, false)
	return view.nodes, err
}

type nodeSnapshot struct {
	nodes      []ProxyNode
	strategies []StrategyGroup
	current    string
	usage      *RuntimeStats
}

func (m *MihomoProcess) readDesktopCatalog(ctx context.Context, stateOnly, withUsage bool) (desktopCatalog, error) {
	path := "/proxies?view=youyu&maxDelay=" + strconv.Itoa(delayTestTimeoutMs)
	if stateOnly {
		path += "&state=1"
	}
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

// A static profile needs only the live chain of selected children. If a
// group has no single active child (e.g. load balancing), resolve from
// full membership just as for a traffic sample.
func (m *MihomoProcess) readGroupState(ctx context.Context, root string, withUsage bool) (desktopCatalog, string, error) {
	live, err := m.readDesktopCatalog(ctx, true, withUsage)
	if err != nil {
		return desktopCatalog{}, "", err
	}
	current := followSelection(root, len(live.Groups), func(name string) (string, bool) {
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
	m.mu.Lock()
	dynamic := m.hasProviders
	m.mu.Unlock()
	if dynamic {
		return m.readGroups(ctx)
	}
	live, err := m.readDesktopCatalog(ctx, true, false)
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
func (m *MihomoProcess) nodeView(ctx context.Context, groups map[string]mihomoProxyItem, withUsage bool) (nodeSnapshot, error) {
	m.cacheMu.Lock()
	generation, catalog := m.generation, m.catalog
	m.cacheMu.Unlock()
	var view nodeSnapshot
	if catalog == nil || time.Since(catalog.measured) >= 10*time.Second {
		live, err := m.readDesktopCatalog(ctx, false, withUsage)
		if err != nil {
			return view, err
		}
		groups, view.usage = live.Groups, live.Runtime
		catalog = m.buildCatalog(live, generation)
	} else if groups == nil {
		live, current, err := m.readGroupState(ctx, catalog.root, withUsage)
		if err != nil {
			return view, err
		}
		groups, view.usage, view.current = live.Groups, live.Runtime, current
	}
	if view.current == "" {
		view.current = resolveCurrentNode(groups, groups[catalog.root])
	}
	view.strategies = strategiesFromProxies(groups, groups[catalog.selector])
	nodes := make([]ProxyNode, len(catalog.names))
	m.cacheMu.Lock()
	if generation != m.generation {
		m.cacheMu.Unlock()
		return nodeSnapshot{}, context.Canceled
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
	Runtime   *RuntimeStats
	Groups    map[string]mihomoProxyItem
	Delays    map[string]int
	Providers []struct {
		Name  string
		Nodes []string
	}
}

func (m *MihomoProcess) buildCatalog(live desktopCatalog, generation uint64) *nodeCatalog {
	selector, sel, _ := findSelector(live.Groups)
	root := selector
	if root != SelectorName {
		for _, name := range effectiveCurrentGroups {
			if len(live.Groups[name].All) > 0 {
				root = name
				break
			}
		}
	}
	m.mu.Lock()
	hasProviders := m.hasProviders
	m.mu.Unlock()
	// Preserve selector order, other groups alphabetically, then provider order.
	keys := make([]string, 0, len(live.Groups))
	for name, item := range live.Groups {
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
	names := collectSelectableNodes(live.Groups, sel.All, others...)
	catalog := &nodeCatalog{selector: selector, root: root, names: names, measured: time.Now(), delays: live.Delays}
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	if generation == m.generation {
		if hasProviders {
			clear(m.providerCache)
			for _, provider := range live.Providers {
				for _, name := range provider.Nodes {
					m.providerCache[name] = provider.Name
				}
			}
		} else {
			m.catalog = catalog
		}
	}
	return catalog
}
