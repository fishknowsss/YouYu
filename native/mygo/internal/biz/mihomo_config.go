package biz

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

const (
	SelectorName                    = "节点选择"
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
	"auto":         "自动选择",
	"fallback":     "故障转移",
	"load-balance": "负载均衡",
	"direct":       "DIRECT",
}

var StrategyOrder = []string{"auto", "fallback", "load-balance", "direct"}

var StrategyLabels = map[string]string{
	"manual":       "手动",
	"auto":         "自动",
	"fallback":     "故障转移",
	"load-balance": "均衡",
	"direct":       "直连",
}

var builtInProxyNames = map[string]bool{
	"COMPATIBLE": true, "DIRECT": true, "PASS": true, "REJECT": true, "REJECT-DROP": true,
}

var reservedSelectableNames = map[string]bool{
	"全球直连": true, "节点选择": true, "自动选择": true, "全球拦截": true,
}

var routableGroupTypes = map[string]bool{
	"select": true, "url-test": true, "fallback": true, "load-balance": true,
}

var healthCheckGroupTypes = map[string]bool{
	"url-test": true, "fallback": true, "load-balance": true,
}

type MihomoConfigInput struct {
	SubscriptionURL        string
	Secret                 string
	Mode                   string
	RuleProfile            string
	AdBlockEnabled         bool
	DNSEnhanced            bool
	SnifferEnabled         bool
	TUNEnabled             bool
	AllowLan               bool
	SubscriptionConfigText string
	ProviderFile           string
	RemoteConfig           *RemoteControlConfig
	UserRules              []UserRule
	Ports                  RuntimePorts
	PhysicalInterface      string // required when TUNEnabled == true
	RuleFallbackNames      map[string]bool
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
	if parsed != nil {
		cfg = buildSubscriptionMap(in, parsed)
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
	if in.RuleProfile == "ruleset" {
		addReleaseRoute(cfg)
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
		mixedPort = 7890
	}
	ctrlPort := in.Ports.ControllerPort
	if ctrlPort <= 0 {
		ctrlPort = 9090
	}
	dnsPort := in.Ports.DNSPort
	if dnsPort <= 0 {
		dnsPort = 1053
	}
	opts := mihomoRuntimeOptions{
		AllowLan:           in.AllowLan,
		MixedPort:          mixedPort,
		Mode:               in.Mode,
		LogLevel:           "warning",
		ExternalController: fmt.Sprintf("127.0.0.1:%d", ctrlPort),
		Secret:             in.Secret,
		IPv6:               false,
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
	if in.DNSEnhanced {
		opts.DNS = buildDNSConfig(dnsPort)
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
	sanitizeExternalProxyProviders(merged)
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
		policyGroups := buildPolicyGroups(proxyTarget, baseRefs)
		if nextTarget := disambiguateInlineProxyCollisions(merged, policyGroups, proxyTarget); nextTarget != proxyTarget {
			proxyTarget = nextTarget
			policyGroups = buildPolicyGroups(proxyTarget, baseRefs)
		}
		merged["rule-providers"] = buildRuleProviders(proxyTarget, in.RuleFallbackNames, in.AdBlockEnabled)
		merged["proxy-groups"] = mergePolicyGroups(merged["proxy-groups"], policyGroups, proxyTarget)
		merged["rules"] = buildRuleSetRules(proxyTarget, in.RemoteConfig, in.AdBlockEnabled, in.UserRules...)
	} else {
		sanitizeSubRules(merged, removedRuleProviders)
		merged["rules"] = buildRulesForFullSubscription(merged["rules"], proxyTarget, in.RemoteConfig, removedRuleProviders, in.UserRules...)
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
		for _, g := range buildPolicyGroups(SelectorName, nil) {
			if m, ok := g.(map[string]any); ok {
				if name, _ := m["name"].(string); name != "" {
					reservedGroups[name] = true
				}
			}
		}
	}
	usedNames := make(map[string]bool, len(rawProxies)+len(reservedGroups))
	for k := range reservedGroups {
		usedNames[k] = true
	}
	for k := range builtInProxyNames {
		usedNames[k] = true
	}
	for _, item := range rawProxies {
		if m, ok := item.(map[string]any); ok {
			if name, _ := m["name"].(string); name != "" {
				usedNames[name] = true
			}
		}
	}
	var validProxies []any
	var names []string
	for _, item := range rawProxies {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		if name != "" && strings.TrimSpace(name) == name && !IsBlockedSelectableNodeName(name) {
			if reservedGroups[name] {
				renamed := uniqueDisambiguatedProxyName(name, usedNames)
				cloned := make(map[string]any, len(m))
				for k, v := range m {
					cloned[k] = v
				}
				cloned["name"] = renamed
				m = cloned
				name = renamed
			}
			validProxies = append(validProxies, m)
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	cfg := map[string]any{"proxies": validProxies}
	groups := buildInlineProxyGroups(names)
	if in.RuleProfile == "ruleset" {
		cfg["rule-providers"] = buildRuleProviders(SelectorName, in.RuleFallbackNames, in.AdBlockEnabled)
		groups = append(groups, buildPolicyGroups(SelectorName, []string{"自动选择", "故障转移", "负载均衡"})...)
		cfg["rules"] = buildRuleSetRules(SelectorName, in.RemoteConfig, in.AdBlockEnabled, in.UserRules...)
	} else {
		cfg["rules"] = buildManagedRules(SelectorName, in.RemoteConfig, in.UserRules...)
	}
	cfg["proxy-groups"] = groups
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
	groups := buildProviderProxyGroups()
	if in.RuleProfile == "ruleset" {
		cfg["rule-providers"] = buildRuleProviders(SelectorName, in.RuleFallbackNames, in.AdBlockEnabled)
		groups = append(groups, buildPolicyGroups(SelectorName, []string{"自动选择", "故障转移", "负载均衡"})...)
		cfg["rules"] = buildRuleSetRules(SelectorName, in.RemoteConfig, in.AdBlockEnabled, in.UserRules...)
	} else {
		cfg["rules"] = buildManagedRules(SelectorName, in.RemoteConfig, in.UserRules...)
	}
	cfg["proxy-groups"] = groups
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

func uniqueDisambiguatedProxyName(base string, used map[string]bool) string {
	candidate := base + " (节点)"
	if !used[candidate] {
		used[candidate] = true
		return candidate
	}
	for n := 2; ; n++ {
		candidate = fmt.Sprintf("%s (节点 %d)", base, n)
		if !used[candidate] {
			used[candidate] = true
			return candidate
		}
	}
}

func disambiguateInlineProxyCollisions(cfg map[string]any, addedGroups []any, proxyTarget string) string {
	rawProxies, ok := cfg["proxies"].([]any)
	if !ok || len(rawProxies) == 0 {
		return proxyTarget
	}
	existingGroups := map[string]bool{}
	if groups, ok := cfg["proxy-groups"].([]any); ok {
		for _, g := range groups {
			if m, ok := g.(map[string]any); ok {
				if name, _ := m["name"].(string); name != "" {
					existingGroups[name] = true
				}
			}
		}
	}
	addedNames := map[string]bool{}
	for _, g := range addedGroups {
		if m, ok := g.(map[string]any); ok {
			if name, _ := m["name"].(string); name != "" && !existingGroups[name] {
				addedNames[name] = true
			}
		}
	}
	if len(addedNames) == 0 {
		return proxyTarget
	}
	used := make(map[string]bool, len(rawProxies)+len(existingGroups)+len(addedNames))
	for k := range existingGroups {
		used[k] = true
	}
	for k := range addedNames {
		used[k] = true
	}
	for k := range builtInProxyNames {
		used[k] = true
	}
	for _, item := range rawProxies {
		if m, ok := item.(map[string]any); ok {
			if name, _ := m["name"].(string); name != "" {
				used[name] = true
			}
		}
	}
	renames := map[string]string{}
	for _, item := range rawProxies {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		name, _ := m["name"].(string)
		if name == "" || !addedNames[name] {
			continue
		}
		renamed := uniqueDisambiguatedProxyName(name, used)
		m["name"] = renamed
		renames[name] = renamed
	}
	if len(renames) == 0 {
		return proxyTarget
	}
	if groups, ok := cfg["proxy-groups"].([]any); ok {
		for _, g := range groups {
			m, ok := g.(map[string]any)
			if !ok {
				continue
			}
			switch arr := m["proxies"].(type) {
			case []any:
				for i, v := range arr {
					if s, ok := v.(string); ok && !existingGroups[s] {
						if renamed, hit := renames[s]; hit {
							arr[i] = renamed
						}
					}
				}
			case []string:
				for i, s := range arr {
					if !existingGroups[s] {
						if renamed, hit := renames[s]; hit {
							arr[i] = renamed
						}
					}
				}
			}
		}
	}
	if !existingGroups[proxyTarget] {
		if renamed, hit := renames[proxyTarget]; hit {
			return renamed
		}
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
			"name":            StrategyTargets["auto"],
			"type":            "url-test",
			"use":             []string{"airport"},
			"url":             secureHealthCheckURL,
			"expected-status": healthCheckExpectedStatus,
			"interval":        nodeHealthCheckIntervalSec,
			"tolerance":       autoSelectToleranceMs,
			"lazy":            true,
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
			"url": secureHealthCheckURL, "expected-status": healthCheckExpectedStatus,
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
	for _, c := range []string{"自动选择", "故障转移", "负载均衡"} {
		if names[c] {
			out = append(out, c)
		}
	}
	return out
}

func mergePolicyGroups(existing any, added []any, proxyTarget string) []any {
	arr, ok := existing.([]any)
	if !ok {
		return added
	}
	override := make(map[string]any, len(added))
	for _, g := range added {
		if m, ok := g.(map[string]any); ok {
			if name, _ := m["name"].(string); isFineGrainedPolicyGroup(name) && name != proxyTarget {
				override[name] = g
			}
		}
	}
	if len(override) == 0 {
		return mergeGroupsByName(existing, added)
	}
	filtered := make([]any, 0, len(arr))
	for _, g := range arr {
		if m, ok := g.(map[string]any); ok {
			if name, _ := m["name"].(string); override[name] != nil {
				continue
			}
		}
		filtered = append(filtered, g)
	}
	return mergeGroupsByName(filtered, added)
}

func mergeGroupsByName(existing any, added []any) []any {
	arr, ok := existing.([]any)
	if !ok {
		return added
	}
	seen := map[string]bool{}
	var out []any
	for _, g := range append(append([]any(nil), arr...), added...) {
		m, ok := g.(map[string]any)
		if !ok {
			out = append(out, g)
			continue
		}
		name, _ := m["name"].(string)
		if name != "" {
			if seen[name] {
				continue
			}
			seen[name] = true
		}
		out = append(out, g)
	}
	return out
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
