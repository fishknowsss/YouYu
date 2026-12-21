package biz

import (
	"bytes"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

var (
	noticeNodeKeywords = []string{
		"失去支持", "更新你的代理客户端", "官网公告", "代理客户端", "剩余", "订阅", "官网", "丛雨云", "全部超时", "congyu.org",
	}
	noticeNodePatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)剩余流量[:：]`),
		regexp.MustCompile(`(?i)距离下次重置|重置剩余|套餐到期|官网地址|更新.*客户端|官网公告|congyu\.org`),
		regexp.MustCompile(`(?i)\b(?:traffic|remaining|subscription|subscribe|official|address|expire|reset)\b`),
	}
	carrierOnlyRe    = regexp.MustCompile(`(?i)^(?:中国)?(?:联通|电信|移动)$|^(?:china\s*)?(?:unicom|telecom|mobile)$`)
	carrierTransitRe = regexp.MustCompile(`(?i)(?:中转|cf|cloudflare|relay)`)
	carrierKeywords  = []string{"联通", "电信", "移动", "unicom", "telecom", "mobile"}
	carrierHints     = []string{
		"订阅", "官网", "地址", "链接", "公告", "剩余", "流量", "重置", "到期", "套餐",
		"失去支持", "客户端", "更新", "通知", "traffic", "remaining", "subscription",
		"subscribe", "official", "address", "expire", "reset",
	}
	noticeExcludeFilter = `(?i)(剩余流量|剩余|订阅|官网|官网地址|订阅地址|订阅链接|距离下次重置|重置剩余|套餐到期|失去支持|更新.*客户端|丛雨云|全部超时|congyu\.org|全球直连|节点选择|自动选择|全球拦截|traffic|remaining|subscription|subscribe|official|address|expire|reset)`

	supportedNodeLinkSchemes = map[string]bool{
		"ss":              true,
		"ssr":             true,
		"vmess":           true,
		"vless":           true,
		"trojan":          true,
		"hysteria":        true,
		"hysteria2":       true,
		"hy2":             true,
		"hysteria2+realm": true,
		"hy2+realm":       true,
		"tuic":            true,
		"socks":           true,
		"socks5":          true,
		"socks5h":         true,
		"wireguard":       true,
		"anytls":          true,
		"mierus":          true,
	}
)

func IsBlockedSelectableNodeName(name string) bool {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || reservedSelectableNames[trimmed] {
		return true
	}
	lower := strings.ToLower(trimmed)
	if carrierOnlyRe.MatchString(lower) {
		return true
	}
	carrierCount := 0
	for _, kw := range carrierKeywords {
		if strings.Contains(lower, kw) {
			carrierCount++
		}
	}
	if carrierCount >= 2 && carrierTransitRe.MatchString(lower) {
		return true
	}
	if carrierCount >= 1 {
		for _, h := range carrierHints {
			if strings.Contains(lower, h) {
				return true
			}
		}
	}
	for _, kw := range noticeNodeKeywords {
		if strings.Contains(trimmed, kw) || strings.Contains(lower, kw) {
			return true
		}
	}
	for _, re := range noticeNodePatterns {
		if re.MatchString(trimmed) {
			return true
		}
	}
	return false
}

func sanitizeHealthChecks(cfg map[string]any) {
	norm := func(m map[string]any) {
		u, _ := m["url"].(string)
		if u == insecureGoogleHealthCheckURL {
			m["url"] = secureHealthCheckURL
			m["expected-status"] = healthCheckExpectedStatus
		} else if u == insecureCloudflareHealthURL {
			m["url"] = secureCloudflareHealthCheckURL
			m["expected-status"] = healthCheckExpectedStatus
		}
	}
	if groups, ok := cfg["proxy-groups"].([]any); ok {
		for _, g := range groups {
			if m, ok := g.(map[string]any); ok {
				norm(m)
			}
		}
	}
	if providers, ok := cfg["proxy-providers"].(map[string]any); ok {
		for _, p := range providers {
			if pm, ok := p.(map[string]any); ok {
				if hc, ok := pm["health-check"].(map[string]any); ok {
					norm(hc)
				}
			}
		}
	}
}

func sanitizeProviderBounds(cfg map[string]any) {
	if groups, ok := cfg["proxy-groups"].([]any); ok {
		for _, g := range groups {
			m, ok := g.(map[string]any)
			if !ok {
				continue
			}
			typ, _ := m["type"].(string)
			u, _ := m["url"].(string)
			if healthCheckGroupTypes[strings.ToLower(strings.TrimSpace(typ))] && strings.TrimSpace(u) != "" {
				m["interval"] = clampIntAny(m["interval"], providerHCIntervalMinSec, providerHCIntervalMaxSec, nodeHealthCheckIntervalSec)
				m["timeout"] = clampIntAny(m["timeout"], providerHCTimeoutMinMs, providerHCTimeoutMaxMs, providerHCTimeoutMs)
				m["lazy"] = true
			}
		}
	}
	clampProviders(cfg["proxy-providers"], proxyProviderSizeLimitBytes, proxyProviderRefreshIntervalSec, true)
	clampProviders(cfg["rule-providers"], ruleProviderSizeLimitBytes, ruleProviderRefreshIntervalSec, false)
}

func clampProviders(raw any, sizeLimit, defaultRefresh int, withHC bool) {
	providers, ok := raw.(map[string]any)
	if !ok {
		return
	}
	for _, p := range providers {
		m, ok := p.(map[string]any)
		if !ok {
			continue
		}
		typ, _ := m["type"].(string)
		if strings.ToLower(strings.TrimSpace(typ)) != "http" {
			continue
		}
		m["size-limit"] = clampPositiveIntAny(m["size-limit"], sizeLimit, sizeLimit)
		m["interval"] = clampIntAny(m["interval"], providerRefreshIntervalMinSec, providerRefreshIntervalMaxSec, defaultRefresh)
		if withHC {
			if hc, ok := m["health-check"].(map[string]any); ok {
				hc["interval"] = clampIntAny(hc["interval"], providerHCIntervalMinSec, providerHCIntervalMaxSec, nodeHealthCheckIntervalSec)
				hc["timeout"] = clampIntAny(hc["timeout"], providerHCTimeoutMinMs, providerHCTimeoutMaxMs, providerHCTimeoutMs)
				hc["lazy"] = true
			}
		}
	}
}

func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int64:
		return int(n), true
	case float64:
		return int(n), true
	default:
		return 0, false
	}
}

func clampIntAny(v any, minVal, maxVal, fallback int) int {
	n, ok := toInt(v)
	if !ok {
		return fallback
	}
	if n < minVal {
		return minVal
	}
	if n > maxVal {
		return maxVal
	}
	return n
}

func clampPositiveIntAny(v any, maxVal, fallback int) int {
	n, ok := toInt(v)
	if !ok || n <= 0 {
		return fallback
	}
	if n > maxVal {
		return maxVal
	}
	return n
}

func sanitizeNoticeNodes(cfg map[string]any) {
	rawProxies, ok := cfg["proxies"].([]any)
	if !ok {
		return
	}
	blocked := map[string]bool{}
	validNames := map[string]bool{}
	var filtered []any
	for _, item := range rawProxies {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		if name == "" {
			continue
		}
		if IsBlockedSelectableNodeName(name) {
			blocked[name] = true
			continue
		}
		validNames[name] = true
		filtered = append(filtered, m)
	}
	cfg["proxies"] = filtered
	groups, ok := cfg["proxy-groups"].([]any)
	if !ok {
		return
	}
	groupNames := map[string]bool{}
	for _, g := range groups {
		if m, ok := g.(map[string]any); ok {
			if name, ok := m["name"].(string); ok && name != "" {
				groupNames[name] = true
			}
		}
	}
	for _, g := range groups {
		m, ok := g.(map[string]any)
		if !ok {
			continue
		}
		arr, ok := m["proxies"].([]any)
		if !ok {
			continue
		}
		var kept []any
		for _, p := range arr {
			s, ok := p.(string)
			if !ok {
				kept = append(kept, p)
				continue
			}
			if reservedSelectableNames[s] && groupNames[s] {
				kept = append(kept, s)
				continue
			}
			if !blocked[s] && !IsBlockedSelectableNodeName(s) && (validNames[s] || groupNames[s] || builtInProxyNames[s]) {
				kept = append(kept, s)
			}
		}
		m["proxies"] = kept
	}
}

func findPrimaryProxyTarget(cfg map[string]any) string {
	groups, ok := cfg["proxy-groups"].([]any)
	if !ok {
		return ""
	}
	for _, g := range groups {
		m, ok := g.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		if strings.TrimSpace(name) == "" {
			continue
		}
		typ, _ := m["type"].(string)
		if !routableGroupTypes[strings.ToLower(strings.TrimSpace(typ))] {
			continue
		}
		proxies, _ := m["proxies"].([]any)
		use, _ := m["use"].([]any)
		if len(proxies) > 0 || len(use) > 0 {
			return name
		}
	}
	return ""
}

func findFirstUsableInlineProxy(cfg map[string]any) string {
	proxies, ok := cfg["proxies"].([]any)
	if !ok {
		return ""
	}
	for _, p := range proxies {
		if m, ok := p.(map[string]any); ok {
			name, _ := m["name"].(string)
			if name != "" && strings.TrimSpace(name) == name && !IsBlockedSelectableNodeName(name) {
				return name
			}
		}
	}
	return ""
}

func orderProxyNames(names []string) []string {
	for _, n := range names {
		if strings.Contains(n, "台湾") && strings.Contains(n, "08") && strings.Contains(n, "家宽") {
			out := []string{n}
			for _, other := range names {
				if other != n {
					out = append(out, other)
				}
			}
			return out
		}
	}
	return names
}

func IsUsableSubscriptionYAML(text string) bool { return parseSubscription([]byte(text)) != nil }

func parseSubscription(text []byte) map[string]any {
	trimmed := bytes.TrimSpace(text)
	if len(trimmed) == 0 || trimmed[0] == '<' {
		return nil
	}
	for _, r := range string(trimmed) {
		if r == 0x7f || (r >= 0x80 && r <= 0x9f) || (r < 0x20 && r != '\t' && r != '\n' && r != '\r') {
			return nil
		}
	}
	var parsed map[string]any
	if err := yaml.Unmarshal(trimmed, &parsed); err != nil || parsed == nil {
		return nil
	}
	if proxies, ok := parsed["proxies"].([]any); ok {
		for _, p := range proxies {
			if m, ok := p.(map[string]any); ok {
				name, _ := m["name"].(string)
				typ, _ := m["type"].(string)
				if strings.TrimSpace(name) != "" && strings.TrimSpace(typ) != "" && !IsBlockedSelectableNodeName(name) {
					return parsed
				}
			}
		}
	}
	if providers, ok := parsed["proxy-providers"].(map[string]any); ok {
		hasProviderURL := false
		for _, p := range providers {
			if m, ok := p.(map[string]any); ok {
				if u, _ := m["url"].(string); strings.TrimSpace(u) != "" {
					hasProviderURL = true
					break
				}
			}
		}
		_, hasRules := parsed["rules"].([]any)
		_, hasGroups := parsed["proxy-groups"].([]any)
		if hasProviderURL && (hasRules || hasGroups) {
			return parsed
		}
	}
	return nil
}

func countParsedNodes(parsed map[string]any) int {
	if parsed == nil {
		return 0
	}
	proxies, ok := parsed["proxies"].([]any)
	if !ok {
		return 0
	}
	count := 0
	for _, p := range proxies {
		if m, ok := p.(map[string]any); ok {
			name, _ := m["name"].(string)
			typ, _ := m["type"].(string)
			if strings.TrimSpace(name) != "" && strings.TrimSpace(typ) != "" && !IsBlockedSelectableNodeName(name) {
				count++
			}
		}
	}
	return count
}

func decodePossibleBase64Links(raw string) (string, bool) {
	if strings.Contains(raw, "://") {
		return raw, true
	}
	compact := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, raw)
	compact = strings.TrimRight(compact, "=")
	if compact == "" {
		return "", false
	}
	decoded, err := base64.RawStdEncoding.DecodeString(compact)
	if err != nil {
		decoded, err = base64.RawURLEncoding.DecodeString(compact)
	}
	if err != nil {
		return "", false
	}
	return string(decoded), true
}

func validateNodeLinkLine(line string) error {
	if strings.IndexFunc(line, unicode.IsControl) >= 0 {
		return errors.New("节点链接包含非法控制字符")
	}
	scheme, rest, ok := strings.Cut(line, "://")
	if !ok || strings.TrimSpace(rest) == "" {
		return errors.New("节点链接格式无效，每行需为完整的节点分享链接")
	}
	if !supportedNodeLinkSchemes[strings.ToLower(scheme)] {
		return errors.New("包含不支持的协议链接，仅支持 ss/ssr/vmess/vless/trojan/hysteria2/tuic/socks5/wireguard/anytls 等节点链接")
	}
	head, _, _ := strings.Cut(rest, "#")
	if strings.TrimSpace(head) == "" || strings.IndexFunc(head, unicode.IsSpace) >= 0 {
		return errors.New("节点链接格式无效，请检查是否有多余空格或残缺内容")
	}
	return nil
}

// NormalizeNodeLinks validates and normalizes plain or base64-encoded single-node share links.
func NormalizeNodeLinks(raw string) (string, int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", 0, errors.New("请粘贴至少一条有效节点链接")
	}
	decoded, ok := decodePossibleBase64Links(trimmed)
	if !ok {
		return "", 0, errors.New("节点链接格式无效，仅支持常见代理协议链接")
	}
	var lines []string
	for line := range strings.SplitSeq(decoded, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if err := validateNodeLinkLine(line); err != nil {
			return "", 0, err
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return "", 0, errors.New("请粘贴至少一条有效节点链接")
	}
	return strings.Join(lines, "\n"), len(lines), nil
}

// Mihomo also accepts native URL lists, optionally wrapped in base64. Retain
// that format without treating arbitrary HTML or diagnostics as providers.
func isProviderList(data []byte) bool {
	_, count, err := NormalizeNodeLinks(string(data))
	return err == nil && count > 0
}
