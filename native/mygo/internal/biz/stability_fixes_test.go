package biz

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func attachMockRunningCore(t *testing.T, svc *Service, controller *httptest.Server, loadedSub string) {
	t.Helper()
	if err := os.MkdirAll(svc.mihomo.workDir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svc.mihomo.workDir(), "config.yaml"), []byte("proxies: [{name: old, type: direct}]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	close(done)
	svc.mihomo.mu.Lock()
	svc.mihomo.cmd = &exec.Cmd{}
	svc.mihomo.done = done
	svc.mihomo.ports = RuntimePorts{
		ControllerPort: controller.Listener.Addr().(*net.TCPAddr).Port,
		MixedPort:      17890,
		DNSPort:        11053,
	}
	svc.mihomo.loadedSubURL = loadedSub
	svc.mihomo.liveMode = "rule"
	svc.mihomo.mu.Unlock()
	svc.stateMu.Lock()
	svc.status = "running"
	svc.stateMu.Unlock()
	t.Cleanup(func() {
		svc.mihomo.mu.Lock()
		svc.mihomo.cmd = nil
		svc.mihomo.ports = RuntimePorts{}
		svc.mihomo.mu.Unlock()
		svc.stateMu.Lock()
		svc.status = "stopped"
		svc.tunnelActive = false
		svc.stateMu.Unlock()
	})
}

func newMockController(t *testing.T, extra func(w http.ResponseWriter, r *http.Request) bool) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	selected := map[string]string{
		SelectorName: "JP-01",
		"自动选择":       "JP-01",
		"GLOBAL":     SelectorName,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if extra != nil && extra(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/group":
			mu.Lock()
			selNow := selected[SelectorName]
			autoNow := selected["自动选择"]
			globalNow := selected["GLOBAL"]
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"proxies": []any{
					map[string]any{"name": SelectorName, "type": "Selector", "now": selNow, "all": []string{"自动选择", "JP-01", "HK-01"}},
					map[string]any{"name": "自动选择", "type": "URLTest", "now": autoNow, "all": []string{"JP-01", "HK-01"}},
					map[string]any{"name": "GLOBAL", "type": "Selector", "now": globalNow, "all": []string{SelectorName}},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/proxies":
			mu.Lock()
			selNow := selected[SelectorName]
			autoNow := selected["自动选择"]
			globalNow := selected["GLOBAL"]
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Groups": map[string]any{
					SelectorName: map[string]any{"type": "Selector", "now": selNow, "all": []string{"自动选择", "JP-01", "HK-01"}},
					"自动选择":       map[string]any{"type": "URLTest", "now": autoNow, "all": []string{"JP-01", "HK-01"}},
					"GLOBAL":     map[string]any{"type": "Selector", "now": globalNow, "all": []string{SelectorName}},
				},
				"Delays": map[string]int{"JP-01": 40, "HK-01": 50},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/configs":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPatch && r.URL.Path == "/configs":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/proxies/"):
			group := strings.TrimPrefix(r.URL.Path, "/proxies/")
			var body struct{ Name string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			selected[group] = body.Name
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/proxies/"):
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/connections/summary":
			_ = json.NewEncoder(w).Encode(map[string]any{"uploadTotal": 0, "downloadTotal": 0, "activeConnections": 0})
		case r.Method == http.MethodPost && r.URL.Path == "/cache/dns/flush":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && r.URL.Path == "/connections":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/connections/desktop":
			_ = json.NewEncoder(w).Encode(map[string]any{"totalCount": 0, "uploadTotal": 0, "downloadTotal": 0, "connections": []any{}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestSaveSubscriptionProfileWhileRunningCreatesOnce(t *testing.T) {
	subEntered := make(chan struct{}, 1)
	releaseFetch := make(chan struct{})
	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sub-b" {
			select {
			case subEntered <- struct{}{}:
			default:
			}
			<-releaseFetch
		}
		_, _ = io.WriteString(w, "proxies:\n  - {name: JP-01, type: direct}\n  - {name: HK-01, type: direct}\nproxy-groups:\n  - {name: 节点选择, type: select, proxies: [JP-01, HK-01]}\nrules: [\"MATCH,节点选择\"]\n")
	}))
	defer subSrv.Close()

	ctrl := newMockController(t, nil)
	svc := cloudTestService(t, t.TempDir(), "")
	callSnapshot(t, svc, "saveSubscriptionProfile", fmt.Sprintf(`[{"name":"订阅 A","kind":"url","url":%q,"activate":true}]`, subSrv.URL+"/sub-a"))
	attachMockRunningCore(t, svc, ctrl, subSrv.URL+"/sub-a")

	type res struct {
		snap AppSnapshot
		err  error
	}
	done := make(chan res, 1)
	go func() {
		raw, err := svc.Dispatch(context.Background(), "saveSubscriptionProfile", []byte(fmt.Sprintf(`[{"name":"订阅 B","kind":"url","url":%q,"activate":true}]`, subSrv.URL+"/sub-b")))
		if err != nil {
			done <- res{err: err}
			return
		}
		var snap AppSnapshot
		err = json.Unmarshal(raw, &snap)
		done <- res{snap: snap, err: err}
	}()

	select {
	case <-subEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("saveSubscriptionProfile did not start fetch")
	}
	// Perform an unrelated non-activating profile add while opMu is unlocked during fetch.
	callSnapshot(t, svc, "saveSubscriptionProfile", `[{"name":"手工备用","kind":"manual","nodeLinks":"socks5://127.0.0.1:1#M1","activate":false}]`)
	close(releaseFetch)

	r := <-done
	if r.err != nil {
		t.Fatalf("saveSubscriptionProfile while running failed: %v", r.err)
	}
	if len(r.snap.Subscriptions) != 3 {
		t.Fatalf("expected 3 distinct subscriptions, got %+v", r.snap.Subscriptions)
	}
	if r.snap.SubscriptionURL != subSrv.URL+"/sub-b" {
		t.Fatalf("new profile not activated: active=%s url=%q", r.snap.ActiveSubscriptionID, r.snap.SubscriptionURL)
	}
	var countB int
	for _, p := range r.snap.Subscriptions {
		if p.Name == "订阅 B" {
			countB++
		}
	}
	if countB != 1 {
		t.Fatalf("expected exactly one 订阅 B profile, got %d", countB)
	}
}

func TestDeleteSubscriptionProfileUnlockedFetchAndDegradeError(t *testing.T) {
	fetchEntered := make(chan struct{}, 1)
	releaseFetch := make(chan struct{})
	var failNext atomic.Bool
	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sub-next" {
			select {
			case fetchEntered <- struct{}{}:
			default:
			}
			<-releaseFetch
			if failNext.Load() {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
		}
		_, _ = io.WriteString(w, "proxies:\n  - {name: JP-01, type: direct}\nproxy-groups:\n  - {name: 节点选择, type: select, proxies: [JP-01]}\nrules: [\"MATCH,节点选择\"]\n")
	}))
	defer subSrv.Close()

	ctrl := newMockController(t, nil)
	svc := cloudTestService(t, t.TempDir(), "")
	first := callSnapshot(t, svc, "saveSubscriptionProfile", fmt.Sprintf(`[{"name":"主订阅","kind":"url","url":%q,"activate":true}]`, subSrv.URL+"/sub-main"))
	callSnapshot(t, svc, "saveSubscriptionProfile", fmt.Sprintf(`[{"name":"备用订阅","kind":"url","url":%q,"activate":false}]`, subSrv.URL+"/sub-next"))
	mainID := first.ActiveSubscriptionID
	attachMockRunningCore(t, svc, ctrl, subSrv.URL+"/sub-main")

	failNext.Store(true)
	done := make(chan error, 1)
	go func() {
		_, err := svc.Dispatch(context.Background(), "deleteSubscriptionProfile", []byte(fmt.Sprintf(`[%q]`, mainID)))
		done <- err
	}()

	select {
	case <-fetchEntered:
	case <-time.After(2 * time.Second):
		t.Fatal("deleteSubscriptionProfile did not fetch fallback subscription")
	}

	// opMu must be released while fetching the fallback subscription.
	modeDone := make(chan error, 1)
	go func() {
		_, err := svc.Dispatch(context.Background(), "setMode", []byte(`["global"]`))
		modeDone <- err
	}()
	select {
	case err := <-modeDone:
		if err != nil {
			t.Fatalf("setMode failed while delete fetch unlocked: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("deleteSubscriptionProfile held opMu across network fetch")
	}

	close(releaseFetch)
	err := <-done
	if err == nil || !strings.Contains(err.Error(), "502") {
		t.Fatalf("expected degradation error to be propagated, got %v", err)
	}
	if svc.isRunning() {
		t.Fatal("core should have degraded to stopped after failed switch on delete")
	}
	st, readErr := svc.settings.Read()
	if readErr != nil || len(st.Subscriptions) != 1 || st.Subscriptions[0].Name != "备用订阅" {
		t.Fatalf("deleted subscription not committed on degradation: %+v err=%v", st.Subscriptions, readErr)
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

func TestRulesetOrderingAntiExit78AndDNS(t *testing.T) {
	// 1. Ruleset ordering: custom -> LAN/RFC1918 -> msDirect -> policy groups -> fallback & MATCH.
	cfgText, err := BuildMihomoConfig(MihomoConfigInput{
		SubscriptionURL: "https://sub.example.com/main",
		Secret:          "0123456789abcdef0123456789abcdef",
		Mode:            "rule",
		RuleProfile:     "ruleset",
		AdBlockEnabled:  true,
		DNSEnhanced:     true,
		RemoteConfig: &RemoteControlConfig{
			DirectRules: []string{"DOMAIN-SUFFIX,openai.com"},
			ProxyRules:  []string{"DOMAIN,internal-override.example.com"},
		},
		SubscriptionConfigText: `
proxies:
  - { name: "AI", type: direct }
  - { name: "香港 电信联通中转 01", type: direct }
  - { name: "US Preset 01", type: direct }
  - { name: "剩余流量：100GB", type: direct }
  - { name: "联通电信中转", type: direct }
proxy-groups:
  - { name: 广告拦截, type: select, proxies: [REJECT, DIRECT] }
  - { name: 全球直连, type: select, proxies: [DIRECT, 主力出口] }
  - { name: 链式中转, type: relay, proxies: ["香港 电信联通中转 01"] }
  - { name: 公告组, type: select, proxies: ["剩余流量：100GB"] }
  - { name: 官网直连, type: select, proxies: [DIRECT] }
  - { name: ai, type: select, proxies: ["香港 电信联通中转 01"] }
  - { name: 主力出口, type: select, proxies: ["AI", "香港 电信联通中转 01", "US Preset 01", "官网直连"] }
rules:
  - MATCH,主力出口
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

	rules := stringSliceField(parsed["rules"])
	idx := func(target string) int { return slices.Index(rules, target) }
	iCustomDirect := idx("DOMAIN-SUFFIX,openai.com,DIRECT")
	iLocal := idx("DOMAIN-SUFFIX,localhost,DIRECT")
	iRFC1918 := idx("IP-CIDR,192.168.0.0/16,DIRECT,no-resolve")
	iMSDirect := idx("DOMAIN-SUFFIX,apps.microsoft.com,DIRECT")
	iAppleDirect := idx("DOMAIN-SUFFIX,captive.apple.com,DIRECT")
	iAdBlock := idx("RULE-SET,Advertising,REJECT")
	iOpenAIRuleSet := idx("RULE-SET,OpenAI,AI")
	iRelease := idx("DOMAIN,release-assets.githubusercontent.com," + releaseGroup)
	iGitHubRuleSet := idx("RULE-SET,GitHub,开发平台")
	iFallbackOpenAI := idx("DOMAIN-SUFFIX,openai.com,主力出口")
	iChina := idx("RULE-SET,China,DIRECT")
	iChinaIP := idx("RULE-SET,China-IP,DIRECT,no-resolve")
	iProxy := idx("RULE-SET,Proxy,主力出口")
	iMatch := idx("MATCH,主力出口")

	if iCustomDirect < 0 || iLocal < 0 || iRFC1918 < 0 || iMSDirect < 0 || iAppleDirect < 0 || iAdBlock < 0 || iOpenAIRuleSet < 0 || iRelease < 0 || iGitHubRuleSet < 0 || iFallbackOpenAI < 0 || iChina < 0 || iChinaIP < 0 || iProxy < 0 || iMatch < 0 {
		t.Fatalf("missing expected rules: custom=%d local=%d rfc1918=%d ms=%d apple=%d ad=%d openaiRS=%d rel=%d ghRS=%d fb=%d china=%d chinaIP=%d proxy=%d match=%d",
			iCustomDirect, iLocal, iRFC1918, iMSDirect, iAppleDirect, iAdBlock, iOpenAIRuleSet, iRelease, iGitHubRuleSet, iFallbackOpenAI, iChina, iChinaIP, iProxy, iMatch)
	}
	if !(iCustomDirect < iLocal && iLocal < iRFC1918 && iRFC1918 < iMSDirect && iMSDirect < iAppleDirect && iAppleDirect < iAdBlock && iAdBlock < iOpenAIRuleSet && iOpenAIRuleSet < iRelease && iRelease < iGitHubRuleSet && iGitHubRuleSet < iFallbackOpenAI && iFallbackOpenAI < iChina && iChina < iChinaIP && iChinaIP < iProxy && iProxy < iMatch) {
		t.Fatalf("unexpected ruleset precedence order: custom=%d local=%d rfc1918=%d ms=%d apple=%d ad=%d openaiRS=%d rel=%d ghRS=%d fb=%d china=%d chinaIP=%d proxy=%d match=%d",
			iCustomDirect, iLocal, iRFC1918, iMSDirect, iAppleDirect, iAdBlock, iOpenAIRuleSet, iRelease, iGitHubRuleSet, iFallbackOpenAI, iChina, iChinaIP, iProxy, iMatch)
	}

	// Verify proxies: notice node & pure carrier placeholder dropped, real carrier+transit & word-boundary nodes kept, colliding "AI" disambiguated.
	proxyNames := map[string]bool{}
	for _, item := range parsed["proxies"].([]any) {
		proxyNames[item.(map[string]any)["name"].(string)] = true
	}
	if !proxyNames["AI (节点)"] || proxyNames["AI"] {
		t.Fatalf("inline proxy colliding with AI policy group not disambiguated: %v", proxyNames)
	}
	if !proxyNames["香港 电信联通中转 01"] || !proxyNames["US Preset 01"] {
		t.Fatalf("valid nodes falsely filtered: %v", proxyNames)
	}
	if proxyNames["剩余流量：100GB"] || proxyNames["联通电信中转"] {
		t.Fatalf("notice nodes survived filtering: %v", proxyNames)
	}

	// Verify groups: exact case keeps both "ai" and "AI"; empty notice group gets DIRECT fallback; sub-group ref "官网直连" kept.
	groupMap := map[string]map[string]any{}
	for _, g := range parsed["proxy-groups"].([]any) {
		m := g.(map[string]any)
		groupMap[m["name"].(string)] = m
	}
	if groupMap["ai"] == nil || groupMap["AI"] == nil {
		t.Fatalf("mergeGroupsByName failed exact-case matching: has ai=%v has AI=%v", groupMap["ai"] != nil, groupMap["AI"] != nil)
	}
	if noticeProxies := stringSliceField(groupMap["公告组"]["proxies"]); !slices.Equal(noticeProxies, []string{"DIRECT"}) {
		t.Fatalf("emptied notice group missing DIRECT fallback: %v", noticeProxies)
	}
	mainProxies := stringSliceField(groupMap["主力出口"]["proxies"])
	if !slices.Contains(mainProxies, "官网直连") || !slices.Contains(mainProxies, "AI (节点)") {
		t.Fatalf("main group lost sub-group ref or renamed proxy: %v", mainProxies)
	}

	// Verify DNS fake-ip-filter uses +. prefix for steamAccelDomains.
	dns := parsed["dns"].(map[string]any)
	fakeFilter := stringSliceField(dns["fake-ip-filter"])
	if !slices.Contains(fakeFilter, "+.steampowered.com") || !slices.Contains(fakeFilter, "+.api.steampowered.com") || slices.Contains(fakeFilter, "*.steampowered.com") {
		t.Fatalf("steamAccelDomains fake-ip-filter does not use +. prefix: %v", fakeFilter)
	}

	// 2. Full subscription mode preserves relative order of non-MATCH rules.
	fullRules := buildRulesForFullSubscription([]any{
		"DOMAIN,api.example.com,Proxy",
		"DOMAIN-SUFFIX,example.com,DIRECT",
		"DOMAIN,ads.example.com,REJECT",
		"MATCH,Proxy",
	}, "Proxy", nil, nil)
	iAPI := slices.Index(fullRules, "DOMAIN,api.example.com,Proxy")
	iDomain := slices.Index(fullRules, "DOMAIN-SUFFIX,example.com,DIRECT")
	iAds := slices.Index(fullRules, "DOMAIN,ads.example.com,REJECT")
	iFullMatch := slices.Index(fullRules, "MATCH,Proxy")
	if !(iAPI >= 0 && iAPI < iDomain && iDomain < iAds && iAds < iFullMatch) {
		t.Fatalf("buildRulesForFullSubscription scrambled relative order: api=%d domain=%d ads=%d match=%d", iAPI, iDomain, iAds, iFullMatch)
	}

	// 3. Hardcoded airport/personal node names removed.
	if IsBlockedSelectableNodeName("丛雨云 01") {
		t.Fatal("hardcoded airport name still blocked")
	}
	if IsBlockedSelectableNodeName("JP Unofficial 02") || IsBlockedSelectableNodeName("Automobile 01") {
		t.Fatal("word-boundary false positive in IsBlockedSelectableNodeName")
	}
}

func TestStrictRegionSelectionSkipsFailingCandidate(t *testing.T) {
	var regionCalls []string
	var mu sync.Mutex
	ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/proxies":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Groups": map[string]any{
					SelectorName: map[string]any{"type": "Selector", "now": "JP-Bad", "all": []string{"JP-Bad", "JP-Good"}},
				},
				"Delays": map[string]int{"JP-Bad": 20, "JP-Good": 35},
			})
			return true
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/region"):
			node := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/proxies/"), "/region")
			mu.Lock()
			regionCalls = append(regionCalls, node)
			mu.Unlock()
			if node == "JP-Bad" {
				w.WriteHeader(http.StatusBadGateway)
				return true
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"Region": "JP"})
			return true
		}
		return false
	})

	svc := cloudTestService(t, t.TempDir(), "")
	attachMockRunningCore(t, svc, ctrl, "https://sub.example.com")
	now := time.Now().UnixNano()
	svc.mihomo.cacheMu.Lock()
	svc.mihomo.delayCache["JP-Bad"] = nodeDelay{ms: 20, successes: 2, checkedAt: now}
	svc.mihomo.delayCache["JP-Good"] = nodeDelay{ms: 35, successes: 2, checkedAt: now}
	svc.mihomo.cacheMu.Unlock()

	chosen, notice, err := svc.mihomo.chooseAutomatic(context.Background(), NodeSelectionPolicy{PreferredRegion: "jp", RegionFallback: "strict"}, nil)
	if err != nil || chosen != "JP-Good" || notice != "" {
		t.Fatalf("strict mode failed to skip failing /region node: chosen=%q notice=%q err=%v calls=%v", chosen, notice, err, regionCalls)
	}
	if !slices.Equal(regionCalls, []string{"JP-Bad", "JP-Good"}) {
		t.Fatalf("unexpected /region probe order: %v", regionCalls)
	}
}

func TestCurrentSettingsOverlaysCloudAndRegionChangeReselects(t *testing.T) {
	var putTargets []string
	var mu sync.Mutex
	selectedDone := make(chan string, 4)
	ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/proxies/") {
			var body struct{ Name string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			putTargets = append(putTargets, body.Name)
			mu.Unlock()
			if body.Name == "HK-01" {
				select {
				case selectedDone <- body.Name:
				default:
				}
			}
			w.WriteHeader(http.StatusNoContent)
			return true
		}
		return false
	})

	var cfgVer atomic.Int32
	cfgVer.Store(1)
	cloudSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/activate":
			fmt.Fprintf(w, `{"userId":"u1","deviceId":"d1","name":"云用户","traffic":{"date":"%s"}}`, BeijingDateKey(time.Now()))
		case "/api/config":
			region := "jp"
			if cfgVer.Load() > 1 {
				region = "hk"
			}
			fmt.Fprintf(w, `{"config":{"version":%d,"enabled":true,"subscriptionUrl":"https://cloud.invalid/sub","preferredRegion":%q,"regionFallback":"global"}}`, cfgVer.Load(), region)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer cloudSrv.Close()

	svc := cloudTestService(t, t.TempDir(), cloudSrv.URL)
	callSnapshot(t, svc, "setCloudEnabled", "[true]")
	callSnapshot(t, svc, "registerTrafficIdentity", `[{"name":"云用户","passphrase":"secret"}]`)

	// Pure cloud user with empty local subscription must get cloud URL via CurrentSettings().
	cur, err := svc.CurrentSettings()
	if err != nil || !cur.HasActiveSource() || cur.SubscriptionURL != "https://cloud.invalid/sub" || cur.RemoteSubscriptionURL != "https://cloud.invalid/sub" {
		t.Fatalf("CurrentSettings did not overlay cloud config: %+v err=%v", cur, err)
	}

	// Simulate running core in auto strategy with fresh delay samples; changing preferredRegion triggers re-selection.
	attachMockRunningCore(t, svc, ctrl, "https://cloud.invalid/sub")
	now := time.Now().UnixNano()
	svc.mihomo.cacheMu.Lock()
	svc.mihomo.delayCache["JP-01"] = nodeDelay{ms: 20, successes: 2, checkedAt: now}
	svc.mihomo.delayCache["HK-01"] = nodeDelay{ms: 30, successes: 2, checkedAt: now}
	svc.mihomo.cacheMu.Unlock()

	cfgVer.Store(2)
	c := svc.cloud.Load()
	svc.opMu.Lock()
	change, err := c.remote.Sync(context.Background(), "")
	if err == nil {
		err = svc.acceptCloudLocked(context.Background(), c, c.active(), change, cloudScheduled)
	}
	svc.opMu.Unlock()
	if err != nil {
		t.Fatalf("acceptCloudLocked failed: %v", err)
	}
	select {
	case got := <-selectedDone:
		if got != "HK-01" {
			t.Fatalf("expected HK-01, got %q", got)
		}
	case <-time.After(3 * time.Second):
		mu.Lock()
		defer mu.Unlock()
		t.Fatalf("cloud preferredRegion change did not trigger auto re-selection, puts=%v", putTargets)
	}
}

func TestRemoteConfigUpdateDoesNotRetryOnHTTP400RequestIdEnvelope(t *testing.T) {
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posts.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"invalid ruleProfile","requestId":"req-server-123"}`)
	}))
	defer srv.Close()

	dir := t.TempDir()
	store := testAccount(t, dir)
	if _, err := store.ActivateIdentity(TrafficIdentity{UserID: "u1", DeviceID: "d1", Name: "tester"}, ActivationTotals{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	client := NewRemoteConfigClient(dir, srv.URL, "2.1.1", store, testCloudTransport(t))
	if err := client.commit(&remoteConfigCache{
		SchemaVersion: 1,
		Identity:      remoteConfigIdentity{UserID: "u1", DeviceID: "d1"},
		Config:        RemoteControlConfig{Version: 1, Enabled: true, CanEditManagedConfig: true},
	}); err != nil {
		t.Fatal(err)
	}

	rp := "ruleset"
	if _, err := client.UpdateUserConfig(context.Background(), nil, &rp, ""); err == nil {
		t.Fatal("expected HTTP 400 error")
	}
	if posts.Load() != 1 {
		t.Fatalf("UpdateUserConfig spuriously retried on 400 envelope requestId: posts=%d", posts.Load())
	}
}

type darwinTestPlatform struct{ PlatformAdapter }

func (darwinTestPlatform) PlatformName() string { return "darwin" }

func TestMacTUNGetsnapshotTryLockThrottleAndCancelNoLastError(t *testing.T) {
	var tunStatusCalls atomic.Int32
	ctrl := newMockController(t, nil)
	svc, err := NewService(Options{
		Platform:     darwinTestPlatform{testPlatform()},
		ResourcesDir: t.TempDir(),
		DataDir:      t.TempDir(),
		AppVersion:   "2.1.1",
		TunnelCall: func(ctx context.Context, op string, target TunnelTarget) error {
			if op == "status" {
				tunStatusCalls.Add(1)
				if ctx.Err() != nil {
					return ctx.Err()
				}
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	attachMockRunningCore(t, svc, ctrl, "https://sub.invalid")
	svc.stateMu.Lock()
	svc.tunnelActive = true
	svc.stateMu.Unlock()

	// 1. Holding opMu must not block getSnapshot (TryLock skips health check).
	svc.opMu.Lock()
	snapDone := make(chan error, 1)
	go func() {
		_, err := svc.Execute(context.Background(), "getSnapshot", nil)
		snapDone <- err
	}()
	select {
	case err := <-snapDone:
		if err != nil {
			svc.opMu.Unlock()
			t.Fatalf("getSnapshot failed while opMu held: %v", err)
		}
	case <-time.After(time.Second):
		svc.opMu.Unlock()
		t.Fatal("getSnapshot blocked waiting for opMu")
	}
	svc.opMu.Unlock()
	if tunStatusCalls.Load() != 0 {
		t.Fatalf("TunnelCall ran despite opMu held: %d", tunStatusCalls.Load())
	}

	// 2. Rapid repeated getSnapshot calls are throttled.
	callSnapshot(t, svc, "getSnapshot", "[]")
	callSnapshot(t, svc, "getSnapshot", "[]")
	callSnapshot(t, svc, "getSnapshot", "[]")
	if tunStatusCalls.Load() != 1 {
		t.Fatalf("expected 1 throttled tunnel status check, got %d", tunStatusCalls.Load())
	}

	// 3. Canceled checkNetworkHealthLocked must not record LastError or stop core.
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	svc.opMu.Lock()
	_ = svc.checkNetworkHealthLocked(cctx, false)
	svc.opMu.Unlock()
	svc.stateMu.Lock()
	lastErr := svc.lastError
	svc.stateMu.Unlock()
	if lastErr != "" || !svc.isRunning() {
		t.Fatalf("canceled health check wrote LastError=%q or stopped core running=%v", lastErr, svc.isRunning())
	}
}

type blockingRebindPlatform struct {
	PlatformAdapter
	rebindEntered  chan struct{}
	rebindCanceled chan struct{}
	watchEntered   chan struct{}
	watchCanceled  chan struct{}
}

func (p *blockingRebindPlatform) RebindSystemProxy(ctx context.Context, _ string, _ int) error {
	select {
	case p.rebindEntered <- struct{}{}:
	default:
	}
	<-ctx.Done()
	select {
	case p.rebindCanceled <- struct{}{}:
	default:
	}
	return ctx.Err()
}

func (p *blockingRebindPlatform) WatchNetwork(ctx context.Context, _ func(string)) error {
	select {
	case p.watchEntered <- struct{}{}:
	default:
	}
	<-ctx.Done()
	select {
	case p.watchCanceled <- struct{}{}:
	default:
	}
	return ctx.Err()
}

func TestCancelAllOpsInterruptsWatchStopAndRebindLocked(t *testing.T) {
	plat := &blockingRebindPlatform{
		PlatformAdapter: testPlatform(),
		rebindEntered:   make(chan struct{}, 1),
		rebindCanceled:  make(chan struct{}, 1),
		watchEntered:    make(chan struct{}, 1),
		watchCanceled:   make(chan struct{}, 1),
	}
	svc, err := NewService(Options{
		Platform:     plat,
		ResourcesDir: t.TempDir(),
		DataDir:      t.TempDir(),
		AppVersion:   "2.1.1",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	ctrl := newMockController(t, nil)
	attachMockRunningCore(t, svc, ctrl, "https://sub.invalid")

	svc.startNetworkWatch()
	select {
	case <-plat.watchEntered:
	case <-time.After(time.Second):
		t.Fatal("network watch did not start")
	}

	rebindDone := make(chan error, 1)
	go func() {
		svc.opMu.Lock()
		err := svc.rebindLocked(context.Background())
		svc.opMu.Unlock()
		rebindDone <- err
	}()
	select {
	case <-plat.rebindEntered:
	case <-time.After(time.Second):
		t.Fatal("rebindLocked did not enter RebindSystemProxy")
	}

	svc.cancelAllOps()

	for name, ch := range map[string]chan struct{}{"watch": plat.watchCanceled, "rebind": plat.rebindCanceled} {
		select {
		case <-ch:
		case <-time.After(time.Second):
			t.Fatalf("cancelAllOps did not interrupt %s", name)
		}
	}
	if err := <-rebindDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from rebindLocked, got %v", err)
	}
	svc.stateMu.Lock()
	lastErr := svc.lastError
	svc.stateMu.Unlock()
	if lastErr != "" {
		t.Fatalf("canceled rebindLocked recorded LastError: %q", lastErr)
	}
}

func TestTrafficTrackerStopCancelsInFlightSample(t *testing.T) {
	entered := make(chan struct{}, 1)
	aborted := make(chan struct{}, 1)
	ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case entered <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
			select {
			case aborted <- struct{}{}:
			default:
			}
		case <-time.After(5 * time.Second):
		}
	}))
	defer ctrl.Close()

	m := NewMihomoProcess(filepath.Join(t.TempDir(), "mihomo"), t.TempDir(), testPlatform(), nil, nil)
	m.mu.Lock()
	m.cmd = &exec.Cmd{}
	m.ports = RuntimePorts{ControllerPort: ctrl.Listener.Addr().(*net.TCPAddr).Port}
	m.mu.Unlock()
	tracker := NewTrafficTracker(func(int64, int64, string, int64, time.Time) {}, m, nil)
	tracker.Start()

	// Trigger an immediate sample via routeHint.
	m.routeHint <- struct{}{}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("in-flight sample did not start")
	}

	start := time.Now()
	tracker.Stop()
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("TrafficTracker.Stop blocked on in-flight sample for %v", elapsed)
	}
	select {
	case <-aborted:
	case <-time.After(time.Second):
		t.Fatal("in-flight sample HTTP request was not canceled by Stop")
	}
}

func TestAllowLanCustomPortRejectsLoopbackOccupancy(t *testing.T) {
	tcpBlocker, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer tcpBlocker.Close()
	tcpPort := tcpBlocker.Addr().(*net.TCPAddr).Port
	if err := checkMixedPortAvailable(tcpPort, true); err == nil {
		t.Fatalf("AllowLan port check missed occupied 127.0.0.1 TCP port %d", tcpPort)
	}

	udpBlocker, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer udpBlocker.Close()
	udpPort := udpBlocker.LocalAddr().(*net.UDPAddr).Port
	if err := checkMixedPortAvailable(udpPort, true); err == nil {
		t.Fatalf("AllowLan port check missed occupied 127.0.0.1 UDP port %d", udpPort)
	}

	if v6Blocker, err := net.ListenTCP("tcp6", &net.TCPAddr{IP: net.IPv6unspecified, Port: 0}); err == nil {
		defer v6Blocker.Close()
		v6Port := v6Blocker.Addr().(*net.TCPAddr).Port
		if err := checkMixedPortAvailable(v6Port, true); err == nil {
			t.Fatalf("AllowLan port check missed occupied [::] TCP port %d", v6Port)
		}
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

func withTestHomeDir(t *testing.T, home string) {
	t.Helper()
	_ = currentHomeRedactor() // ensure sync.Once has already executed
	cachedHomeMu.Lock()
	prev := cachedHomeRedactor
	cachedHomeRedactor = compileHomePathRedactor(home)
	cachedHomeMu.Unlock()
	t.Cleanup(func() {
		cachedHomeMu.Lock()
		cachedHomeRedactor = prev
		cachedHomeMu.Unlock()
	})
}

func TestDiagnosticsSpaceUsernameAndExportTargetIPRedaction(t *testing.T) {
	// 1. Spaced and Unicode home directories are hidden without eating trailing error text or breaking classification.
	cases := []struct {
		home     string
		input    string
		leaks    []string
		preserve string
		wantKind string
	}{
		{
			home:     "/Users/John Doe",
			input:    `open /Users/John Doe/Library/Application Support/YouYu/settings.json: permission denied`,
			leaks:    []string{"John", "Doe"},
			preserve: "permission denied",
			wantKind: "permission",
		},
		{
			home:     "/Users/Alice Smith",
			input:    `/Users/Alice Smith timeout`,
			leaks:    []string{"Alice", "Smith"},
			preserve: "timeout",
			wantKind: "network",
		},
		{
			home:     `C:\Users\John Doe`,
			input:    `C:\Users\John Doe\AppData\Local\YouYu permission denied`,
			leaks:    []string{"John", "Doe"},
			preserve: "permission denied",
			wantKind: "permission",
		},
		{
			home:     "/Users/张 三",
			input:    `open /Users/张 三/Library/YouYu/config.yaml: connection timed out`,
			leaks:    []string{"张", "三"},
			preserve: "timed out",
			wantKind: "network",
		},
	}
	for _, tc := range cases {
		t.Run(tc.home, func(t *testing.T) {
			withTestHomeDir(t, tc.home)
			out := RedactDiagnosticText(tc.input)
			for _, leak := range tc.leaks {
				if strings.Contains(out, leak) {
					t.Fatalf("username token %q leaked: in=%q out=%q", leak, tc.input, out)
				}
			}
			if !strings.Contains(out, tc.preserve) {
				t.Fatalf("redaction ate trailing error text %q: out=%q", tc.preserve, out)
			}
			if got := ClassifyDiagnosticIssue(out); got != tc.wantKind {
				t.Fatalf("ClassifyDiagnosticIssue(%q) = %q, want %q", out, got, tc.wantKind)
			}
		})
	}

	// Quoted paths with spaces are also redacted without matching currentHome, and unquoted unrelated errors keep classification.
	for _, s := range []string{`failed to open "/Users/John Mary Doe"`, `open "C:\Users\Alice Bob\AppData"`} {
		out := RedactDiagnosticText(s)
		if containsAny(out, "John", "Mary", "Doe", "Alice", "Bob") {
			t.Fatalf("quoted spaced username leaked: in=%q out=%q", s, out)
		}
	}
	unmatched := RedactDiagnosticText(`/Users/Other User timeout`)
	if !strings.Contains(unmatched, "timeout") || ClassifyDiagnosticIssue(unmatched) != "network" {
		t.Fatalf("unmatched path ate trailing error text: %q", unmatched)
	}

	// 2. Exported diagnostic report redacts dial targets, mixed-case (Match ...), and real public proxy IPs while keeping local info readable.
	withTestHomeDir(t, `C:\Users\John Doe`)
	buf := NewDiagnosticLogBuffer()
	buf.Append(`[mihomo] time="2026-12-22T01:02:03Z" level=warning msg="[TCP] dial 节点选择[JP-01] (Match DomainSuffix/secret.corp.example) 127.0.0.1:51234 --> api.secret-target.example:443 error: dial tcp 45.67.89.10:443: i/o timeout"`)
	buf.Append(`[mihomo] level=warning msg="[UDP] dial 节点选择[HK-02] 127.0.0.1:53000 --> [2606:4700:4700::1111]:443 error: write udp 192.168.1.5:55555->103.21.244.10:443: network is unreachable"`)
	buf.Append(`dial tcp: lookup private-relay.airport.example: no such host (fallback 203.0.113.55)`)

	exportedLogs, _, _ := buf.snapshot(10, true)
	report := BuildDiagnosticReport(DiagnosticReportInput{
		ExportedAt:      time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC),
		AppVersion:      "2.1.1",
		BuildChannel:    "standard",
		Status:          "running",
		Platform:        "darwin",
		Architecture:    "arm64",
		OSRelease:       "24.0.0",
		Ports:           RuntimePorts{MixedPort: 7890, ControllerPort: 9090, DNSPort: 1053},
		LastError:       "dial tcp 198.51.100.77:443: connection refused at C:\\Users\\John Doe\\AppData\\Local\\YouYu",
		Logs:            exportedLogs,
		LogCapacity:     200,
		DroppedLogCount: 0,
	})
	for _, secret := range []string{
		"api.secret-target.example",
		"secret.corp.example",
		"45.67.89.10",
		"2606:4700:4700::1111",
		"103.21.244.10",
		"private-relay.airport.example",
		"203.0.113.55",
		"198.51.100.77",
		"John",
		"Doe",
	} {
		if strings.Contains(report, secret) {
			t.Fatalf("exported diagnostics leaked %q:\n%s", secret, report)
		}
	}
	if !strings.Contains(report, "2026-12-22") || !strings.Contains(report, "版本: 2.1.1") || !strings.Contains(report, "mixed=7890") {
		t.Fatalf("exported diagnostics corrupted non-sensitive metadata:\n%s", report)
	}
}

func TestDelayOmitzeroContractPreserved(t *testing.T) {
	// Guardrail: zero delay must omit JSON field so untested/failed nodes never render as 0ms.
	bNode, _ := json.Marshal(ProxyNode{Name: "dead"})
	bHealth, _ := json.Marshal(CurrentNodeHealth{NodeName: "dead", DelayStatus: "failed"})
	bStrat, _ := json.Marshal(StrategyGroup{Key: "auto", Label: "自动", Target: "自动选择"})
	for name, raw := range map[string][]byte{"ProxyNode": bNode, "CurrentNodeHealth": bHealth, "StrategyGroup": bStrat} {
		if strings.Contains(string(raw), `"delay"`) {
			t.Fatalf("%s marshaled zero delay: %s", name, string(raw))
		}
	}
	// Avoid unused import warning if sha256 ever gets trimmed elsewhere.
	_ = sha256.Size
}

func TestFakeIPAndDNSPoisoningFallbackToProxyAndDowngradeShortCircuit(t *testing.T) {
	origAllow := allowLoopbackInTests
	origLookup := subscriptionLookupNetIP
	origEdge := ruleEdgeBaseURL
	origFallback := ruleFallbackBaseURL
	t.Cleanup(func() {
		allowLoopbackInTests = origAllow
		subscriptionLookupNetIP = origLookup
		ruleEdgeBaseURL = origEdge
		ruleFallbackBaseURL = origFallback
	})

	allowLoopbackInTests = false
	subscriptionLookupNetIP = func(_ context.Context, _, host string) ([]netip.Addr, error) {
		switch strings.ToLower(host) {
		case "sub.example.com", "dl.fishknowsss.com":
			return []netip.Addr{netip.MustParseAddr("198.18.0.42")}, nil
		case "poisoned.example.com":
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		default:
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		}
	}

	var proxyMu sync.Mutex
	proxyHosts := map[string]int{}
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyMu.Lock()
		proxyHosts[strings.ToLower(r.Host)]++
		proxyMu.Unlock()
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxySrv.Close()
	proxyCount := func(host string) int {
		proxyMu.Lock()
		defer proxyMu.Unlock()
		if host == "" {
			total := 0
			for _, n := range proxyHosts {
				total += n
			}
			return total
		}
		return proxyHosts[strings.ToLower(host)]
	}

	// 1. Literal private/Fake-IP or non-public hostnames must stay hard-blocked and NEVER touch fallbackProxy.
	for _, blocked := range []string{
		"https://127.0.0.1/sub",
		"https://198.18.0.42/sub",
		"https://10.0.0.1/sub",
		"https://router.local/sub",
	} {
		before := proxyCount("")
		if _, err := downloadSubscription(context.Background(), blocked, "", proxySrv.URL); !errors.Is(err, errBlockedSubscriptionAddress) {
			t.Fatalf("expected hard block for %s, got %v", blocked, err)
		}
		if proxyCount("") != before {
			t.Fatalf("hard-blocked target %s leaked to fallbackProxy", blocked)
		}
	}

	// 2. Public HTTPS domain whose local DNS resolves to Fake-IP or DNS-poisoned loopback:
	//    - Direct-only refuses connection and returns errBlockedSubscriptionAddress.
	//    - With fallbackProxy, direct refuses but falls back to proxy (bypassing Fake-IP/poisoning).
	for _, tc := range []struct{ url, host string }{
		{"https://sub.example.com/sub", "sub.example.com:443"},
		{"https://poisoned.example.com/sub", "poisoned.example.com:443"},
	} {
		if _, err := downloadSubscription(context.Background(), tc.url, "", ""); !errors.Is(err, errBlockedSubscriptionAddress) {
			t.Fatalf("direct-only %s expected errBlockedSubscriptionAddress, got %v", tc.url, err)
		}
		before := proxyCount(tc.host)
		_, _ = downloadSubscription(context.Background(), tc.url, "", proxySrv.URL)
		if proxyCount(tc.host) == before {
			t.Fatalf("public domain %s under Fake-IP/DNS poisoning did not fall back to proxy", tc.url)
		}
	}

	// 3. Ruleset edge prefetch (dl.fishknowsss.com) under Fake-IP falls back to proxyURL.
	beforeRuleset := proxyCount("dl.fishknowsss.com:443")
	ruleEdgeBaseURL = "https://dl.fishknowsss.com/rules"
	ruleFallbackBaseURL = "https://127.0.0.1:1/unused"
	m := &MihomoProcess{userDataDir: t.TempDir()}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := fetchRulesetMRS(ctx, ruleEdgeBaseURL+"/China.mrs", time.Second, "")
	if !errors.Is(err, errResolvedNonPublicAddress) {
		t.Fatalf("expected errResolvedNonPublicAddress on direct Fake-IP ruleset fetch, got %v", err)
	}
	_ = m.prefetchMissingRulesets(ctx, proxySrv.URL, true)
	if proxyCount("dl.fishknowsss.com:443") == beforeRuleset {
		t.Fatal("dl.fishknowsss.com ruleset prefetch under Fake-IP did not fall back to proxy")
	}

	// 4. HTTPS -> HTTP redirect downgrade must return errInvalidSubscriptionRedirect and short-circuit fallbackProxy.
	origReq, _ := http.NewRequest(http.MethodGet, "https://sub.example.com/start", nil)
	downgradeReq, _ := http.NewRequest(http.MethodGet, "http://sub.example.com/plain", nil)
	if err := subscriptionRedirect(downgradeReq, []*http.Request{origReq}); !errors.Is(err, errInvalidSubscriptionRedirect) {
		t.Fatalf("HTTPS->HTTP downgrade expected errInvalidSubscriptionRedirect, got %v", err)
	}
}

func TestStopLockedCancelsInFlightSampleAndTryCheckTunnelHealthIsCancelable(t *testing.T) {
	// 1. stopLocked cancels an in-flight TrafficTracker sample before running bounded Flush.
	entered := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)
	var blockFirst atomic.Bool
	ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if blockFirst.CompareAndSwap(false, true) {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-r.Context().Done()
			select {
			case canceled <- struct{}{}:
			default:
			}
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{}`)
	}))
	defer ctrl.Close()

	svc, err := NewService(Options{
		Platform:     testPlatform(),
		ResourcesDir: t.TempDir(),
		DataDir:      t.TempDir(),
		AppVersion:   "2.1.1",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	attachMockRunningCore(t, svc, ctrl, "https://sub.invalid")

	svc.tracker.Start()
	select {
	case svc.mihomo.routeHint <- struct{}{}:
	default:
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("background tracker sample did not start")
	}
	stopDone := make(chan error, 1)
	go func() {
		svc.opMu.Lock()
		err := svc.stopLocked(context.Background())
		svc.opMu.Unlock()
		stopDone <- err
	}()
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("stopLocked did not cancel in-flight tracker sample before Flush")
	}
	select {
	case <-stopDone:
	case <-time.After(3 * time.Second):
		t.Fatal("stopLocked stalled waiting for tracker Flush")
	}

	// 2. tryCheckTunnelHealth wraps withOperation so cancelAllOps interrupts a blocked TunnelCall.
	tunEntered := make(chan struct{}, 1)
	tunCanceled := make(chan struct{}, 1)
	svc2, err := NewService(Options{
		Platform:     darwinTestPlatform{testPlatform()},
		ResourcesDir: t.TempDir(),
		DataDir:      t.TempDir(),
		AppVersion:   "2.1.1",
		TunnelCall: func(ctx context.Context, op string, _ TunnelTarget) error {
			if op == "status" {
				select {
				case tunEntered <- struct{}{}:
				default:
				}
				<-ctx.Done()
				select {
				case tunCanceled <- struct{}{}:
				default:
				}
				return ctx.Err()
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc2.Close() })
	attachMockRunningCore(t, svc2, ctrl, "https://sub.invalid")
	svc2.stateMu.Lock()
	svc2.tunnelActive = true
	svc2.stateMu.Unlock()

	checkDone := make(chan struct{})
	go func() {
		defer close(checkDone)
		svc2.tryCheckTunnelHealth(context.Background())
	}()
	select {
	case <-tunEntered:
	case <-time.After(time.Second):
		t.Fatal("tryCheckTunnelHealth did not call TunnelCall(status)")
	}
	svc2.cancelAllOps()
	select {
	case <-tunCanceled:
	case <-time.After(time.Second):
		t.Fatal("cancelAllOps did not interrupt tryCheckTunnelHealth")
	}
	<-checkDone
}

func TestRuleProvidersUseDisambiguatedTargetAndSubRulesSanitized(t *testing.T) {
	// 1. In ruleset mode, if primary target collides with an injected built-in policy group,
	//    rule-providers must reference the disambiguated target name.
	yamlRuleset := `
proxies:
  - { name: "开发平台", type: ss, server: 1.2.3.4, port: 443, cipher: aes-128-gcm, password: p }
rules:
  - MATCH,开发平台
`
	parsed := parseSubscription([]byte(yamlRuleset))
	if parsed == nil {
		t.Fatal("parseSubscription returned nil for yamlRuleset")
	}
	out := buildSubscriptionMap(MihomoConfigInput{
		RuleProfile:     "ruleset",
		SubscriptionURL: "https://sub.example.com/s",
	}, parsed)
	if out == nil {
		t.Fatal("buildSubscriptionMap returned nil")
	}
	rps, _ := out["rule-providers"].(map[string]any)
	china, _ := rps["China"].(map[string]any)
	gotProxy, _ := china["proxy"].(string)
	if gotProxy != "开发平台 (节点)" {
		t.Fatalf("rule-providers proxy used pre-disambiguation target %q, want %q", gotProxy, "开发平台 (节点)")
	}

	// 2. In subscription mode, sub-rules referencing a stripped type:file rule-provider are cleaned.
	yamlSub := `
proxies:
  - { name: "JP-01", type: ss, server: 1.2.3.4, port: 443, cipher: aes-128-gcm, password: p }
proxy-groups:
  - { name: "节点选择", type: select, proxies: ["JP-01"] }
rule-providers:
  secret_file:
    type: file
    behavior: domain
    path: /etc/passwd
  ok_http:
    type: http
    behavior: domain
    url: https://rules.example.com/list.yaml
    path: ./list.yaml
sub-rules:
  nested:
    - RULE-SET,secret_file,节点选择
    - RULE-SET,ok_http,节点选择
    - DOMAIN-SUFFIX,example.com,DIRECT
rules:
  - SUB-RULE,(NETWORK,TCP),nested
  - MATCH,节点选择
`
	parsedSub := parseSubscription([]byte(yamlSub))
	if parsedSub == nil {
		t.Fatal("parseSubscription returned nil for yamlSub")
	}
	outSub := buildSubscriptionMap(MihomoConfigInput{
		RuleProfile:     "subscription",
		SubscriptionURL: "https://sub.example.com/s",
	}, parsedSub)
	subRules, _ := outSub["sub-rules"].(map[string]any)
	nested, _ := subRules["nested"].([]any)
	for _, item := range nested {
		if s, _ := item.(string); strings.Contains(s, "secret_file") {
			t.Fatalf("sub-rules retained dangling reference to stripped rule-provider: %v", nested)
		}
	}
	if len(nested) != 2 {
		t.Fatalf("expected 2 valid sub-rules retained, got %v", nested)
	}
}
