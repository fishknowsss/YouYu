package biz

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestLocalSubscriptionSSRFBoundaryAndLocalYAMLImport(t *testing.T) {
	// Default public validation still rejects LAN/HTTP URLs.
	for _, blocked := range []string{"http://127.0.0.1:3001/sub", "http://192.168.1.5:25500/sub", "http://sub.example.com/sub"} {
		if err := validateSubscriptionAddress(blocked, false); err == nil {
			t.Fatalf("strict public validation unexpectedly accepted %q", blocked)
		}
		if err := validateLocalSubscriptionAddress(blocked); err != nil {
			t.Fatalf("explicit local validation unexpectedly rejected %q: %v", blocked, err)
		}
	}
	// Local validation still blocks dangerous schemes, userinfo, and HTTPS downgrade redirects.
	for _, bad := range []string{"file:///etc/passwd", "gopher://127.0.0.1/1", "http://user:pass@127.0.0.1/sub", "http://127.0.0.1/sub\r\n"} {
		if err := validateLocalSubscriptionAddress(bad); err == nil {
			t.Fatalf("local validation accepted unsafe URL %q", bad)
		}
	}
	downgradeReq, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/next", nil)
	origHTTPS, _ := http.NewRequest(http.MethodGet, "https://127.0.0.1/start", nil)
	if err := localSubscriptionRedirect(downgradeReq, []*http.Request{origHTTPS}); err == nil {
		t.Fatal("localSubscriptionRedirect allowed HTTPS -> HTTP downgrade")
	}

	// Service saves explicit allowLocal URL and local YAML profile cleanly.
	localSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "proxies:\n  - { name: \"日本 01\", type: direct }\n")
	}))
	defer localSrv.Close()

	svc, err := NewService(Options{
		Platform:     testPlatform(),
		ResourcesDir: t.TempDir(),
		DataDir:      t.TempDir(),
		AppVersion:   "2.4.0",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	// Save explicit allowLocal HTTP subscription profile.
	snap := callSnapshot(t, svc, "saveSubscriptionProfile", `[{"name":"本机 Sub-Store","kind":"url","url":"`+localSrv.URL+`/sub","allowLocal":true,"activate":true}]`)
	if len(snap.Subscriptions) != 1 || !snap.Subscriptions[0].AllowLocal {
		t.Fatalf("allowLocal subscription profile not saved: %+v", snap.Subscriptions)
	}

	// Import local YAML file profile.
	yamlBody := "proxies:\n  - { name: \"香港 01\", type: direct }\n  - { name: \"日本 01\", type: direct }\n"
	payload, _ := json.Marshal([]any{map[string]any{
		"name":        "本地配置",
		"kind":        "yaml",
		"yamlContent": yamlBody,
		"activate":    true,
	}})
	snap = callSnapshot(t, svc, "saveSubscriptionProfile", string(payload))
	if len(snap.Subscriptions) != 2 || snap.Subscriptions[1].Kind != "yaml" || snap.Subscriptions[1].NodeCount != 2 {
		t.Fatalf("local YAML subscription profile not saved: %+v", snap.Subscriptions)
	}
	if snap.ActiveSubscriptionID != snap.Subscriptions[1].ID {
		t.Fatalf("local YAML profile was not activated: active=%q want=%q", snap.ActiveSubscriptionID, snap.Subscriptions[1].ID)
	}
}

func TestNoticeNodeFilterV220BoundariesAndEmojiPreservation(t *testing.T) {
	excludeRe := regexp.MustCompile(noticeExcludeFilter)

	blocked := []string{
		"Telegram群组：@demo",
		"加入 Telegram 群获取最新通知",
		"TG群：@airport_chat",
		"官方TG群防失联",
		"TG 频道订阅",
		"电报群 t.me/demo",
		"电报通知频道",
		"通知群 @demo",
		"交流群 @demo",
		"官方频道：@demo",
		"联系客服",
		"在线客服处理工单",
		"防失联地址：example.com",
		"失联备用入口",
		"防走失导航页",
		"最新网址：demo.com",
		"永久导航页",
		"邀请返利 30%",
		"套餐即将到期请及时续费",
		"TG Group Official",
		"Telegram Channel",
	}
	for _, name := range blocked {
		if !IsBlockedSelectableNodeName(name) {
			t.Errorf("IsBlockedSelectableNodeName failed to block promo/notice %q", name)
		}
		if !excludeRe.MatchString(name) {
			t.Errorf("noticeExcludeFilter failed to match promo/notice %q", name)
		}
	}

	allowed := []string{
		"香港 TG 专线 01",
		"日本 TG 节点",
		"新加坡 01 🎞",
		"台湾 02 🇹🇼 🎞 流媒体",
		"香港 Telegram 专线 02",
		"日本 Telegram 节点",
		"美国 GPT 专线 01",
		"丛雨云 01",
		"JP Unofficial 02",
		"Automobile 01",
		"香港 电信联通中转 01",
	}
	for _, name := range allowed {
		if IsBlockedSelectableNodeName(name) {
			t.Errorf("IsBlockedSelectableNodeName false positive on real node %q", name)
		}
		if excludeRe.MatchString(name) {
			t.Errorf("noticeExcludeFilter false positive on real node %q", name)
		}
	}

	cfgText, err := BuildMihomoConfig(MihomoConfigInput{
		SubscriptionURL: "https://example.invalid/sub",
		Secret:          "0123456789abcdef",
		Mode:            "rule",
		RuleProfile:     "ruleset",
		AdBlockEnabled:  true,
		SubscriptionConfigText: `
proxies:
  - { name: "香港 TG 专线 01", type: direct }
  - { name: "日本 TG 节点", type: direct }
  - { name: "新加坡 01 🎞", type: direct }
  - { name: "台湾 02 🇹🇼 🎞", type: direct }
  - { name: "Telegram群组 @demo", type: direct }
  - { name: "防失联导航页", type: direct }
  - { name: "邀请返利 20%", type: direct }
  - { name: "请及时续费", type: direct }
`,
		Ports: RuntimePorts{MixedPort: 17890, ControllerPort: 19090, DNSPort: 11053},
	})
	if err != nil {
		t.Fatalf("BuildMihomoConfig failed: %v", err)
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(cfgText), &parsed); err != nil {
		t.Fatal(err)
	}
	gotNames := map[string]bool{}
	for _, raw := range parsed["proxies"].([]any) {
		m := raw.(map[string]any)
		gotNames[m["name"].(string)] = true
	}
	for _, keep := range []string{"香港 TG 专线 01", "日本 TG 节点", "新加坡 01 🎞", "台湾 02 🇹🇼 🎞"} {
		if !gotNames[keep] {
			t.Fatalf("expected node %q preserved verbatim (including emojis), got %v", keep, gotNames)
		}
	}
	for _, drop := range []string{"Telegram群组 @demo", "防失联导航页", "邀请返利 20%", "请及时续费"} {
		if gotNames[drop] {
			t.Fatalf("notice node %q was not filtered out", drop)
		}
	}
}

func TestSSRFProductionBlockingAndProviderScoping(t *testing.T) {
	// 1. Verify netip non-public classification covers all IPv4/IPv6/mapped/CGNAT/link-local/multicast/unspecified ranges.
	nonPublic := []string{
		"127.0.0.1", "127.0.0.2", "0.0.0.0", "0.1.2.3",
		"10.0.0.1", "172.16.0.1", "192.168.1.1", "169.254.169.254",
		"100.64.0.1", "100.100.100.200", "198.18.0.1", "224.0.0.1", "240.0.0.1", "255.255.255.255",
		"::", "::1", "fc00::1", "fd12::1", "fe80::1", "ff02::1",
		"::ffff:127.0.0.1", "::ffff:10.0.0.1", "::ffff:169.254.169.254", "::ffff:100.64.0.1",
		"64:ff9b::127.0.0.1", "64:ff9b::169.254.169.254", "2002:7f00:0001::1",
	}
	for _, s := range nonPublic {
		addr := netip.MustParseAddr(s)
		if !isNonPublicAddr(addr) {
			t.Errorf("expected %s to be non-public", s)
		}
	}
	for _, s := range []string{"1.1.1.1", "8.8.8.8", "93.184.216.34", "2606:4700:4700::1111"} {
		if isNonPublicAddr(netip.MustParseAddr(s)) {
			t.Errorf("public IP %s falsely blocked", s)
		}
	}

	// 2. Test strict production mode (allowLoopbackInTests = false).
	origHook := allowLoopbackInTests
	allowLoopbackInTests = false
	t.Cleanup(func() { allowLoopbackInTests = origHook })

	blockedURLs := []string{
		"http://127.0.0.1:8080/sub",
		"https://127.0.0.1/sub",
		"https://127.0.0.2/sub",
		"https://[::1]/sub",
		"https://[::ffff:127.0.0.1]/sub",
		"https://169.254.169.254/latest/meta-data",
		"https://10.0.0.1/sub",
		"https://100.64.0.1/sub",
		"https://0.0.0.0/sub",
		"https://localhost/sub",
		"https://localhost./sub",
		"https://a.localhost/sub",
		"https://nas.local/sub",
		"https://metadata.google.internal/sub",
		"https://0177.0.0.1/sub",
		"https://127.1/sub",
		"https://2130706433/sub",
		"http://example.com/sub",
	}
	for _, raw := range blockedURLs {
		u := raw
		if err := validateSubscription(&u); err == nil {
			t.Errorf("production validateSubscription accepted %q", raw)
		}
	}

	// Redirect blocking & header stripping.
	originReq, _ := http.NewRequest(http.MethodGet, "https://sub.example.com/feed", nil)
	for _, target := range []string{
		"https://169.254.169.254/meta",
		"https://10.0.0.1/internal",
		"https://127.0.0.2/admin",
		"https://[::ffff:127.0.0.1]/admin",
		"https://100.64.0.1/cgnat",
		"https://localhost./secret",
		"http://cdn.example.com/downgrade",
	} {
		req, _ := http.NewRequest(http.MethodGet, target, nil)
		if err := subscriptionRedirect(req, []*http.Request{originReq}); err == nil {
			t.Errorf("subscriptionRedirect allowed %q", target)
		}
	}
	okRedir, _ := http.NewRequest(http.MethodGet, "https://cdn.example.com/sub", nil)
	okRedir.Header.Set("Authorization", "Bearer secret")
	okRedir.Header.Set("Cookie", "sid=1")
	okRedir.Header.Set("Referer", "https://sub.example.com/feed")
	if err := subscriptionRedirect(okRedir, []*http.Request{originReq}); err != nil {
		t.Fatalf("valid HTTPS redirect rejected: %v", err)
	}
	for _, h := range []string{"Authorization", "Cookie", "Referer"} {
		if okRedir.Header.Get(h) != "" {
			t.Fatalf("redirect leaked header %s", h)
		}
	}

	// DialContext + downloadSubscription refuse loopback server and do not fall back to proxy.
	var proxyHits atomic.Int32
	loopbackSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		_, _ = io.WriteString(w, "secret")
	}))
	defer loopbackSrv.Close()
	if _, err := safeSubscriptionDialContext(context.Background(), "tcp", loopbackSrv.Listener.Addr().String()); !errors.Is(err, errBlockedSubscriptionAddress) {
		t.Fatalf("safeSubscriptionDialContext did not block loopback: %v", err)
	}
	if _, err := downloadSubscription(context.Background(), loopbackSrv.URL+"/sub", "", loopbackSrv.URL); !errors.Is(err, errBlockedSubscriptionAddress) {
		t.Fatalf("downloadSubscription did not block loopback: %v", err)
	}
	if proxyHits.Load() != 0 {
		t.Fatalf("SSRF blocked request still hit server/proxy %d times", proxyHits.Load())
	}
	// Production fallback proxy check also refuses plaintext HTTP and non-public hosts.
	if err := downloadSubscriptionCheckFallback("http://sub.example.com/feed"); !errors.Is(err, errBlockedSubscriptionAddress) {
		t.Fatalf("production fallback allowed plaintext HTTP: %v", err)
	}
	if err := downloadSubscriptionCheckFallback("https://10.0.0.1/feed"); !errors.Is(err, errBlockedSubscriptionAddress) {
		t.Fatalf("production fallback allowed private IP: %v", err)
	}
	if err := downloadSubscriptionCheckFallback("https://sub.example.com/feed"); err != nil {
		t.Fatalf("production fallback rejected valid public HTTPS host: %v", err)
	}

	// parseSubscription requires explicit type: http on proxy-providers, and scopeProxyProviders drops empty-URL providers.
	if parseSubscription([]byte("proxy-providers:\n  p1:\n    url: https://sub.example.com/p.yaml\nproxy-groups:\n  - {name: 节点选择, type: select, use: [p1]}\n")) != nil {
		t.Fatal("parseSubscription accepted proxy-provider with missing type")
	}
	cfgEmptyURL := map[string]any{
		"proxy-providers": map[string]any{
			"empty": map[string]any{"type": "http", "url": ""},
			"valid": map[string]any{"type": "http", "url": "https://sub.example.com/p.yaml"},
		},
	}
	scopeProxyProviders(cfgEmptyURL, "https://sub.example.com/main", "")
	scopedPPs := cfgEmptyURL["proxy-providers"].(map[string]any)
	if _, exists := scopedPPs["empty"]; exists {
		t.Fatal("scopeProxyProviders kept HTTP provider with empty URL")
	}
	if _, exists := scopedPPs["valid"]; !exists {
		t.Fatal("scopeProxyProviders dropped valid HTTP provider")
	}

	// 3. Provider scoping, external type:file / header removal, SSRF URL blocking & ruleset mode dropping subscription rule-providers.
	untrustedSub := `
proxies:
  - { name: "JP-01", type: direct }
proxy-providers:
  good_pp:
    type: http
    url: https://sub.example.com/nodes.yaml
    path: ../../escape.yaml
    header:
      Authorization: ["Bearer leak"]
  evil_file_pp:
    type: file
    path: /etc/passwd
  evil_ssrf_pp:
    type: http
    url: https://169.254.169.254/latest/meta-data
rule-providers:
  good_rp:
    type: http
    behavior: classical
    format: mrs
    url: https://rules.example.com/custom.mrs
    path: ../../../tmp/pwn.mrs
    header:
      Cookie: ["a=b"]
  evil_file_rp:
    type: file
    behavior: classical
    path: /etc/hosts
  evil_ssrf_rp:
    type: http
    behavior: domain
    url: http://10.0.0.1/rules.yaml
proxy-groups:
  - name: 节点选择
    type: select
    proxies: [JP-01]
    use: [good_pp, evil_file_pp, evil_ssrf_pp]
  - name: 自动选择
    type: url-test
    url: http://169.254.169.254/check
    proxies: [JP-01]
rules:
  - RULE-SET,good_rp,节点选择
  - RULE-SET,evil_file_rp,节点选择
  - RULE-SET,evil_ssrf_rp,节点选择
  - MATCH,节点选择
`
	subCfgText, err := BuildMihomoConfig(MihomoConfigInput{
		SubscriptionURL:        "https://sub.example.com/main",
		Secret:                 "0123456789abcdef0123456789abcdef",
		Mode:                   "rule",
		RuleProfile:            "subscription",
		SubscriptionConfigText: untrustedSub,
		Ports:                  RuntimePorts{MixedPort: 17890, ControllerPort: 19090, DNSPort: 11053},
	})
	if err != nil {
		t.Fatalf("BuildMihomoConfig(subscription) failed: %v", err)
	}
	var subCfg map[string]any
	if err := yaml.Unmarshal([]byte(subCfgText), &subCfg); err != nil {
		t.Fatal(err)
	}
	pps := subCfg["proxy-providers"].(map[string]any)
	if _, ok := pps["evil_file_pp"]; ok {
		t.Fatal("external file proxy-provider was not stripped")
	}
	if _, ok := pps["evil_ssrf_pp"]; ok {
		t.Fatal("SSRF proxy-provider was not stripped")
	}
	goodPP := pps["good_pp"].(map[string]any)
	if _, hasHeader := goodPP["header"]; hasHeader {
		t.Fatal("proxy-provider custom header was not stripped")
	}
	if !strings.HasPrefix(goodPP["path"].(string), "./providers/youyu-") || strings.Contains(goodPP["path"].(string), "..") {
		t.Fatalf("proxy-provider path not isolated: %v", goodPP["path"])
	}
	rps := subCfg["rule-providers"].(map[string]any)
	if _, ok := rps["evil_file_rp"]; ok {
		t.Fatal("external file rule-provider was not stripped")
	}
	if _, ok := rps["evil_ssrf_rp"]; ok {
		t.Fatal("SSRF rule-provider was not stripped")
	}
	goodRP := rps["good_rp"].(map[string]any)
	if _, hasHeader := goodRP["header"]; hasHeader {
		t.Fatal("rule-provider custom header was not stripped")
	}
	rpPath := goodRP["path"].(string)
	if !strings.HasPrefix(rpPath, "./rule-providers/youyu-") || !strings.HasSuffix(rpPath, ".mrs") || strings.Contains(rpPath, "..") {
		t.Fatalf("rule-provider path not isolated: %q", rpPath)
	}
	for _, g := range subCfg["proxy-groups"].([]any) {
		m := g.(map[string]any)
		if m["name"] == "自动选择" && m["url"] != secureHealthCheckURL {
			t.Fatalf("SSRF health-check URL not neutralized: %v", m["url"])
		}
		if m["name"] == "节点选择" {
			use := stringSliceField(m["use"])
			if !slices.Equal(use, []string{"good_pp"}) {
				t.Fatalf("dangling proxy-provider refs not scrubbed: %v", use)
			}
		}
	}
	subRules := stringSliceField(subCfg["rules"])
	for _, r := range subRules {
		if strings.Contains(r, "evil_file_rp") || strings.Contains(r, "evil_ssrf_rp") {
			t.Fatalf("dangling stripped RULE-SET survived: %s", r)
		}
	}

	// ruleset mode must discard subscription's own rule-providers completely.
	rsCfgText, err := BuildMihomoConfig(MihomoConfigInput{
		SubscriptionURL:        "https://sub.example.com/main",
		Secret:                 "0123456789abcdef0123456789abcdef",
		Mode:                   "rule",
		RuleProfile:            "ruleset",
		SubscriptionConfigText: untrustedSub,
		Ports:                  RuntimePorts{MixedPort: 17890, ControllerPort: 19090, DNSPort: 11053},
	})
	if err != nil {
		t.Fatalf("BuildMihomoConfig(ruleset) failed: %v", err)
	}
	var rsCfg map[string]any
	if err := yaml.Unmarshal([]byte(rsCfgText), &rsCfg); err != nil {
		t.Fatal(err)
	}
	rsProviders := rsCfg["rule-providers"].(map[string]any)
	if _, leaked := rsProviders["good_rp"]; leaked {
		t.Fatal("ruleset mode kept subscription rule-provider")
	}
	if _, ok := rsProviders["OpenAI"]; !ok {
		t.Fatal("ruleset mode missing built-in OpenAI rule-provider")
	}
}

func downloadSubscriptionCheckFallback(raw string) error {
	u, err := parseURLHelper(raw)
	if err != nil {
		return err
	}
	return validateFallbackProxyTarget(u)
}

func parseURLHelper(raw string) (*url.URL, error) { return url.Parse(raw) }
