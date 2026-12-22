package biz

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

const (
	defaultRuleEdgeBaseURL     = "https://dl.fishknowsss.com/rulesets"
	defaultRuleFallbackBaseURL = "https://raw.githubusercontent.com/blackmatrix7/ios_rule_script/master/rule/Clash"
	rulesetEdgeTimeout         = 4 * time.Second
	rulesetFallbackTimeout     = 5 * time.Second
	rulesetPrefetchConcurrency = 6
	rulesetPrefetchMaxBytes    = 8 * 1024 * 1024
)

var (
	ruleEdgeBaseURL     = defaultRuleEdgeBaseURL
	ruleFallbackBaseURL = defaultRuleFallbackBaseURL
)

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

var captchaPolicyDomains = []string{
	"hcaptcha.com", "hcaptchausercontent.com", "js.hcaptcha.com",
	"recaptcha.net", "challenges.cloudflare.com", "turnstile.cloudflare.com",
}

var lanPrivateDomains = []string{
	"local", "localhost", "lan", "home.arpa",
}

var lanPrivateCIDRs = []string{
	"10.0.0.0/8", "100.64.0.0/10", "172.16.0.0/12", "192.168.0.0/16",
	"127.0.0.0/8", "169.254.0.0/16", "224.0.0.0/4", "255.255.255.255/32",
}

var lanPrivateCIDR6s = []string{
	"::1/128", "fc00::/7", "fe80::/10",
}

var chinaDirectCIDRs = lanPrivateCIDRs

type ruleSetDef struct {
	Name, File, Behavior string
}

var ruleSetDefs = []ruleSetDef{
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

var supportedCustomRuleTypes = map[string]bool{
	"DOMAIN": true, "DOMAIN-SUFFIX": true, "DOMAIN-KEYWORD": true, "DOMAIN-WILDCARD": true,
	"IP-CIDR": true, "IP-CIDR6": true, "PROCESS-NAME": true, "PROCESS-PATH": true,
}

func isValidRulesetYAML(data []byte) bool {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] == '<' {
		return false
	}
	var doc struct {
		Payload []string `yaml:"payload"`
	}
	if err := yaml.Unmarshal(trimmed, &doc); err != nil {
		return false
	}
	return len(doc.Payload) > 0
}

func fetchRulesetYAML(ctx context.Context, rawURL string, timeout time.Duration, proxyURL string) ([]byte, error) {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var proxyFunc func(*http.Request) (*url.URL, error)
	if proxyURL != "" {
		parsedTarget, parseTargetErr := url.Parse(strings.TrimSpace(rawURL))
		if parseTargetErr != nil {
			return nil, parseTargetErr
		}
		if err := validateFallbackProxyTarget(parsedTarget); err != nil {
			return nil, err
		}
		u, err := url.Parse(proxyURL)
		if err != nil {
			return nil, err
		}
		proxyFunc = http.ProxyURL(u)
	}
	transport := newHTTPTransport(proxyFunc)
	if proxyFunc == nil {
		transport.DialContext = safeSubscriptionDialContext
	}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: subscriptionRedirect}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", mihomoUserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, errors.New("ruleset fetch non-200")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, rulesetPrefetchMaxBytes+1))
	if err != nil || len(body) > rulesetPrefetchMaxBytes || !isValidRulesetYAML(body) {
		return nil, errors.New("invalid ruleset yaml")
	}
	return body, nil
}

// Pre-warm missing ruleset files before Mihomo starts so cold start does not
// stall waiting for GitHub Raw through an unready proxy. Never performs real
// internet requests inside `go test` unless loopback test servers are injected.
func (m *MihomoProcess) prefetchMissingRulesets(ctx context.Context, proxyURL string) map[string]bool {
	edgeBase := strings.TrimRight(ruleEdgeBaseURL, "/")
	fallbackBase := strings.TrimRight(ruleFallbackBaseURL, "/")
	if testing.Testing() && !isLoopbackURL(edgeBase) && !isLoopbackURL(fallbackBase) {
		return nil
	}
	dir := filepath.Join(m.workDir(), "rulesets")
	var missing []ruleSetDef
	for _, def := range ruleSetDefs {
		info, err := os.Stat(filepath.Join(dir, def.Name+".yaml"))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			missing = append(missing, def)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil
	}

	var fallbackMu sync.Mutex
	var fallbackNames map[string]bool
	sem := make(chan struct{}, rulesetPrefetchConcurrency)
	var wg sync.WaitGroup
	for _, def := range missing {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(r ruleSetDef) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			target := filepath.Join(dir, r.Name+".yaml")
			if edgeBase != "" {
				edgeURL := edgeBase + "/" + r.Name + ".yaml"
				body, err := fetchRulesetYAML(ctx, edgeURL, rulesetEdgeTimeout, "")
				if errors.Is(err, errResolvedNonPublicAddress) && proxyURL != "" && ctx.Err() == nil {
					body, err = fetchRulesetYAML(ctx, edgeURL, rulesetEdgeTimeout, proxyURL)
				}
				if err == nil {
					_ = writeFileAtomic(target, body)
					return
				}
			}
			if ctx.Err() != nil || fallbackBase == "" {
				return
			}
			rawURL := fallbackBase + "/" + r.File
			body, err := fetchRulesetYAML(ctx, rawURL, rulesetEdgeTimeout, "")
			if err != nil && proxyURL != "" && ctx.Err() == nil &&
				!errors.Is(err, errBlockedSubscriptionAddress) && !errors.Is(err, errInvalidSubscriptionRedirect) {
				body, err = fetchRulesetYAML(ctx, rawURL, rulesetFallbackTimeout, proxyURL)
			}
			if err == nil && writeFileAtomic(target, body) == nil {
				fallbackMu.Lock()
				if fallbackNames == nil {
					fallbackNames = make(map[string]bool)
				}
				fallbackNames[r.Name] = true
				fallbackMu.Unlock()
			}
		}(def)
	}
	wg.Wait()
	return fallbackNames
}

func buildRuleProviders(downloadProxy string, fallbackNames map[string]bool) map[string]any {
	edgeBase := strings.TrimRight(ruleEdgeBaseURL, "/")
	fallbackBase := strings.TrimRight(ruleFallbackBaseURL, "/")
	out := make(map[string]any, len(ruleSetDefs))
	for _, r := range ruleSetDefs {
		providerURL := edgeBase + "/" + r.Name + ".yaml"
		if fallbackNames[r.Name] {
			providerURL = fallbackBase + "/" + r.File
		}
		out[r.Name] = map[string]any{
			"type":       "http",
			"behavior":   r.Behavior,
			"format":     "yaml",
			"interval":   ruleProviderRefreshIntervalSec,
			"size-limit": ruleProviderSizeLimitBytes,
			"proxy":      downloadProxy,
			"path":       "./rulesets/" + r.Name + ".yaml",
			"url":        providerURL,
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
	target := ""
	fallbackIdx := -1
	githubIdx := -1
	for i, rule := range rules {
		if githubIdx < 0 && strings.HasPrefix(rule, "RULE-SET,GitHub,") {
			githubIdx = i
		}
		if t, ok := strings.CutPrefix(rule, "DOMAIN-SUFFIX,githubusercontent.com,"); ok && t != "" && !builtInProxyNames[t] {
			target = t
			fallbackIdx = i
			break
		}
	}
	if target == "" || fallbackIdx < 0 {
		return
	}
	if !slices.ContainsFunc(groups, func(raw any) bool {
		item, _ := raw.(map[string]any)
		return item["name"] == target
	}) {
		return
	}
	insertIdx := fallbackIdx
	if githubIdx >= 0 && githubIdx < insertIdx {
		insertIdx = githubIdx
	}
	cfg["proxy-groups"] = append(groups, map[string]any{
		"name": releaseGroup, "type": "select", "hidden": true,
		"proxies": []string{target}, "include-all": true,
	})
	cfg["rules"] = slices.Insert(rules, insertIdx, "DOMAIN,release-assets.githubusercontent.com,"+releaseGroup)
}

func buildLANPrivateDirectRules() []string {
	out := make([]string, 0, len(lanPrivateDomains)+len(lanPrivateCIDRs)+len(lanPrivateCIDR6s))
	for _, d := range lanPrivateDomains {
		out = append(out, "DOMAIN-SUFFIX,"+d+",DIRECT")
	}
	for _, c := range lanPrivateCIDRs {
		out = append(out, "IP-CIDR,"+c+",DIRECT,no-resolve")
	}
	for _, c := range lanPrivateCIDR6s {
		out = append(out, "IP-CIDR6,"+c+",DIRECT,no-resolve")
	}
	return out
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
	for _, c := range lanPrivateCIDR6s {
		out = append(out, "IP-CIDR6,"+c+",DIRECT,no-resolve")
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
	// 1. Custom rules take top precedence.
	if remote != nil {
		out = append(out, normalizeCustomRules(remote.DirectRules, "DIRECT")...)
		out = append(out, normalizeCustomRules(remote.ProxyRules, proxy)...)
	}
	// 2. Private/LAN/local direct rules.
	out = append(out, buildLANPrivateDirectRules()...)
	// 3. Anti-breakage direct rules (Windows Store / Update / Live auth).
	out = append(out, buildRulePrefix()...)
	// 4. Fine-grained policy groups.
	out = append(out,
		"RULE-SET,OpenAI,AI",
		"RULE-SET,Claude,AI",
		"RULE-SET,Gemini,AI",
		"RULE-SET,Telegram,Telegram",
		"RULE-SET,Discord,Discord",
		"RULE-SET,GitHub,开发平台",
	)
	captchaSet := make(map[string]bool, len(captchaPolicyDomains))
	for _, d := range captchaPolicyDomains {
		captchaSet[d] = true
		out = append(out, "DOMAIN-SUFFIX,"+d+",验证码")
	}
	out = append(out,
		"RULE-SET,YouTube,国际媒体",
		"RULE-SET,Netflix,国际媒体",
		"RULE-SET,GlobalMedia,国际媒体",
		"RULE-SET,Steam,"+proxy,
		"RULE-SET,Google,"+proxy,
		"RULE-SET,Apple,苹果服务",
		"RULE-SET,Microsoft,微软服务",
	)
	// 5. Built-in fallback domains (single pass, no duplicate criticalProxyDomains) & MATCH.
	for _, d := range criticalProxyDomains {
		if !captchaSet[d] {
			out = append(out, "DOMAIN-SUFFIX,"+d+","+proxy)
		}
	}
	for _, d := range aiFlowDomains {
		out = append(out, "DOMAIN-SUFFIX,"+d+","+proxy)
	}
	for _, d := range steamAccelDomains {
		out = append(out, "DOMAIN-SUFFIX,"+d+","+proxy)
	}
	out = append(out,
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
	out = append(out, buildLANPrivateDirectRules()...)
	out = append(out, buildRulePrefix()...)
	out = append(out, buildChinaDirectRules()...)
	out = append(out, buildPriorityProxyRules(target)...)
	out = append(out, "MATCH,"+target)
	return dedupeStrings(out)
}

func buildRulesForFullSubscription(rawRules any, target string, remote *RemoteControlConfig, removedRuleProviders map[string]bool) []string {
	arr, ok := rawRules.([]any)
	if !ok || len(arr) == 0 {
		return buildManagedRules(target, remote)
	}
	var body, match []string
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
		if len(removedRuleProviders) > 0 && strings.HasPrefix(upper, "RULE-SET,") {
			parts := strings.Split(trimmed, ",")
			if len(parts) >= 2 && removedRuleProviders[strings.TrimSpace(parts[1])] {
				continue
			}
		}
		if strings.HasPrefix(upper, "MATCH,") {
			match = append(match, trimmed)
		} else {
			body = append(body, trimmed)
		}
	}
	var out []string
	if remote != nil {
		out = append(out, normalizeCustomRules(remote.DirectRules, "DIRECT")...)
		out = append(out, normalizeCustomRules(remote.ProxyRules, target)...)
	}
	out = append(out, buildLANPrivateDirectRules()...)
	out = append(out, buildRulePrefix()...)
	out = append(out, buildChinaDirectRules()...)
	out = append(out, buildPriorityProxyRules(target)...)
	out = append(out, body...)
	out = append(out, match...)
	return dedupeStrings(out)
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
