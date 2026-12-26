package biz

import (
	"context"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
)

// Static representative domains for offline rule-set simulation so users can
// verify how smart rules route common domains without sending live traffic.
var offlineRuleSetDomainHints = map[string][]string{
	"Advertising": {
		"doubleclick.net", "googlesyndication.com", "googleadservices.com", "adservice.google.com",
		"ads.twitter.com", "ads.tiktok.com", "ad.doubleclick.net", "pagead2.googlesyndication.com",
		"analytics.google.com", "app-measurement.com", "adnxs.com", "criteo.com", "taboola.com",
		"outbrain.com", "umeng.com", "pangolin-sdk-toutiao.com", "gdt.qq.com", "e.qq.com",
		"pos.baidu.com", "cpro.baidu.com", "union.baidu.com",
	},
	"OpenAI": {
		"openai.com", "chatgpt.com", "oaistatic.com", "oaiusercontent.com", "sora.com", "chatgpt.livekit.cloud",
	},
	"Claude": {
		"anthropic.com", "claude.ai", "claude.com", "claudeusercontent.com",
	},
	"Gemini": {
		"gemini.google.com", "aistudio.google.com", "generativelanguage.googleapis.com",
		"makersuite.google.com", "deepmind.com", "deepmind.google", "bard.google.com",
		"labs.google", "flow.google.com", "notebooklm.google.com", "alkalimakersuite-pa.clients6.google.com",
	},
	"Telegram": {
		"telegram.org", "t.me", "tdesktop.com", "telegra.ph", "telesco.pe", "telegram.me",
	},
	"Discord": {
		"discord.com", "discord.gg", "discordapp.com", "discordapp.net", "discord.media", "discordstatus.com",
	},
	"GitHub": {
		"github.com", "github.io", "githubassets.com", "githubusercontent.com", "githubcopilot.com", "ghcr.io", "git.io",
	},
	"YouTube": {
		"youtube.com", "youtu.be", "ytimg.com", "googlevideo.com", "youtube-nocookie.com", "yt.be",
	},
	"Netflix": {
		"netflix.com", "netflix.net", "nflxext.com", "nflximg.com", "nflximg.net", "nflxso.net", "nflxvideo.net",
	},
	"Steam": steamAccelDomains,
	"Google": {
		"google.com", "googleapis.com", "googleusercontent.com", "gstatic.com", "ggpht.com",
		"gmail.com", "google.co.jp", "google.com.hk", "google.com.tw", "withgoogle.com",
		"firebaseapp.com", "firebaseio.com", "chromium.org", "android.com", "g.co",
	},
	"Apple": append(append([]string(nil), appleDirectDomains...),
		"apple.com", "icloud.com", "icloud-content.com", "mzstatic.com", "cdn-apple.com", "aaplimg.com",
	),
	"Microsoft": append(append([]string(nil), msDirectDomains...),
		"microsoft.com", "msn.com", "live.com", "outlook.com", "office.com", "office365.com", "bing.com", "windows.com",
	),
	"China": chinaDirectDomains,
}

var offlineRuleSetCIDRHints = map[string][]string{
	"Telegram-IP": {"91.108.4.0/22", "91.108.8.0/22", "91.108.12.0/22", "91.108.16.0/22", "91.108.56.0/22", "149.154.160.0/20"},
	"Google-IP":   {"8.8.8.8/32", "8.8.4.4/32", "142.250.0.0/15", "172.217.0.0/16"},
}

func normalizeRuleTestTarget(raw string) (host string, addr netip.Addr, isIP bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", netip.Addr{}, false
	}
	candidate := trimmed
	if strings.Contains(candidate, "://") {
		if u, err := url.Parse(candidate); err == nil && u.Hostname() != "" {
			candidate = u.Hostname()
		}
	} else {
		if slash := strings.IndexByte(candidate, '/'); slash >= 0 {
			candidate = candidate[:slash]
		}
		if strings.HasPrefix(candidate, "[") {
			if end := strings.IndexByte(candidate, ']'); end > 1 {
				candidate = candidate[1:end]
			}
		} else if strings.Count(candidate, ":") == 1 {
			candidate, _, _ = strings.Cut(candidate, ":")
		}
	}
	candidate = strings.TrimSpace(strings.TrimSuffix(candidate, "."))
	if parsed, err := netip.ParseAddr(candidate); err == nil {
		return parsed.Unmap().String(), parsed.Unmap(), true
	}
	return strings.ToLower(candidate), netip.Addr{}, false
}

func domainMatchesSuffix(host, suffix string) bool {
	if host == "" || suffix == "" {
		return false
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	suffix = strings.ToLower(strings.TrimPrefix(strings.TrimSuffix(suffix, "."), "."))
	return host == suffix || strings.HasSuffix(host, "."+suffix)
}

func domainMatchesWildcard(host, pattern string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	pattern = strings.ToLower(strings.TrimSpace(pattern))
	if host == "" || pattern == "" {
		return false
	}
	var b strings.Builder
	b.WriteByte('^')
	for i := 0; i < len(pattern); i++ {
		switch pattern[i] {
		case '*':
			b.WriteString(`[^.]*`)
		case '+':
			b.WriteString(`.+`)
		case '?':
			b.WriteString(`[^.]`)
		default:
			b.WriteString(regexp.QuoteMeta(pattern[i : i+1]))
		}
	}
	b.WriteByte('$')
	re, err := regexp.Compile(b.String())
	if err != nil {
		return false
	}
	return re.MatchString(host)
}

func matchOfflineRuleSet(setName, host string, addr netip.Addr, isIP bool) bool {
	if isIP {
		for _, cidr := range offlineRuleSetCIDRHints[setName] {
			if p, err := netip.ParsePrefix(cidr); err == nil && p.Contains(addr) {
				return true
			}
		}
		return false
	}
	if setName == "China" && (strings.HasSuffix(host, ".cn") || host == "cn") {
		return true
	}
	for _, d := range offlineRuleSetDomainHints[setName] {
		if domainMatchesSuffix(host, d) {
			return true
		}
	}
	return false
}

func matchRuleLine(ruleLine, host string, addr netip.Addr, isIP bool, procName, procPath string) (ruleType, payload, policy string, matched bool) {
	parts := strings.Split(ruleLine, ",")
	if len(parts) < 2 {
		return "", "", "", false
	}
	typ := strings.ToUpper(strings.TrimSpace(parts[0]))
	if typ == "MATCH" {
		return "MATCH", "", strings.TrimSpace(parts[1]), true
	}
	if len(parts) < 3 {
		return "", "", "", false
	}
	val := strings.TrimSpace(parts[1])
	tgt := strings.TrimSpace(parts[2])
	switch typ {
	case "DOMAIN":
		if !isIP && strings.EqualFold(host, val) {
			return typ, val, tgt, true
		}
	case "DOMAIN-SUFFIX":
		if !isIP && domainMatchesSuffix(host, val) {
			return typ, val, tgt, true
		}
	case "DOMAIN-KEYWORD":
		if !isIP && strings.Contains(host, strings.ToLower(val)) {
			return typ, val, tgt, true
		}
	case "DOMAIN-WILDCARD":
		if !isIP && domainMatchesWildcard(host, val) {
			return typ, val, tgt, true
		}
	case "IP-CIDR", "IP-CIDR6":
		if isIP {
			if p, err := netip.ParsePrefix(val); err == nil && p.Contains(addr) {
				return typ, val, tgt, true
			}
		}
	case "PROCESS-NAME":
		if procName != "" && strings.EqualFold(procName, val) {
			return typ, val, tgt, true
		}
	case "PROCESS-PATH":
		if procPath != "" && strings.EqualFold(filepath.Clean(procPath), filepath.Clean(val)) {
			return typ, val, tgt, true
		}
	case "RULE-SET":
		if matchOfflineRuleSet(val, host, addr, isIP) {
			return typ, val, tgt, true
		}
	}
	return "", "", "", false
}

func (s *Service) testRuleMatch(ctx context.Context, in RuleMatchInput) (RuleMatchResult, error) {
	host, addr, isIP := normalizeRuleTestTarget(in.Target)
	procName := strings.TrimSpace(in.Process)
	procPath := strings.TrimSpace(in.ProcessPath)
	if procName == "" && procPath != "" {
		procName = filepath.Base(procPath)
	}
	if host == "" && procName == "" && procPath == "" {
		return RuleMatchResult{}, errWindowArgs
	}

	st, err := s.settings.Read()
	if err != nil {
		return RuleMatchResult{}, err
	}
	displayTarget := host
	if displayTarget == "" {
		displayTarget = procPath
		if displayTarget == "" {
			displayTarget = procName
		}
	}

	// Read live groups when running so policy chains show actual exit nodes
	// including AI auto-avoidance selections.
	var groups map[string]mihomoProxyItem
	currentNode := rememberedCurrentNode(st)
	if s.isRunning() {
		if live, readErr := s.mihomo.readGroups(ctx); readErr == nil && len(live) > 0 {
			groups = live
			if sel, ok := findCurrentSelector(live); ok {
				if resolved := resolveCurrentNode(live, sel); resolved != "" {
					currentNode = resolved
				}
			}
		}
	}

	resolveChain := func(policy string) ([]string, string, string) {
		p := strings.TrimSpace(policy)
		switch strings.ToUpper(p) {
		case "DIRECT":
			return []string{"DIRECT"}, "DIRECT", ""
		case "REJECT", "REJECT-DROP":
			return []string{"REJECT"}, "REJECT", ""
		}
		if len(groups) > 0 {
			chain := []string{}
			visited := map[string]bool{}
			cur := p
			for cur != "" && !visited[cur] && len(chain) < 8 {
				visited[cur] = true
				chain = append(chain, cur)
				item, ok := groups[cur]
				if !ok || len(item.All) == 0 {
					break
				}
				next := item.Now
				if next == "" {
					next = firstSelectableNode(groups, item.All, map[string]bool{})
				}
				if next == "" || next == cur {
					break
				}
				cur = next
			}
			resolved := ""
			if len(chain) > 0 {
				resolved = chain[len(chain)-1]
			}
			note := ""
			if p == aiGroupName && slicesContains(chain, aiFallbackGroupName) {
				note = "主节点位于 AI 受限区，已自动经「AI 自动避坑」切至非受限最快节点"
			} else if p == aiGroupName && resolved != "" {
				note = "主节点位于 AI 可用区，AI 流量直接复用主节点"
			}
			return chain, resolved, note
		}
		if p == aiGroupName {
			if currentNode != "" && IsAIRestrictedNode(currentNode) {
				return []string{aiGroupName, aiFallbackGroupName}, aiFallbackGroupName, "主节点位于 AI 受限区，启动后将自动经「AI 自动避坑」选用非受限最快节点"
			}
			return []string{aiGroupName, SelectorName, currentNode}, currentNode, "主节点位于 AI 可用区，AI 流量直接复用主节点"
		}
		if p == "苹果服务" || p == "微软服务" {
			return []string{p, "DIRECT"}, "DIRECT", ""
		}
		if currentNode != "" && currentNode != p {
			return []string{p, currentNode}, currentNode, ""
		}
		return []string{p}, p, ""
	}

	if st.Mode == "direct" {
		return RuleMatchResult{
			Target:       displayTarget,
			Mode:         st.Mode,
			RuleProfile:  st.RuleProfile,
			Matched:      true,
			RuleType:     "MODE",
			Policy:       "DIRECT",
			ResolvedNode: "DIRECT",
			Chain:        []string{"DIRECT"},
			Source:       "mode",
			Note:         "当前为直连模式，全部流量直接出站",
		}, nil
	}
	if st.Mode == "global" {
		chain, resolved, _ := resolveChain("GLOBAL")
		if len(chain) == 0 {
			chain = []string{"GLOBAL", currentNode}
			resolved = currentNode
		}
		return RuleMatchResult{
			Target:       displayTarget,
			Mode:         st.Mode,
			RuleProfile:  st.RuleProfile,
			Matched:      true,
			RuleType:     "MODE",
			Policy:       "GLOBAL",
			ResolvedNode: resolved,
			Chain:        chain,
			Source:       "mode",
			Note:         "当前为全局模式，全部流量走主出口",
		}, nil
	}

	userRuleCount := len(st.UserRules)
	var rules []string
	if st.RuleProfile == "ruleset" {
		rules = buildRuleSetRules(SelectorName, MihomoConfigInput{
			RuleProfile:    "ruleset",
			AdBlockEnabled: st.AdBlockEnabled,
			UserRules:      st.UserRules,
		}, nil)
	} else {
		rules = buildManagedRules(SelectorName, nil, st.UserRules...)
	}

	for idx, line := range rules {
		rType, payload, policy, ok := matchRuleLine(line, host, addr, isIP, procName, procPath)
		if !ok {
			continue
		}
		source := "builtin"
		if idx < userRuleCount {
			source = "user"
		} else if rType == "RULE-SET" {
			source = "ruleset"
		}
		chain, resolved, note := resolveChain(policy)
		if rType == "MATCH" && st.RuleProfile == "ruleset" && note == "" {
			note = "离线模拟未命中静态快表，默认按兜底规则走主出口（实际以内核已加载的 .mrs 规则集为准）"
		}
		return RuleMatchResult{
			Target:       displayTarget,
			Mode:         st.Mode,
			RuleProfile:  st.RuleProfile,
			Matched:      true,
			RuleType:     rType,
			RulePayload:  payload,
			Policy:       policy,
			ResolvedNode: resolved,
			Chain:        chain,
			Source:       source,
			Note:         note,
		}, nil
	}

	chain, resolved, _ := resolveChain(SelectorName)
	return RuleMatchResult{
		Target:       displayTarget,
		Mode:         st.Mode,
		RuleProfile:  st.RuleProfile,
		Matched:      false,
		RuleType:     "MATCH",
		Policy:       SelectorName,
		ResolvedNode: resolved,
		Chain:        chain,
		Source:       "builtin",
	}, nil
}

func slicesContains(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}
