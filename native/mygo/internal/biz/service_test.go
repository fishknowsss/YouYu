package biz

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestSettingsStoreNormalizationAndPersistence(t *testing.T) {
	dir := t.TempDir()
	store := NewSettingsStore(dir)
	s, err := store.Read()
	if err != nil {
		t.Fatal(err)
	}
	if s.SettingsVersion != currentSettingsVersion || s.Mode != "rule" || s.Strategy != "auto" || s.RuleProfile != "ruleset" || len(s.ControllerSecret) < 16 {
		t.Fatalf("unexpected defaults: %+v", s)
	}
	mode := "direct"
	tun := true
	sub := "https://example.com/sub.yaml"
	updated, err := store.Update(AppSettingsInput{
		Mode:            &mode,
		TUNEnabled:      &tun,
		SubscriptionURL: &sub,
		SelectedNode:    NullableString{Set: true, Valid: true, Value: "JP-01"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Mode != "direct" || !updated.TUNEnabled || updated.SubscriptionURL != sub || updated.SelectedNode != "JP-01" {
		t.Fatalf("unexpected updated settings: %+v", updated)
	}
	// Reload from disk with a fresh store instance.
	reloaded, err := NewSettingsStore(dir).Read()
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.ControllerSecret != s.ControllerSecret || reloaded.Mode != "direct" || !reloaded.TUNEnabled || reloaded.SelectedNode != "JP-01" {
		t.Fatalf("reloaded settings mismatch: %+v", reloaded)
	}
}

func TestSettingsStoreDefersUpgradeUntilInstallConfirmed(t *testing.T) {
	dir := t.TempDir()
	rawV6 := []byte(`{"settingsVersion":6,"subscriptionUrl":"https://sub.example.com/v6","controllerSecret":"0123456789abcdef0123456789abcdef","mode":"rule","strategy":"auto","ruleProfile":"ruleset","systemProxyEnabled":true,"dnsEnhanced":true,"snifferEnabled":true,"tunEnabled":false,"strictRouteEnabled":true,"allowLan":false,"subscriptionRefreshIntervalHours":12}`)
	settingsPath := filepath.Join(dir, settingsFileName)
	if err := os.WriteFile(settingsPath, rawV6, 0o600); err != nil {
		t.Fatal(err)
	}

	// Simulate startup during --finish-install before confirmInstallation() succeeds.
	svc, err := NewService(Options{
		DataDir:              dir,
		ResourcesDir:         t.TempDir(),
		AppVersion:           "2.2.0",
		DeferSettingsUpgrade: true,
		Platform:             testPlatform(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	// Reading settings / snapshot normalizes to v7 in memory but MUST NOT bump
	// settingsVersion on disk yet so a rollback to v2.0.5 never hits errNewerProfile.
	st, err := svc.CurrentSettings()
	if err != nil {
		t.Fatal(err)
	}
	if st.SettingsVersion != currentSettingsVersion || st.SubscriptionURL != "https://sub.example.com/v6" {
		t.Fatalf("expected normalized in-memory v%d settings, got %+v", currentSettingsVersion, st)
	}
	if _, err := svc.ReadSnapshot(context.Background()); err != nil {
		t.Fatal(err)
	}
	onDiskBefore, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(onDiskBefore) != string(rawV6) {
		t.Fatalf("settings.json modified before install confirmation: %s", string(onDiskBefore))
	}

	// Once installation is confirmed, the deferred v6->v7 upgrade is persisted cleanly.
	if err := svc.ConfirmInstallation(); err != nil {
		t.Fatal(err)
	}
	onDiskAfter, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	var persisted map[string]any
	if err := json.Unmarshal(onDiskAfter, &persisted); err != nil {
		t.Fatal(err)
	}
	if ver, _ := persisted["settingsVersion"].(float64); int(ver) != currentSettingsVersion {
		t.Fatalf("expected persisted settingsVersion=%d after ConfirmInstallation, got %v", currentSettingsVersion, persisted["settingsVersion"])
	}
	// Repeating ConfirmInstallation is a no-op.
	if err := svc.ConfirmInstallation(); err != nil {
		t.Fatal(err)
	}

	// Fresh install without settings.json also defers initial creation until confirmed.
	freshDir := t.TempDir()
	freshStore := NewSettingsStore(freshDir)
	freshStore.SetDeferUpgrade(true)
	if _, err := freshStore.Read(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(freshDir, settingsFileName)); !os.IsNotExist(err) {
		t.Fatalf("expected fresh settings.json deferred until confirmation, err=%v", err)
	}
	if err := freshStore.ConfirmUpgrade(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(freshDir, settingsFileName)); err != nil {
		t.Fatalf("expected fresh settings.json written after ConfirmUpgrade, err=%v", err)
	}
}

func TestBuildMihomoConfigIPDirectDoHAndSecurityBounds(t *testing.T) {
	sub := `
proxies:
  - { name: "JP Tokyo 01", type: direct }
  - { name: "剩余流量：100GB", type: direct }
  - { name: "联通电信中转", type: direct }
proxy-providers:
  airport:
    type: http
    url: https://example.com/provider.yaml
    path: ./providers/airport.yaml
    interval: 10
    size-limit: 999999999
    health-check:
      enable: true
      url: http://www.gstatic.com/generate_204
      interval: 5
proxy-groups:
  - name: 节点选择
    type: select
    proxies: ["JP Tokyo 01", "剩余流量：100GB"]
    use: [airport]
rules:
  - GEOIP,CN,DIRECT
  - MATCH,节点选择
`
	cfgYAML, err := BuildMihomoConfig(MihomoConfigInput{
		SubscriptionURL:        "https://example.com/sub",
		Secret:                 "test-secret-0123456789",
		Mode:                   "rule",
		RuleProfile:            "subscription",
		DNSEnhanced:            true,
		SnifferEnabled:         true,
		TUNEnabled:             true,
		PhysicalInterface:      "en0",
		SubscriptionConfigText: sub,
		Ports:                  RuntimePorts{MixedPort: 17890, ControllerPort: 19090, DNSPort: 11053},
	})
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(cfgYAML), &parsed); err != nil {
		t.Fatal(err)
	}
	// 1) Physical interface pinned, tun disabled on unprivileged engine.
	if parsed["interface-name"] != "en0" {
		t.Fatalf("interface-name = %v, want en0", parsed["interface-name"])
	}
	if _, hasTun := parsed["tun"]; hasTun {
		t.Fatal("unprivileged engine config must not enable tun")
	}
	// 2) Zero-bootstrap IP-direct DoH configured.
	dns := parsed["dns"].(map[string]any)
	ns := dns["nameserver"].([]any)
	if len(ns) < 2 || ns[0] != "https://223.5.5.5/dns-query" || ns[1] != "https://1.12.12.12/dns-query" {
		t.Fatalf("unexpected IP-direct DoH nameserver: %v", ns)
	}
	// 3) Notice nodes filtered out.
	proxies := parsed["proxies"].([]any)
	if len(proxies) != 1 || proxies[0].(map[string]any)["name"] != "JP Tokyo 01" {
		t.Fatalf("notice nodes were not filtered: %v", proxies)
	}
	// 4) Provider path scoped and size-limit/interval/health-check clamped.
	prov := parsed["proxy-providers"].(map[string]any)["airport"].(map[string]any)
	if !strings.HasPrefix(prov["path"].(string), "./providers/youyu-") {
		t.Fatalf("provider path not scoped: %v", prov["path"])
	}
	if prov["size-limit"].(int) != 8*1024*1024 {
		t.Fatalf("provider size-limit not clamped: %v", prov["size-limit"])
	}
	if prov["interval"].(int) != 3600 {
		t.Fatalf("provider interval not clamped: %v", prov["interval"])
	}
	hc := prov["health-check"].(map[string]any)
	if hc["url"] != "https://www.gstatic.com/generate_204" {
		t.Fatalf("insecure health check URL not upgraded: %v", hc["url"])
	}
	// 5) Reject tunnel interfaces for interface-name pinning.
	if _, err := ValidatePhysicalInterface("utun30"); err == nil {
		t.Fatal("expected utun30 to be rejected")
	}
}

func TestTrafficStoreBeijingDayRollover(t *testing.T) {
	store := &TrafficStore{localOnly: true, filePath: filepath.Join(t.TempDir(), "local-usage.json")}
	if err := store.loadLocal(); err != nil {
		t.Fatal(err)
	}
	// 2026-12-08 16:30 UTC == 2026-12-09 00:30 Asia/Shanghai
	t1 := time.Date(2026, 12, 8, 16, 30, 0, 0, time.UTC)
	if BeijingDateKey(t1) != "2026-12-09" {
		t.Fatalf("BeijingDateKey = %s, want 2026-12-09", BeijingDateKey(t1))
	}
	if err := store.AddTraffic(50, 75, "JP-01", 5000, t1); err != nil {
		t.Fatal(err)
	}
	stats := store.Snapshot(t1)
	if stats.TotalUpload != 50 || stats.TotalDownload != 75 || stats.TodayUpload != 50 || stats.TodayDownload != 75 {
		t.Fatalf("unexpected traffic snapshot: stats=%+v", stats)
	}
	if stats.NodeUsage.MostUsed == nil || stats.NodeUsage.MostUsed.Name != "JP-01" {
		t.Fatalf("missing node usage summary: %+v", stats.NodeUsage)
	}
}

func TestDiagnosticsRedactionAndCoalescing(t *testing.T) {
	redacted := RedactDiagnosticText("Bearer abcdefgh12345678 subscription_url=https://sub.example.com/token?k=secret /Users/alice/test user@example.com")
	if strings.Contains(redacted, "abcdefgh") || strings.Contains(redacted, "secret") || strings.Contains(redacted, "alice") || strings.Contains(redacted, "user@example.com") {
		t.Fatalf("sensitive info leaked in diagnostic redaction: %s", redacted)
	}
	buf := NewDiagnosticLogBuffer()
	now := time.Now()
	buf.AppendAt("网络超时", now)
	buf.AppendAt("网络超时", now.Add(5*time.Second))
	logs := buf.GetLogs(10)
	if len(logs) != 1 || !strings.Contains(logs[0], "重复 2 次") {
		t.Fatalf("expected coalesced log entry, got: %v", logs)
	}
}

func TestConnectivityClassificationAndTrace(t *testing.T) {
	if got := ConnectivityServiceCount(); got != 15 {
		t.Fatalf("expected strictly 15 connectivity services, got %d", got)
	}
	for _, keep := range []string{"github", "googleAiApi", "googleSearch", "youtube", "tco"} {
		if _, ok := findConnectivityService(keep); !ok {
			t.Fatalf("expected connectivity service %q to be registered", keep)
		}
	}
	for _, removed := range []string{"steamCloud", "microsoftStore", "recaptcha", "hcaptcha"} {
		if _, ok := findConnectivityService(removed); ok {
			t.Fatalf("expected removed connectivity service %q to be absent", removed)
		}
	}

	trace := ParseTraceData("ip=1.2.3.4\nloc=JP\ncolo=NRT\n")
	if trace.IP != "1.2.3.4" || trace.Loc != "JP" || trace.Colo != "NRT" || formatRegionCode(trace.Loc) != "日本" {
		t.Fatalf("unexpected trace parse: %+v", trace)
	}
	st, reach, text := classifyHTTPProbe("flow", 200, "https://labs.google/fx/tools/flow/unsupported-country")
	if st != "blocked" || reach != "blocked" || text != "地区受限" {
		t.Fatalf("unexpected flow classification: %s %s %s", st, reach, text)
	}
	// 403 and Cloudflare challenges must never be classified as available.
	if st, _, _ := classifyHTTPProbe("discord", 403, "https://discord.com"); st != "blocked" {
		t.Fatalf("expected HTTP 403 to be blocked, got %q", st)
	}
	cfHeaders := http.Header{"Cf-Mitigated": []string{"challenge"}}
	if st, _, text, _ := classifyHTTPResponse("chatgpt", probeResponse{code: 403, headers: cfHeaders}); st != "blocked" || text != "需验证" {
		t.Fatalf("expected Cloudflare challenge to be blocked/需验证, got %s/%s", st, text)
	}
	// Gemini unsupported region detection (redirect and body).
	if st, _, text, _ := classifyGeminiResponse(probeResponse{code: 200, finalURL: "https://gemini.google.com/faq"}); st != "blocked" || text != "地区受限" {
		t.Fatalf("expected Gemini FAQ redirect to be blocked/地区受限, got %s/%s", st, text)
	}
	if st, _, text, _ := classifyGeminiResponse(probeResponse{code: 200, finalURL: "https://gemini.google.com/app", body: "Gemini isn't currently supported in your country"}); st != "blocked" || text != "地区受限" {
		t.Fatalf("expected Gemini body restriction to be blocked/地区受限, got %s/%s", st, text)
	}
	// Google Search anti-bot/risk control detection.
	if st, _, text, _ := classifyGoogleSearchResponse(probeResponse{code: 429, finalURL: "https://www.google.com/search?q=test"}); st != "blocked" || text != "风控受限" {
		t.Fatalf("expected Google Search 429 to be blocked/风控受限, got %s/%s", st, text)
	}
	if st, _, text, _ := classifyGoogleSearchResponse(probeResponse{code: 200, finalURL: "https://www.google.com/sorry/index?continue=..."}); st != "blocked" || text != "风控受限" {
		t.Fatalf("expected Google Search /sorry/ to be blocked/风控受限, got %s/%s", st, text)
	}
	// Google AI API HTTP/2 negotiation, region block, and generic 403 discrimination.
	if st, _, text, _ := classifyGoogleAIAPIResponse(probeResponse{
		code: 403, tlsUsed: true, proto: "HTTP/2.0", protoMajor: 2, negotiatedProto: "h2",
		body: `{"error":{"code":403,"message":"Method doesn't allow unregistered callers","status":"PERMISSION_DENIED"}}`,
	}); st != "available" || text != "可用" {
		t.Fatalf("expected Google AI API over H2 with auth error to be available, got %s/%s", st, text)
	}
	if st, _, text, _ := classifyGoogleAIAPIResponse(probeResponse{
		code: 403, tlsUsed: true, proto: "HTTP/1.1", protoMajor: 1,
		body: `{"error":{"code":403,"message":"Method doesn't allow unregistered callers","status":"PERMISSION_DENIED"}}`,
	}); st != "blocked" || text != "无 H2" {
		t.Fatalf("expected Google AI API over HTTP/1.1 to fail H2 check, got %s/%s", st, text)
	}
	if st, _, text, _ := classifyGoogleAIAPIResponse(probeResponse{
		code: 400, tlsUsed: true, proto: "HTTP/2.0", protoMajor: 2, negotiatedProto: "h2",
		body: `{"error":{"code":400,"message":"User location is not supported for the API use.","status":"FAILED_PRECONDITION"}}`,
	}); st != "blocked" || text != "地区受限" {
		t.Fatalf("expected Google AI API unsupported location to be blocked/地区受限, got %s/%s", st, text)
	}
	if st, _, _, _ := classifyGoogleAIAPIResponse(probeResponse{
		code: 403, tlsUsed: true, proto: "HTTP/2.0", protoMajor: 2, negotiatedProto: "h2",
		body: `<html><body>Access denied by proxy</body></html>`,
	}); st != "blocked" {
		t.Fatalf("expected generic WAF 403 on Google AI API to be blocked, got %s", st)
	}
	// YouTube GL extraction (>64KB streaming) and CN / unsupported / available verdicts.
	padding := strings.Repeat("x", 96*1024)
	cnData, err := readProbeBody(strings.NewReader(padding+`"INNERTUBE_CONTEXT_GL":"CN"`+strings.Repeat("y", 256*1024)), youtubeProbeBodyLimit, false, shouldStopYouTubeRead)
	if err != nil || len(cnData) >= 200*1024 {
		t.Fatalf("expected YouTube streaming reader to stop early after CN marker, len=%d err=%v", len(cnData), err)
	}
	if st, _, text, _, region := classifyYouTubeResponse(probeResponse{code: 200, body: string(cnData)}); st != "blocked" || text != "已送中" || region != "中国" {
		t.Fatalf("expected YouTube CN to be blocked/已送中/中国, got %s/%s/%s", st, text, region)
	}
	if st, _, text, _, region := classifyYouTubeResponse(probeResponse{code: 200, body: padding + `"GL":"JP" Try it free`}); st != "available" || text != "可用" || region != "日本" {
		t.Fatalf("expected YouTube JP to be available/可用/日本, got %s/%s/%s", st, text, region)
	}
	if st, _, text, _, region := classifyYouTubeResponse(probeResponse{code: 200, body: `"INNERTUBE_CONTEXT_GL":"RU" YouTube Premium is not available in your country`}); st != "blocked" || text != "地区受限" || region != "俄罗斯" {
		t.Fatalf("expected YouTube RU to be blocked/地区受限/俄罗斯, got %s/%s/%s", st, text, region)
	}
}

func TestConnectivityAITraceAndGoogleAIH2EndToEnd(t *testing.T) {
	var traceLoc, checkMode string
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/trace":
			fmt.Fprintf(w, "ip=198.51.100.9\nloc=%s\ncolo=HKG\n", traceLoc)
		case "/check":
			switch checkMode {
			case "challenge":
				w.Header().Set("Cf-Mitigated", "challenge")
				w.WriteHeader(http.StatusForbidden)
			case "forbidden":
				w.WriteHeader(http.StatusForbidden)
			case "ok":
				w.WriteHeader(http.StatusOK)
				fmt.Fprint(w, `{}`)
			}
		}
	}))
	t.Cleanup(backend.Close)

	probe := &connectivityProbe{
		core:   &MihomoProcess{},
		client: backend.Client(),
	}
	svc := connectivityServiceDef{
		Key: "chatgpt", Name: "ChatGPT", URL: backend.URL,
		ProbeURL: backend.URL + "/trace", CheckURL: backend.URL + "/check",
		Category: "ai", Kind: "aiTrace",
	}

	traceLoc, checkMode = "HK", "ok"
	res, err := probe.test(t.Context(), svc)
	if err != nil || res.Status != "blocked" || res.StatusText != "地区受限" || res.Region != "中国香港" || res.IP != "198.51.100.9" {
		t.Fatalf("HK trace should be blocked/地区受限 with region: %+v err=%v", res, err)
	}

	traceLoc, checkMode = "JP", "challenge"
	res, err = probe.test(t.Context(), svc)
	if err != nil || res.Status != "blocked" || res.StatusText != "需验证" || res.Region != "日本" {
		t.Fatalf("JP + CF challenge should be blocked/需验证: %+v err=%v", res, err)
	}

	traceLoc, checkMode = "US", "forbidden"
	res, err = probe.test(t.Context(), svc)
	if err != nil || res.Status != "blocked" || res.StatusText != "受限" || res.Region != "美国" {
		t.Fatalf("US + 403 should be blocked/受限: %+v err=%v", res, err)
	}

	traceLoc, checkMode = "US", "ok"
	res, err = probe.test(t.Context(), svc)
	if err != nil || res.Status != "available" || res.StatusText != "可用" || res.Region != "美国" {
		t.Fatalf("US + 200 should be available/可用: %+v err=%v", res, err)
	}
}

func TestCrossNICAndNetworkEventParsing(t *testing.T) {
	for _, line := range []string{"[]", `{"services":[],"uplink":""}`} {
		if _, offline := parseNetworkEvent(line); !offline {
			t.Fatal("disconnected network event was not recognized", line)
		}
	}
	for line, name := range map[string]string{`{"services":["ethernet"],"uplink":"en9"}`: "en9", `{"uplink":"以太网 2","route":"a"}`: "以太网 2"} {
		if got, offline := parseNetworkEvent(line); offline || got != name {
			t.Fatal("wrong physical uplink", got, offline)
		}
	}
	for _, valid := range []string{"en0", "en9", "en12"} {
		if _, err := ValidatePhysicalInterface(valid); err != nil {
			t.Fatalf("expected %s to be valid physical interface: %v", valid, err)
		}
	}
	for _, bad := range []string{"utun30", "lo0", "tun0", "tap0", "../en0", ""} {
		if _, err := ValidatePhysicalInterface(bad); err == nil {
			t.Fatalf("expected %q to be rejected as physical interface", bad)
		}
	}
}

func TestFormatISOMillis(t *testing.T) {
	now := time.Date(2026, 12, 10, 10, 35, 13, 123456789, time.UTC)
	if got := formatISOMillis(now); got != "2026-12-10T10:35:13.123Z" {
		t.Fatalf("formatISOMillis = %q, want millisecond ISO", got)
	}
}

func TestFormatBackgroundNetworkError(t *testing.T) {
	if got := formatBackgroundNetworkError("监听网络变化", context.DeadlineExceeded); !strings.Contains(got, "超时") {
		t.Fatalf("unexpected timeout format: %q", got)
	}
	if got := formatBackgroundNetworkError("监听网络变化", os.ErrClosed); !strings.Contains(got, "连接中断") {
		t.Fatalf("unexpected closed format: %q", got)
	}
}

func TestServiceSnapshotRateAndNetworkOverviewLifecycle(t *testing.T) {
	svc, err := NewService(Options{
		Platform:     testPlatform(),
		ResourcesDir: t.TempDir(),
		DataDir:      t.TempDir(),
		AppVersion:   "2.0.2",
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	// 1) rememberConnectivity rejects DIRECT and non-available entries, and replaces fields atomically.
	if svc.rememberConnectivity(ConnectivityResult{Key: "cloudflare", Status: "available", IP: "1.1.1.1", Region: "中国", Chains: []string{"DIRECT", SelectorName}}) {
		t.Fatal("DIRECT route must not update network overview")
	}
	if svc.rememberConnectivity(ConnectivityResult{Key: "cloudflare", Status: "blocked", IP: "2.2.2.2", Region: "日本", Chains: []string{"JP", "节点选择"}}) {
		t.Fatal("non-available probe must not update network overview")
	}
	if !svc.rememberConnectivity(ConnectivityResult{Key: "cloudflare", Status: "available", IP: "203.0.113.10", Region: "日本", Colo: "NRT", Chains: []string{"direct", "日本组"}}) {
		t.Fatal("valid proxy trace should update network overview")
	}
	if !svc.rememberConnectivity(ConnectivityResult{Key: "ip", Status: "available", IP: "198.51.100.7", Region: "新加坡", Colo: "", Chains: []string{"SG", "direct"}}) {
		t.Fatal("subsequent valid trace should replace network overview")
	}
	svc.stateMu.Lock()
	if svc.lastNetwork.PublicIP != "198.51.100.7" || svc.lastNetwork.Region != "新加坡" || svc.lastNetwork.Colo != "" {
		svc.stateMu.Unlock()
		t.Fatalf("stale colo survived replacement: %+v", svc.lastNetwork)
	}
	svc.stateMu.Unlock()

	// 2) selectNetworkOverviewResult prefers available non-DIRECT cloudflare, falling back otherwise.
	chosen, ok := selectNetworkOverviewResult([]ConnectivityResult{
		{Key: "ip", Status: "available", IP: "198.51.100.1", Region: "新加坡", Chains: []string{"SG"}},
		{Key: "cloudflare", Status: "available", IP: "203.0.113.2", Region: "日本", Colo: "NRT", Chains: []string{"JP"}},
	})
	if !ok || chosen.Key != "cloudflare" || chosen.IP != "203.0.113.2" {
		t.Fatalf("expected cloudflare overview result, got ok=%v %+v", ok, chosen)
	}
	fallback, ok := selectNetworkOverviewResult([]ConnectivityResult{
		{Key: "cloudflare", Status: "available", IP: "1.2.3.4", Region: "中国", Chains: []string{"DIRECT"}},
		{Key: "ip", Status: "available", IP: "198.51.100.1", Region: "新加坡", Chains: []string{"SG"}},
	})
	if !ok || fallback.Key != "ip" || fallback.IP != "198.51.100.1" {
		t.Fatalf("expected non-DIRECT fallback overview result, got ok=%v %+v", ok, fallback)
	}

	// 3) snapshotFor computes live delta rate when totals advance and hides network when stopped.
	controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/proxies":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"proxies": map[string]any{
					"节点选择":  map[string]any{"name": "节点选择", "type": "Selector", "now": "日本 01", "all": []string{"日本 01"}},
					"日本 01": map[string]any{"name": "日本 01", "type": "Shadowsocks", "history": []any{map[string]any{"delay": 45}}},
				},
			})
		case "/connections/summary":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"uploadTotal":   20480,
				"downloadTotal": 61440,
				"active":        4,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer controller.Close()

	svc.mihomo.mu.Lock()
	svc.mihomo.cmd = &exec.Cmd{}
	svc.mihomo.ports = RuntimePorts{
		ControllerPort: controller.Listener.Addr().(*net.TCPAddr).Port,
		DNSPort:        1053,
		MixedPort:      7897,
	}
	svc.mihomo.mu.Unlock()

	svc.stateMu.Lock()
	svc.status = "running"
	svc.lastNode = "日本 01"
	svc.lastRuntime = RuntimeStats{UploadTotal: 10240, DownloadTotal: 20480, UploadPerSecond: 100, DownloadPerSecond: 200}
	svc.lastRuntime.SampledAt = time.Now().Add(-2 * time.Second).UnixMilli()
	svc.lastNetwork = NetworkOverview{PublicIP: "203.0.113.10", Region: "日本", Colo: "NRT"}
	svc.stateMu.Unlock()

	snap, err := svc.ReadSnapshot(context.Background())
	if err != nil {
		t.Fatalf("ReadSnapshot(running): %v", err)
	}
	if snap.Runtime.UploadPerSecond <= 0 || snap.Runtime.DownloadPerSecond <= 0 {
		t.Fatalf("expected live delta rates to stay positive, got %+v", snap.Runtime)
	}
	if snap.Network.PublicIP != "203.0.113.10" || snap.Network.Region != "日本" || snap.Network.Colo != "NRT" {
		t.Fatalf("expected running snapshot network overview, got %+v", snap.Network)
	}

	svc.stateMu.Lock()
	svc.lastRuntime = snap.Runtime
	svc.lastRuntime.SampledAt -= 1000
	svc.stateMu.Unlock()
	idle, err := svc.ReadSnapshot(t.Context())
	if err != nil || idle.Runtime.UploadPerSecond != 0 || idle.Runtime.DownloadPerSecond != 0 {
		t.Fatal("idle counters replayed an old rate", err, idle.Runtime)
	}

	// Active node switch clears stale network overview.
	svc.publishSample(controllerStats{RuntimeStats: RuntimeStats{UploadTotal: 20480, DownloadTotal: 61440}}, "新加坡 01")
	svc.stateMu.Lock()
	if svc.lastNetwork.PublicIP != "" || svc.lastNetwork.Region != "" || svc.lastNetwork.Colo != "" {
		svc.stateMu.Unlock()
		t.Fatalf("node change did not clear network overview: %+v", svc.lastNetwork)
	}
	svc.lastNetwork = NetworkOverview{PublicIP: "198.51.100.8", Region: "新加坡", Colo: "SIN"}
	svc.stateMu.Unlock()

	// Stopped state clears network overview from snapshot and stopLocked resets runtime state.
	svc.mihomo.mu.Lock()
	svc.mihomo.cmd = nil
	svc.mihomo.ports = RuntimePorts{}
	svc.mihomo.mu.Unlock()
	svc.lifecycleMu.Lock()
	_ = svc.stopLocked(context.Background())
	svc.lifecycleMu.Unlock()

	stopped, err := svc.ReadSnapshot(context.Background())
	if err != nil {
		t.Fatalf("ReadSnapshot(stopped): %v", err)
	}
	if stopped.Network.PublicIP != "" || stopped.Network.Region != "" || stopped.Network.Colo != "" || stopped.Runtime.UploadPerSecond != 0 || stopped.Runtime.DownloadPerSecond != 0 {
		t.Fatalf("stopped snapshot leaked runtime or network state: runtime=%+v network=%+v", stopped.Runtime, stopped.Network)
	}
}
