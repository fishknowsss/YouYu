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
	"ci-en.jp", "duga.jp", "hnext.jp", "nijiyome.jp", "illgames.jp",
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

type serviceCandidates struct {
	ai, media, providers    []string
	hasJapan, mediaConflict bool
}

// Both configuration builders already removed notices and resolved duplicate
// node names. Classify each remaining node just once for both service routes.
func collectServiceCandidates(cfg map[string]any, favorites []string) serviceCandidates {
	var c serviceCandidates
	c.providers = extractProxyProviderNames(cfg)
	groups, _ := cfg["proxy-groups"].([]any)
	c.mediaConflict = slices.Contains(c.providers, mediaSelector) || slices.Contains(c.providers, mediaBackup) || slices.ContainsFunc(groups, func(raw any) bool {
		g, _ := raw.(map[string]any)
		return g["name"] == mediaSelector || g["name"] == mediaBackup
	})
	var allowed map[string]bool
	if len(favorites) > 0 {
		allowed = make(map[string]bool, len(favorites))
		for _, name := range favorites {
			allowed[name] = true
		}
	}
	var unlabeled, other []string
	proxies, _ := cfg["proxies"].([]any)
	for _, raw := range proxies {
		item, _ := raw.(map[string]any)
		name := stringField(item["name"])
		if name == mediaBackup || name == mediaSelector {
			c.mediaConflict = true
		}
		if name == "" || builtInProxyNames[name] || strategyTargetSet[name] || builtInRuleGroupSet[name] {
			continue
		}
		code := MatchNodeRegion(name).Code
		if !aiRestrictedRegion(name, code) {
			if code == "" {
				unlabeled = append(unlabeled, name)
			} else {
				c.ai = append(c.ai, name)
			}
		}
		c.hasJapan = c.hasJapan || code == "JP"
		if !mediaRegionAllowed(code) || allowed != nil && !allowed[name] {
			continue
		}
		switch strings.ToLower(stringField(item["type"])) {
		case "direct", "reject", "reject-drop", "pass", "dns", "compatible":
			continue
		}
		if code == "TW" || code == "HK" {
			c.media = append(c.media, name)
		} else {
			other = append(other, name)
		}
	}
	if len(c.ai) == 0 {
		c.ai = unlabeled
	}
	c.media = append(c.media, other...)
	return c
}

func (c serviceCandidates) mediaBackupGroup(favorites []string) map[string]any {
	if c.mediaConflict || len(c.providers) == 0 && (!c.hasJapan || len(c.media) == 0) {
		return nil
	}
	group := map[string]any{
		"name": mediaBackup, "type": "url-test", "hidden": true,
		"url": secureHealthCheckURL, "expected-status": healthCheckExpectedStatus,
		"youyu-reuse-health": true, "tolerance": autoSelectToleranceMs, "lazy": true,
		"empty-fallback": "REJECT", "exclude-type": "Direct|Reject|RejectDrop|Pass|PassRule|Compatible|Dns|Rematch",
	}
	if len(c.media) != 0 {
		group["proxies"] = c.media
	}
	if len(c.providers) > 0 {
		filter, exclude := mediaProviderFilters()
		if len(favorites) != 0 {
			var eligible []string
			for _, name := range favorites {
				if mediaRegionAllowed(MatchNodeRegion(name).Code) {
					eligible = append(eligible, name)
				}
			}
			filter = exactNodeFilter(eligible)
			if filter == "" {
				return nil
			}
		}
		group["use"], group["filter"], group["exclude-filter"] = c.providers, filter, exclude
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
