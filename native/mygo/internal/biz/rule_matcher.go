package biz

import (
	"context"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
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
	"AI-Global": {
		"cursor.com", "cursor.sh", "cursorapi.com", "githubcopilot.com", "copilot.microsoft.com",
		"antigravity.google", "antigravity.google.com", "notebooklm.google", "grok.com",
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

	read, err := s.mihomo.readableCatalog(ctx)
	if err != nil {
		return RuleMatchResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return RuleMatchResult{}, err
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

	result := RuleMatchResult{Target: displayTarget, Mode: st.Mode, RuleProfile: st.RuleProfile}
	running := s.isRunning()
	if st.Mode == "direct" {
		result.Matched, result.RuleType, result.Source, result.Policy = true, "MODE", "mode", "DIRECT"
		result.Chain, result.ResolvedNode = []string{"DIRECT"}, "DIRECT"
		return result, nil
	}
	var cfg ruleConfiguration
	approximate := false
	if st.Mode == "rule" {
		cfg, approximate, err = s.ruleConfiguration(st, running)
		if err != nil {
			return RuleMatchResult{}, err
		}
	}
	var groups map[string]mihomoProxyItem
	if running {
		// Only live choices are needed here. Avoid retransmitting every member
		// of every group for a single rule lookup.
		state, err := s.mihomo.readDesktopCatalog(ctx, "&state=1", false)
		if err == nil {
			groups = state.Groups
		} else if ctx.Err() == nil {
			groups, _ = s.mihomo.readGroups(ctx)
		}
	}
	live := len(groups) > 0
	if !live {
		nodes, _ := s.subscriptionView(st, true)
		groups = cfg.offlineGroups(st, nodes)
	}
	uncertain := ""
	if approximate {
		uncertain = "本机订阅未完整加载"
	}
	if st.Mode == "global" {
		result.Matched, result.RuleType, result.Source, result.Policy = true, "MODE", "mode", "GLOBAL"
	} else {
		query := ruleQuery{host: host, addr: addr, process: procName, path: procPath}
		subscriptionStart := 0
		if st.RuleProfile == "subscription" {
			subscriptionStart = len(buildManagedRules(SelectorName, nil, st.UserRules...)) - 1
		}
		// Category matches are used by the intersection and the following
		// service rules. Decode each local provider only once per query.
		type lookup struct {
			name      string
			noResolve bool
		}
		hits := map[lookup]bool{}
		matches := func(name string, noResolve bool) bool {
			key := lookup{name, noResolve}
			if hit, ok := hits[key]; ok {
				return hit
			}
			provider, exists := cfg.Providers[name]
			hit, known := false, false
			if exists {
				hit, known = query.providerMatches(ctx, s.mihomo.workDir(), provider, noResolve)
			}
			if !known {
				if uncertain == "" {
					uncertain = "部分规则集缺失、损坏或需要解析目标地址"
				}
				if st.RuleProfile == "ruleset" {
					hit = matchOfflineRuleSet(name, host, addr, isIP)
				}
			}
			hits[key] = hit
			return hit
		}
		for i, line := range cfg.Rules {
			if err := ctx.Err(); err != nil {
				return RuleMatchResult{}, err
			}
			kind, payload, policy, hit := matchRuleLine(line, host, addr, isIP, procName, procPath)
			if !hit {
				t, rest, _ := strings.Cut(line, ",")
				t = strings.ToUpper(strings.TrimSpace(t))
				switch t {
				case "RULE-SET":
					name, params, _ := strings.Cut(rest, ",")
					name = strings.TrimSpace(name)
					target, flags, _ := strings.Cut(params, ",")
					target = strings.TrimSpace(target)
					hit = matches(name, strings.Contains(flags, "no-resolve"))
					kind, payload, policy = "RULE-SET", name, target
				case "AND":
					if st.RuleProfile == "ruleset" && line == domesticCategoryRule {
						hit = (matches("AI-Global", false) || matches("Media", false)) && matches("China", false)
						kind, payload, policy = "RULE-SET", "China", "DIRECT"
					} else if uncertain == "" {
						uncertain = "部分前置规则需要实际连接信息"
					}
				case "IP-CIDR", "IP-CIDR6":
					if !isIP && !strings.Contains(rest, ",no-resolve") && uncertain == "" {
						uncertain = "未进行在线域名解析"
					}
				case "PROCESS-NAME", "PROCESS-PATH":
					if (t == "PROCESS-NAME" && procName == "" || t == "PROCESS-PATH" && procPath == "") && uncertain == "" {
						uncertain = "未提供完整应用信息"
					}
				default:
					if !supportedCustomRuleTypes[t] && uncertain == "" {
						uncertain = "部分前置规则需要实际连接信息"
					}
				}
			}
			if !hit {
				continue
			}
			result.Matched, result.RuleType, result.RulePayload, result.Policy = true, kind, payload, policy
			result.Source = "builtin"
			if i < len(st.UserRules) {
				result.Source = "user"
			} else if st.RuleProfile == "subscription" && i >= subscriptionStart {
				result.Source = "subscription"
			} else if kind == "RULE-SET" {
				result.Source = "ruleset"
			}
			break
		}
	}
	if err := ctx.Err(); err != nil {
		return RuleMatchResult{}, err
	}
	after, err := s.mihomo.readableCatalog(ctx)
	if err != nil {
		return RuleMatchResult{}, err
	}
	latest, err := s.settings.Read()
	if err != nil {
		return RuleMatchResult{}, err
	}
	if after.generation != read.generation || s.isRunning() != running || subscriptionChanged(st, latest) || st.RuleProfile != latest.RuleProfile || st.Mode != latest.Mode || st.AdBlockEnabled != latest.AdBlockEnabled || !userRulesEqual(st.UserRules, latest.UserRules) || st.SelectedNode != latest.SelectedNode || st.Strategy != latest.Strategy || st.AIExit != latest.AIExit || st.AINode != latest.AINode {
		return RuleMatchResult{}, context.Canceled
	}
	if !result.Matched {
		result.Source = "builtin"
		result.RuleType = "MATCH"
		result.Policy = "DIRECT"
		uncertain = "未命中可验证的规则"
	}
	current := result.Policy
	result.Chain = []string{current}
	for {
		group, ok := groups[current]
		if !ok {
			if current == "GLOBAL" && !live {
				current = rememberedCurrentNode(st)
				result.Chain = append(result.Chain, current)
			}
			result.ResolvedNode = current
			break
		}
		if !live && uncertain == "" {
			uncertain = "出口按已保存的配置推断"
		}
		if group.Now == "" || slices.Contains(result.Chain, group.Now) || len(result.Chain) >= 32 {
			if uncertain == "" {
				uncertain = "动态策略没有固定出口"
			}
			break
		}
		current = group.Now
		result.Chain = append(result.Chain, current)
	}
	if !live && st.Mode == "global" {
		uncertain = "出口按已保存的配置推断"
	}
	if st.RuleProfile == "ruleset" && (result.Policy == aiGroupName || result.Policy == "YouYu AI") {
		result.Note = "分流路径不代表服务可用性"
		if !live {
			result.Note = "备用出口取决于节点地区和实际可用候选"
		}
	}
	mediaMatch := result.Source == "ruleset" && result.RulePayload == "Media" ||
		result.Source == "builtin" && result.RuleType == "DOMAIN-SUFFIX" && slices.Contains(mediaCoreDomains, result.RulePayload)
	if st.RuleProfile == "ruleset" && mediaMatch {
		switch {
		case MatchNodeRegion(result.ResolvedNode).Code == "JP":
			result.Note = "当前仍走日本节点，请检查其他地区的可用节点"
		case slices.Contains(result.Chain, mediaBackup):
			result.Note = "日本主节点保持不变，此类网站使用其他地区的节点"
		}
	}
	if uncertain != "" {
		result.Inferred = true
		if result.Note != "" {
			uncertain += "，" + result.Note
		}
		result.Note = uncertain
	}
	return result, nil
}
