package biz

import (
	"slices"
	"strings"
)

const (
	mediaSelector = "YouYu 地区分流"
	mediaBackup   = "YouYu 备用地区"
)

// Keep core hosts working before the first successful category update.
var mediaCoreDomains = []string{
	"18comic.vip", "18comic.org", "18comic.cc", "jmcomic.me", "jmcomic2.moe",
	"cdnmhws.cc", "cdnmhwscc.vip", "cdnblackmyth.club", "cdnuc.vip",
	"hanime1.me", "hanimeone.me", "jable.tv", "javbus.com", "javdb.com", "missav.com", "missav.ws",
}

var japanStoreDomains = []string{
	"dmm.co.jp", "dmmrex.com", "fanza.jp", "getchu.com", "gyutto.com", "melonbooks.co.jp",
	"dlsite.com", "dlsite.jp", "dlsite.com.tw", "dlsitenews.com", "dlsitestudio.com",
}

func mediaRegionAllowed(code string) bool {
	return code != "" && code != "JP" && code != "CN"
}

// Provider membership can change without a desktop reload. Derive the core's
// filters from the same region catalog used by the node list.
func mediaProviderFilters() (string, string) {
	var allow, deny []string
	for _, region := range compiledRegions {
		code := region.match.Code
		patterns := []string{strings.Map(func(r rune) rune { return r - 'A' + 0x1F1E6 }, code)}
		if region.pass1Re != nil {
			patterns = append(patterns, region.pass1Re.String())
		}
		// CN2 is a carrier label. A bare CN cannot pass the positive region
		// filter, so it must not veto an identified overseas destination.
		if region.pass2Re != nil && code != "CN" {
			patterns = append(patterns, region.pass2Re.String())
		}
		if mediaRegionAllowed(code) {
			allow = append(allow, patterns...)
		} else {
			deny = append(deny, patterns...)
		}
	}
	return strings.Join(allow, "|"), noticeExcludeFilter + "\x60" + strings.Join(deny, "|")
}

func mediaBackupGroup(cfg map[string]any, groups []any, favorites []string) map[string]any {
	conflict := func(raw any) bool {
		row, _ := raw.(map[string]any)
		return row["name"] == mediaSelector || row["name"] == mediaBackup
	}
	proxies, _ := cfg["proxies"].([]any)
	providers := extractProxyProviderNames(cfg)
	if slices.ContainsFunc(groups, conflict) || slices.ContainsFunc(proxies, conflict) ||
		slices.Contains(providers, mediaSelector) || slices.Contains(providers, mediaBackup) {
		return nil
	}
	var allowed map[string]bool
	var eligibleFavorites []string
	if len(favorites) != 0 {
		allowed = make(map[string]bool, len(favorites))
		for _, name := range favorites {
			if mediaRegionAllowed(MatchNodeRegion(name).Code) {
				allowed[name] = true
				eligibleFavorites = append(eligibleFavorites, name)
			}
		}
		if len(allowed) == 0 {
			return nil
		}
	}
	var nearby, others []string
	hasJapan := false
	for _, raw := range proxies {
		item, _ := raw.(map[string]any)
		name, _ := item["name"].(string)
		code := MatchNodeRegion(name).Code
		hasJapan = hasJapan || code == "JP"
		if !mediaRegionAllowed(code) || allowed != nil && !allowed[name] || IsBlockedSelectableNodeName(name) || builtInProxyNames[name] {
			continue
		}
		switch strings.ToLower(stringField(item["type"])) {
		case "direct", "reject", "reject-drop", "pass", "dns", "compatible":
			continue
		}
		if code == "TW" || code == "HK" {
			nearby = append(nearby, name)
		} else {
			others = append(others, name)
		}
	}
	nodes := append(nearby, others...)
	if len(providers) == 0 && (!hasJapan || len(nodes) == 0) {
		return nil
	}
	group := map[string]any{
		"name": mediaBackup, "type": "url-test", "hidden": true,
		"url": secureHealthCheckURL, "expected-status": healthCheckExpectedStatus,
		"interval": nodeHealthCheckIntervalSec, "tolerance": autoSelectToleranceMs, "lazy": true,
		"empty-fallback": "REJECT", "exclude-type": "Direct|Reject|RejectDrop|Pass|PassRule|Compatible|Dns|Rematch",
	}
	if len(nodes) != 0 {
		group["proxies"] = nodes
	}
	if len(providers) > 0 {
		filter, exclude := mediaProviderFilters()
		if allowed != nil {
			filter = exactNodeFilter(eligibleFavorites)
			if filter == "" {
				return nil
			}
		}
		group["use"], group["filter"], group["exclude-filter"] = providers, filter, exclude
	}
	return group
}

func useMediaBackup(node, backup string) bool {
	return MatchNodeRegion(node).Code == "JP" && mediaRegionAllowed(MatchNodeRegion(backup).Code) && !IsBlockedSelectableNodeName(backup)
}

func mediaTarget(groups map[string]mihomoProxyItem, node string) string {
	sel, backup := groups[mediaSelector], groups[mediaBackup]
	if !sel.Hidden || sel.Type != "Selector" || len(sel.All) != 2 || sel.All[1] != mediaBackup || !backup.Hidden || !backup.automatic() {
		return ""
	}
	main := sel.All[0]
	if node == "" {
		node = routeLeaf(groups, main)
		if node == "" {
			node = main
		}
	}
	if useMediaBackup(node, backup.Now) {
		return mediaBackup
	}
	return main
}
