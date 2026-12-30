package biz

import (
	"context"
	"errors"
	"slices"
	"strings"
)

const (
	aiGroupName         = "AI"
	aiFallbackGroupName = "AI 自动避坑"
	aiSelectorAlias     = "YouYu AI"
	aiFallbackAlias     = "YouYu AI 自动避坑"
)

// Excludes restricted AI regions and notice nodes for provider-only subscriptions.
const aiRestrictedExcludeFilter = `(?i)(香港|深港|广港|廣港|沪港|滬港|京港|莞港|粤港|粵港|中港|hong\s*kong|\bhk\b|\bhkg\b|澳门|澳門|macau|macao|\bmo\b|\bmfm\b|中国大陆|中国内地|中國大陸|北京|上海|广州|深圳|杭州|成都|\bchina\b|\bcn\b|俄罗斯|俄羅斯|俄国|莫斯科|圣彼得堡|russia|moscow|\bru\b|白俄罗斯|belarus|朝鲜|北韩|north\s*korea|伊朗|iran|叙利亚|syria|古巴|cuba)|` + noticeExcludeFilter

var extraAIRestrictedKeywords = []string{
	"白俄罗斯", "白俄羅斯", "belarus",
	"朝鲜", "朝鮮", "北韩", "北韓", "north korea",
	"伊朗", "iran",
	"叙利亚", "敘利亞", "syria",
	"古巴", "cuba",
}

// IsAIRestrictedNode reports whether a node name belongs to a region where
// mainstream AI services (OpenAI / Claude / Gemini) restrict access.
func IsAIRestrictedNode(name string) bool {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || builtInProxyNames[trimmed] || strategyTargetSet[trimmed] || builtInRuleGroupSet[trimmed] {
		return false
	}
	return aiRestrictedRegion(trimmed, MatchNodeRegion(trimmed).Code)
}

func aiRestrictedRegion(name, code string) bool {
	if code != "" {
		return aiBlockedRegions[code]
	}
	lower := strings.ToLower(name)
	for _, kw := range extraAIRestrictedKeywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func extractInlineProxyNames(cfg map[string]any) []string {
	rawProxies, ok := cfg["proxies"].([]any)
	if !ok || len(rawProxies) == 0 {
		return nil
	}
	names := make([]string, 0, len(rawProxies))
	for _, item := range rawProxies {
		if m, ok := item.(map[string]any); ok {
			if name := stringField(m["name"]); name != "" && !IsBlockedSelectableNodeName(name) {
				names = append(names, name)
			}
		}
	}
	return names
}

func extractProxyProviderNames(cfg map[string]any) []string {
	providers, ok := cfg["proxy-providers"].(map[string]any)
	if !ok || len(providers) == 0 {
		return nil
	}
	names := make([]string, 0, len(providers))
	for name := range providers {
		if trimmed := strings.TrimSpace(name); trimmed != "" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func buildAIFallbackGroup(usableNodes []string, providerNames []string) map[string]any {
	if len(usableNodes)+len(providerNames) == 0 {
		return nil
	}
	group := map[string]any{
		"name": aiFallbackGroupName, "type": "url-test", "hidden": true,
		"youyu-keep-active": true,
		"url":               secureHealthCheckURL, "expected-status": healthCheckExpectedStatus,
		"interval": nodeHealthCheckIntervalSec, "tolerance": autoSelectToleranceMs, "lazy": true,
	}
	if len(usableNodes) > 0 {
		group["proxies"] = usableNodes
	}
	if len(providerNames) > 0 {
		group["use"] = providerNames
		group["exclude-filter"] = aiRestrictedExcludeFilter
	}
	return group
}

func managedAI(groups map[string]mihomoProxyItem) (selector, backup string) {
	for _, name := range []string{aiSelectorAlias, aiGroupName} {
		item := groups[name]
		if !strings.EqualFold(item.Type, "Selector") || len(item.All) == 0 {
			continue
		}
		for _, fallback := range []string{aiFallbackAlias, aiFallbackGroupName} {
			f := groups[fallback]
			if f.Hidden && strings.EqualFold(f.Type, "URLTest") && slices.Contains(item.All, fallback) {
				return name, fallback
			}
		}
		if item.Hidden {
			return name, ""
		}
	}
	return "", ""
}

func eligibleAIAlternative(name string) bool {
	if IsBlockedSelectableNodeName(name) || builtInProxyNames[name] {
		return false
	}
	code := MatchNodeRegion(name).Code
	return code != "" && !aiRestrictedRegion(name, code)
}

func aiTarget(groups map[string]mihomoProxyItem, node string, st AppSettings) (name, target string) {
	if st.RuleProfile == "subscription" {
		return "", ""
	}
	selector, backup := managedAI(groups)
	if selector == "" {
		return "", ""
	}
	options := groups[selector].All
	main := options[0]
	if main == backup && len(options) > 1 {
		main = options[1]
	}
	if st.AIExit == "follow" {
		return selector, main
	}
	if st.AIExit == "fixed" && st.AINode != "" && !builtInProxyNames[st.AINode] && !IsBlockedSelectableNodeName(st.AINode) && slices.Contains(options, st.AINode) {
		if _, group := groups[st.AINode]; !group {
			return selector, st.AINode
		}
	}
	if node == "" {
		node = routeLeaf(groups, main)
		if node == "" {
			node = main
		}
	}
	if IsAIRestrictedNode(node) {
		if leaf := routeLeaf(groups, backup); backup != "" && leaf != "" && leaf != "DIRECT" && !IsAIRestrictedNode(leaf) {
			return selector, backup
		}
		// A provider may reject or empty the optional URL-test group.
		for _, candidate := range options {
			if _, group := groups[candidate]; !group && eligibleAIAlternative(candidate) {
				return selector, candidate
			}
		}
	}
	return selector, main
}

// Region inference selects the route. A generic URL test is never treated
// as verification of any particular service.
func (m *MihomoProcess) syncServiceRoutes(ctx context.Context, groups map[string]mihomoProxyItem, currentNode string, st AppSettings) (bool, error) {
	if st.RuleProfile == "subscription" || !m.IsRunning() {
		return false, nil
	}
	if len(groups) == 0 {
		var err error
		groups, err = m.readGroups(ctx)
		if err != nil {
			return false, err
		}
	}
	var changed bool
	var syncErr error
	apply := func(name, want string) {
		item := groups[name]
		if want == "" || item.Now == want {
			return
		}
		if err := m.setGroup(ctx, name, want); err != nil {
			syncErr = errors.Join(syncErr, err)
			return
		}
		item.Now = want
		groups[name] = item
		changed = true
	}
	apply(mediaSelector, mediaTarget(groups, currentNode))
	apply(aiTarget(groups, currentNode, st))
	return changed, syncErr
}

func serviceExits(groups map[string]mihomoProxyItem, catalog *nodeCatalog, current string) []ServiceExit {
	var exits []ServiceExit
	add := func(name, service string) {
		if name == "" {
			return
		}
		if node := routeLeaf(groups, name); node != "" && node != current && !builtInProxyNames[node] {
			exits = append(exits, ServiceExit{Service: service, Node: node})
		}
	}
	add(catalog.aiSelector, "AI")
	if groups[mediaSelector].Now == mediaBackup {
		add(mediaSelector, "地区分流")
	}
	if catalog.release {
		add(releaseGroup, "GitHub 下载")
	}
	return exits
}

// Explicit settings changes must restore the previous selector if the
// controller or the settings commit fails.
func (s *Service) changeAIExitLocked(ctx context.Context, next AppSettings, undo *rollbackStack) error {
	if next.RuleProfile != "ruleset" {
		return nil
	}
	groups, err := s.mihomo.readGroups(ctx)
	if err != nil {
		return err
	}
	name, want := aiTarget(groups, "", next)
	if next.AIExit == "fixed" && want != next.AINode {
		return errors.New("指定的 AI 节点不可用，请重新选择")
	}
	if want == "" || groups[name].Now == want {
		return nil
	}
	previous := groups[name].Now
	undo.push(func(rb context.Context) error { return s.mihomo.setGroup(rb, name, previous) })
	return s.mihomo.setGroup(ctx, name, want)
}

func (s *Service) needsServiceSync(selected map[string]string, node string) bool {
	if node == "" {
		return false
	}
	name := aiGroupName
	if selected[aiSelectorAlias] != "" {
		name = aiSelectorAlias
	}
	current := selected[name]
	media := selected[mediaSelector]
	if current == "" && media == "" {
		return false
	}
	st, smart := s.settings.ruleFeatures()
	if !smart {
		return false
	}
	if media != "" && selected[mediaBackup] != "" && (media == mediaBackup) != useMediaBackup(node, selected[mediaBackup]) {
		return true
	}
	if current == "" || st.AIExit == "" {
		return false
	}
	if st.AIExit == "fixed" && st.AINode != "" {
		if current == st.AINode {
			return false
		}
		s.mihomo.cacheMu.Lock()
		catalog := s.mihomo.catalog
		available := catalog == nil || slices.ContainsFunc(catalog.rows, func(n ProxyNode) bool { return n.Name == st.AINode })
		s.mihomo.cacheMu.Unlock()
		if available {
			return true
		}
	}
	wantBackup := st.AIExit != "follow" && IsAIRestrictedNode(node)
	viaBackup := current == aiFallbackGroupName || current == aiFallbackAlias
	// An empty provider group can leave aiTarget pointing straight at an eligible leaf.
	if !viaBackup && selected[current] == "" && (selected[aiFallbackGroupName] == "COMPATIBLE" || selected[aiFallbackAlias] == "COMPATIBLE") {
		viaBackup = eligibleAIAlternative(current)
	}
	return wantBackup != viaBackup && (selected[aiFallbackGroupName] != "" || selected[aiFallbackAlias] != "")
}
