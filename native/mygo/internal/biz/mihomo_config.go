package biz

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	SelectorName                    = "节点选择"
	legacyAutoTarget                = "自动选择"
	releaseGroup                    = "YouYu GitHub 下载"
	secureHealthCheckURL            = "https://www.gstatic.com/generate_204"
	insecureGoogleHealthCheckURL    = "http://www.gstatic.com/generate_204"
	secureCloudflareHealthCheckURL  = "https://cp.cloudflare.com/generate_204"
	insecureCloudflareHealthURL     = "http://1.1.1.1/generate_204"
	healthCheckExpectedStatus       = 204
	nodeHealthCheckIntervalSec      = 1800
	autoSelectToleranceMs           = 150
	proxyProviderSizeLimitBytes     = 8 * 1024 * 1024
	ruleProviderSizeLimitBytes      = 32 * 1024 * 1024
	providerRefreshIntervalMinSec   = 3600
	providerRefreshIntervalMaxSec   = 7 * 24 * 3600
	proxyProviderRefreshIntervalSec = 12 * 3600
	ruleProviderRefreshIntervalSec  = 24 * 3600
	providerHCIntervalMinSec        = 300
	providerHCIntervalMaxSec        = 24 * 3600
	providerHCTimeoutMinMs          = 1000
	providerHCTimeoutMaxMs          = 10000
	providerHCTimeoutMs             = 5000
)

var StrategyTargets = map[string]string{
	"auto":         "自动节点",
	"fallback":     "故障转移",
	"load-balance": "负载均衡",
	"direct":       "DIRECT",
}

var StrategyOrder = []string{"auto", "fallback", "load-balance", "direct"}

var StrategyLabels = map[string]string{
	"manual":       "手动",
	"auto":         "自动节点",
	"fallback":     "故障转移",
	"load-balance": "均衡",
	"direct":       "直连",
}

var builtInProxyNames = map[string]bool{
	"COMPATIBLE": true, "DIRECT": true, "PASS": true, "REJECT": true, "REJECT-DROP": true,
}

var reservedSelectableNames = map[string]bool{
	"全球直连": true, "节点选择": true, "自动节点": true, legacyAutoTarget: true, "全球拦截": true,
}

var routableGroupTypes = map[string]bool{
	"select": true, "url-test": true, "fallback": true, "load-balance": true,
}

var healthCheckGroupTypes = map[string]bool{
	"url-test": true, "fallback": true, "load-balance": true,
}

type MihomoConfigInput struct {
	UsageOwner             string
	SubscriptionURL        string
	Secret                 string
	Mode                   string
	LogLevel               string
	RuleProfile            string
	AdBlockEnabled         bool
	DNSEnhanced            bool
	DNSSystemFallback      bool
	SnifferEnabled         bool
	IPv6Enabled            bool
	TUNEnabled             bool
	AllowLan               bool
	SubscriptionConfigText string
	ProviderFile           string
	UserRules              []UserRule
	Ports                  RuntimePorts
	PhysicalInterface      string // required when TUNEnabled == true
	RuleFallbackNames      map[string]bool
	FavoriteNodes          []string `json:"favoriteNodes,omitempty"`
	withoutAIBackup        bool
}

func BuildMihomoConfig(in MihomoConfigInput) (string, error) {
	var parsed map[string]any
	if strings.TrimSpace(in.SubscriptionConfigText) != "" {
		parsed = parseSubscription([]byte(in.SubscriptionConfigText))
		if parsed == nil {
			return "", errors.New("订阅内容无效")
		}
	}
	data, _, err := renderConfig(in, parsed)
	return string(data), err
}

func renderConfig(in MihomoConfigInput, parsed map[string]any) ([]byte, int, error) {
	if in.TUNEnabled {
		iface, err := ValidatePhysicalInterface(in.PhysicalInterface)
		if err != nil {
			return nil, 0, err
		}
		in.PhysicalInterface = iface
	}
	if in.RuleProfile != "ruleset" && in.RuleProfile != "subscription" {
		in.RuleProfile = "ruleset"
	}

	var cfg map[string]any
	managed := true
	sanitizeExternalProxyProviders(parsed)
	dialers := indexDialerTargets(parsed)
	if parsed != nil {
		cfg = buildSubscriptionMap(in, parsed)
		managed = cfg == nil
		if cfg == nil {
			cfg = buildInlineSubscriptionMap(in, parsed)
			if cfg == nil {
				return nil, 0, errors.New("订阅中没有可用节点")
			}
		}
	}
	if cfg == nil {
		cfg = buildFallbackProviderMap(in)
	}
	if len(in.FavoriteNodes) != 0 {
		if err := addFavoritePolicy(cfg, in.FavoriteNodes, managed); err != nil {
			return nil, 0, err
		}
	}
	if in.RuleProfile == "ruleset" {
		addReleaseRoute(cfg)
	}
	if err := dialers.bind(cfg); err != nil {
		return nil, 0, err
	}
	if in.ProviderFile != "" {
		providers := cfg["proxy-providers"].(map[string]any)
		provider := providers["airport"].(map[string]any)
		provider["type"] = "file"
		provider["path"] = "./" + in.ProviderFile
		delete(provider, "url")
		delete(provider, "interval")
	}
	scopeProxyProviders(cfg, in.SubscriptionURL, in.ProviderFile)
	applyTUNConfig(cfg, in)

	// Only whitelisted subscription fields are in cfg. Keep them together
	// so another launch can attach fresh runtime options to the accepted
	// policy without parsing or retaining the entire node list in memory.
	policy, err := json.Marshal(cfg)
	if err != nil {
		for k, v := range buildRuntimeOptions(in).asMap() {
			cfg[k] = v
		}
		data, err := yaml.Marshal(cfg)
		return data, 0, err
	}
	policy[len(policy)-1] = ','
	data, err := appendRuntimeOptions(policy, in)
	return data, len(policy), err
}

type mihomoProfileOptions struct {
	StoreSelected bool `json:"store-selected"`
	StoreFakeIP   bool `json:"store-fake-ip"`
}

// AllowLan is pinned as the first field so JSON serialization order matches
// resources/mihomo/config/youyu_policy.go deterministically instead of relying
// on map-key alphabetical sorting.
type mihomoRuntimeOptions struct {
	AllowLan           bool                 `json:"allow-lan"`
	UsageOwner         string               `json:"youyu-owner,omitempty"`
	BindAddress        string               `json:"bind-address,omitempty"`
	MixedPort          int                  `json:"mixed-port"`
	Mode               string               `json:"mode"`
	LogLevel           string               `json:"log-level"`
	ExternalController string               `json:"external-controller"`
	Secret             string               `json:"secret"`
	IPv6               bool                 `json:"ipv6"`
	UnifiedDelay       bool                 `json:"unified-delay"`
	TCPConcurrent      bool                 `json:"tcp-concurrent"`
	DisableKeepAlive   bool                 `json:"disable-keep-alive"`
	KeepAliveIdle      int                  `json:"keep-alive-idle"`
	KeepAliveInterval  int                  `json:"keep-alive-interval"`
	FindProcessMode    string               `json:"find-process-mode"`
	GeodataMode        bool                 `json:"geodata-mode"`
	GeoAutoUpdate      bool                 `json:"geo-auto-update"`
	GeodataLoader      string               `json:"geodata-loader"`
	GlobalUA           string               `json:"global-ua"`
	Profile            mihomoProfileOptions `json:"profile"`
	DNS                map[string]any       `json:"dns,omitempty"`
	Sniffer            map[string]any       `json:"sniffer,omitempty"`
}

func (o mihomoRuntimeOptions) asMap() map[string]any {
	m := map[string]any{
		"allow-lan":           o.AllowLan,
		"youyu-owner":         o.UsageOwner,
		"mixed-port":          o.MixedPort,
		"mode":                o.Mode,
		"log-level":           o.LogLevel,
		"external-controller": o.ExternalController,
		"secret":              o.Secret,
		"ipv6":                o.IPv6,
		"unified-delay":       o.UnifiedDelay,
		"tcp-concurrent":      o.TCPConcurrent,
		"disable-keep-alive":  o.DisableKeepAlive,
		"keep-alive-idle":     o.KeepAliveIdle,
		"keep-alive-interval": o.KeepAliveInterval,
		"find-process-mode":   o.FindProcessMode,
		"geodata-mode":        o.GeodataMode,
		"geo-auto-update":     o.GeoAutoUpdate,
		"geodata-loader":      o.GeodataLoader,
		"global-ua":           o.GlobalUA,
		"profile": map[string]any{
			"store-selected": o.Profile.StoreSelected,
			"store-fake-ip":  o.Profile.StoreFakeIP,
		},
	}
	if o.BindAddress != "" {
		m["bind-address"] = o.BindAddress
	}
	if o.DNS != nil {
		m["dns"] = o.DNS
	}
	if o.Sniffer != nil {
		m["sniffer"] = o.Sniffer
	}
	return m
}

// Both objects are nonempty and have disjoint keys. Only use a prefix
// produced above or read back from that exact accepted configuration.
func appendRuntimeOptions(policy []byte, in MihomoConfigInput) ([]byte, error) {
	runtimeJSON, err := json.Marshal(buildRuntimeOptions(in))
	if err != nil {
		return nil, err
	}
	// This newline is valid JSON whitespace. It lets the managed core
	// decode the large policy without reinterpreting typed runtime options.
	runtimeJSON[0] = '\n'
	return append(policy, runtimeJSON...), nil
}

func buildRuntimeOptions(in MihomoConfigInput) mihomoRuntimeOptions {
	if in.Mode != "rule" && in.Mode != "global" && in.Mode != "direct" {
		in.Mode = "rule"
	}
	mixedPort := in.Ports.MixedPort
	if mixedPort <= 0 {
		mixedPort = firstMixedPort
	}
	ctrlPort := in.Ports.ControllerPort
	if ctrlPort <= 0 {
		ctrlPort = 9090
	}
	dnsPort := in.Ports.DNSPort
	if dnsPort <= 0 {
		dnsPort = 1053
	}
	logLevel := normalizeKernelLogLevel(in.LogLevel)
	opts := mihomoRuntimeOptions{
		AllowLan:           in.AllowLan,
		UsageOwner:         in.UsageOwner,
		MixedPort:          mixedPort,
		Mode:               in.Mode,
		LogLevel:           logLevel,
		ExternalController: fmt.Sprintf("127.0.0.1:%d", ctrlPort),
		Secret:             in.Secret,
		IPv6:               in.IPv6Enabled,
		UnifiedDelay:       true,
		TCPConcurrent:      true,
		DisableKeepAlive:   false,
		KeepAliveIdle:      30,
		KeepAliveInterval:  15,
		FindProcessMode:    "strict",
		GeodataMode:        false,
		GeoAutoUpdate:      false,
		GeodataLoader:      "memconservative",
		GlobalUA:           "Clash Verge/2.3.2",
		Profile: mihomoProfileOptions{
			// The application persists the user's choice. The core's second
			// store blocks each selector change on a separate database batch
			// and can carry a choice into an unrelated subscription.
			StoreSelected: false,
			StoreFakeIP:   true,
		},
	}
	if in.AllowLan {
		opts.BindAddress = "*"
	}
	// Both admission and the privileged TUN relay require the loopback DNS listener.
	opts.DNS = buildDNSConfig(dnsPort, in.IPv6Enabled, in.DNSSystemFallback, in.RuleProfile == "ruleset")
	if !in.DNSEnhanced {
		opts.DNS["enhanced-mode"] = "redir-host"
		delete(opts.DNS, "fake-ip-range")
		delete(opts.DNS, "fake-ip-filter")
	}
	if in.SnifferEnabled {
		opts.Sniffer = buildSnifferConfig()
	}
	return opts
}

func buildSubscriptionMap(in MihomoConfigInput, parsed map[string]any) map[string]any {
	_, hasProxies := parsed["proxies"].([]any)
	_, hasProviders := parsed["proxy-providers"].(map[string]any)
	_, hasRules := parsed["rules"].([]any)
	_, hasGroups := parsed["proxy-groups"].([]any)
	if (!hasProxies && !hasProviders) || (!hasRules && !hasGroups) {
		return nil
	}

	merged := map[string]any{}
	for _, k := range []string{"proxies", "proxy-groups", "rules"} {
		if arr, ok := parsed[k].([]any); ok {
			merged[k] = arr
		}
	}
	for _, k := range []string{"proxy-providers", "rule-providers", "sub-rules"} {
		if rec, ok := parsed[k].(map[string]any); ok {
			merged[k] = rec
		}
	}
	if in.RuleProfile == "ruleset" {
		delete(merged, "rule-providers")
		delete(merged, "sub-rules")
	}
	var removedRuleProviders map[string]bool
	if in.RuleProfile == "subscription" {
		removedRuleProviders = scopeRuleProviders(merged, in.SubscriptionURL)
	}
	sanitizeHealthChecks(merged)
	sanitizeProviderBounds(merged)
	sanitizeNoticeNodes(merged)

	proxyTarget := findPrimaryProxyTarget(merged)
	if proxyTarget == "" {
		proxyTarget = findFirstUsableInlineProxy(merged)
	}
	if proxyTarget == "" {
		return nil
	}

	if in.RuleProfile == "ruleset" {
		baseRefs := pickExistingBaseRefs(merged["proxy-groups"])
		reserved := buildPolicyGroups(proxyTarget, baseRefs, map[string]any{"name": aiFallbackGroupName})
		reserved = append(reserved, map[string]any{"name": aiSelectorAlias}, map[string]any{"name": aiFallbackAlias})
		proxyTarget = disambiguateInlineProxyCollisions(merged, reserved, proxyTarget)
		in.applySmartRules(merged, proxyTarget, baseRefs, false)
	} else {
		proxyTarget = disambiguateInlineProxyCollisions(merged, nil, proxyTarget)
		sanitizeSubRules(merged, removedRuleProviders)
		merged["rules"] = buildSubscriptionRules(proxyTarget, in.UserRules, merged["rules"], removedRuleProviders)
	}
	return merged
}

func buildInlineSubscriptionMap(in MihomoConfigInput, parsed map[string]any) map[string]any {
	rawProxies, ok := parsed["proxies"].([]any)
	if !ok || len(rawProxies) == 0 {
		return nil
	}
	reservedGroups := map[string]bool{
		SelectorName:                    true,
		StrategyTargets["auto"]:         true,
		StrategyTargets["fallback"]:     true,
		StrategyTargets["load-balance"]: true,
		"GLOBAL":                        true,
	}
	if in.RuleProfile == "ruleset" {
		for _, g := range buildPolicyGroups(SelectorName, nil, map[string]any{"name": aiFallbackGroupName}) {
			if m, ok := g.(map[string]any); ok {
				if name, _ := m["name"].(string); name != "" {
					reservedGroups[name] = true
				}
			}
		}
	}
	namesInUse := reserveNodeNames(rawProxies, reservedGroups)
	var validProxies []any
	var names []string
	for _, item := range rawProxies {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		if !IsBlockedSelectableNodeName(name) {
			if unique := namesInUse.claim(name, reservedGroups[name]); unique != name {
				name = unique
				m["name"] = unique
			}
			validProxies = append(validProxies, m)
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	cfg := map[string]any{"proxies": validProxies}
	cfg["proxy-groups"] = buildInlineProxyGroups(names)
	if in.RuleProfile == "ruleset" {
		in.applySmartRules(cfg, SelectorName, []string{StrategyTargets["auto"], StrategyTargets["fallback"], StrategyTargets["load-balance"]}, true)
	} else {
		cfg["rules"] = buildSubscriptionRules(SelectorName, in.UserRules, nil, nil)
	}
	return cfg
}

func buildFallbackProviderMap(in MihomoConfigInput) map[string]any {
	cfg := map[string]any{
		"proxy-providers": map[string]any{
			"airport": map[string]any{
				"type":           "http",
				"url":            in.SubscriptionURL,
				"path":           "./providers/airport.yaml",
				"interval":       proxyProviderRefreshIntervalSec,
				"size-limit":     proxyProviderSizeLimitBytes,
				"exclude-filter": noticeExcludeFilter,
				"health-check": map[string]any{
					"enable":          true,
					"url":             secureHealthCheckURL,
					"expected-status": healthCheckExpectedStatus,
					"interval":        nodeHealthCheckIntervalSec,
					"timeout":         providerHCTimeoutMs,
					"lazy":            true,
				},
			},
		},
	}
	cfg["proxy-groups"] = buildProviderProxyGroups()
	if in.RuleProfile == "ruleset" {
		in.applySmartRules(cfg, SelectorName, []string{StrategyTargets["auto"], StrategyTargets["fallback"], StrategyTargets["load-balance"]}, true)
	} else {
		cfg["rules"] = buildSubscriptionRules(SelectorName, in.UserRules, nil, nil)
	}
	return cfg
}

func scopeProxyProviders(cfg map[string]any, subscriptionURL, internalProviderFile string) {
	providers, ok := cfg["proxy-providers"].(map[string]any)
	if !ok {
		return
	}
	for name, raw := range providers {
		entry, ok := raw.(map[string]any)
		if !ok {
			delete(providers, name)
			continue
		}
		delete(entry, "header")
		typ := strings.ToLower(strings.TrimSpace(stringField(entry["type"])))
		if internalProviderFile != "" && name == "airport" && typ == "file" && stringField(entry["path"]) == "./"+internalProviderFile {
			continue
		}
		if typ != "http" {
			delete(providers, name)
			continue
		}
		u := strings.TrimSpace(stringField(entry["url"]))
		if u == "" || validateExternalURL(u) != nil {
			delete(providers, name)
			continue
		}
		entry["type"] = "http"
		entry["url"] = u
		payload, _ := json.Marshal([]string{subscriptionURL, name, u})
		sum := sha256.Sum256(payload)
		entry["path"] = "./providers/youyu-" + hex.EncodeToString(sum[:]) + ".yaml"
	}
	if len(providers) == 0 {
		delete(cfg, "proxy-providers")
	}
}

func scopeRuleProviders(cfg map[string]any, subscriptionURL string) map[string]bool {
	providers, ok := cfg["rule-providers"].(map[string]any)
	if !ok {
		return nil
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
		switch typ {
		case "http":
			u := strings.TrimSpace(stringField(entry["url"]))
			if u == "" || validateExternalURL(u) != nil {
				markRemoved(name)
				continue
			}
			ext := ".yaml"
			switch strings.ToLower(strings.TrimSpace(stringField(entry["format"]))) {
			case "mrs":
				ext = ".mrs"
			case "text":
				ext = ".txt"
			}
			entry["type"] = "http"
			entry["url"] = u
			payload, _ := json.Marshal([]string{subscriptionURL, name, u})
			sum := sha256.Sum256(payload)
			entry["path"] = "./rule-providers/youyu-" + hex.EncodeToString(sum[:]) + ext
		case "inline":
			delete(entry, "path")
			delete(entry, "url")
		default:
			markRemoved(name)
		}
	}
	if len(providers) == 0 {
		delete(cfg, "rule-providers")
	}
	return removed
}

func sanitizeSubRules(cfg map[string]any, removedRuleProviders map[string]bool) {
	if len(removedRuleProviders) == 0 {
		return
	}
	subRules, ok := cfg["sub-rules"].(map[string]any)
	if !ok {
		return
	}
	for name, raw := range subRules {
		arr, ok := raw.([]any)
		if !ok {
			continue
		}
		filtered := make([]any, 0, len(arr))
		for _, item := range arr {
			r, ok := item.(string)
			if !ok {
				filtered = append(filtered, item)
				continue
			}
			trimmed := strings.TrimSpace(r)
			if strings.HasPrefix(strings.ToUpper(trimmed), "RULE-SET,") {
				parts := strings.Split(trimmed, ",")
				if len(parts) >= 2 && removedRuleProviders[strings.TrimSpace(parts[1])] {
					continue
				}
			}
			filtered = append(filtered, item)
		}
		subRules[name] = filtered
	}
}

func stringField(v any) string {
	s, _ := v.(string)
	return s
}

// Reserve even later labels before allocating suffixes. A duplicate must
// never take over a distinct node already named “X (节点)” in the source.
type nodeNames map[string]int

func reserveNodeNames(proxies []any, groups map[string]bool) nodeNames {
	used := make(nodeNames, len(proxies)+len(groups))
	for name := range groups {
		used[name] = 0
	}
	for _, raw := range proxies {
		if proxy, ok := raw.(map[string]any); ok {
			used[stringField(proxy["name"])] = 0
		}
	}
	return used
}

func (used nodeNames) claim(name string, reserved bool) string {
	if used[name] == 0 && !reserved {
		used[name] = 1
		return name
	}
	for n := max(1, used[name]); ; n++ {
		next := name + " (节点)"
		if n > 1 {
			next = fmt.Sprintf("%s (节点 %d)", name, n)
		}
		if _, taken := used[next]; !taken {
			used[name], used[next] = n+1, 1
			return next
		}
	}
}

// Keep references to the original proxy objects. Both import paths rename them
// in place, and a dialer may precede its target or itself depend on another.
type dialerTargets map[string][]map[string]any

func providerDialer(raw any) map[string]any {
	provider, _ := raw.(map[string]any)
	override, _ := provider["override"].(map[string]any)
	// Mihomo applies override last, including an explicit empty string.
	if override["dialer-proxy"] != nil {
		return override
	}
	return provider
}

func indexDialerTargets(parsed map[string]any) dialerTargets {
	proxies, _ := parsed["proxies"].([]any)
	var targets dialerTargets
	record := func(proxy map[string]any) {
		if via := stringField(proxy["dialer-proxy"]); via != "" {
			if targets == nil {
				targets = make(dialerTargets)
			}
			targets[via] = nil
		}
	}
	for _, raw := range proxies {
		proxy, _ := raw.(map[string]any)
		record(proxy)
	}
	providers, _ := parsed["proxy-providers"].(map[string]any)
	for _, raw := range providers {
		record(providerDialer(raw))
	}
	if targets == nil {
		return nil
	}
	groups, _ := parsed["proxy-groups"].([]any)
	for _, raw := range groups {
		group, _ := raw.(map[string]any)
		delete(targets, stringField(group["name"]))
	}
	for _, raw := range proxies {
		proxy, _ := raw.(map[string]any)
		name := stringField(proxy["name"])
		if list, ok := targets[name]; ok {
			targets[name] = append(list, proxy)
		}
	}
	return targets
}

func (targets dialerTargets) bind(cfg map[string]any) error {
	if len(targets) == 0 {
		return nil
	}
	proxies, _ := cfg["proxies"].([]any)
	groups, _ := cfg["proxy-groups"].([]any)
	reserved := make(map[string]bool, len(groups))
	for _, raw := range groups {
		g, _ := raw.(map[string]any)
		reserved[stringField(g["name"])] = true
	}
	visible := len(proxies)
	id := 0
	bind := func(proxy map[string]any) error {
		via := stringField(proxy["dialer-proxy"])
		matches := targets[via]
		if len(matches) == 0 {
			return nil
		}
		if len(matches) != 1 {
			return errors.New("中转节点重名，请在订阅中为它们设置不同的名称")
		}
		target := matches[0]
		if target["name"] == via && IsBlockedSelectableNodeName(via) {
			// Retain only reachable dependencies after building selectable groups.
			for {
				id++
				name := fmt.Sprintf("YouYu 订阅中转 %d", id)
				if _, referenced := targets[name]; !referenced && !reserved[name] {
					target["name"] = name
					break
				}
			}
			proxies = append(proxies, target)
		}
		proxy["dialer-proxy"] = target["name"]
		return nil
	}
	providers, _ := cfg["proxy-providers"].(map[string]any)
	for _, name := range slices.Sorted(maps.Keys(providers)) {
		if err := bind(providerDialer(providers[name])); err != nil {
			return err
		}
	}
	for i := 0; i < len(proxies); i++ {
		proxy, _ := proxies[i].(map[string]any)
		if err := bind(proxy); err != nil {
			return err
		}
	}
	if len(proxies) > visible {
		cfg["proxies"] = proxies
		for _, raw := range groups {
			g, _ := raw.(map[string]any)
			if g["include-all"] == true || g["include-all-proxies"] == true {
				filter := "^YouYu 订阅中转 [0-9]+$"
				if old := stringField(g["exclude-filter"]); old != "" {
					filter = old + "\x60" + filter
				}
				g["exclude-filter"] = filter
			}
		}
	}
	return nil
}

func disambiguateInlineProxyCollisions(cfg map[string]any, addedGroups []any, proxyTarget string) string {
	proxies, _ := cfg["proxies"].([]any)
	if len(proxies) == 0 {
		return proxyTarget
	}
	groups, _ := cfg["proxy-groups"].([]any)
	reserved := map[string]bool{}
	for _, list := range [][]any{groups, addedGroups} {
		for _, raw := range list {
			if group, ok := raw.(map[string]any); ok {
				reserved[stringField(group["name"])] = true
			}
		}
	}
	used := reserveNodeNames(proxies, reserved)
	renames := map[string][]string{}
	for _, raw := range proxies {
		proxy, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		name := stringField(proxy["name"])
		if name == "" {
			continue
		}
		unique := used.claim(name, reserved[name])
		if unique == name {
			continue
		}
		proxy["name"] = unique
		if !reserved[name] && len(renames[name]) == 0 {
			renames[name] = []string{name}
		}
		renames[name] = append(renames[name], unique)
	}
	if len(renames) == 0 {
		return proxyTarget
	}
	// An existing group reference must continue to select that group.
	for _, raw := range groups {
		if group, ok := raw.(map[string]any); ok {
			delete(renames, stringField(group["name"]))
		}
	}
	for _, raw := range groups {
		group, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		refs := stringSliceField(group["proxies"])
		if len(refs) == 0 {
			continue
		}
		expanded := make([]string, 0, len(refs))
		seen := map[string]bool{}
		for _, name := range refs {
			if aliases, ok := renames[name]; !ok {
				expanded = append(expanded, name)
			} else if !seen[name] {
				expanded = append(expanded, aliases...)
				seen[name] = true
			}
		}
		group["proxies"] = expanded
	}
	if aliases := renames[proxyTarget]; len(aliases) > 0 {
		return aliases[0]
	}
	return proxyTarget
}

// Managed profiles always route GLOBAL through the same selector as the
// rules. This also keeps the synthetic group from duplicating every node
// and starting in DIRECT until a later controller request.
func managedGlobal() map[string]any {
	return map[string]any{"name": "GLOBAL", "type": "select", "proxies": []string{SelectorName}}
}

func buildProviderProxyGroups() []any {
	return []any{
		map[string]any{
			"name":    SelectorName,
			"type":    "select",
			"use":     []string{"airport"},
			"proxies": []string{StrategyTargets["auto"], StrategyTargets["fallback"], StrategyTargets["load-balance"], StrategyTargets["direct"]},
		},
		map[string]any{
			"name":              StrategyTargets["auto"],
			"type":              "url-test",
			"youyu-keep-active": true,
			"use":               []string{"airport"},
			"url":               secureHealthCheckURL,
			"expected-status":   healthCheckExpectedStatus,
			"interval":          nodeHealthCheckIntervalSec,
			"tolerance":         autoSelectToleranceMs,
			"lazy":              true,
		},
		map[string]any{
			"name":            StrategyTargets["fallback"],
			"type":            "fallback",
			"use":             []string{"airport"},
			"url":             secureHealthCheckURL,
			"expected-status": healthCheckExpectedStatus,
			"interval":        nodeHealthCheckIntervalSec,
			"lazy":            true,
		},
		map[string]any{
			"name":            StrategyTargets["load-balance"],
			"type":            "load-balance",
			"strategy":        "consistent-hashing",
			"use":             []string{"airport"},
			"url":             secureHealthCheckURL,
			"expected-status": healthCheckExpectedStatus,
			"interval":        nodeHealthCheckIntervalSec,
			"lazy":            true,
		},
		managedGlobal(),
	}
}

func buildInlineProxyGroups(ordered []string) []any {
	selProxies := []string{StrategyTargets["auto"], ordered[0], StrategyTargets["fallback"], StrategyTargets["load-balance"], StrategyTargets["direct"]}
	selProxies = append(selProxies, ordered[1:]...)
	return []any{
		map[string]any{"name": SelectorName, "type": "select", "proxies": selProxies},
		map[string]any{
			"name": StrategyTargets["auto"], "type": "url-test", "proxies": ordered,
			"youyu-keep-active": true,
			"url":               secureHealthCheckURL, "expected-status": healthCheckExpectedStatus,
			"interval": nodeHealthCheckIntervalSec, "tolerance": autoSelectToleranceMs, "lazy": true,
		},
		map[string]any{
			"name": StrategyTargets["fallback"], "type": "fallback", "proxies": ordered,
			"url": secureHealthCheckURL, "expected-status": healthCheckExpectedStatus,
			"interval": nodeHealthCheckIntervalSec, "lazy": true,
		},
		map[string]any{
			"name": StrategyTargets["load-balance"], "type": "load-balance", "proxies": ordered,
			"url": secureHealthCheckURL, "expected-status": healthCheckExpectedStatus,
			"interval": nodeHealthCheckIntervalSec, "strategy": "consistent-hashing", "lazy": true,
		},
		managedGlobal(),
	}
}

func pickExistingBaseRefs(rawGroups any) []string {
	groups, ok := rawGroups.([]any)
	if !ok {
		return nil
	}
	names := map[string]bool{}
	for _, g := range groups {
		if m, ok := g.(map[string]any); ok {
			if name, ok := m["name"].(string); ok {
				names[name] = true
			}
		}
	}
	var out []string
	for _, c := range []string{StrategyTargets["auto"], legacyAutoTarget, StrategyTargets["fallback"], StrategyTargets["load-balance"]} {
		if names[c] {
			out = append(out, c)
		}
	}
	return out
}

// Imported groups keep their names and references. If they shadow a built-in
// group, send managed rules to the built-in default, never the imported group.
func mergePolicyGroups(existing any, policies []any) ([]any, map[string]string) {
	groups, _ := existing.([]any)
	seen := make(map[string]bool, len(groups))
	merged := make([]any, 0, len(groups)+len(policies))
	for _, raw := range groups {
		g, _ := raw.(map[string]any)
		name, _ := g["name"].(string)
		if name != "" && seen[name] {
			continue
		}
		seen[name] = true
		merged = append(merged, raw)
	}
	targets := map[string]string{}
	// Keep imported groups untouched. Point managed rules and references at
	// our own groups when their display names have been taken.
	for _, raw := range policies {
		g := raw.(map[string]any)
		switch g["name"] {
		case aiGroupName:
			if seen[aiGroupName] && !seen[aiSelectorAlias] {
				g["name"] = aiSelectorAlias
				targets[aiGroupName] = aiSelectorAlias
			}
			if seen[aiFallbackGroupName] {
				proxies := g["proxies"].([]string)
				for i, p := range proxies {
					if p == aiFallbackGroupName {
						if seen[aiFallbackAlias] {
							g["proxies"] = append(proxies[:i], proxies[i+1:]...)
						} else {
							proxies[i] = aiFallbackAlias
						}
						break
					}
				}
			}
		case aiFallbackGroupName:
			if seen[aiFallbackGroupName] && !seen[aiFallbackAlias] {
				g["name"] = aiFallbackAlias
			}
		}
	}
	for _, raw := range policies {
		policy := raw.(map[string]any)
		name := policy["name"].(string)
		if seen[name] {
			if proxies := stringSliceField(policy["proxies"]); len(proxies) > 0 {
				targets[name] = proxies[0]
			}
		} else {
			merged = append(merged, raw)
		}
	}
	return merged, targets
}

func dedupeStrings(items []string) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		k := strings.ToLower(strings.TrimSpace(item))
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, item)
	}
	return out
}
