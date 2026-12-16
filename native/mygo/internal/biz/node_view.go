package biz

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"
)

// Keep just the display order and latest measured delay, never controller
// responses or a cached selection. Static membership changes only at reload.
// Provider-backed subscriptions resolve membership live on every read.
type nodeCatalog struct {
	measured time.Time
	names    []string
	delays   map[string]int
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
	nodes, _, _, err := m.nodeView(ctx, nil)
	return nodes, err
}

// A successful manual selection already returned fresh groups. Reuse them for
// the accompanying UI reply. Other reads always ask the core for live groups.
func (m *MihomoProcess) nodeView(ctx context.Context, groups map[string]mihomoProxyItem) ([]ProxyNode, []StrategyGroup, string, error) {
	m.cacheMu.Lock()
	generation, catalog := m.generation, m.catalog
	m.cacheMu.Unlock()
	refresh := catalog == nil || time.Since(catalog.measured) >= 10*time.Second
	var err error
	var live desktopCatalog
	proxies := groups
	if refresh {
		err = m.ctrlRequest(ctx, http.MethodGet, "/proxies?view=youyu&maxDelay="+strconv.Itoa(delayTestTimeoutMs), nil, &live)
		proxies = live.Groups
		if err == nil && proxies == nil {
			err = errors.New("无法读取节点清单")
		}
	} else if proxies == nil {
		proxies, err = m.readGroups(ctx)
	}
	if err != nil {
		return nil, nil, "", err
	}
	selector, sel, _ := findSelector(proxies)
	current := sel
	if selector != SelectorName {
		for _, name := range effectiveCurrentGroups {
			if g := proxies[name]; len(g.All) > 0 {
				current = g
				break
			}
		}
	}
	currentNode := resolveCurrentNode(proxies, current)

	if refresh {
		catalog = m.buildCatalog(live, selector, sel, generation)
	}
	nodes := make([]ProxyNode, len(catalog.names))
	m.cacheMu.Lock()
	if generation != m.generation {
		m.cacheMu.Unlock()
		return nil, nil, "", context.Canceled
	}
	for i, name := range catalog.names {
		node := &nodes[i]
		node.Name, node.Active = name, name == currentNode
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
			v := delay
			node.Delay = &v
		}
	}
	m.cacheMu.Unlock()
	return nodes, strategiesFromProxies(proxies, sel), currentNode, nil
}

// Keep the controller response private to the native process. It contains no
// provider URL, configuration or per-probe history for individual nodes.
type desktopCatalog struct {
	Groups    map[string]mihomoProxyItem
	Delays    map[string]int
	Providers []struct {
		Name  string
		Nodes []string
	}
}

func (m *MihomoProcess) buildCatalog(live desktopCatalog, selector string, sel mihomoProxyItem, generation uint64) *nodeCatalog {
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
	catalog := &nodeCatalog{names: names, measured: time.Now(), delays: live.Delays}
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
