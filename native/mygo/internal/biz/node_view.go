package biz

import (
	"context"
	"slices"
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
	if m.cancelDownload != nil {
		m.cancelDownload()
		m.cancelDownload = nil
	}
	m.catalog = nil
	clear(m.delayCache)
	clear(m.testStateCache)
	clear(m.probeSuccess)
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
	proxies := groups
	if refresh {
		proxies, err = m.readProxies(ctx)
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
		catalog = m.buildCatalog(ctx, proxies, selector, sel, generation)
	}
	nodes := make([]ProxyNode, len(catalog.names))
	m.cacheMu.Lock()
	if generation != m.generation {
		m.cacheMu.Unlock()
		return nil, nil, "", context.Canceled
	}
	for i, name := range catalog.names {
		delay, ok := m.delayCache[name]
		if !ok {
			delay, ok = catalog.delays[name]
		}
		nodes[i] = ProxyNode{Name: name, Active: name == currentNode, TestState: m.testStateCache[name]}
		if ok {
			v := delay
			nodes[i].Delay = &v
		}
	}
	m.cacheMu.Unlock()
	return nodes, strategiesFromProxies(proxies, sel), currentNode, nil
}

func (m *MihomoProcess) buildCatalog(ctx context.Context, proxies map[string]mihomoProxyItem, selector string, sel mihomoProxyItem, generation uint64) *nodeCatalog {
	m.mu.Lock()
	hasProviders := m.hasProviders
	m.mu.Unlock()
	var provNodes []providerNodeEntry
	if hasProviders {
		provNodes = m.readProviderNodes(ctx)
	}
	provMap := make(map[string]mihomoProxyItem, len(provNodes))
	providerNames := make([]string, 0, len(provNodes))
	for _, pn := range provNodes {
		provMap[pn.name] = pn.item
		providerNames = append(providerNames, pn.name)
	}

	// Preserve selector order, other groups alphabetically, then provider order.
	var keys []string
	for name, item := range proxies {
		if name != selector && len(item.All) != 0 {
			keys = append(keys, name)
		}
	}
	slices.Sort(keys)
	others := make([][]string, 0, len(keys)+1)
	for _, name := range keys {
		others = append(others, proxies[name].All)
	}
	others = append(others, providerNames)
	names := collectSelectableNodes(proxies, sel.All, others...)

	catalog := &nodeCatalog{names: names, measured: time.Now(), delays: map[string]int{}}
	for _, name := range names {
		item, ok := proxies[name]
		if !ok {
			item = provMap[name]
		}
		if d := latestDelayFromItem(item); d != nil {
			catalog.delays[name] = *d
		}
	}
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	if generation == m.generation {
		if hasProviders {
			clear(m.providerCache)
			for _, pn := range provNodes {
				m.providerCache[pn.name] = pn.provider
			}
		} else {
			m.catalog = catalog
		}
	}
	return catalog
}
