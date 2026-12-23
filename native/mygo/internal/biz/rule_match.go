package biz

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

type staticRuleSetEntry struct {
	name     string
	target   string
	behavior string // "domain" | "ipcidr"
	domains  []string
	cidrs    []string
}

var (
	staticAdvertisingDomains = []string{
		"doubleclick.net", "googlesyndication.com", "googleadservices.com", "google-analytics.com",
		"adservice.google.com", "pagead2.googlesyndication.com", "ads.google.com",
		"adnxs.com", "adsrvr.org", "amazon-adsystem.com", "taboola.com", "outbrain.com",
		"criteo.com", "criteo.net", "pubmatic.com", "rubiconproject.com", "openx.net",
		"scorecardresearch.com", "quantserve.com", "mixpanel.com", "segment.io", "amplitude.com",
		"appsflyer.com", "adjust.com", "branch.io", "umeng.com", "umengcloud.com",
		"cpro.baidu.com", "pos.baidu.com", "hm.baidu.com", "eclick.baidu.com",
		"pglstatp-toutiao.com", "pangolin-sdk-toutiao.com", "ad.qq.com", "gdt.qq.com",
		"beacon.qq.com", "ad.weibo.com", "tanx.com", "ads.tiktok.com", "analytics.tiktok.com",
		"ads-twitter.com", "ads.reddit.com", "ads.linkedin.com",
	}
	staticOpenAIDomains = []string{
		"openai.com", "chatgpt.com", "oaistatic.com", "oaiusercontent.com",
		"sora.com", "chat.com",
	}
	staticClaudeDomains = []string{
		"anthropic.com", "claude.ai", "claudeusercontent.com", "clau.de",
	}
	staticGeminiDomains = []string{
		"gemini.google.com", "aistudio.google.com", "generativelanguage.googleapis.com",
		"makersuite.google.com", "deepmind.com", "deepmind.google", "bard.google.com",
		"notebooklm.google.com", "notebooklm.google",
	}
	staticTelegramDomains = []string{
		"telegram.org", "telegram.me", "telegram.dog", "t.me", "telegra.ph",
		"telesco.pe", "tx.me", "cdn-telegram.org", "fragment.com", "graph.org",
		"telegramdownload.com", "comments.app",
	}
	staticTelegramCIDRs = []string{
		"91.105.192.0/23", "91.108.4.0/22", "91.108.8.0/22", "91.108.12.0/22",
		"91.108.16.0/22", "91.108.20.0/22", "91.108.56.0/22", "149.154.160.0/20",
		"185.76.151.0/24", "2001:b28:f23c::/48", "2001:b28:f23d::/48",
		"2001:b28:f23f::/48", "2001:67c:4e8::/48", "2a0a:f280::/32",
	}
	staticDiscordDomains = []string{
		"discord.com", "discord.gg", "discordapp.com", "discordapp.net", "discord.media",
		"discord.co", "discord.new", "discord.gift", "discord.gifts", "discord.design",
		"discord.dev", "discord.store", "discord.tools", "discordstatus.com", "dis.gd",
	}
	staticGitHubDomains = []string{
		"github.com", "github.io", "github.dev", "github.blog", "github.community",
		"githubassets.com", "githubusercontent.com", "githubcopilot.com",
		"githubstatus.com", "githubapp.com", "ghcr.io", "git.io", "dependabot.com",
		"npmjs.com", "npmjs.org",
	}
	staticYouTubeDomains = []string{
		"youtube.com", "youtu.be", "ytimg.com", "googlevideo.com", "yt.be",
		"ggpht.com", "youtube-nocookie.com", "youtubeeducation.com",
		"youtubekids.com", "youtubego.com", "youtubei.googleapis.com",
	}
	staticNetflixDomains = []string{
		"netflix.com", "netflix.net", "nflxext.com", "nflximg.com",
		"nflximg.net", "nflxso.net", "nflxvideo.net", "fast.com",
	}
	staticNetflixCIDRs = []string{
		"23.246.0.0/18", "37.77.184.0/21", "45.57.0.0/17", "64.120.128.0/17",
		"66.197.128.0/17", "108.175.32.0/20", "185.2.220.0/22", "185.9.188.0/22",
		"192.173.64.0/18", "198.38.96.0/19", "198.45.48.0/20", "207.45.72.0/22",
		"208.75.76.0/22", "2620:108:700f::/48", "2a00:86c0::/32",
	}
	staticSteamDomains = append(slicesCloneNonEmpty(steamAccelDomains),
		"steamdb.info", "steamdeck.com", "s.team",
	)
	staticGoogleDomains = []string{
		"google.com", "google.co.jp", "google.com.hk", "google.com.tw", "google.co.uk",
		"googleapis.com", "googleusercontent.com", "gstatic.com", "gmail.com", "googlemail.com",
		"goo.gl", "g.co", "g.page", "android.com", "chromium.org", "chrome.com",
		"firebaseapp.com", "firebaseio.com", "web.dev", "withgoogle.com",
		"blogger.com", "blogspot.com", "google.dev", "golang.org", "go.dev",
		"pkg.go.dev", "tensorflow.org", "flutter.dev", "dart.dev", "abc.xyz",
		"gvt1.com", "gvt2.com", "1e100.net",
	}
	staticGoogleCIDRs = []string{
		"8.8.8.8/32", "8.8.4.4/32", "34.64.0.0/10", "35.190.0.0/16",
		"142.250.0.0/15", "172.217.0.0/16", "172.253.0.0/16",
		"216.58.192.0/19", "216.239.32.0/19", "2001:4860:4860::/48", "2607:f8b0::/32",
	}
	staticAppleDomains = []string{
		"apple.com", "icloud.com", "icloud-content.com", "mzstatic.com",
		"cdn-apple.com", "aaplimg.com", "apple-cloudkit.com", "apple-dns.net",
		"apple-mapkit.com", "apple.news", "me.com", "mac.com", "swift.org",
		"webkit.org", "appstore.com",
	}
	staticMicrosoftDomains = []string{
		"microsoft.com", "microsoftonline.com", "live.com", "outlook.com",
		"office.com", "office365.com", "sharepoint.com", "onedrive.com",
		"msedge.net", "msn.com", "bing.com", "windows.com", "windows.net",
		"azure.com", "azureedge.net", "visualstudio.com", "vsassets.io",
		"xbox.com", "xboxlive.com", "skype.com", "sfx.ms", "aka.ms",
		"msftauth.net", "msauth.net", "microsoftstore.com",
	}
	staticChinaDomains = append(slicesCloneNonEmpty(chinaDirectDomains),
		"ctrip.com", "trip.com", "fliggy.com", "qunar.com", "ele.me", "didiglobal.com", "didichuxing.com",
		"ccb.com", "cmbchina.com", "boc.cn", "abchina.com", "bankcomm.com", "pingan.com", "unionpay.com",
		"sf-express.com", "cainiao.com", "zto.com", "sto.cn", "yto.net.cn", "yundaex.com",
		"ximalaya.com", "kugou.com", "kuwo.cn", "huya.com", "douyu.com", "acfun.cn", "mihoyo.com",
		"taptap.cn", "nga.cn", "ngabbs.com", "juejin.cn", "cnblogs.com", "oschina.net", "segmentfault.com",
		"yuque.com", "jianshu.com", "smzdm.com", "vip.com", "suning.com", "dangdang.com",
		"58.com", "anjuke.com", "ke.com", "lianjia.com", "bosszhipin.com", "zhipin.com", "zhaopin.com",
		"wps.com", "shimo.im", "volcengine.com", "volccdn.com", "bytegoofy.com", "qiniu.com", "qiniucdn.com",
		"upyun.com", "ksyun.com", "ucloud.cn", "jdcloud.com", "huaweicloud.com", "ctyun.cn",
		"189.cn", "10086.cn", "10010.com", "sohu.com", "ifeng.com", "thepaper.cn", "36kr.com", "ithome.com",
		"chiphell.com", "hupu.com", "qidian.com", "servicewechat.com", "wecom.work", "tenpay.com",
		"antgroup.com", "tbcdn.cn", "taobaocdn.com", "1688.com", "alibaba.com", "alibabagroup.com",
		"uc.cn", "quark.cn", "gaode.com", "damai.cn", "maoyan.com", "dji.com", "byd.com",
		"deepseek.com", "moonshot.cn", "zhipuai.cn", "bigmodel.cn", "doubao.com", "xfyun.cn", "iflytek.com",
	)
	staticChinaCIDRs = []string{
		"114.114.114.114/32", "114.114.115.115/32", "223.5.5.5/32", "223.6.6.6/32",
		"119.29.29.29/32", "180.76.76.76/32", "1.2.4.8/32", "210.2.4.8/32",
		"39.156.0.0/16", "42.120.0.0/16", "47.92.0.0/14", "58.217.0.0/16",
		"59.111.0.0/16", "61.135.0.0/16", "101.226.0.0/16", "110.242.68.0/24",
		"111.13.0.0/16", "112.80.0.0/16", "113.108.0.0/16", "114.114.0.0/16",
		"116.211.0.0/16", "117.185.0.0/16", "118.26.0.0/16", "119.75.0.0/16",
		"120.24.0.0/14", "121.14.0.0/16", "123.125.0.0/16", "124.237.0.0/16",
		"140.205.0.0/16", "180.101.0.0/16", "182.61.0.0/16", "183.2.0.0/16",
		"202.108.0.0/16", "220.181.0.0/16",
		"2400:3200::/32", "2402:4e00::/32", "2400:da00::/32",
	}
	staticProxyDomains = []string{
		"x.com", "twitter.com", "twimg.com", "t.co", "instagram.com", "facebook.com",
		"fbcdn.net", "fb.com", "meta.com", "threads.net", "whatsapp.com", "whatsapp.net",
		"messenger.com", "reddit.com", "redd.it", "redditmedia.com", "redditstatic.com",
		"wikipedia.org", "wikimedia.org", "wikidata.org", "medium.com", "substack.com",
		"quora.com", "stackoverflow.com", "stackexchange.com", "docker.com", "docker.io",
		"cloudflare.com", "cloudflare.net", "cloudflare-dns.com", "amazon.com", "amazonaws.com",
		"spotify.com", "scdn.co", "twitch.tv", "jtvnw.net", "tiktok.com", "tiktokv.com",
		"tiktokcdn.com", "pinterest.com", "pinimg.com", "dropbox.com", "dropboxusercontent.com",
		"notion.so", "notion.site", "figma.com", "linear.app", "slack.com", "slack-edge.com",
		"vercel.com", "vercel.app", "netlify.com", "netlify.app", "heroku.com", "fly.io",
		"supabase.com", "supabase.co", "huggingface.co", "hf.co", "cursor.sh", "cursor.com",
		"perplexity.ai", "poe.com", "x.ai", "grok.com", "midjourney.com", "stability.ai",
		"replicate.com", "cohere.com", "mistral.ai", "groq.com", "together.ai", "openrouter.ai",
		"pypi.org", "pythonhosted.org", "python.org", "rust-lang.org", "crates.io", "docs.rs",
		"rubygems.org", "maven.org", "gradle.org", "brew.sh", "archlinux.org", "debian.org",
		"ubuntu.com", "kernel.org", "gnu.org", "apache.org", "mozilla.org", "firefox.com",
		"archive.org", "bbc.com", "bbc.co.uk", "nytimes.com", "wsj.com", "economist.com",
		"reuters.com", "bloomberg.com", "cnn.com", "theguardian.com", "ft.com", "apnews.com",
		"nhk.or.jp", "yahoo.com", "yahoo.co.jp", "line.me", "line-scdn.net", "pixiv.net",
		"pximg.net", "nicovideo.jp", "bahamut.com.tw", "ptt.cc", "dcard.tw", "v2ex.com",
		"linux.do", "nodeseek.com", "duckduckgo.com", "brave.com", "proton.me", "protonmail.com",
		"1password.com", "bitwarden.com", "tailscale.com", "zoom.us", "stripe.com", "paypal.com",
		"wise.com", "binance.com", "okx.com", "coinbase.com", "tradingview.com", "imdb.com",
		"hulu.com", "disneyplus.com", "hbomax.com", "max.com", "primevideo.com", "crunchyroll.com",
		"soundcloud.com", "vimeo.com", "flickr.com", "imgur.com", "giphy.com", "gravatar.com",
		"wordpress.com", "shopify.com", "ebay.com", "etsy.com", "airbnb.com", "booking.com",
		"uber.com", "gitlab.com", "bitbucket.org", "atlassian.com", "atlassian.net", "trello.com",
		"jetbrains.com", "deno.land", "deno.com", "bun.sh", "nodejs.org", "react.dev", "vite.dev",
		"vuejs.org", "nextjs.org", "tailwindcss.com", "caniuse.com", "codepen.io", "replit.com",
		"leetcode.com", "kaggle.com", "arxiv.org", "ieee.org", "nature.com", "science.org",
		"overleaf.com", "obsidian.md", "raycast.com", "warp.dev",
	}
)

func slicesCloneNonEmpty(items []string) []string {
	out := make([]string, 0, len(items))
	for _, s := range items {
		if t := strings.TrimSpace(s); t != "" {
			out = append(out, t)
		}
	}
	return out
}

type compiledStaticRuleSet struct {
	domains map[string]bool
	cidrs   []netip.Prefix
}

var (
	staticRuleSetsOnce sync.Once
	staticRuleSetsMap  map[string]*compiledStaticRuleSet
)

func getStaticRuleSet(name string) *compiledStaticRuleSet {
	staticRuleSetsOnce.Do(func() {
		compileDomains := func(items []string) *compiledStaticRuleSet {
			m := make(map[string]bool, len(items))
			for _, d := range items {
				m[strings.ToLower(strings.Trim(strings.TrimSpace(d), "."))] = true
			}
			return &compiledStaticRuleSet{domains: m}
		}
		compileCIDRs := func(items []string) *compiledStaticRuleSet {
			out := make([]netip.Prefix, 0, len(items))
			for _, c := range items {
				if p, err := netip.ParsePrefix(strings.TrimSpace(c)); err == nil {
					out = append(out, p)
				}
			}
			return &compiledStaticRuleSet{cidrs: out}
		}
		staticRuleSetsMap = map[string]*compiledStaticRuleSet{
			"Advertising": compileDomains(staticAdvertisingDomains),
			"OpenAI":      compileDomains(staticOpenAIDomains),
			"Claude":      compileDomains(staticClaudeDomains),
			"Gemini":      compileDomains(staticGeminiDomains),
			"Telegram":    compileDomains(staticTelegramDomains),
			"Telegram-IP": compileCIDRs(staticTelegramCIDRs),
			"Discord":     compileDomains(staticDiscordDomains),
			"GitHub":      compileDomains(staticGitHubDomains),
			"YouTube":     compileDomains(staticYouTubeDomains),
			"Netflix":     compileDomains(staticNetflixDomains),
			"Netflix-IP":  compileCIDRs(staticNetflixCIDRs),
			"Steam":       compileDomains(staticSteamDomains),
			"Google":      compileDomains(staticGoogleDomains),
			"Google-IP":   compileCIDRs(staticGoogleCIDRs),
			"Apple":       compileDomains(staticAppleDomains),
			"Microsoft":   compileDomains(staticMicrosoftDomains),
			"China":       compileDomains(staticChinaDomains),
			"China-IP":    compileCIDRs(staticChinaCIDRs),
			"Proxy":       compileDomains(staticProxyDomains),
		}
	})
	return staticRuleSetsMap[name]
}

func (c *compiledStaticRuleSet) match(host string, ip netip.Addr, isIP bool) bool {
	if c == nil {
		return false
	}
	if isIP {
		for _, p := range c.cidrs {
			if p.Contains(ip) {
				return true
			}
		}
		return false
	}
	return matchDomainInSet(host, c.domains)
}

func matchDomainInSet(host string, set map[string]bool) bool {
	if len(set) == 0 || host == "" {
		return false
	}
	for candidate := host; candidate != ""; {
		if set[candidate] {
			return true
		}
		dot := strings.IndexByte(candidate, '.')
		if dot < 0 {
			break
		}
		candidate = candidate[dot+1:]
	}
	return false
}

func domainMatchesSuffix(host, suffix string) bool {
	suffix = strings.ToLower(strings.Trim(strings.TrimSpace(suffix), "."))
	if host == "" || suffix == "" {
		return false
	}
	return host == suffix || (len(host) > len(suffix) && strings.HasSuffix(host, "."+suffix))
}

func domainMatchesWildcard(host, pattern string) bool {
	pattern = strings.ToLower(strings.Trim(strings.TrimSpace(pattern), "."))
	if host == "" || pattern == "" {
		return false
	}
	if strings.HasPrefix(pattern, "+.") {
		return domainMatchesSuffix(host, pattern[2:])
	}
	hostParts := strings.Split(host, ".")
	patParts := strings.Split(pattern, ".")
	return matchWildcardLabels(hostParts, patParts)
}

func matchWildcardLabels(host, pat []string) bool {
	hi, pi := 0, 0
	for pi < len(pat) {
		switch pat[pi] {
		case "+":
			if pi == len(pat)-1 {
				return hi < len(host)
			}
			for next := hi + 1; next <= len(host); next++ {
				if matchWildcardLabels(host[next:], pat[pi+1:]) {
					return true
				}
			}
			return false
		case "*":
			if hi >= len(host) {
				return false
			}
			hi++
			pi++
		default:
			if hi >= len(host) || !matchSimpleGlob(host[hi], pat[pi]) {
				return false
			}
			hi++
			pi++
		}
	}
	return hi == len(host)
}

func matchSimpleGlob(s, pat string) bool {
	if !strings.Contains(pat, "*") {
		return s == pat
	}
	parts := strings.Split(pat, "*")
	if !strings.HasPrefix(s, parts[0]) || !strings.HasSuffix(s, parts[len(parts)-1]) {
		return false
	}
	pos := len(parts[0])
	end := len(s) - len(parts[len(parts)-1])
	if pos > end {
		return false
	}
	for _, mid := range parts[1 : len(parts)-1] {
		idx := strings.Index(s[pos:end], mid)
		if idx < 0 {
			return false
		}
		pos += idx + len(mid)
	}
	return true
}

func normalizeMatchQuery(raw string) (string, netip.Addr, bool, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || utf8.RuneCountInString(trimmed) > 512 || strings.IndexFunc(trimmed, unicode.IsControl) >= 0 {
		return "", netip.Addr{}, false, errors.New("请输入有效的域名、网址或 IP 地址")
	}
	host := trimmed
	if strings.Contains(trimmed, "://") {
		u, err := url.Parse(trimmed)
		if err != nil || u.Hostname() == "" {
			return "", netip.Addr{}, false, errors.New("请输入有效的域名、网址或 IP 地址")
		}
		host = u.Hostname()
	} else if slash := strings.IndexAny(trimmed, "/?#"); slash >= 0 {
		u, err := url.Parse("https://" + trimmed)
		if err != nil || u.Hostname() == "" {
			return "", netip.Addr{}, false, errors.New("请输入有效的域名、网址或 IP 地址")
		}
		host = u.Hostname()
	} else if addr, err := netip.ParseAddr(trimmed); err == nil {
		unmapped := addr.Unmap()
		return unmapped.String(), unmapped, true, nil
	} else if strings.HasPrefix(trimmed, "[") {
		if h, _, err := net.SplitHostPort(trimmed); err == nil {
			host = h
		} else if strings.HasSuffix(trimmed, "]") {
			host = trimmed[1 : len(trimmed)-1]
		}
	} else if strings.Count(trimmed, ":") == 1 {
		if h, _, err := net.SplitHostPort(trimmed); err == nil {
			host = h
		}
	}

	host = strings.TrimSpace(host)
	if addr, err := netip.ParseAddr(host); err == nil {
		unmapped := addr.Unmap()
		return unmapped.String(), unmapped, true, nil
	}
	host = strings.ToLower(strings.TrimRight(host, "."))
	if !isValidRuleDomain(host) {
		return "", netip.Addr{}, false, errors.New("请输入有效的域名、网址或 IP 地址")
	}
	return host, netip.Addr{}, false, nil
}

type localSubscriptionRuleProvider struct {
	behavior string
	domains  map[string]bool
	suffixes map[string]bool
	cidrs    []netip.Prefix
	rules    []string
}

func (p *localSubscriptionRuleProvider) match(host string, ip netip.Addr, isIP bool) bool {
	if p == nil {
		return false
	}
	switch p.behavior {
	case "domain":
		if isIP {
			return false
		}
		return p.domains[host] || matchDomainInSet(host, p.suffixes)
	case "ipcidr":
		if !isIP {
			return false
		}
		for _, pref := range p.cidrs {
			if pref.Contains(ip) {
				return true
			}
		}
		return false
	case "classical":
		for _, r := range p.rules {
			if _, _, ok := matchRawRuleLine(r, host, ip, isIP, nil); ok {
				return true
			}
		}
		return false
	}
	return false
}

func parseLocalRuleProviderEntries(behavior string, entries []string) *localSubscriptionRuleProvider {
	p := &localSubscriptionRuleProvider{
		behavior: strings.ToLower(strings.TrimSpace(behavior)),
		domains:  map[string]bool{},
		suffixes: map[string]bool{},
	}
	if p.behavior == "" {
		p.behavior = "classical"
	}
	for _, raw := range entries {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		switch p.behavior {
		case "domain":
			v := strings.ToLower(strings.TrimRight(line, "."))
			switch {
			case strings.HasPrefix(v, "+."):
				p.suffixes[v[2:]] = true
			case strings.HasPrefix(v, "."):
				p.suffixes[v[1:]] = true
			default:
				p.domains[v] = true
			}
		case "ipcidr":
			if pref, err := netip.ParsePrefix(line); err == nil {
				p.cidrs = append(p.cidrs, pref)
			}
		case "classical":
			p.rules = append(p.rules, line+",MATCH")
		}
	}
	return p
}

func loadLocalSubscriptionRuleProviders(workDir string, parsed map[string]any, subscriptionURL string) map[string]*localSubscriptionRuleProvider {
	rawProviders, ok := parsed["rule-providers"].(map[string]any)
	if !ok || len(rawProviders) == 0 {
		return nil
	}
	out := make(map[string]*localSubscriptionRuleProvider, len(rawProviders))
	for name, raw := range rawProviders {
		entry, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		behavior := strings.ToLower(strings.TrimSpace(stringField(entry["behavior"])))
		typ := strings.ToLower(strings.TrimSpace(stringField(entry["type"])))
		if typ == "inline" {
			if payload := stringSliceField(entry["payload"]); len(payload) > 0 {
				out[name] = parseLocalRuleProviderEntries(behavior, payload)
			}
			continue
		}
		if typ != "http" {
			continue
		}
		format := strings.ToLower(strings.TrimSpace(stringField(entry["format"])))
		if format == "mrs" {
			continue
		}
		u := strings.TrimSpace(stringField(entry["url"]))
		if u == "" || validateExternalURL(u) != nil {
			continue
		}
		ext := ".yaml"
		if format == "text" {
			ext = ".txt"
		}
		scopedCfg := map[string]any{
			"rule-providers": map[string]any{
				name: map[string]any{"type": "http", "url": u, "format": format},
			},
		}
		scopeRuleProviders(scopedCfg, subscriptionURL)
		scopedProviders, _ := scopedCfg["rule-providers"].(map[string]any)
		scopedEntry, _ := scopedProviders[name].(map[string]any)
		relPath := strings.TrimSpace(stringField(scopedEntry["path"]))
		if relPath == "" {
			continue
		}
		data, err := regularFile(filepath.Join(workDir, filepath.FromSlash(relPath)), maxSubscriptionBody)
		if err != nil {
			continue
		}
		if ext == ".txt" {
			out[name] = parseLocalRuleProviderEntries(behavior, strings.Split(string(data), "\n"))
			continue
		}
		var doc struct {
			Payload []string `yaml:"payload"`
		}
		if yaml.Unmarshal(data, &doc) == nil && len(doc.Payload) > 0 {
			out[name] = parseLocalRuleProviderEntries(behavior, doc.Payload)
		}
	}
	return out
}

func matchRawRuleLine(line, host string, ip netip.Addr, isIP bool, localProviders map[string]*localSubscriptionRuleProvider) (ruleType, payload string, ok bool) {
	parts := strings.Split(line, ",")
	if len(parts) < 2 {
		return "", "", false
	}
	typ := strings.ToUpper(strings.TrimSpace(parts[0]))
	arg := strings.TrimSpace(parts[1])
	switch typ {
	case "DOMAIN":
		if !isIP && host == strings.ToLower(strings.TrimRight(arg, ".")) {
			return typ, arg, true
		}
	case "DOMAIN-SUFFIX":
		if !isIP && domainMatchesSuffix(host, arg) {
			return typ, arg, true
		}
	case "DOMAIN-KEYWORD":
		if !isIP && arg != "" && strings.Contains(host, strings.ToLower(arg)) {
			return typ, arg, true
		}
	case "DOMAIN-WILDCARD":
		if !isIP && domainMatchesWildcard(host, arg) {
			return typ, arg, true
		}
	case "IP-CIDR", "IP-CIDR6":
		if isIP {
			if pref, err := netip.ParsePrefix(arg); err == nil && pref.Contains(ip) {
				return typ, arg, true
			}
		}
	case "RULE-SET":
		if localProviders != nil {
			if prov := localProviders[arg]; prov != nil && prov.match(host, ip, isIP) {
				return typ, arg, true
			}
		}
		if rs := getStaticRuleSet(arg); rs != nil && rs.match(host, ip, isIP) {
			return typ, arg, true
		}
	case "MATCH":
		return "MATCH", "", true
	}
	return "", "", false
}

func extractRuleTarget(line string) string {
	parts := strings.Split(line, ",")
	if len(parts) < 2 {
		return ""
	}
	typ := strings.ToUpper(strings.TrimSpace(parts[0]))
	if typ == "MATCH" {
		return strings.TrimSpace(parts[1])
	}
	if len(parts) >= 3 {
		return strings.TrimSpace(parts[2])
	}
	return ""
}

func (s *Service) matchRule(ctx context.Context, rawQuery string) (RuleMatchResult, error) {
	query, ip, isIP, err := normalizeMatchQuery(rawQuery)
	if err != nil {
		return RuleMatchResult{}, err
	}

	settings, err := s.settings.Read()
	if err != nil {
		return RuleMatchResult{}, err
	}
	snap := s.cloud.Load().active()
	effective := withCloudConfig(settings, snap)

	mode := effective.Mode
	if mode != "rule" && mode != "global" && mode != "direct" {
		mode = "rule"
	}

	var liveGroups map[string]mihomoProxyItem
	var liveMainNode string
	running := s.isRunning()
	if running {
		if groups, gErr := s.mihomo.readGroups(ctx); gErr == nil {
			liveGroups = groups
			if sel, ok := findCurrentSelector(groups); ok {
				liveMainNode = resolveCurrentNode(groups, sel)
			}
		}
	}

	var cachedSub map[string]any
	if effective.ManualNodeLinks() == "" && effective.EffectiveSourceKey() != "" {
		cachePath := filepath.Join(s.mihomo.workDir(), subscriptionCacheName(effective.EffectiveSourceKey()))
		if rawSub, rErr := regularFile(cachePath, maxSubscriptionBody); rErr == nil {
			cachedSub = parseSubscription(rawSub)
		}
	}

	proxyTarget := SelectorName
	if len(liveGroups) > 0 {
		if root, _, ok := findSelector(liveGroups); ok && root != "" {
			proxyTarget = root
		}
	} else if cachedSub != nil {
		if primary := findPrimaryProxyTarget(cachedSub); primary != "" {
			proxyTarget = primary
		} else if first := findFirstUsableInlineProxy(cachedSub); first != "" {
			proxyTarget = first
		}
	}

	resolveExit := func(target string) string {
		if target == "DIRECT" || target == "REJECT" || target == "REJECT-DROP" {
			return target
		}
		if len(liveGroups) > 0 {
			return resolveGroupExitNode(liveGroups, target, liveMainNode)
		}
		if isFineGrainedPolicyGroup(target) {
			if saved := strings.TrimSpace(effective.PolicyGroupSelections[target]); saved != "" {
				return saved
			}
		}
		if target == "苹果服务" || target == "微软服务" {
			return "DIRECT"
		}
		if effective.Strategy == "direct" {
			return "DIRECT"
		}
		if effective.Strategy == "manual" && effective.SelectedNode != "" {
			return effective.SelectedNode
		}
		if st, ok := StrategyTargets[effective.Strategy]; ok {
			return st
		}
		return StrategyTargets["auto"]
	}

	// 1. Mode short-circuit.
	switch mode {
	case "direct":
		return RuleMatchResult{
			Query:       query,
			Matched:     true,
			RuleType:    "MODE",
			RulePayload: "direct",
			Target:      "DIRECT",
			ExitNode:    "DIRECT",
			Source:      "mode",
			Mode:        mode,
		}, nil
	case "global":
		return RuleMatchResult{
			Query:       query,
			Matched:     true,
			RuleType:    "MODE",
			RulePayload: "global",
			Target:      "GLOBAL",
			ExitNode:    resolveExit("GLOBAL"),
			Source:      "mode",
			Mode:        mode,
		}, nil
	}

	// 2. Local user custom rules (highest precedence in both ruleset and subscription modes).
	for _, r := range effective.UserRules {
		switch r.Type {
		case "DOMAIN":
			if !isIP && query == strings.ToLower(r.Value) {
				tgt := userRuleTarget(r.Action, proxyTarget)
				return RuleMatchResult{
					Query:       query,
					Matched:     true,
					RuleType:    r.Type,
					RulePayload: r.Value,
					Target:      tgt,
					ExitNode:    resolveExit(tgt),
					Source:      "user",
					Mode:        mode,
				}, nil
			}
		case "DOMAIN-SUFFIX":
			if !isIP && domainMatchesSuffix(query, r.Value) {
				tgt := userRuleTarget(r.Action, proxyTarget)
				return RuleMatchResult{
					Query:       query,
					Matched:     true,
					RuleType:    r.Type,
					RulePayload: r.Value,
					Target:      tgt,
					ExitNode:    resolveExit(tgt),
					Source:      "user",
					Mode:        mode,
				}, nil
			}
		}
	}

	// 3. Remote control custom rules.
	if snap.Config != nil {
		remoteRules := append(
			normalizeCustomRules(snap.Config.DirectRules, "DIRECT"),
			normalizeCustomRules(snap.Config.ProxyRules, proxyTarget)...,
		)
		remoteSource := "ruleset"
		if effective.RuleProfile == "subscription" {
			remoteSource = "subscription"
		}
		for _, line := range remoteRules {
			if rt, rp, ok := matchRawRuleLine(line, query, ip, isIP, nil); ok {
				tgt := extractRuleTarget(line)
				return RuleMatchResult{
					Query:       query,
					Matched:     true,
					RuleType:    rt,
					RulePayload: rp,
					Target:      tgt,
					ExitNode:    resolveExit(tgt),
					Source:      remoteSource,
					Mode:        mode,
				}, nil
			}
		}
	}

	// 4. Active rule profile evaluation.
	if effective.RuleProfile == "subscription" {
		var localProviders map[string]*localSubscriptionRuleProvider
		var rules []string
		if cachedSub != nil {
			if rawRules, ok := cachedSub["rules"].([]any); ok && len(rawRules) > 0 {
				localProviders = loadLocalSubscriptionRuleProviders(s.mihomo.workDir(), cachedSub, effective.EffectiveSourceKey())
				rules = buildRulesForFullSubscription(rawRules, proxyTarget, nil, nil)
			}
		}
		if len(rules) == 0 {
			rules = buildManagedRules(proxyTarget, nil)
		}
		for _, line := range rules {
			if rt, rp, ok := matchRawRuleLine(line, query, ip, isIP, localProviders); ok {
				tgt := extractRuleTarget(line)
				src := "subscription"
				if rt == "MATCH" {
					src = "fallback"
				}
				return RuleMatchResult{
					Query:       query,
					Matched:     true,
					RuleType:    rt,
					RulePayload: rp,
					Target:      tgt,
					ExitNode:    resolveExit(tgt),
					Source:      src,
					Mode:        mode,
				}, nil
			}
		}
	} else {
		rules := buildRuleSetRules(proxyTarget, nil, effective.AdBlockEnabled)
		for _, line := range rules {
			if rt, rp, ok := matchRawRuleLine(line, query, ip, isIP, nil); ok {
				tgt := extractRuleTarget(line)
				src := "ruleset"
				if rt == "MATCH" {
					src = "fallback"
				}
				return RuleMatchResult{
					Query:       query,
					Matched:     true,
					RuleType:    rt,
					RulePayload: rp,
					Target:      tgt,
					ExitNode:    resolveExit(tgt),
					Source:      src,
					Mode:        mode,
				}, nil
			}
		}
	}

	return RuleMatchResult{
		Query:    query,
		Matched:  true,
		RuleType: "MATCH",
		Target:   proxyTarget,
		ExitNode: resolveExit(proxyTarget),
		Source:   "fallback",
		Mode:     mode,
	}, nil
}
