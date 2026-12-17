package biz

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"runtime"
	"slices"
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
	ruleBaseURL                     = "https://raw.githubusercontent.com/blackmatrix7/ios_rule_script/master/rule/Clash"
)

// Zero-bootstrap IP-direct DoH resolvers eliminate cold-start/wake DNS stall.
var (
	ipDirectDoHResolvers = []string{
		"https://223.5.5.5/dns-query",
		"https://1.12.12.12/dns-query",
	}
	defaultBootstrapDNS = []string{"223.5.5.5", "119.29.29.29"}
	stableProxyDoH      = []string{
		"https://1.1.1.1/dns-query#RULES",
		"https://8.8.8.8/dns-query#RULES",
	}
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
	"select": true, "url-test": true, "fallback": true, "load-balance": true, "relay": true,
}

var healthCheckGroupTypes = map[string]bool{
	"url-test": true, "fallback": true, "load-balance": true,
}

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
	windowsIfaceRe      = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} _().#-]{0,126}$`)
	validIfaceRe        = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,12}\d+$`)
	tunnelIfaceRe       = regexp.MustCompile(`(?i)^(?:(?:utun|lo|tun|tap)\d*$|loopback|wintun|youyu|mihomo|wireguard)`)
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

var criticalProxyDomains = []string{
	"openai.com", "chatgpt.com", "oaistatic.com", "oaiusercontent.com",
	"anthropic.com", "claude.ai", "gemini.google.com", "aistudio.google.com",
	"generativelanguage.googleapis.com", "labs.google", "flow.google.com",
	"perplexity.ai", "poe.com", "pixverse.ai",
	"github.com", "githubassets.com", "githubusercontent.com", "githubcopilot.com",
	"discord.com", "discord.gg", "discordapp.com", "discordapp.net", "discord.media",
	"hcaptcha.com", "hcaptchausercontent.com", "js.hcaptcha.com",
	"recaptcha.net", "gstatic.com", "challenges.cloudflare.com", "turnstile.cloudflare.com",
}

var aiFlowDomains = []string{
	"openai.com", "chatgpt.com", "oaistatic.com", "oaiusercontent.com",
	"anthropic.com", "claude.ai", "flow.google.com", "labs.google",
	"google.com", "google", "googleapis.com", "googleusercontent.com",
	"gstatic.com", "ggpht.com", "googlevideo.com", "ytimg.com",
	"withgoogle.com", "firebaseapp.com", "firebaseio.com",
}

var steamAccelDomains = []string{
	"steampowered.com", "api.steampowered.com", "checkout.steampowered.com",
	"help.steampowered.com", "login.steampowered.com", "steamcommunity.com",
	"steamstatic.com", "steamcontent.com", "steamserver.net", "steam-chat.com",
	"steamgames.com", "steamusercontent.com", "valvesoftware.com",
	"cdn.cloudflare.steamstatic.com", "community.cloudflare.steamstatic.com",
	"store.cloudflare.steamstatic.com", "avatars.cloudflare.steamstatic.com",
	"clan.cloudflare.steamstatic.com", "shared.cloudflare.steamstatic.com",
	"steamcdn-a.akamaihd.net", "steamstore-a.akamaihd.net", "steamuserimages-a.akamaihd.net",
	"shared.akamai.steamstatic.com", "clan.akamai.steamstatic.com",
	"steamcloud-ugc.storage.googleapis.com", "steamcloud-eu-ams.storage.googleapis.com",
	"steamcloud-eu-fra.storage.googleapis.com", "steamcloud-eu.storage.googleapis.com",
	"steamcloud-finland.storage.googleapis.com", "steamcloud-saopaulo.storage.googleapis.com",
	"steamcloud-singapore.storage.googleapis.com", "steamcloud-sydney.storage.googleapis.com",
	"steamcloud-taiwan.storage.googleapis.com",
}

var codexDNSDomains = []string{"openai.com", "chatgpt.com", "oaistatic.com", "oaiusercontent.com"}

var msDirectDomains = []string{
	"apps.microsoft.com", "mp.microsoft.com", "delivery.mp.microsoft.com",
	"storeedgefd.dsx.mp.microsoft.com", "displaycatalog.mp.microsoft.com",
	"purchase.mp.microsoft.com", "licensing.mp.microsoft.com",
	"dl.delivery.mp.microsoft.com", "tlu.dl.delivery.mp.microsoft.com",
	"fe3.delivery.mp.microsoft.com", "store-images.s-microsoft.com",
	"store-images.microsoft.com", "storecatalogrevocation.storequality.microsoft.com",
	"sls.update.microsoft.com", "login.live.com", "login.microsoftonline.com",
	"windowsupdate.com", "update.microsoft.com", "xboxlive.com",
	"xboxservices.com", "assets1.xboxlive.com", "assets2.xboxlive.com",
}

var chinaDirectDomains = []string{
	"local", "localhost", "cn", "12306.cn", "gov.cn", "edu.cn",
	"baidu.com", "baidubce.com", "baidupcs.com", "bdstatic.com", "bcebos.com",
	"qq.com", "qpic.cn", "weixin.qq.com", "wechat.com", "tencent.com",
	"tencent-cloud.com", "tencentmeeting.com", "gtimg.com", "myqcloud.com", "qcloud.com",
	"alicdn.com", "aliyun.com", "alipay.com", "taobao.com", "tmall.com", "mmstat.com", "dingtalk.com",
	"jd.com", "jdl.com", "360buyimg.com", "pinduoduo.com", "yangkeduo.com",
	"bilibili.com", "hdslb.com", "163.com", "126.com", "netease.com", "music.163.com",
	"douyin.com", "douyinpic.com", "douyinstatic.com", "snssdk.com", "bytedance.com", "byteimg.com", "toutiao.com",
	"kuaishou.com", "ksapisrv.com", "xiaohongshu.com", "xhscdn.com",
	"meituan.com", "dianping.com", "amap.com", "autonavi.com",
	"mi.com", "xiaomi.com", "huawei.com", "hicloud.com", "honor.com", "oppo.com", "vivo.com",
	"iqiyi.com", "youku.com", "mgtv.com", "douban.com", "zhihu.com",
	"wps.cn", "kingsoft.com", "sogou.com", "360.cn", "gitee.com", "csdn.net",
	"feishu.cn", "larksuite.com", "sina.com.cn", "weibo.com",
}

var chinaDirectCIDRs = []string{
	"10.0.0.0/8", "100.64.0.0/10", "172.16.0.0/12", "192.168.0.0/16",
	"127.0.0.0/8", "169.254.0.0/16", "224.0.0.0/4", "255.255.255.255/32",
}

var ruleSetDefs = []struct {
	Name, File, Behavior string
}{
	{"Advertising", "Advertising/Advertising_Classical.yaml", "classical"},
	{"Privacy", "Privacy/Privacy_Classical.yaml", "classical"},
	{"OpenAI", "OpenAI/OpenAI.yaml", "classical"},
	{"Claude", "Claude/Claude.yaml", "classical"},
	{"Gemini", "Gemini/Gemini.yaml", "classical"},
	{"Telegram", "Telegram/Telegram.yaml", "classical"},
	{"Discord", "Discord/Discord.yaml", "classical"},
	{"GitHub", "GitHub/GitHub.yaml", "classical"},
	{"Google", "Google/Google.yaml", "classical"},
	{"YouTube", "YouTube/YouTube.yaml", "classical"},
	{"Netflix", "Netflix/Netflix.yaml", "classical"},
	{"GlobalMedia", "GlobalMedia/GlobalMedia_Classical.yaml", "classical"},
	{"Steam", "Steam/Steam.yaml", "classical"},
	{"Apple", "Apple/Apple_Classical.yaml", "classical"},
	{"Microsoft", "Microsoft/Microsoft.yaml", "classical"},
	{"China", "China/China_Classical_No_Resolve.yaml", "classical"},
	{"Proxy", "Proxy/Proxy_Classical_No_Resolve.yaml", "classical"},
}

type MihomoConfigInput struct {
	SubscriptionURL        string
	Secret                 string
	Mode                   string
	RuleProfile            string
	DNSEnhanced            bool
	SnifferEnabled         bool
	TUNEnabled             bool
	AllowLan               bool
	SubscriptionConfigText string
	ProviderFile           string
	RemoteConfig           *RemoteControlConfig
	Ports                  RuntimePorts
	PhysicalInterface      string // required when TUNEnabled == true
}

func ValidatePhysicalInterface(iface string) (string, error) {
	iface = strings.TrimSpace(iface)
	valid := validIfaceRe.MatchString(iface)
	if runtime.GOOS == "windows" {
		valid = windowsIfaceRe.MatchString(iface)
	}
	if !valid || tunnelIfaceRe.MatchString(iface) {
		return "", errors.New("请先连接可用的物理网络并断开其他系统隧道")
	}
	return iface, nil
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
	scopeProxyProviders(cfg, in.SubscriptionURL)
	if in.TUNEnabled {
		delete(cfg, "tun")
		cfg["interface-name"] = in.PhysicalInterface
	}
	// Only whitelisted subscription fields are in cfg. Keep them together
	// so another launch can attach fresh runtime options to the accepted
	// policy without parsing or retaining the entire node list in memory.
	policy, err := json.Marshal(cfg)
	if err != nil {
		// Preserve unusual YAML keys that cannot be represented as JSON.
		for k, v := range buildRuntimeOptions(in) {
			cfg[k] = v
		}
		data, err := yaml.Marshal(cfg)
		return data, 0, err
	}
	policy[len(policy)-1] = ','
	data, err := appendRuntimeOptions(policy, in)
	return data, len(policy), err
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

func buildRuntimeOptions(in MihomoConfigInput) map[string]any {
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
	opts := map[string]any{
		"mixed-port":          mixedPort,
		"allow-lan":           in.AllowLan,
		"mode":                in.Mode,
		"log-level":           "warning",
		"external-controller": fmt.Sprintf("127.0.0.1:%d", ctrlPort),
		"secret":              in.Secret,
		"ipv6":                false,
		"unified-delay":       true,
		"tcp-concurrent":      true,
		"disable-keep-alive":  false,
		"keep-alive-idle":     30,
		"keep-alive-interval": 15,
		"find-process-mode":   "strict",
		"geodata-mode":        false,
		"geo-auto-update":     false,
		"geodata-loader":      "memconservative",
		"global-ua":           "Clash Verge/2.3.2",
		"profile": map[string]any{
			// The application persists the user's choice. The core's second
			// store blocks each selector change on a separate database batch
			// and can carry a choice into an unrelated subscription.
			"store-selected": false,
			"store-fake-ip":  true,
		},
	}
	if in.DNSEnhanced {
		fakeIPFilter := []string{
			"*.lan", "*.local", "localhost.ptlogin2.qq.com",
			"dns.msftncsi.com", "www.msftconnecttest.com", "*.msftconnecttest.com", "*.msftncsi.com",
		}
		for _, d := range msDirectDomains {
			fakeIPFilter = append(fakeIPFilter, d, "*."+d)
		}
		for _, d := range steamAccelDomains {
			if strings.HasPrefix(d, "steamcloud-") || strings.HasPrefix(d, "steamcdn-") ||
				strings.HasPrefix(d, "steamstore-") || strings.HasPrefix(d, "steamuserimages-") {
				fakeIPFilter = append(fakeIPFilter, d)
			} else {
				fakeIPFilter = append(fakeIPFilter, "*."+d)
			}
		}
		fakeIPFilter = append(fakeIPFilter, "stun.*.*")

		nsPolicy := map[string]any{}
		for _, d := range append(append([]string(nil), steamAccelDomains...), codexDNSDomains...) {
			nsPolicy["+."+d] = append([]string(nil), stableProxyDoH...)
		}
		opts["dns"] = map[string]any{
			"enable":                          true,
			"listen":                          fmt.Sprintf("127.0.0.1:%d", dnsPort),
			"ipv6":                            false,
			"cache-algorithm":                 "arc",
			"prefer-h3":                       false,
			"enhanced-mode":                   "fake-ip",
			"fake-ip-range":                   "198.18.0.1/16",
			"fake-ip-filter":                  dedupeStrings(fakeIPFilter),
			"default-nameserver":              append([]string(nil), defaultBootstrapDNS...),
			"nameserver":                      append([]string(nil), ipDirectDoHResolvers...),
			"nameserver-policy":               nsPolicy,
			"direct-nameserver":               append([]string(nil), ipDirectDoHResolvers...),
			"proxy-server-nameserver":         append([]string(nil), ipDirectDoHResolvers...),
			"direct-nameserver-follow-policy": false,
			"respect-rules":                   true,
		}
	}
	if in.SnifferEnabled {
		opts["sniffer"] = map[string]any{
			"enable":            true,
			"parse-pure-ip":     true,
			"force-dns-mapping": true,
			"sniff": map[string]any{
				"HTTP": map[string]any{"ports": []string{"80", "8080-8880"}, "override-destination": true},
				"TLS":  map[string]any{"ports": []string{"443", "8443"}},
				"QUIC": map[string]any{"ports": []string{"443", "8443"}},
			},
		}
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
		existingRP, _ := merged["rule-providers"].(map[string]any)
		rp := map[string]any{}
		for k, v := range existingRP {
			rp[k] = v
		}
		for k, v := range buildRuleProviders(proxyTarget) {
			rp[k] = v
		}
		merged["rule-providers"] = rp
		merged["proxy-groups"] = mergeGroupsByName(merged["proxy-groups"], buildPolicyGroups(proxyTarget, pickExistingBaseRefs(merged["proxy-groups"])))
		var rules []string
		rules = append(rules, buildRulePrefix()...)
		rules = append(rules, buildPriorityProxyRules(proxyTarget)...)
		rules = append(rules, buildRuleSetRules(proxyTarget, in.RemoteConfig)...)
		merged["rules"] = dedupeStrings(rules)
	} else {
		merged["rules"] = buildRulesForFullSubscription(merged["rules"], proxyTarget, in.RemoteConfig)
	}
	return merged
}

func buildInlineSubscriptionMap(in MihomoConfigInput, parsed map[string]any) map[string]any {
	rawProxies, ok := parsed["proxies"].([]any)
	if !ok || len(rawProxies) == 0 {
		return nil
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
			validProxies = append(validProxies, m)
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	ordered := orderProxyNames(names)
	cfg := map[string]any{}
	cfg["proxies"] = validProxies
	groups := buildInlineProxyGroups(ordered)
	if in.RuleProfile == "ruleset" {
		cfg["rule-providers"] = buildRuleProviders(SelectorName)
		groups = append(groups, buildPolicyGroups(SelectorName, []string{"自动选择", "故障转移", "负载均衡"})...)
		var rules []string
		rules = append(rules, buildRulePrefix()...)
		rules = append(rules, buildPriorityProxyRules(SelectorName)...)
		rules = append(rules, buildRuleSetRules(SelectorName, in.RemoteConfig)...)
		cfg["rules"] = dedupeStrings(rules)
	} else {
		cfg["rules"] = buildManagedRules(SelectorName, in.RemoteConfig)
	}
	cfg["proxy-groups"] = groups
	return cfg
}

func buildFallbackProviderMap(in MihomoConfigInput) map[string]any {
	cfg := map[string]any{}
	cfg["proxy-providers"] = map[string]any{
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
	}
	groups := buildProviderProxyGroups()
	if in.RuleProfile == "ruleset" {
		cfg["rule-providers"] = buildRuleProviders(SelectorName)
		groups = append(groups, buildPolicyGroups(SelectorName, []string{"自动选择", "故障转移", "负载均衡"})...)
		var rules []string
		rules = append(rules, buildRulePrefix()...)
		rules = append(rules, buildPriorityProxyRules(SelectorName)...)
		rules = append(rules, buildRuleSetRules(SelectorName, in.RemoteConfig)...)
		cfg["rules"] = dedupeStrings(rules)
	} else {
		cfg["rules"] = buildManagedRules(SelectorName, in.RemoteConfig)
	}
	cfg["proxy-groups"] = groups
	return cfg
}

func scopeProxyProviders(cfg map[string]any, subscriptionURL string) {
	providers, ok := cfg["proxy-providers"].(map[string]any)
	if !ok {
		return
	}
	for name, raw := range providers {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		typ, _ := entry["type"].(string)
		u, _ := entry["url"].(string)
		if typ != "http" || u == "" {
			continue
		}
		payload, _ := json.Marshal([]string{subscriptionURL, name, u})
		sum := sha256.Sum256(payload)
		entry["path"] = "./providers/youyu-" + hex.EncodeToString(sum[:]) + ".yaml"
	}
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

func buildRuleProviders(downloadProxy string) map[string]any {
	out := map[string]any{}
	for _, r := range ruleSetDefs {
		out[r.Name] = map[string]any{
			"type":       "http",
			"behavior":   r.Behavior,
			"format":     "yaml",
			"interval":   ruleProviderRefreshIntervalSec,
			"size-limit": ruleProviderSizeLimitBytes,
			"proxy":      downloadProxy,
			"path":       "./rulesets/" + r.Name + ".yaml",
			"url":        ruleBaseURL + "/" + r.File,
		}
	}
	return out
}

func buildPolicyGroups(proxyTarget string, baseRefs []string) []any {
	base := dedupeStrings(append(append([]string{proxyTarget}, baseRefs...), "DIRECT"))
	directFirst := dedupeStrings(append([]string{"DIRECT", proxyTarget}, baseRefs...))
	return []any{
		map[string]any{"name": "AI", "type": "select", "proxies": base},
		map[string]any{"name": "Telegram", "type": "select", "proxies": base},
		map[string]any{"name": "Discord", "type": "select", "proxies": base},
		map[string]any{"name": "开发平台", "type": "select", "proxies": base},
		map[string]any{"name": "验证码", "type": "select", "proxies": base},
		map[string]any{"name": "国际媒体", "type": "select", "proxies": base},
		map[string]any{"name": "苹果服务", "type": "select", "proxies": directFirst},
		map[string]any{"name": "微软服务", "type": "select", "proxies": directFirst},
	}
}

// Follow the existing target by default. A slow release download may change
// only this exact host, never Git, Copilot, other assets or a custom rule.
func addReleaseRoute(cfg map[string]any) {
	groups, _ := cfg["proxy-groups"].([]any)
	proxies, _ := cfg["proxies"].([]any)
	conflict := func(raw any) bool {
		item, _ := raw.(map[string]any)
		return item["name"] == releaseGroup
	}
	if slices.ContainsFunc(groups, conflict) || slices.ContainsFunc(proxies, conflict) {
		return
	}
	rules, _ := cfg["rules"].([]string)
	for i, rule := range rules {
		target, ok := strings.CutPrefix(rule, "DOMAIN-SUFFIX,githubusercontent.com,")
		if !ok || target == "" || builtInProxyNames[target] {
			continue
		}
		if !slices.ContainsFunc(groups, func(raw any) bool {
			item, _ := raw.(map[string]any)
			return item["name"] == target
		}) {
			return // A rule pointing directly at one leaf must stay pinned.
		}
		cfg["proxy-groups"] = append(groups, map[string]any{
			"name": releaseGroup, "type": "select", "hidden": true,
			"proxies": []string{target}, "include-all": true,
		})
		cfg["rules"] = slices.Insert(rules, i, "DOMAIN,release-assets.githubusercontent.com,"+releaseGroup)
		return
	}
}

func buildRulePrefix() []string {
	var out []string
	for _, d := range msDirectDomains {
		out = append(out, "DOMAIN-SUFFIX,"+d+",DIRECT")
	}
	return dedupeStrings(out)
}

func buildChinaDirectRules() []string {
	var out []string
	for _, d := range chinaDirectDomains {
		out = append(out, "DOMAIN-SUFFIX,"+d+",DIRECT")
	}
	for _, c := range chinaDirectCIDRs {
		out = append(out, "IP-CIDR,"+c+",DIRECT,no-resolve")
	}
	return out
}

func buildPriorityProxyRules(target string) []string {
	var out []string
	for _, d := range criticalProxyDomains {
		out = append(out, "DOMAIN-SUFFIX,"+d+","+target)
	}
	for _, d := range aiFlowDomains {
		out = append(out, "DOMAIN-SUFFIX,"+d+","+target)
	}
	for _, d := range steamAccelDomains {
		out = append(out, "DOMAIN-SUFFIX,"+d+","+target)
	}
	return dedupeStrings(out)
}

func buildRuleSetRules(proxy string, remote *RemoteControlConfig) []string {
	var out []string
	if remote != nil {
		out = append(out, normalizeCustomRules(remote.DirectRules, "DIRECT")...)
		out = append(out, normalizeCustomRules(remote.ProxyRules, proxy)...)
	}
	for _, d := range criticalProxyDomains {
		out = append(out, "DOMAIN-SUFFIX,"+d+","+proxy)
	}
	out = append(out,
		"RULE-SET,OpenAI,AI",
		"RULE-SET,Claude,AI",
		"RULE-SET,Gemini,AI",
		"RULE-SET,Telegram,Telegram",
		"RULE-SET,Discord,Discord",
		"RULE-SET,GitHub,开发平台",
		"RULE-SET,YouTube,国际媒体",
		"RULE-SET,Netflix,国际媒体",
		"RULE-SET,GlobalMedia,国际媒体",
		"RULE-SET,Steam,"+proxy,
		"RULE-SET,Google,"+proxy,
		"RULE-SET,Apple,苹果服务",
		"RULE-SET,Microsoft,微软服务",
		"RULE-SET,China,DIRECT",
		"RULE-SET,Proxy,"+proxy,
		"MATCH,"+proxy,
	)
	return dedupeStrings(out)
}

func buildManagedRules(target string, remote *RemoteControlConfig) []string {
	var out []string
	if remote != nil {
		out = append(out, normalizeCustomRules(remote.DirectRules, "DIRECT")...)
		out = append(out, normalizeCustomRules(remote.ProxyRules, target)...)
	}
	out = append(out, buildRulePrefix()...)
	out = append(out, buildChinaDirectRules()...)
	out = append(out, buildPriorityProxyRules(target)...)
	out = append(out, "MATCH,"+target)
	return dedupeStrings(out)
}

func buildRulesForFullSubscription(rawRules any, target string, remote *RemoteControlConfig) []string {
	arr, ok := rawRules.([]any)
	if !ok || len(arr) == 0 {
		return buildManagedRules(target, remote)
	}
	var reject, direct, other, match []string
	for _, item := range arr {
		r, ok := item.(string)
		if !ok {
			continue
		}
		trimmed := strings.TrimSpace(r)
		upper := strings.ToUpper(trimmed)
		if upper == "" || strings.HasPrefix(upper, "GEOIP,") || strings.HasPrefix(upper, "GEOSITE,") {
			continue
		}
		parts := strings.Split(upper, ",")
		ruleTarget := ""
		if len(parts) >= 2 && parts[0] == "MATCH" {
			ruleTarget = strings.TrimSpace(parts[1])
		} else if len(parts) >= 3 {
			ruleTarget = strings.TrimSpace(parts[2])
		}
		switch {
		case strings.HasPrefix(upper, "MATCH,"):
			match = append(match, trimmed)
		case ruleTarget == "REJECT" || ruleTarget == "REJECT-DROP":
			reject = append(reject, trimmed)
		case ruleTarget == "DIRECT":
			direct = append(direct, trimmed)
		default:
			other = append(other, trimmed)
		}
	}
	var out []string
	if remote != nil {
		out = append(out, normalizeCustomRules(remote.DirectRules, "DIRECT")...)
		out = append(out, normalizeCustomRules(remote.ProxyRules, target)...)
	}
	out = append(out, buildRulePrefix()...)
	out = append(out, buildChinaDirectRules()...)
	out = append(out, buildPriorityProxyRules(target)...)
	out = append(out, reject...)
	out = append(out, direct...)
	out = append(out, other...)
	out = append(out, match...)
	return dedupeStrings(out)
}

var supportedCustomRuleTypes = map[string]bool{
	"DOMAIN": true, "DOMAIN-SUFFIX": true, "DOMAIN-KEYWORD": true, "DOMAIN-WILDCARD": true,
	"IP-CIDR": true, "IP-CIDR6": true, "PROCESS-NAME": true, "PROCESS-PATH": true,
}

func normalizeCustomRules(rules []string, fallbackTarget string) []string {
	var out []string
	for _, r := range rules {
		rawParts := strings.Split(r, ",")
		var parts []string
		for _, p := range rawParts {
			if t := strings.TrimSpace(p); t != "" {
				parts = append(parts, t)
			}
		}
		if len(parts) < 2 {
			continue
		}
		typ := strings.ToUpper(parts[0])
		if !supportedCustomRuleTypes[typ] {
			continue
		}
		if len(parts) == 2 {
			out = append(out, typ+","+parts[1]+","+fallbackTarget)
			continue
		}
		tgt := parts[2]
		if strings.ToUpper(tgt) == "PROXY" {
			tgt = fallbackTarget
		}
		out = append(out, strings.Join(append([]string{typ, parts[1], tgt}, parts[3:]...), ","))
	}
	return out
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
		key := strings.ToLower(strings.TrimSpace(name))
		if key != "" {
			if seen[key] {
				continue
			}
			seen[key] = true
		}
		out = append(out, g)
	}
	return out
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
