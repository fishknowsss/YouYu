package biz

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	defaultRuleEdgeBaseURL     = "https://dl.fishknowsss.com/rulesets"
	defaultRuleFallbackBaseURL = "https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo"
	rulesetPrefetchConcurrency = 6
	rulesetPrefetchMaxBytes    = 8 * 1024 * 1024
	rulesetEdgeFailureLimit    = 3
)

var (
	ruleEdgeBaseURL        = defaultRuleEdgeBaseURL
	ruleFallbackBaseURL    = defaultRuleFallbackBaseURL
	rulesetEdgeTimeout     = 4 * time.Second
	rulesetFallbackTimeout = 5 * time.Second
	rulesetTotalTimeout    = 12 * time.Second
	zstdFrameMagic         = [4]byte{0x28, 0xB5, 0x2F, 0xFD}
)

// The two broad categories also contain domestic sites. Test the live
// intersection instead of freezing today's exceptions in a second list.
const domesticCategoryRule = "AND,((OR,((RULE-SET,AI-Global),(RULE-SET,Media))),(RULE-SET,China)),DIRECT"

var exitCheckHosts = []string{
	"www.cloudflare.com", "ipinfo.io", "api.ipify.org", "api64.ipify.org",
	"ifconfig.me", "icanhazip.com", "ipleak.net", "www.ipleak.net",
	"dnsleaktest.com", "www.dnsleaktest.com", "browserleaks.com",
}

var aiCoreDomains = []string{
	"openai.com", "chatgpt.com", "oaistatic.com", "oaiusercontent.com",
	"anthropic.com", "claude.ai", "gemini.google.com", "aistudio.google.com",
	"generativelanguage.googleapis.com", "labs.google", "flow.google.com",
	"perplexity.ai", "poe.com", "pixverse.ai",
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

var msDirectDomains = []string{
	"apps.microsoft.com", "mp.microsoft.com", "delivery.mp.microsoft.com",
	"storeedgefd.dsx.mp.microsoft.com", "displaycatalog.mp.microsoft.com",
	"purchase.mp.microsoft.com", "licensing.mp.microsoft.com",
	"dl.delivery.mp.microsoft.com", "tlu.dl.delivery.mp.microsoft.com",
	"fe3.delivery.mp.microsoft.com", "store-images.s-microsoft.com",
	"store-images.microsoft.com", "storecatalogrevocation.storequality.microsoft.com",
	"sls.update.microsoft.com", "login.live.com", "login.microsoftonline.com",
	"windowsupdate.com", "update.microsoft.com", "ctldl.windowsupdate.com",
	"officecdn.microsoft.com", "time.windows.com",
	"xboxlive.com", "xboxservices.com", "assets1.xboxlive.com", "assets2.xboxlive.com",
}

var appleDirectDomains = []string{
	"captive.apple.com", "time.apple.com", "time-ios.apple.com",
	"ocsp.apple.com", "ocsp2.apple.com", "mesu.apple.com", "gdmf.apple.com",
	"swscan.apple.com", "swcdn.apple.com", "updates.cdn-apple.com", "updates-http.cdn-apple.com",
	"push.apple.com", "idmsa.apple.com", "appleid.apple.com", "gsa.apple.com",
	"itunes.apple.com", "apps.apple.com", "gspe1-ssl.ls.apple.com",
}

var connectivityDirectDomains = []string{
	"msftconnecttest.com", "msftncsi.com", "detectportal.firefox.com",
	"connectivitycheck.platform.hicloud.com", "connect.rom.miui.com", "wifi.vivo.com.cn",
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
	{"Advertising", "geosite/category-ads-all.mrs", "domain"},
	{"Media", "geosite/category-porn.mrs", "domain"},
	{"AI-Global", "geosite/category-ai-!cn.mrs", "domain"},
	{"OpenAI", "geosite/openai.mrs", "domain"},
	{"Claude", "geosite/anthropic.mrs", "domain"},
	{"Gemini", "geosite/google-gemini.mrs", "domain"},
	{"Telegram", "geosite/telegram.mrs", "domain"},
	{"Telegram-IP", "geoip/telegram.mrs", "ipcidr"},
	{"Discord", "geosite/discord.mrs", "domain"},
	{"GitHub", "geosite/github.mrs", "domain"},
	{"Google", "geosite/google.mrs", "domain"},
	{"Google-IP", "geoip/google.mrs", "ipcidr"},
	{"YouTube", "geosite/youtube.mrs", "domain"},
	{"Netflix", "geosite/netflix.mrs", "domain"},
	{"Netflix-IP", "geoip/netflix.mrs", "ipcidr"},
	{"Steam", "geosite/steam.mrs", "domain"},
	{"Apple", "geosite/apple.mrs", "domain"},
	{"Microsoft", "geosite/microsoft.mrs", "domain"},
	{"China", "geosite/cn.mrs", "domain"},
	{"China-IP", "geoip/cn.mrs", "ipcidr"},
	{"Proxy", "geosite/geolocation-!cn.mrs", "domain"},
}

var supportedCustomRuleTypes = map[string]bool{
	"DOMAIN": true, "DOMAIN-SUFFIX": true, "DOMAIN-KEYWORD": true, "DOMAIN-WILDCARD": true,
	"IP-CIDR": true, "IP-CIDR6": true, "PROCESS-NAME": true, "PROCESS-PATH": true,
}

func newRulesetHTTPTransport(proxyFunc func(*http.Request) (*url.URL, error)) *http.Transport {
	t := &http.Transport{
		Proxy:               proxyFunc,
		ForceAttemptHTTP2:   true,
		MaxIdleConns:        rulesetPrefetchConcurrency * 2,
		MaxIdleConnsPerHost: rulesetPrefetchConcurrency,
		MaxConnsPerHost:     rulesetPrefetchConcurrency,
		IdleConnTimeout:     30 * time.Second,
		TLSHandshakeTimeout: 4 * time.Second,
		TLSClientConfig:     buildTLSConfig(),
	}
	if proxyFunc == nil {
		t.DialContext = safeSubscriptionDialContext
	} else {
		t.DialContext = (&net.Dialer{Timeout: 4 * time.Second}).DialContext
	}
	return t
}

func fetchRulesetMRSWithClient(ctx context.Context, client *http.Client, rawURL string, timeout time.Duration, proxied bool, behavior string) ([]byte, error) {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if proxied {
		parsedTarget, err := url.Parse(strings.TrimSpace(rawURL))
		if err != nil {
			return nil, err
		}
		if err := validateFallbackProxyTarget(parsedTarget); err != nil {
			return nil, err
		}
	}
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
	body, err := readProviderBody(resp, rulesetPrefetchMaxBytes)
	if ok, _ := readMRS(body, behavior, "", netip.Addr{}); err != nil || len(body) > rulesetPrefetchMaxBytes || !ok {
		return nil, errors.New("invalid ruleset mrs")
	}
	return body, nil
}

func fetchRulesetMRS(ctx context.Context, rawURL string, timeout time.Duration, proxyURL string) ([]byte, error) {
	var proxyFunc func(*http.Request) (*url.URL, error)
	if proxyURL != "" {
		u, err := url.Parse(proxyURL)
		if err != nil {
			return nil, err
		}
		proxyFunc = http.ProxyURL(u)
	}
	transport := newRulesetHTTPTransport(proxyFunc)
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, CheckRedirect: subscriptionRedirect}
	return fetchRulesetMRSWithClient(ctx, client, rawURL, timeout, proxyFunc != nil, "")
}

func (m *MihomoProcess) readRuleFile(def ruleSetDef) ([]byte, error) {
	path := filepath.Join(m.workDir(), "rulesets", def.Name+".mrs")
	data, err := regularFile(path, ruleProviderSizeLimitBytes)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(data)
	m.mu.Lock()
	cached := m.ruleDigests[def.Name] == digest
	m.mu.Unlock()
	if cached {
		return data, nil
	}
	if valid, _ := readMRS(data, def.Behavior, "", netip.Addr{}); !valid {
		return nil, errors.New("规则文件损坏或类别错误")
	}
	m.mu.Lock()
	if m.ruleDigests == nil {
		m.ruleDigests = make(map[string][32]byte)
	}
	m.ruleDigests[def.Name] = digest
	m.mu.Unlock()
	return data, nil
}

func (m *MihomoProcess) repairRulesets(ctx context.Context, ad bool, proxy string) error {
	if err := m.verifyBinary(); err != nil {
		return err
	}
	m.prefetchMissingRulesets(ctx, proxy, ad)
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(m.workDir(), ".rules-check-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	for _, r := range ruleSetDefs {
		if !ad && r.Name == "Advertising" {
			continue
		}
		data, err := m.readRuleFile(r)
		if err != nil {
			return errors.New(r.Name + " 规则暂不可用，请检查网络后重试")
		}
		if err = m.verifyRuleLoad(ctx, dir, r, data); err != nil {
			return err
		}
	}
	return nil
}

func (m *MihomoProcess) prefetchMissingRulesets(ctx context.Context, proxyURL string, adBlockEnabled bool) map[string]bool {
	edgeBase := strings.TrimRight(ruleEdgeBaseURL, "/")
	fallbackBase := strings.TrimRight(ruleFallbackBaseURL, "/")
	if testing.Testing() && !isLoopbackURL(edgeBase) && !isLoopbackURL(fallbackBase) {
		return nil
	}
	dir := filepath.Join(m.workDir(), "rulesets")
	var missing []ruleSetDef
	for _, def := range ruleSetDefs {
		if !adBlockEnabled && def.Name == "Advertising" {
			continue
		}
		if _, err := m.readRuleFile(def); err != nil {
			missing = append(missing, def)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil
	}

	prefetchCtx, cancel := context.WithTimeout(ctx, rulesetTotalTimeout)
	defer cancel()

	directTransport := newRulesetHTTPTransport(nil)
	defer directTransport.CloseIdleConnections()
	directClient := &http.Client{Transport: directTransport, CheckRedirect: subscriptionRedirect}

	var proxyClient *http.Client
	if proxyURL != "" {
		if parsedProxy, err := url.Parse(proxyURL); err == nil {
			proxyTransport := newRulesetHTTPTransport(http.ProxyURL(parsedProxy))
			defer proxyTransport.CloseIdleConnections()
			proxyClient = &http.Client{Transport: proxyTransport, CheckRedirect: subscriptionRedirect}
		}
	}

	var fallbackMu sync.Mutex
	var fallbackNames map[string]bool
	var edgeConsecFailures atomic.Int32
	var edgeTripped atomic.Bool

	sem := make(chan struct{}, rulesetPrefetchConcurrency)
	var wg sync.WaitGroup
	for _, def := range missing {
		if prefetchCtx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(r ruleSetDef) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-prefetchCtx.Done():
				return
			}
			target := filepath.Join(dir, r.Name+".mrs")
			if edgeBase != "" && !edgeTripped.Load() {
				edgeURL := edgeBase + "/" + r.Name + ".mrs"
				body, err := fetchRulesetMRSWithClient(prefetchCtx, directClient, edgeURL, rulesetEdgeTimeout, false, r.Behavior)
				if errors.Is(err, errResolvedNonPublicAddress) && proxyClient != nil && prefetchCtx.Err() == nil {
					body, err = fetchRulesetMRSWithClient(prefetchCtx, proxyClient, edgeURL, rulesetEdgeTimeout, true, r.Behavior)
				}
				if err == nil && writeFileAtomic(target, body) == nil {
					edgeConsecFailures.Store(0)
					return
				}
				if prefetchCtx.Err() == nil && edgeConsecFailures.Add(1) >= rulesetEdgeFailureLimit {
					edgeTripped.Store(true)
				}
			}
			if prefetchCtx.Err() != nil || fallbackBase == "" {
				return
			}
			rawURL := fallbackBase + "/" + r.File
			body, err := fetchRulesetMRSWithClient(prefetchCtx, directClient, rawURL, rulesetEdgeTimeout, false, r.Behavior)
			if err != nil && proxyClient != nil && prefetchCtx.Err() == nil &&
				!errors.Is(err, errBlockedSubscriptionAddress) && !errors.Is(err, errInvalidSubscriptionRedirect) {
				body, err = fetchRulesetMRSWithClient(prefetchCtx, proxyClient, rawURL, rulesetFallbackTimeout, true, r.Behavior)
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

func buildRuleProviders(downloadProxy string, fallbackNames map[string]bool, adBlockEnabled bool) map[string]any {
	edgeBase := strings.TrimRight(ruleEdgeBaseURL, "/")
	fallbackBase := strings.TrimRight(ruleFallbackBaseURL, "/")
	out := make(map[string]any, len(ruleSetDefs))
	for _, r := range ruleSetDefs {
		if !adBlockEnabled && r.Name == "Advertising" {
			continue
		}
		providerURL := edgeBase + "/" + r.Name + ".mrs"
		if fallbackNames[r.Name] {
			providerURL = fallbackBase + "/" + r.File
		}
		out[r.Name] = map[string]any{
			"type":       "http",
			"behavior":   r.Behavior,
			"format":     "mrs",
			"interval":   ruleProviderRefreshIntervalSec,
			"size-limit": ruleProviderSizeLimitBytes,
			"proxy":      downloadProxy,
			"path":       "./rulesets/" + r.Name + ".mrs",
			"url":        providerURL,
		}
	}
	return out
}

func buildPolicyGroups(proxyTarget string, baseRefs []string, aiFallback map[string]any) []any {
	aiProxies := []string{proxyTarget}
	if aiFallback != nil {
		aiProxies = append(aiProxies, aiFallbackGroupName)
	}
	aiProxies = dedupeStrings(append(append(aiProxies, baseRefs...), "DIRECT"))
	directFirst := dedupeStrings(append([]string{"DIRECT", proxyTarget}, baseRefs...))
	groups := []any{
		map[string]any{"name": aiGroupName, "type": "select", "hidden": true, "include-all": true, "proxies": aiProxies},
	}
	if aiFallback != nil {
		groups = append(groups, aiFallback)
	}
	groups = append(groups,
		map[string]any{"name": "苹果服务", "type": "select", "proxies": directFirst},
		map[string]any{"name": "微软服务", "type": "select", "proxies": directFirst},
	)
	return groups
}

var builtInRuleGroupSet = map[string]bool{
	mediaSelector: true, mediaBackup: true,
	aiGroupName:         true,
	aiFallbackGroupName: true,
	aiSelectorAlias:     true, aiFallbackAlias: true,
	"苹果服务": true,
	"微软服务": true,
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
	out := make([]string, 0, len(msDirectDomains)+len(appleDirectDomains)+len(connectivityDirectDomains))
	for _, d := range msDirectDomains {
		out = append(out, "DOMAIN-SUFFIX,"+d+",DIRECT")
	}
	for _, d := range appleDirectDomains {
		out = append(out, "DOMAIN-SUFFIX,"+d+",DIRECT")
	}
	for _, d := range connectivityDirectDomains {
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

func (in MihomoConfigInput) applySmartRules(cfg map[string]any, proxy string, baseRefs []string, managed bool) {
	candidates := collectServiceCandidates(cfg, in.FavoriteNodes)
	var aiBackup map[string]any
	if !in.withoutAIBackup {
		aiBackup = buildAIFallbackGroup(candidates.ai, candidates.providers)
		// Generated groups already check every leaf at this URL. Imported
		// policies may have no checks of their own.
		if managed && aiBackup != nil {
			aiBackup["youyu-reuse-health"] = true
		}
	}
	groups, targets := mergePolicyGroups(cfg["proxy-groups"], buildPolicyGroups(proxy, baseRefs, aiBackup))
	cfg["rule-providers"] = buildRuleProviders(proxy, in.RuleFallbackNames, in.AdBlockEnabled)
	if backup := candidates.mediaBackupGroup(in.FavoriteNodes); backup != nil {
		groups = append(groups, backup, map[string]any{
			"name": mediaSelector, "type": "select", "hidden": true,
			"proxies": []string{proxy, mediaBackup},
		})
	} else {
		targets[mediaSelector] = proxy
	}
	cfg["proxy-groups"] = groups
	cfg["rules"] = buildRuleSetRules(proxy, in, targets)
}

func buildRuleSetRules(proxy string, in MihomoConfigInput, targets map[string]string) []string {
	target := func(name string) string {
		if route := targets[name]; route != "" {
			return route
		}
		return name
	}
	var out []string
	// 0. Local user rules take highest precedence.
	out = append(out, buildUserRuleLines(in.UserRules, proxy)...)
	// 1. Remote custom rules.
	if remote := in.RemoteConfig; remote != nil {
		out = append(out, normalizeCustomRules(remote.DirectRules, "DIRECT")...)
		out = append(out, normalizeCustomRules(remote.ProxyRules, proxy)...)
	}
	// 2. Private/LAN/local direct rules.
	out = append(out, buildLANPrivateDirectRules()...)
	// 3. Apple/Microsoft/connectivity anti-breakage whitelist.
	out = append(out, buildRulePrefix()...)
	// 4. Optional ad & tracker blocking.
	if in.AdBlockEnabled {
		out = append(out, "RULE-SET,Advertising,REJECT")
	}
	// Exit checks must reflect the main route, even if a service list overlaps.
	for _, host := range exitCheckHosts {
		out = append(out, "DOMAIN,"+host+","+proxy)
	}
	// Match specific services before their parent platforms.
	ai := target(aiGroupName)
	out = append(out,
		"RULE-SET,OpenAI,"+ai,
		"RULE-SET,Claude,"+ai,
		"RULE-SET,Gemini,"+ai,
	)
	aiDomainSet := make(map[string]bool, len(aiCoreDomains))
	for _, d := range aiCoreDomains {
		aiDomainSet[d] = true
		out = append(out, "DOMAIN-SUFFIX,"+d+","+ai)
	}
	// The category also includes stores that should keep a Japanese exit.
	for _, d := range japanStoreDomains {
		out = append(out, "DOMAIN-SUFFIX,"+d+","+proxy)
	}
	media := target(mediaSelector)
	for _, d := range mediaCoreDomains {
		out = append(out, "DOMAIN-SUFFIX,"+d+","+media)
	}
	out = append(out,
		domesticCategoryRule,
		"RULE-SET,AI-Global,"+ai,
		"RULE-SET,Media,"+media,
		"RULE-SET,Telegram,"+proxy,
		"RULE-SET,Telegram-IP,"+proxy+",no-resolve",
		"RULE-SET,Discord,"+proxy,
		"RULE-SET,GitHub,"+proxy,
	)
	for _, d := range captchaPolicyDomains {
		out = append(out, "DOMAIN-SUFFIX,"+d+","+proxy)
	}
	out = append(out,
		"RULE-SET,YouTube,"+proxy,
		"RULE-SET,Netflix,"+proxy,
		"RULE-SET,Netflix-IP,"+proxy+",no-resolve",
		"RULE-SET,Steam,"+proxy,
		"RULE-SET,Google,"+proxy,
		"RULE-SET,Google-IP,"+proxy+",no-resolve",
		"RULE-SET,Apple,"+target("苹果服务"),
		"RULE-SET,Microsoft,"+target("微软服务"),
	)
	for _, d := range criticalProxyDomains {
		if !aiDomainSet[d] {
			out = append(out, "DOMAIN-SUFFIX,"+d+","+proxy)
		}
	}
	for _, d := range aiFlowDomains {
		if !aiDomainSet[d] {
			out = append(out, "DOMAIN-SUFFIX,"+d+","+proxy)
		}
	}
	for _, d := range steamAccelDomains {
		out = append(out, "DOMAIN-SUFFIX,"+d+","+proxy)
	}
	// 6. China domain/IP direct.
	out = append(out,
		"RULE-SET,China,DIRECT",
		"RULE-SET,China-IP,DIRECT,no-resolve",
	)
	// 7. Proxy & MATCH.
	out = append(out,
		"RULE-SET,Proxy,"+proxy,
		"MATCH,"+proxy,
	)
	return dedupeStrings(out)
}

func buildManagedRules(target string, remote *RemoteControlConfig, userRules ...UserRule) []string {
	var out []string
	out = append(out, buildUserRuleLines(userRules, target)...)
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

func buildRulesForFullSubscription(rawRules any, target string, remote *RemoteControlConfig, removedRuleProviders map[string]bool, userRules ...UserRule) []string {
	arr, ok := rawRules.([]any)
	if !ok || len(arr) == 0 {
		return buildManagedRules(target, remote, userRules...)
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
	out = append(out, buildUserRuleLines(userRules, target)...)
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
