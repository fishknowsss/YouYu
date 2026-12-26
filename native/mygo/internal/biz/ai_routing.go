package biz

import (
	"context"
	"slices"
	"strings"
)

const (
	aiGroupName         = "AI"
	aiFallbackGroupName = "AI 自动避坑"
)

// Excludes restricted AI regions and notice nodes for provider-only subscriptions.
const aiRestrictedExcludeFilter = `(?i)(香港|深港|广港|廣港|沪港|滬港|京港|莞港|粤港|粵港|中港|hong\s*kong|\bhk\b|\bhkg\b|澳门|澳門|macau|macao|\bmo\b|\bmfm\b|中国大陆|中国内地|中國大陸|北京|上海|广州|深圳|杭州|成都|\bchina\b|\bcn\b|俄罗斯|俄羅斯|俄国|莫斯科|圣彼得堡|russia|moscow|\bru\b|白俄罗斯|belarus|朝鲜|北韩|north\s*korea|伊朗|iran|叙利亚|syria|古巴|cuba|剩余流量|剩余|订阅|官网|官网地址|订阅地址|订阅链接|距离下次重置|重置剩余|套餐到期|失去支持|更新.*客户端|全部超时|通知群|交流群|售后群|用户群|官方群|官方频道|客服|防失联|失联|防走失|最新网址|最新地址|最新域名|导航页|发布页|永久域名|永久地址|邀请返利|续费|全球直连|节点选择|自动节点|自动选择|全球拦截)`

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
	if match := MatchNodeRegion(trimmed); match.Code != "" {
		return aiBlockedRegions[match.Code]
	}
	lower := strings.ToLower(trimmed)
	for _, kw := range extraAIRestrictedKeywords {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

// collectAIUsableNodeNames returns candidate node names eligible for the AI
// auto-avoidance url-test group. Nodes with an explicitly recognized non-restricted
// region are strongly preferred over unlabeled nodes; if every node is restricted,
// nil is returned so no empty url-test group is created.
func collectAIUsableNodeNames(names []string) []string {
	var preferred, unlabeled []string
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		if strings.TrimSpace(name) == "" || seen[name] || builtInProxyNames[name] || strategyTargetSet[name] || builtInRuleGroupSet[name] || IsBlockedSelectableNodeName(name) {
			continue
		}
		seen[name] = true
		if IsAIRestrictedNode(name) {
			continue
		}
		if MatchNodeRegion(name).Code != "" {
			preferred = append(preferred, name)
		} else {
			unlabeled = append(unlabeled, name)
		}
	}
	if len(preferred) > 0 {
		return preferred
	}
	return unlabeled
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
	if len(usableNodes) > 0 {
		return map[string]any{
			"name":            aiFallbackGroupName,
			"type":            "url-test",
			"hidden":          true,
			"proxies":         usableNodes,
			"url":             secureHealthCheckURL,
			"expected-status": healthCheckExpectedStatus,
			"interval":        nodeHealthCheckIntervalSec,
			"tolerance":       autoSelectToleranceMs,
			"lazy":            true,
		}
	}
	if len(providerNames) > 0 {
		return map[string]any{
			"name":            aiFallbackGroupName,
			"type":            "url-test",
			"hidden":          true,
			"use":             providerNames,
			"exclude-filter":  aiRestrictedExcludeFilter,
			"url":             secureHealthCheckURL,
			"expected-status": healthCheckExpectedStatus,
			"interval":        nodeHealthCheckIntervalSec,
			"tolerance":       autoSelectToleranceMs,
			"lazy":            true,
		}
	}
	return nil
}

// syncAIRoute aligns the built-in "AI" selector with the active main node:
// when the main node sits in an AI-restricted region (HK/MO/CN/RU/etc.),
// AI traffic is automatically routed through the hidden url-test group
// "AI 自动避坑"; otherwise it reuses the main selector directly.
func (m *MihomoProcess) syncAIRoute(ctx context.Context, groups map[string]mihomoProxyItem, currentNode string) (bool, error) {
	if !m.IsRunning() {
		return false, nil
	}
	if len(groups) == 0 {
		var err error
		groups, err = m.readGroups(ctx)
		if err != nil {
			return false, err
		}
	}
	aiGroup, hasAI := groups[aiGroupName]
	if !hasAI || len(aiGroup.All) == 0 || !slices.Contains(aiGroup.All, aiFallbackGroupName) {
		return false, nil
	}
	if fallback, ok := groups[aiFallbackGroupName]; !ok || !fallback.Hidden || !strings.EqualFold(fallback.Type, "URLTest") {
		return false, nil
	}
	primaryTarget := aiGroup.All[0]
	if primaryTarget == aiFallbackGroupName && len(aiGroup.All) > 1 {
		primaryTarget = aiGroup.All[1]
	}
	resolvedMain := strings.TrimSpace(currentNode)
	if resolvedMain == "" {
		if sel, ok := findCurrentSelector(groups); ok {
			resolvedMain = resolveCurrentNode(groups, sel)
		}
	}
	want := primaryTarget
	if resolvedMain != "" && !strings.EqualFold(resolvedMain, "DIRECT") && IsAIRestrictedNode(resolvedMain) {
		want = aiFallbackGroupName
	}
	if aiGroup.Now == want {
		return false, nil
	}
	if err := m.setGroup(ctx, aiGroupName, want); err != nil {
		return false, err
	}
	return true, nil
}
