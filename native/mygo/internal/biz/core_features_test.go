package biz

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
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

func TestRulesetEdgeMirrorAndFallback(t *testing.T) {
	edgePayload := append([]byte{0x28, 0xb5, 0x2f, 0xfd}, []byte("edge-mrs-fixture-data")...)
	fallbackPayload := append([]byte{0x28, 0xb5, 0x2f, 0xfd}, []byte("fallback-mrs-fixture")...)
	proxyPayload := append([]byte{0x28, 0xb5, 0x2f, 0xfd}, []byte("via-proxy-mrs-fixture")...)

	var edgeCalls, fallbackCalls atomic.Int32
	edgeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		edgeCalls.Add(1)
		switch r.URL.Path {
		case "/OpenAI.mrs":
			w.WriteHeader(http.StatusBadGateway)
			_, _ = io.WriteString(w, "upstream error")
		case "/China.mrs":
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, "<html><body>blocked</body></html>")
		default:
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(edgePayload)
		}
	}))
	defer edgeSrv.Close()

	fallbackSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackCalls.Add(1)
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(fallbackPayload)
	}))
	defer fallbackSrv.Close()

	origEdge, origFallback := ruleEdgeBaseURL, ruleFallbackBaseURL
	ruleEdgeBaseURL = edgeSrv.URL
	ruleFallbackBaseURL = fallbackSrv.URL
	t.Cleanup(func() {
		ruleEdgeBaseURL = origEdge
		ruleFallbackBaseURL = origFallback
	})

	dir := t.TempDir()
	m := NewMihomoProcess(filepath.Join(dir, "mihomo"), dir, testPlatform(), nil, nil)
	fallback := m.prefetchMissingRulesets(context.Background(), "", true)
	if !fallback["OpenAI"] || !fallback["China"] || len(fallback) != 2 {
		t.Fatalf("unexpected fallback map: %+v", fallback)
	}
	if edgeCalls.Load() != int32(len(ruleSetDefs)) || fallbackCalls.Load() != 2 {
		t.Fatalf("edgeCalls=%d fallbackCalls=%d", edgeCalls.Load(), fallbackCalls.Load())
	}

	// Verify atomic writes on disk contain expected MRS payloads.
	openAIFile, err := os.ReadFile(filepath.Join(m.workDir(), "rulesets", "OpenAI.mrs"))
	if err != nil || !strings.Contains(string(openAIFile), "fallback-mrs-fixture") {
		t.Fatalf("OpenAI fallback MRS missing: %q err=%v", string(openAIFile), err)
	}
	googleFile, err := os.ReadFile(filepath.Join(m.workDir(), "rulesets", "Google.mrs"))
	if err != nil || !strings.Contains(string(googleFile), "edge-mrs-fixture") {
		t.Fatalf("Google edge MRS missing: %q err=%v", string(googleFile), err)
	}

	// Second prefetch with all files present must make zero HTTP requests.
	beforeEdge, beforeFallback := edgeCalls.Load(), fallbackCalls.Load()
	if again := m.prefetchMissingRulesets(context.Background(), "", true); len(again) != 0 {
		t.Fatalf("expected nil fallback when cached, got %+v", again)
	}
	if edgeCalls.Load() != beforeEdge || fallbackCalls.Load() != beforeFallback {
		t.Fatal("cached rulesets triggered redundant fetches")
	}

	// buildRuleProviders points OpenAI/China to fallback URL and others to edge URL with format=mrs.
	providers := buildRuleProviders(SelectorName, fallback, true)
	if len(providers) != 19 {
		t.Fatalf("expected 19 providers with adBlockEnabled=true, got %d", len(providers))
	}
	openAIProv := providers["OpenAI"].(map[string]any)
	if openAIProv["url"].(string) != fallbackSrv.URL+"/geosite/openai.mrs" || openAIProv["format"] != "mrs" || openAIProv["behavior"] != "domain" {
		t.Fatalf("OpenAI provider mismatch: %+v", openAIProv)
	}
	chinaIPProv := providers["China-IP"].(map[string]any)
	if chinaIPProv["url"].(string) != edgeSrv.URL+"/China-IP.mrs" || chinaIPProv["format"] != "mrs" || chinaIPProv["behavior"] != "ipcidr" {
		t.Fatalf("China-IP provider mismatch: %+v", chinaIPProv)
	}
	if got := providers["China"].(map[string]any)["url"].(string); got != fallbackSrv.URL+"/geosite/cn.mrs" {
		t.Fatalf("China provider URL = %q", got)
	}
	if got := providers["Google"].(map[string]any)["url"].(string); got != edgeSrv.URL+"/Google.mrs" {
		t.Fatalf("Google provider URL = %q", got)
	}
	noAdProviders := buildRuleProviders(SelectorName, fallback, false)
	if _, hasAd := noAdProviders["Advertising"]; hasAd || len(noAdProviders) != 18 {
		t.Fatalf("expected 18 providers without Advertising when adBlockEnabled=false, got %d", len(noAdProviders))
	}

	// Proxy fallback when both edge and direct fallback fail.
	var proxyHits atomic.Int32
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits.Add(1)
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(proxyPayload)
	}))
	defer proxySrv.Close()

	dead := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	deadURL := dead.URL
	dead.Close()

	ruleEdgeBaseURL = deadURL
	ruleFallbackBaseURL = "http://rules-fallback.invalid"
	_ = os.Remove(filepath.Join(m.workDir(), "rulesets", "GitHub.mrs"))
	viaProxy := m.prefetchMissingRulesets(context.Background(), proxySrv.URL, true)
	if !viaProxy["GitHub"] || proxyHits.Load() != 1 {
		t.Fatalf("proxy fallback failed: viaProxy=%+v proxyHits=%d", viaProxy, proxyHits.Load())
	}
}

func TestSettingsV6ToV7MigrationAndExtendedPreferences(t *testing.T) {
	dir := t.TempDir()
	saveFixture(t, dir, settingsFileName, map[string]any{
		"settingsVersion":                  6,
		"subscriptionUrl":                  "https://sub.example.com/v6",
		"controllerSecret":                 "0123456789abcdef0123456789abcdef",
		"mode":                             "rule",
		"strategy":                         "auto",
		"ruleProfile":                      "ruleset",
		"systemProxyEnabled":               true,
		"dnsEnhanced":                      true,
		"snifferEnabled":                   true,
		"tunEnabled":                       false,
		"strictRouteEnabled":               true,
		"allowLan":                         false,
		"subscriptionRefreshIntervalHours": 12,
	})

	store := NewSettingsStore(dir)
	st, err := store.Read()
	if err != nil {
		t.Fatal(err)
	}
	if st.SettingsVersion != 7 || st.SubscriptionURL != "https://sub.example.com/v6" || st.ActiveSubscriptionID != "default" {
		t.Fatalf("v6->v7 migration failed: %+v", st)
	}
	if len(st.Subscriptions) != 1 || st.Subscriptions[0].ID != "default" || st.Subscriptions[0].Name != "默认订阅" ||
		st.Subscriptions[0].Kind != "url" || st.Subscriptions[0].URL != "https://sub.example.com/v6" {
		t.Fatalf("unexpected migrated profiles: %+v", st.Subscriptions)
	}
	if !st.SystemProxyEnabled || !st.AdBlockEnabled || !st.CloseConnectionsOnNodeSwitch || st.CloseBehavior != "tray" || st.MenuBarDisplay != "icon" || st.ThemePreference != "system" || st.AutoConnectOnLaunch || st.CustomMixedPort != 0 {
		t.Fatalf("unexpected v7 defaults: %+v", st.FeatureSettings)
	}

	// Verify disabling systemProxyEnabled, adBlockEnabled, closeConnectionsOnNodeSwitch and enabling allowLan survive disk reload.
	sysProxy := false
	adBlock := false
	allowLan := true
	closeConn := false
	autoConn := true
	port := 17899
	closeBeh := "quit"
	menuBar := "speed"
	theme := "dark"
	if _, err := store.Update(AppSettingsInput{
		SystemProxyEnabled:           &sysProxy,
		AdBlockEnabled:               &adBlock,
		AllowLan:                     &allowLan,
		CustomMixedPort:              &port,
		CloseConnectionsOnNodeSwitch: &closeConn,
		AutoConnectOnLaunch:          &autoConn,
		CloseBehavior:                &closeBeh,
		MenuBarDisplay:               &menuBar,
		ThemePreference:              &theme,
	}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := NewSettingsStore(dir).Read()
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.SystemProxyEnabled || reloaded.AdBlockEnabled || !reloaded.AllowLan || reloaded.CustomMixedPort != 17899 || reloaded.CloseConnectionsOnNodeSwitch || !reloaded.AutoConnectOnLaunch ||
		reloaded.CloseBehavior != "quit" || reloaded.MenuBarDisplay != "speed" || reloaded.ThemePreference != "dark" ||
		!reloaded.DNSEnhanced || !reloaded.SnifferEnabled || !reloaded.StrictRouteEnabled {
		t.Fatalf("extended preferences lost after reload: %+v", reloaded.FeatureSettings)
	}
}

func TestMultiSubscriptionCRUDAndManualNodeLinks(t *testing.T) {
	// 1. Validate single-node URI normalization & rejection.
	rawLinks := strings.Join([]string{
		"# comment line",
		"ss://YWVzLTI1Ni1nY206cGFzcw@1.2.3.4:8388#HK-01",
		"ssr://MTIuMy40LjU6NDQzOm9yaWdpbg==",
		"vmess://eyJ2IjoiMiIsInBzIjoiSlAiLCJhZGQiOiIxLjIuMy40IiwicG9ydCI6IjQ0MyJ9",
		"vless://11111111-1111-1111-1111-111111111111@example.com:443?security=tls#日本 01",
		"trojan://pass@example.com:443#SG-01",
		"hysteria2://pass@example.com:443#US-01",
		"hy2://pass@example.com:443#US-02",
		"tuic://uuid:pass@example.com:443#KR-01",
		"socks5://127.0.0.1:1080#S5",
		"socks5h://127.0.0.1:1080#S5H",
		"wireguard://priv@example.com:51820#WG",
		"anytls://pass@example.com:443#ATLS",
	}, "\n")
	norm, count, err := NormalizeNodeLinks(rawLinks)
	if err != nil || count != 12 || strings.Contains(norm, "# comment line") {
		t.Fatalf("NormalizeNodeLinks valid input failed: count=%d err=%v", count, err)
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(rawLinks))
	if _, b64Count, err := NormalizeNodeLinks(encoded); err != nil || b64Count != 12 {
		t.Fatalf("NormalizeNodeLinks base64 failed: count=%d err=%v", b64Count, err)
	}
	for _, bad := range []string{"", "   \n# only comment", "https://example.com/sub", "http://127.0.0.1:8080", "ss://bad host name", "javascript://alert(1)"} {
		if _, _, err := NormalizeNodeLinks(bad); err == nil {
			t.Errorf("NormalizeNodeLinks unexpectedly accepted %q", bad)
		}
	}

	// 2. Service-level multi-subscription CRUD & manual prepareConfiguration.
	dir := t.TempDir()
	svc := cloudTestService(t, dir, "")
	binary := []byte("fixture-binary")
	if err := os.WriteFile(svc.mihomo.binaryPath, binary, 0600); err != nil {
		t.Fatal(err)
	}
	svc.mihomo.expectedHash = fmt.Sprintf("%x", sha256.Sum256(binary))

	snap := callSnapshot(t, svc, "saveSubscriptionProfile", `[{"name":"主订阅","kind":"url","url":"https://a.invalid/sub","activate":true}]`)
	if len(snap.Subscriptions) != 1 || snap.ActiveSubscriptionID != snap.Subscriptions[0].ID || snap.SubscriptionURL != "https://a.invalid/sub" {
		t.Fatalf("unexpected url profile snapshot: %+v", snap.Subscriptions)
	}
	urlID := snap.Subscriptions[0].ID

	snap = callSnapshot(t, svc, "saveSubscriptionProfile", `[{"name":"自建节点","kind":"manual","nodeLinks":"vless://11111111-1111-1111-1111-111111111111@1.2.3.4:443#JP\ntrojan://secret@1.2.3.4:443#SG","activate":true}]`)
	if len(snap.Subscriptions) != 2 || snap.SubscriptionURL != "" || snap.ActiveSubscriptionID == urlID {
		t.Fatalf("manual profile activation failed: active=%s url=%q subs=%+v", snap.ActiveSubscriptionID, snap.SubscriptionURL, snap.Subscriptions)
	}
	manualID := snap.ActiveSubscriptionID
	if snap.Subscriptions[1].NodeCount != 2 {
		t.Fatalf("expected manual nodeCount=2, got %d", snap.Subscriptions[1].NodeCount)
	}

	// Verify prepareConfiguration loads manual links as local file provider with zero HTTP requests.
	st, err := svc.CurrentSettings()
	if err != nil {
		t.Fatal(err)
	}
	ports, err := AllocateDistinctRuntimePorts()
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := svc.mihomo.prepareConfiguration(context.Background(), st, nil, ports, startupSubscription, nil, nil)
	if err != nil {
		t.Fatalf("prepareConfiguration(manual) failed: %v", err)
	}
	var cfg map[string]any
	if err := yaml.Unmarshal(candidate.config, &cfg); err != nil {
		t.Fatal(err)
	}
	airport := cfg["proxy-providers"].(map[string]any)["airport"].(map[string]any)
	if airport["type"] != "file" || !strings.HasPrefix(airport["path"].(string), "./provider-") {
		t.Fatalf("manual profile did not render file provider: %+v", airport)
	}
	providerDiskPath := filepath.Join(svc.mihomo.workDir(), strings.TrimPrefix(airport["path"].(string), "./"))
	if data, err := os.ReadFile(providerDiskPath); err != nil || !strings.Contains(string(data), "trojan://secret@1.2.3.4:443#SG") {
		t.Fatalf("manual provider file missing or corrupt: %v", err)
	}

	// Switch back to URL profile and delete manual profile.
	snap = callSnapshot(t, svc, "selectSubscriptionProfile", fmt.Sprintf(`[%q]`, urlID))
	if snap.ActiveSubscriptionID != urlID || snap.SubscriptionURL != "https://a.invalid/sub" {
		t.Fatalf("selectSubscriptionProfile failed: active=%s url=%q", snap.ActiveSubscriptionID, snap.SubscriptionURL)
	}
	snap = callSnapshot(t, svc, "deleteSubscriptionProfile", fmt.Sprintf(`[%q]`, manualID))
	if len(snap.Subscriptions) != 1 || snap.ActiveSubscriptionID != urlID {
		t.Fatalf("deleteSubscriptionProfile non-active failed: %+v", snap.Subscriptions)
	}
	snap = callSnapshot(t, svc, "deleteSubscriptionProfile", fmt.Sprintf(`[%q]`, urlID))
	if len(snap.Subscriptions) != 0 || snap.ActiveSubscriptionID != "" || snap.SubscriptionURL != "" {
		t.Fatalf("deleteSubscriptionProfile last failed: %+v", snap.Subscriptions)
	}
}

func TestParseSubscriptionUserinfoAndPersistence(t *testing.T) {
	u1 := parseSubscriptionUserinfo("upload=0; download=2048; total=1048576; expire=1799999999")
	if u1 == nil || u1.Upload == nil || *u1.Upload != 0 || u1.Download == nil || *u1.Download != 2048 ||
		u1.Total == nil || *u1.Total != 1048576 || u1.Expire == nil || *u1.Expire != 1799999999 {
		t.Fatalf("unexpected u1: %+v", u1)
	}
	u2 := parseSubscriptionUserinfo("UPLOAD=1.5e9; Download=2.5e10; Total=1e11; Expire=1800000000.4")
	if u2 == nil || *u2.Upload != 1500000000 || *u2.Download != 25000000000 || *u2.Total != 100000000000 || *u2.Expire != 1800000000 {
		t.Fatalf("unexpected scientific/float u2: %+v", u2)
	}
	u3 := parseSubscriptionUserinfo("download=500; invalid=foo; upload=-5")
	if u3 == nil || u3.Upload != nil || u3.Total != nil || u3.Expire != nil || u3.Download == nil || *u3.Download != 500 {
		t.Fatalf("unexpected partial u3: %+v", u3)
	}
	if parseSubscriptionUserinfo("invalid-header") != nil || parseSubscriptionUserinfo("") != nil {
		t.Fatal("invalid userinfo header returned non-nil")
	}

	// Verify HTTP header parsing in downloadSubscription and persistence via recordAcceptedSubscriptionMetadata.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Subscription-Userinfo", "upload=100; download=200; total=1000; expire=1900000000")
		w.Header().Set("ETag", `"u1"`)
		_, _ = io.WriteString(w, "proxies:\n  - {name: JP-1, type: direct}\n  - {name: SG-1, type: direct}\n")
	}))
	defer srv.Close()

	resp, err := downloadSubscription(context.Background(), srv.URL, "", "")
	if err != nil || resp.userinfo == nil || *resp.userinfo.Total != 1000 {
		t.Fatalf("downloadSubscription userinfo failed: resp=%+v err=%v", resp, err)
	}

	svc := cloudTestService(t, t.TempDir(), "")
	subURL := srv.URL + "/sub"
	callSnapshot(t, svc, "saveSettings", fmt.Sprintf(`[{"subscriptionUrl":%q},"advanced-save"]`, subURL))
	svc.mihomo.mu.Lock()
	svc.mihomo.lastAcceptedMeta = &subscriptionAcceptedMeta{
		sourceKey: subURL,
		userinfo:  resp.userinfo,
		nodeCount: 2,
		fetched:   true,
		at:        time.Now(),
	}
	svc.mihomo.mu.Unlock()
	st, _ := svc.CurrentSettings()
	svc.recordAcceptedSubscriptionMetadata(st)

	snap := callSnapshot(t, svc, "getSnapshot", "[]")
	if snap.SubscriptionUserinfo == nil || *snap.SubscriptionUserinfo.Download != 200 || *snap.SubscriptionUserinfo.Total != 1000 {
		t.Fatalf("snapshot missing persisted userinfo: %+v", snap.SubscriptionUserinfo)
	}
	if len(snap.Subscriptions) != 1 || snap.Subscriptions[0].NodeCount != 2 || snap.Subscriptions[0].UpdatedAt == "" {
		t.Fatalf("profile metadata not persisted: %+v", snap.Subscriptions)
	}

	// Cloud-managed subscription persists userinfo in subscription-userinfo.json without polluting local settings.json.
	remoteURL := "https://cloud.invalid/managed"
	svc.mihomo.mu.Lock()
	svc.mihomo.lastAcceptedMeta = &subscriptionAcceptedMeta{
		sourceKey: remoteURL,
		userinfo:  u1,
		fetched:   true,
		at:        time.Now(),
	}
	svc.mihomo.mu.Unlock()
	cloudEffective := st
	cloudEffective.RemoteSubscriptionURL = remoteURL
	svc.recordAcceptedSubscriptionMetadata(cloudEffective)
	cachedRemote := svc.userinfoCache.Get(remoteURL)
	if cachedRemote == nil || cachedRemote.Total == nil || *cachedRemote.Total != 1048576 {
		t.Fatalf("cloud userinfo not recorded in cache: %+v", cachedRemote)
	}
	reloadedRemote := newSubscriptionUserinfoStore(svc.opts.DataDir).Get(remoteURL)
	if reloadedRemote == nil || reloadedRemote.Total == nil || *reloadedRemote.Total != 1048576 {
		t.Fatalf("cloud userinfo not persisted on disk: %+v", reloadedRemote)
	}
	localAfter, _ := NewSettingsStore(svc.opts.DataDir).Read()
	if localAfter.Subscriptions[0].URL != subURL || *localAfter.Subscriptions[0].Userinfo.Total != 1000 {
		t.Fatal("cloud userinfo overwrote local profile")
	}
}

func TestReadConnectionsCloseGroupConnectionsAndSwitchPolicy(t *testing.T) {
	var mu sync.Mutex
	var closedIDs []string
	var flushedDNS int

	controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/connections":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"uploadTotal":   1234,
				"downloadTotal": 5678,
				"connections": []any{
					map[string]any{
						"id":          "conn-ai-ws",
						"upload":      100,
						"download":    900,
						"start":       "2026-12-21T10:00:00Z",
						"chains":      []string{"JP 01", "自动选择", "节点选择", "AI"},
						"rule":        "RuleSet",
						"rulePayload": "OpenAI",
						"metadata": map[string]any{
							"network":         "tcp",
							"type":            "HTTP Connect",
							"sourceIP":        "127.0.0.1",
							"destinationIP":   "104.18.1.1",
							"destinationPort": "443",
							"host":            "api.openai.com",
							"process":         "Claude",
						},
					},
					map[string]any{
						"id":          "conn-direct-cn",
						"upload":      50,
						"download":    50,
						"start":       "2026-12-21T10:00:01Z",
						"chains":      []string{"DIRECT"},
						"rule":        "RuleSet",
						"rulePayload": "China",
						"metadata": map[string]any{
							"network":         "tcp",
							"destinationPort": "443",
							"host":            "www.baidu.com",
						},
					},
					map[string]any{
						"id":          "conn-direct-apple",
						"upload":      20,
						"download":    30,
						"start":       "2026-12-21T10:00:02Z",
						"chains":      []string{"DIRECT", "苹果服务"},
						"rule":        "RuleSet",
						"rulePayload": "Apple",
						"metadata": map[string]any{
							"network":         "tcp",
							"destinationPort": "443",
							"host":            "apple.com",
						},
					},
					map[string]any{
						"id":       "conn-other-group",
						"upload":   10,
						"download": 10,
						"start":    "2026-12-21T10:00:03Z",
						"chains":   []string{"SG 02", "自定义出口"},
						"rule":     "MATCH",
						"metadata": map[string]any{
							"network":         "udp",
							"destinationIP":   "8.8.8.8",
							"destinationPort": "53",
						},
					},
				},
			})
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/connections/"):
			mu.Lock()
			closedIDs = append(closedIDs, strings.TrimPrefix(r.URL.Path, "/connections/"))
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/cache/dns/flush":
			mu.Lock()
			flushedDNS++
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/proxies":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Groups": map[string]any{
					"节点选择": map[string]any{"type": "Selector", "now": "JP 01", "all": []string{"JP 01", "SG 02"}},
				},
				"Delays": map[string]int{"JP 01": 30, "SG 02": 50},
			})
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/proxies/"):
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/connections/summary":
			_ = json.NewEncoder(w).Encode(map[string]any{"uploadTotal": 1234, "downloadTotal": 5678, "activeConnections": 4})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer controller.Close()

	svc := cloudTestService(t, t.TempDir(), "")
	callSnapshot(t, svc, "saveSettings", `[{"subscriptionUrl":"https://mock.invalid/sub"},"advanced-save"]`)
	// Stopped service returns empty snapshot without error.
	emptyRaw, err := svc.Dispatch(context.Background(), "getConnections", []byte("[]"))
	if err != nil {
		t.Fatal(err)
	}
	var emptySnap ConnectionsSnapshot
	if err := json.Unmarshal(emptyRaw, &emptySnap); err != nil || emptySnap.Connections == nil || len(emptySnap.Connections) != 0 {
		t.Fatalf("stopped getConnections = %s err=%v", string(emptyRaw), err)
	}

	// Simulate running core bound to mock controller.
	svc.mihomo.mu.Lock()
	svc.mihomo.cmd = &exec.Cmd{}
	svc.mihomo.ports = RuntimePorts{
		ControllerPort: controller.Listener.Addr().(*net.TCPAddr).Port,
		MixedPort:      17890,
		DNSPort:        11053,
	}
	svc.mihomo.mu.Unlock()
	t.Cleanup(func() {
		svc.mihomo.mu.Lock()
		svc.mihomo.cmd = nil
		svc.mihomo.ports = RuntimePorts{}
		svc.mihomo.mu.Unlock()
	})
	svc.stateMu.Lock()
	svc.status = "running"
	svc.stateMu.Unlock()

	raw, err := svc.Dispatch(context.Background(), "getConnections", []byte("[]"))
	if err != nil {
		t.Fatal(err)
	}
	var conns ConnectionsSnapshot
	if err := json.Unmarshal(raw, &conns); err != nil || len(conns.Connections) != 4 || conns.DownloadTotal != 5678 {
		t.Fatalf("unexpected connections snapshot: %+v err=%v", conns, err)
	}
	if conns.Connections[0].Host != "api.openai.com" || conns.Connections[0].Process != "Claude" || conns.Connections[0].RulePayload != "OpenAI" {
		t.Fatalf("connection metadata mismatch: %+v", conns.Connections[0])
	}
	if conns.Connections[3].Host != "8.8.8.8" || conns.Connections[3].Network != "udp" {
		t.Fatalf("IP fallback host mismatch: %+v", conns.Connections[3])
	}

	// CloseGroupConnections targets only non-DIRECT connections matching target group/node.
	if err := svc.mihomo.CloseGroupConnections(context.Background(), SelectorName, "JP 01"); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	gotClosed := slices.Clone(closedIDs)
	closedIDs = nil
	mu.Unlock()
	if !slices.Equal(gotClosed, []string{"conn-ai-ws"}) {
		t.Fatalf("CloseGroupConnections closed %v, want only [conn-ai-ws]", gotClosed)
	}

	// closeConnection RPC closes single connection by ID and rejects invalid IDs.
	okRaw, err := svc.Dispatch(context.Background(), "closeConnection", []byte(`["conn-other-group"]`))
	if err != nil || string(okRaw) != "true" {
		t.Fatalf("closeConnection failed: raw=%s err=%v", string(okRaw), err)
	}
	if _, err := svc.Dispatch(context.Background(), "closeConnection", []byte(`["../all"]`)); err == nil {
		t.Fatal("expected invalid connection id to be rejected")
	}

	// Verify closeConnectionsOnNodeSwitch=false skips closing connections on strategy switch.
	mu.Lock()
	closedIDs = nil
	flushedDNS = 0
	mu.Unlock()
	callSnapshot(t, svc, "saveSettings", `[{"closeConnectionsOnNodeSwitch":false,"strategy":"direct"},"advanced-save"]`)
	mu.Lock()
	if len(closedIDs) != 0 || flushedDNS != 0 {
		mu.Unlock()
		t.Fatalf("expected no connection close when CloseConnectionsOnNodeSwitch=false, got closed=%v dns=%d", closedIDs, flushedDNS)
	}
	mu.Unlock()

	// Re-enabling closeConnectionsOnNodeSwitch closes proxied connections on strategy switch.
	callSnapshot(t, svc, "saveSettings", `[{"closeConnectionsOnNodeSwitch":true,"strategy":"auto"},"advanced-save"]`)
	mu.Lock()
	gotClosed = slices.Clone(closedIDs)
	gotFlushed := flushedDNS
	mu.Unlock()
	if !slices.Equal(gotClosed, []string{"conn-ai-ws"}) || gotFlushed != 1 {
		t.Fatalf("expected targeted close + DNS flush on strategy switch, got closed=%v dns=%d", gotClosed, gotFlushed)
	}
}

func TestFavoriteNodesOpenAtLoginAndSettingsCallbacks(t *testing.T) {
	var loginEnabled atomic.Bool
	var callbackCalls atomic.Int32
	var lastTheme atomic.Value

	controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/proxies":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Groups": map[string]any{
					"节点选择": map[string]any{"type": "Selector", "now": "JP 01", "all": []string{"JP 01", "SG 02"}},
				},
				"Delays": map[string]int{"JP 01": 40, "SG 02": 60},
			})
		case "/connections/summary":
			_ = json.NewEncoder(w).Encode(map[string]any{"uploadTotal": 0, "downloadTotal": 0})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer controller.Close()

	svc, err := NewService(Options{
		Platform:     testPlatform(),
		ResourcesDir: t.TempDir(),
		DataDir:      t.TempDir(),
		AppVersion:   "2.0.5",
		GetOpenAtLogin: func() bool {
			return loginEnabled.Load()
		},
		SetOpenAtLogin: func(v bool) error {
			loginEnabled.Store(v)
			return nil
		},
		OnSettingsChanged: func(st AppSettings) {
			callbackCalls.Add(1)
			lastTheme.Store(st.ThemePreference)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		svc.mihomo.mu.Lock()
		svc.mihomo.cmd = nil
		svc.mihomo.ports = RuntimePorts{}
		svc.mihomo.mu.Unlock()
		_ = svc.Close()
	})
	callSnapshot(t, svc, "saveSettings", `[{"subscriptionUrl":"https://mock.invalid/sub"},"advanced-save"]`)

	svc.mihomo.mu.Lock()
	svc.mihomo.cmd = &exec.Cmd{}
	svc.mihomo.ports = RuntimePorts{
		ControllerPort: controller.Listener.Addr().(*net.TCPAddr).Port,
		MixedPort:      17891,
		DNSPort:        11054,
	}
	svc.mihomo.mu.Unlock()
	svc.stateMu.Lock()
	svc.status = "running"
	svc.stateMu.Unlock()

	snap0 := callSnapshot(t, svc, "getSnapshot", "[]")
	if snap0.OpenAtLogin == nil || *snap0.OpenAtLogin {
		t.Fatalf("expected OpenAtLogin=false initially, got %v", snap0.OpenAtLogin)
	}
	if len(snap0.FavoriteNodes) != 0 {
		t.Fatalf("expected empty FavoriteNodes, got %v", snap0.FavoriteNodes)
	}

	snap1 := callSnapshot(t, svc, "toggleFavoriteNode", `["SG 02"]`)
	if !slices.Equal(snap1.FavoriteNodes, []string{"SG 02"}) || snap1.NodesRevision == snap0.NodesRevision {
		t.Fatalf("favorite node not persisted or revision unchanged: fav=%v rev0=%d rev1=%d", snap1.FavoriteNodes, snap0.NodesRevision, snap1.NodesRevision)
	}
	foundFav := false
	for _, n := range snap1.Nodes {
		if n.Name == "SG 02" && n.Favorite {
			foundFav = true
		}
		if n.Name == "JP 01" && n.Favorite {
			t.Fatal("non-favorite node marked favorite")
		}
	}
	if !foundFav {
		t.Fatalf("favorite flag missing on node list: %+v", snap1.Nodes)
	}

	// Toggle off.
	snap2 := callSnapshot(t, svc, "toggleFavoriteNode", `["SG 02"]`)
	if len(snap2.FavoriteNodes) != 0 {
		t.Fatalf("favorite toggle-off failed: %v", snap2.FavoriteNodes)
	}

	// Open at login RPC.
	snapLogin := callSnapshot(t, svc, "setOpenAtLogin", `[true]`)
	if snapLogin.OpenAtLogin == nil || !*snapLogin.OpenAtLogin || !loginEnabled.Load() {
		t.Fatalf("setOpenAtLogin failed: snap=%v state=%v", snapLogin.OpenAtLogin, loginEnabled.Load())
	}

	// CurrentSettings & OnSettingsChanged callback.
	callSnapshot(t, svc, "saveSettings", `[{"themePreference":"light"},"advanced-save"]`)
	cur, err := svc.CurrentSettings()
	if err != nil || cur.ThemePreference != "light" || callbackCalls.Load() == 0 || lastTheme.Load() != "light" {
		t.Fatalf("CurrentSettings or OnSettingsChanged mismatch: cur=%+v calls=%d lastTheme=%v", cur, callbackCalls.Load(), lastTheme.Load())
	}
}

func TestCustomMixedPortConflictAndAllowLanConfig(t *testing.T) {
	// Occupy a loopback TCP port and verify port conflict rejection.
	blocker, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()
	busyPort := blocker.Addr().(*net.TCPAddr).Port

	if err := checkMixedPortAvailable(busyPort, false); err == nil || !strings.Contains(err.Error(), "已被占用") {
		t.Fatalf("expected conflict error for busy port %d, got %v", busyPort, err)
	}
	if _, err := AllocateRuntimePorts(busyPort, false); err == nil || !strings.Contains(err.Error(), "已被占用") {
		t.Fatalf("AllocateRuntimePorts accepted busy port %d: %v", busyPort, err)
	}

	svc := cloudTestService(t, t.TempDir(), "")
	if _, err := svc.Dispatch(context.Background(), "saveSettings", []byte(fmt.Sprintf(`[{"customMixedPort":%d},"advanced-save"]`, busyPort))); err == nil || !strings.Contains(err.Error(), "已被占用") {
		t.Fatalf("saveSettings accepted busy customMixedPort %d: %v", busyPort, err)
	}
	if st, _ := svc.CurrentSettings(); st.CustomMixedPort != 0 {
		t.Fatalf("failed port save mutated settings: %d", st.CustomMixedPort)
	}

	// Free port allocation yields exact mixed port and distinct controller/DNS ports.
	probe, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	freePort := probe.Addr().(*net.TCPAddr).Port
	_ = probe.Close()

	ports, err := AllocateRuntimePorts(freePort, false)
	if err != nil {
		t.Fatalf("AllocateRuntimePorts(freePort=%d) failed: %v", freePort, err)
	}
	if ports.MixedPort != freePort || ports.ControllerPort == freePort || ports.DNSPort == freePort || ports.ControllerPort == ports.DNSPort {
		t.Fatalf("invalid allocated ports: %+v", ports)
	}

	// AllowLan config rendering.
	sub := "proxies:\n  - { name: \"JP 01\", type: direct }\n"
	lanYAML, err := BuildMihomoConfig(MihomoConfigInput{
		SubscriptionURL:        "https://example.com/sub",
		Secret:                 "secret-0123456789abcdef",
		Mode:                   "rule",
		RuleProfile:            "subscription",
		AllowLan:               true,
		SubscriptionConfigText: sub,
		Ports:                  RuntimePorts{MixedPort: 18890, ControllerPort: 19090, DNSPort: 11053},
	})
	if err != nil {
		t.Fatal(err)
	}
	var parsedLAN map[string]any
	if err := yaml.Unmarshal([]byte(lanYAML), &parsedLAN); err != nil {
		t.Fatal(err)
	}
	if parsedLAN["allow-lan"] != true || parsedLAN["bind-address"] != "*" || parsedLAN["mixed-port"] != 18890 {
		t.Fatalf("unexpected AllowLan=true config: allow-lan=%v bind-address=%v mixed-port=%v", parsedLAN["allow-lan"], parsedLAN["bind-address"], parsedLAN["mixed-port"])
	}

	localYAML, err := BuildMihomoConfig(MihomoConfigInput{
		SubscriptionURL:        "https://example.com/sub",
		Secret:                 "secret-0123456789abcdef",
		Mode:                   "rule",
		RuleProfile:            "subscription",
		AllowLan:               false,
		SubscriptionConfigText: sub,
		Ports:                  RuntimePorts{MixedPort: 18890, ControllerPort: 19090, DNSPort: 11053},
	})
	if err != nil {
		t.Fatal(err)
	}
	var parsedLocal map[string]any
	if err := yaml.Unmarshal([]byte(localYAML), &parsedLocal); err != nil {
		t.Fatal(err)
	}
	if parsedLocal["allow-lan"] != false {
		t.Fatalf("expected allow-lan=false, got %v", parsedLocal["allow-lan"])
	}
	if _, hasBind := parsedLocal["bind-address"]; hasBind {
		t.Fatalf("allow-lan=false should not set bind-address: %v", parsedLocal["bind-address"])
	}

	// Verify listLANIPv4Addresses filters loopback and fake-ip addresses.
	for _, addr := range listLANIPv4Addresses() {
		ip := net.ParseIP(addr).To4()
		if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || (ip[0] == 198 && (ip[1] == 18 || ip[1] == 19)) {
			t.Fatalf("invalid LAN address returned: %q", addr)
		}
	}
}

func TestLiveAllowLanCustomPortAndManualProfile(t *testing.T) {
	t.Parallel()
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Subscription-Userinfo", "upload=111; download=222; total=999999; expire=1999999999")
		fmt.Fprint(w, "proxies:\n  - {name: local-a, type: direct}\n  - {name: local-b, type: direct}\nproxy-groups:\n  - {name: 节点选择, type: select, proxies: [local-a, local-b]}\nrules: [\"MATCH,节点选择\"]\n")
	}))
	t.Cleanup(sub.Close)

	s, p := realCore(t, sub.URL)
	pickFreePort := func() int {
		l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
		if err != nil {
			t.Fatal(err)
		}
		port := l.Addr().(*net.TCPAddr).Port
		_ = l.Close()
		return port
	}
	portA := pickFreePort()
	portB := pickFreePort()
	for portB == portA {
		portB = pickFreePort()
	}

	callSnapshot(t, s, "saveSettings", fmt.Sprintf(`[{"subscriptionUrl":%q,"ruleProfile":"subscription","allowLan":true,"customMixedPort":%d},"advanced-save"]`, sub.URL+"/sub", portA))
	started := callSnapshot(t, s, "start", "[]")
	if started.Status != "running" || started.Network.MixedPort != portA || !started.Features.AllowLan {
		t.Fatalf("live start with AllowLan+CustomPort failed: status=%s port=%d allowLan=%v", started.Status, started.Network.MixedPort, started.Features.AllowLan)
	}
	if started.SubscriptionUserinfo == nil || *started.SubscriptionUserinfo.Total != 999999 {
		t.Fatalf("live userinfo not captured: %+v", started.SubscriptionUserinfo)
	}

	// Toggle allowLan while running (hot reload in place, same mixed port).
	reloaded := callSnapshot(t, s, "saveSettings", `[{"allowLan":false},"advanced-save"]`)
	if reloaded.Status != "running" || reloaded.Features.AllowLan || reloaded.Network.MixedPort != portA {
		t.Fatalf("live allowLan reload failed: allowLan=%v port=%d", reloaded.Features.AllowLan, reloaded.Network.MixedPort)
	}

	// Change customMixedPort while running -> smooth restart + system proxy re-claim.
	claimsBefore := p.claims.Load()
	switched := callSnapshot(t, s, "saveSettings", fmt.Sprintf(`[{"customMixedPort":%d},"advanced-save"]`, portB))
	if switched.Status != "running" || switched.Network.MixedPort != portB || p.claims.Load() <= claimsBefore {
		t.Fatalf("live customMixedPort switch failed: status=%s port=%d claims=%d->%d", switched.Status, switched.Network.MixedPort, claimsBefore, p.claims.Load())
	}

	// On-demand /connections read against live Mihomo controller.
	conns, err := s.mihomo.ReadConnections(context.Background())
	if err != nil || conns.Connections == nil {
		t.Fatalf("live ReadConnections failed: %+v err=%v", conns, err)
	}

	// Switch to manual node-links profile while running.
	manualSnap := callSnapshot(t, s, "saveSubscriptionProfile", `[{"name":"手工节点","kind":"manual","nodeLinks":"socks5://127.0.0.1:1#Manual-A\nsocks5h://127.0.0.1:1#Manual-B","activate":true}]`)
	if manualSnap.Status != "running" || manualSnap.SubscriptionURL != "" || len(manualSnap.Nodes) != 2 {
		t.Fatalf("live manual profile switch failed: status=%s url=%q nodes=%+v", manualSnap.Status, manualSnap.SubscriptionURL, manualSnap.Nodes)
	}
}
