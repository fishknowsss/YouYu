package biz

import (
	"context"
	"net/http"
	"strings"
)

var (
	effectiveCurrentGroups = []string{"Final", "GLOBAL"}
	strategyTargetSet      = map[string]bool{
		"自动节点": true, legacyAutoTarget: true, "故障转移": true, "负载均衡": true,
		"COMPATIBLE": true, "DIRECT": true, "PASS": true, "REJECT": true, "REJECT-DROP": true,
	}
)

type mihomoProxyItem struct {
	Hidden  bool     `json:"hidden"`
	Delay   int      `json:"delay"`
	Type    string   `json:"type"`
	Now     string   `json:"now"`
	Fixed   string   `json:"fixed"`
	All     []string `json:"all"`
	History []struct {
		Delay int `json:"delay"`
	} `json:"history"`
}

func (item mihomoProxyItem) releaseSelector(name string) bool {
	return name == releaseGroup && item.Hidden && item.Type == "Selector" && len(item.All) > 0
}

// Selection only follows group membership and the active child. The offline
// core's /group API omits the full per-node histories and connection options.
func (m *MihomoProcess) readGroups(ctx context.Context) (map[string]mihomoProxyItem, error) {
	var response struct {
		Proxies []struct {
			Name string
			mihomoProxyItem
		}
	}
	if err := m.ctrlRequest(ctx, http.MethodGet, "/group", nil, &response); err != nil {
		return nil, err
	}
	groups := make(map[string]mihomoProxyItem, len(response.Proxies))
	for _, group := range response.Proxies {
		groups[group.Name] = group.mihomoProxyItem
	}
	return groups, nil
}

// During a single controller read, groups can overlap or form cycles.
// Each traversal gets a fresh mark. Only name eligibility is shared across
// groups, so every candidate receives its own exact unique node count.
type groupMembers struct {
	groups map[string]mihomoProxyItem
	seen   map[string]int // -1 for an excluded name, positive for a traversal
	pass   int
	nodes  []string
}

func (g *groupMembers) visit(names []string) {
	for _, name := range names {
		stamp := g.seen[name]
		if stamp < 0 || stamp == g.pass {
			continue
		}
		item, isGroup := g.groups[name]
		if stamp == 0 && (builtInProxyNames[name] || item.releaseSelector(name) || len(item.All) == 0 && (isGroup || strategyTargetSet[name] || IsBlockedSelectableNodeName(name))) {
			g.seen[name] = -1
			continue
		}
		g.seen[name] = g.pass
		if len(item.All) != 0 {
			g.visit(item.All)
		} else {
			g.nodes = append(g.nodes, name)
		}
	}
}

func (g *groupMembers) collect(names []string, others ...[]string) []string {
	if g.seen == nil {
		g.seen = make(map[string]int, len(names))
		g.nodes = make([]string, 0, len(names))
	}
	g.pass++
	g.nodes = g.nodes[:0]
	g.visit(names)
	for _, group := range others {
		g.visit(group)
	}
	return g.nodes
}

func findSelector(proxies map[string]mihomoProxyItem) (string, mihomoProxyItem, bool) {
	members := groupMembers{groups: proxies}
	return members.selector()
}

func (g *groupMembers) selector() (string, mihomoProxyItem, bool) {
	return g.selectorExcluding(nil)
}

func (g *groupMembers) selectorExcluding(excluded map[string]bool) (string, mihomoProxyItem, bool) {
	proxies := g.groups
	if !excluded[SelectorName] {
		if item, ok := proxies[SelectorName]; ok && firstSelectableNode(proxies, item.All, map[string]bool{}) != "" {
			return SelectorName, item, true
		}
	}
	pick := func(skipManaged bool) (string, int) {
		var bestName string
		var bestScore int
		for name, item := range proxies {
			if excluded[name] || (skipManaged && builtInRuleGroupSet[name]) || len(item.All) == 0 || builtInProxyNames[name] || item.releaseSelector(name) {
				continue
			}
			nodes := g.collect(item.All)
			if len(nodes) == 0 {
				continue
			}
			score := len(nodes)
			lt := strings.ToLower(item.Type)
			if lt == "selector" || lt == "select" {
				score += 10000
			}
			ln := strings.ToLower(name)
			if strings.Contains(name, "节点") || strings.Contains(name, "选择") || strings.Contains(name, "代理") ||
				strings.Contains(ln, "proxy") || strings.Contains(ln, "global") || strings.Contains(ln, "final") || strings.Contains(ln, "select") {
				score += 5000
			}
			if strategyTargetSet[name] {
				score -= 2000
			}
			if lt == "urltest" || lt == "url-test" || lt == "fallback" || lt == "load-balance" || lt == "loadbalance" {
				score -= 2000
			}
			if bestName == "" || score > bestScore || score == bestScore && name < bestName {
				bestName, bestScore = name, score
			}
		}
		return bestName, bestScore
	}
	bestName, _ := pick(true)
	if bestName == "" {
		bestName, _ = pick(false)
	}
	return bestName, proxies[bestName], bestName != ""
}

func findCurrentSelector(proxies map[string]mihomoProxyItem) (mihomoProxyItem, bool) {
	if item, ok := proxies[SelectorName]; ok && len(item.All) > 0 {
		return item, true
	}
	for _, n := range effectiveCurrentGroups {
		if item, ok := proxies[n]; ok && len(item.All) > 0 {
			return item, true
		}
	}
	_, item, ok := findSelector(proxies)
	return item, ok
}

// A load-balancing group may not expose a single current child. In that
// case stop at the first selectable leaf instead of materializing all of them.
func firstSelectableNode(proxies map[string]mihomoProxyItem, names []string, seen map[string]bool) string {
	for _, name := range names {
		if seen[name] || builtInProxyNames[name] || proxies[name].releaseSelector(name) {
			continue
		}
		if item, group := proxies[name]; group {
			seen[name] = true
			if n := firstSelectableNode(proxies, item.All, seen); n != "" {
				return n
			}
		} else if !strategyTargetSet[name] && !IsBlockedSelectableNodeName(name) {
			return name
		}
	}
	return ""
}

func resolveProxyNode(proxies map[string]mihomoProxyItem, name string, visited map[string]bool) string {
	if name == "DIRECT" {
		return name
	}
	item, ok := proxies[name]
	if !ok {
		if builtInProxyNames[name] || strategyTargetSet[name] || IsBlockedSelectableNodeName(name) {
			return ""
		}
		return name
	}
	if visited[name] {
		return ""
	}
	visited[name] = true
	if item.Now != "" && item.Now != name {
		if r := resolveProxyNode(proxies, item.Now, visited); r != "" {
			return r
		}
	}
	return firstSelectableNode(proxies, item.All, map[string]bool{})
}

func autoGroupTarget(proxies map[string]mihomoProxyItem) string {
	if _, ok := proxies[StrategyTargets["auto"]]; ok {
		return StrategyTargets["auto"]
	}
	if _, ok := proxies[legacyAutoTarget]; ok {
		return legacyAutoTarget
	}
	return StrategyTargets["auto"]
}

func resolveCurrentNode(proxies map[string]mihomoProxyItem, sel mihomoProxyItem) string {
	cur := sel.Now
	if cur == "" {
		cur = autoGroupTarget(proxies)
	}
	if r := resolveProxyNode(proxies, cur, map[string]bool{}); r != "" {
		return r
	}
	if name := firstSelectableNode(proxies, sel.All, map[string]bool{}); name != "" {
		return name
	}
	return cur
}

func latestDelayFromItem(item mihomoProxyItem, maxDelay int) int {
	if maxDelay <= 0 {
		maxDelay = delayTestTimeoutMs
	}
	if item.Delay > 0 && item.Delay < maxDelay {
		return item.Delay
	}
	if n := len(item.History); n > 0 {
		d := item.History[n-1].Delay
		if d > 0 && d < maxDelay {
			return d
		}
	}
	return 0
}

func strategiesFromProxies(proxies map[string]mihomoProxyItem, sel mihomoProxyItem, maxDelay int) []StrategyGroup {
	selected := sel.Now
	if selected == "" {
		selected = autoGroupTarget(proxies)
	}
	out := make([]StrategyGroup, 0, len(StrategyOrder))
	for _, key := range StrategyOrder {
		tgt := StrategyTargets[key]
		item := proxies[tgt]
		active := selected == tgt
		if key == "auto" {
			if _, hasNew := proxies[tgt]; !hasNew {
				if legacy, hasLegacy := proxies[legacyAutoTarget]; hasLegacy {
					item = legacy
				}
			}
			active = selected == tgt || selected == legacyAutoTarget
			if selected == favoriteGroup && proxies[favoriteGroup].Hidden {
				item = proxies[favoriteGroup]
				active = true
			}
		}
		out = append(out, StrategyGroup{
			Key:    key,
			Label:  StrategyLabels[key],
			Target: tgt,
			Active: active,
			Now:    item.Now,
			Delay:  latestDelayFromItem(item, maxDelay),
		})
	}
	return out
}

func DefaultStrategies(active string) []StrategyGroup {
	out := make([]StrategyGroup, 0, len(StrategyOrder))
	for _, key := range StrategyOrder {
		out = append(out, StrategyGroup{
			Key:    key,
			Label:  StrategyLabels[key],
			Target: StrategyTargets[key],
			Active: active == key,
		})
	}
	return out
}

func (m *MihomoProcess) GetCurrentNode(ctx context.Context) (string, error) {
	read, err := m.readableCatalog(ctx)
	if err != nil {
		return "", err
	}
	var current string
	if read.catalog != nil && read.catalog.providerVersion == 0 {
		_, current, err = m.readGroupState(ctx, read.catalog, false)
	} else {
		current, err = m.fullCurrentNode(ctx)
	}
	m.cacheMu.Lock()
	stale := read.generation != m.generation
	m.cacheMu.Unlock()
	if stale {
		return "", context.Canceled
	}
	return current, err
}

func (m *MihomoProcess) fullCurrentNode(ctx context.Context) (string, error) {
	proxies, err := m.readGroups(ctx)
	if err != nil {
		return "", err
	}
	sel, _ := findCurrentSelector(proxies)
	return resolveCurrentNode(proxies, sel), nil
}

func (m *MihomoProcess) sampledNode(selected map[string]string) string {
	return usageLeaf(m.sampledRoute(selected))
}

func (m *MihomoProcess) sampledRoute(selected map[string]string) string {
	return m.selectedRoute(len(selected), func(n string) (string, bool) { child, ok := selected[n]; return child, ok })
}

func (m *MihomoProcess) groupUsageNode(groups map[string]mihomoProxyItem) string {
	return usageLeaf(m.selectedRoute(len(groups), func(n string) (string, bool) { item, ok := groups[n]; return item.Now, ok }))
}

// A chooser can display its first available row when a group has no
// current child. That row is not evidence that it carried any traffic.
func (m *MihomoProcess) selectedRoute(depth int, child func(string) (string, bool)) string {
	m.mu.Lock()
	mode := m.liveMode
	m.mu.Unlock()
	root := SelectorName
	switch mode {
	case "direct":
		return "DIRECT"
	case "global":
		root = "GLOBAL"
	default:
		if _, ok := child(root); !ok {
			for _, candidate := range effectiveCurrentGroups {
				if _, ok := child(candidate); ok {
					root = candidate
					break
				}
			}
		}
	}
	return followSelection(root, depth, child)
}

func usageLeaf(name string) string {
	if name == "DIRECT" || strategyTargetSet[name] {
		return ""
	}
	return name
}

// Follow only names read together, never the last displayed selection.
func followSelection(name string, depthLimit int, child func(string) (string, bool)) string {
	for depth := 0; name != "" && depth <= depthLimit; depth++ {
		next, group := child(name)
		if !group {
			if depth == 0 {
				return ""
			}
			if name == "DIRECT" || (!builtInProxyNames[name] && !IsBlockedSelectableNodeName(name)) {
				return name
			}
			break
		}
		name = next
	}
	return ""
}
