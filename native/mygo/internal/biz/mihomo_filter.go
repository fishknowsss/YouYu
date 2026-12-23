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
		"失去支持", "更新你的代理客户端", "官网公告", "代理客户端", "剩余", "订阅", "官网", "全部超时",
		"通知群", "交流群", "售后群", "用户群", "官方群", "官方频道",
		"客服", "失联", "防失联", "防走失",
		"最新网址", "最新地址", "最新域名", "导航页", "发布页", "永久域名", "永久地址",
		"邀请返利", "续费",
	}
	noticeNodePatterns = []*regexp.Regexp{
		regexp.MustCompile(`(?i)剩余流量[:：]`),
		regexp.MustCompile(`(?i)距离下次重置|重置剩余|套餐到期|官网地址|更新.*客户端|官网公告`),
		regexp.MustCompile(`(?i)(?:\btelegram|\btg|电报)[\s\-_·:：]*(?:群组?|频道|通知|交流|客服|\b(?:group|channel)\b)`),
		regexp.MustCompile(`(?i)\b(?:traffic|remaining|subscription|subscribe|official|address|expire|reset)\b`),
	}
	carrierOnlyRe       = regexp.MustCompile(`(?i)^(?:中国)?(?:联通|电信|移动)$|^(?:china\s*)?(?:unicom|telecom|mobile)$`)
	carrierWordsRe      = regexp.MustCompile(`(?i)联通|电信|移动|\b(?:unicom|telecom|mobile)\b`)
	carrierTransitRe    = regexp.MustCompile(`(?i)中转|\b(?:cf|cloudflare|relay)\b`)
	carrierNoiseStripRe = regexp.MustCompile(`(?i)(?:中国|\bchina\b|联通|电信|移动|\b(?:unicom|telecom|mobile)\b|中转|\b(?:cf|cloudflare|relay)\b|线路|入口|专用|仅限|[\s/|·\-_+、，,()（）【】\[\]:：])`)
	carrierHintsCN      = []string{
		"订阅", "官网", "地址", "链接", "公告", "剩余", "流量", "重置", "到期", "套餐",
		"失去支持", "客户端", "更新", "通知",
	}
	carrierHintsASCIIRe            = regexp.MustCompile(`(?i)\b(?:traffic|remaining|subscription|subscribe|official|address|expire|reset)\b`)
	promoNoticeFilterBody          = `剩余流量|剩余|订阅|官网|官网地址|订阅地址|订阅链接|距离下次重置|重置剩余|套餐到期|失去支持|更新.*客户端|全部超时|通知群|交流群|售后群|用户群|官方群|官方频道|客服|防失联|失联|防走失|最新网址|最新地址|最新域名|导航页|发布页|永久域名|永久地址|邀请返利|续费|(?:\btelegram|\btg|电报)[\s\-_·:：]*(?:群组?|频道|通知|交流|客服|\b(?:group|channel)\b)|\b(?:traffic|remaining|subscription|subscribe|official|address|expire|reset)\b`
	policyGroupNoticeExcludeFilter = `(?i)(` + promoNoticeFilterBody + `)`
	noticeExcludeFilter            = `(?i)(` + promoNoticeFilterBody + `|全球直连|节点选择|自动选择|全球拦截)`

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

func countDistinctCarriers(lower string) int {
	var hasUnicom, hasTelecom, hasMobile bool
	for _, m := range carrierWordsRe.FindAllString(lower, -1) {
		switch m {
		case "联通", "unicom":
			hasUnicom = true
		case "电信", "telecom":
			hasTelecom = true
		case "移动", "mobile":
			hasMobile = true
		}
	}
	count := 0
	if hasUnicom {
		count++
	}
	if hasTelecom {
		count++
	}
	if hasMobile {
		count++
	}
	return count
}

func IsBlockedSelectableNodeName(name string) bool {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || reservedSelectableNames[trimmed] {
		return true
	}
	lower := strings.ToLower(trimmed)
	if carrierOnlyRe.MatchString(lower) {
		return true
	}
	carrierCount := countDistinctCarriers(lower)
	if carrierCount >= 2 && carrierTransitRe.MatchString(lower) && carrierNoiseStripRe.ReplaceAllString(lower, "") == "" {
		return true
	}
	if carrierCount >= 1 {
		if carrierHintsASCIIRe.MatchString(lower) {
			return true
		}
		for _, h := range carrierHintsCN {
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
		u := strings.TrimSpace(stringField(m["url"]))
		if u == "" {
			return
		}
		if u == insecureGoogleHealthCheckURL {
			m["url"] = secureHealthCheckURL
			m["expected-status"] = healthCheckExpectedStatus
			return
		}
		if u == insecureCloudflareHealthURL {
			m["url"] = secureCloudflareHealthCheckURL
			m["expected-status"] = healthCheckExpectedStatus
			return
		}
		if validateExternalURL(u) != nil {
			m["url"] = secureHealthCheckURL
			m["expected-status"] = healthCheckExpectedStatus
			return
		}
		m["url"] = u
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

func sanitizeExternalProxyProviders(cfg map[string]any) {
	providers, ok := cfg["proxy-providers"].(map[string]any)
	if !ok {
		return
	}
	var removed map[string]bool
	markRemoved := func(name string) {
		if removed == nil {
			removed = map[string]bool{}
		}
		removed[name] = true
		delete(providers, name)
	}
	for name, raw := range providers {
		entry, ok := raw.(map[string]any)
		if !ok {
			markRemoved(name)
			continue
		}
		delete(entry, "header")
		typ := strings.ToLower(strings.TrimSpace(stringField(entry["type"])))
		if typ != "http" {
			markRemoved(name)
			continue
		}
		u := strings.TrimSpace(stringField(entry["url"]))
		if u == "" || validateExternalURL(u) != nil {
			markRemoved(name)
			continue
		}
		entry["type"] = "http"
		entry["url"] = u
	}
	if len(providers) == 0 {
		delete(cfg, "proxy-providers")
	}
	if len(removed) == 0 {
		return
	}
	groups, ok := cfg["proxy-groups"].([]any)
	if !ok {
		return
	}
	for _, g := range groups {
		m, ok := g.(map[string]any)
		if !ok {
			continue
		}
		rawUse, ok := m["use"].([]any)
		if !ok {
			continue
		}
		var kept []any
		for _, item := range rawUse {
			if name, ok := item.(string); ok && removed[name] {
				continue
			}
			kept = append(kept, item)
		}
		if len(kept) == 0 {
			delete(m, "use")
		} else {
			m["use"] = kept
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

func hasDynamicGroupMembers(m map[string]any) bool {
	if arr, ok := m["use"].([]any); ok && len(arr) > 0 {
		return true
	}
	if arr, ok := m["use"].([]string); ok && len(arr) > 0 {
		return true
	}
	for _, key := range [...]string{"include-all", "include-all-proxies", "include-all-providers"} {
		if b, ok := m[key].(bool); ok && b {
			return true
		}
	}
	return false
}

func stringSliceField(v any) []string {
	switch arr := v.(type) {
	case []string:
		return arr
	case []any:
		out := make([]string, 0, len(arr))
		for _, item := range arr {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}

func sanitizeNoticeNodes(cfg map[string]any) {
	blocked := map[string]bool{}
	validNames := map[string]bool{}
	rawProxies, hasProxies := cfg["proxies"].([]any)
	if hasProxies {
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
	}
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
		hasDynamic := hasDynamicGroupMembers(m)
		arr, hasList := m["proxies"].([]any)
		if !hasList {
			if !hasDynamic {
				m["proxies"] = []any{"DIRECT"}
			}
			continue
		}
		var kept []any
		for _, p := range arr {
			s, ok := p.(string)
			if !ok {
				kept = append(kept, p)
				continue
			}
			if groupNames[s] || builtInProxyNames[s] {
				kept = append(kept, s)
				continue
			}
			if !blocked[s] && !IsBlockedSelectableNodeName(s) && validNames[s] {
				kept = append(kept, s)
			}
		}
		if len(kept) == 0 {
			if hasDynamic {
				delete(m, "proxies")
			} else {
				m["proxies"] = []any{"DIRECT"}
			}
		} else {
			m["proxies"] = kept
		}
	}
}

func findPrimaryProxyTarget(cfg map[string]any) string {
	groups, ok := cfg["proxy-groups"].([]any)
	if !ok {
		return ""
	}
	items := make(map[string]mihomoProxyItem, len(groups))
	excluded := map[string]bool{}
	for _, g := range groups {
		m, ok := g.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		if strings.TrimSpace(name) == "" {
			continue
		}
		typ := strings.ToLower(strings.TrimSpace(stringField(m["type"])))
		if !routableGroupTypes[typ] {
			continue
		}
		hidden, _ := m["hidden"].(bool)
		if hidden {
			excluded[name] = true
		}
		proxies := stringSliceField(m["proxies"])
		use := stringSliceField(m["use"])
		hasDynamic := hasDynamicGroupMembers(m)
		if len(proxies) == 0 && !hasDynamic {
			continue
		}
		if len(proxies) > 0 && !hasDynamic {
			first := strings.ToUpper(strings.TrimSpace(proxies[0]))
			if first == "REJECT" || first == "REJECT-DROP" || first == "DIRECT" {
				excluded[name] = true
			}
		}
		all := make([]string, 0, len(proxies)+len(use)+1)
		all = append(all, proxies...)
		for _, providerName := range use {
			if strings.TrimSpace(providerName) != "" {
				all = append(all, "__provider__:"+providerName)
			}
		}
		if hasDynamic && len(use) == 0 {
			all = append(all, "__include_all__")
		}
		items[name] = mihomoProxyItem{Type: typ, All: all, Hidden: hidden}
	}
	members := groupMembers{groups: items}
	name, _, ok := members.selectorExcluding(excluded)
	if !ok {
		return ""
	}
	return name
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
				typ := strings.ToLower(strings.TrimSpace(stringField(m["type"])))
				u := strings.TrimSpace(stringField(m["url"]))
				if typ == "http" && u != "" && validateExternalURL(u) == nil {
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
