package biz

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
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

func TestDeviceAuthHeadersMatchProtocol(t *testing.T) {
	now := time.UnixMilli(1700000000000)
	secret := "seed-secret-123"
	body := `{"ok":true}`
	headers := CreateDeviceAuthHeaders("POST", "https://api.example.com/api/config?a=1", body, secret, "req-42", now)
	if headers["x-youyu-timestamp"] != "1700000000000" || headers["x-youyu-request-id"] != "req-42" {
		t.Fatalf("unexpected headers: %+v", headers)
	}
	sum := sha256.Sum256([]byte(body))
	canonical := "POST\n/api/config?a=1\n1700000000000\nreq-42\n" + hex.EncodeToString(sum[:])
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(canonical))
	want := hex.EncodeToString(mac.Sum(nil))
	if headers["x-youyu-signature"] != want {
		t.Fatalf("signature mismatch: got %s, want %s", headers["x-youyu-signature"], want)
	}
}

func TestTrafficStoreBeijingDayRolloverAndServerBaseline(t *testing.T) {
	store := testAccount(t, t.TempDir())
	// 2026-12-08 16:30 UTC == 2026-12-09 00:30 Asia/Shanghai
	t1 := time.Date(2026, 12, 8, 16, 30, 0, 0, time.UTC)
	if BeijingDateKey(t1) != "2026-12-09" {
		t.Fatalf("BeijingDateKey = %s, want 2026-12-09", BeijingDateKey(t1))
	}
	_, err := store.ActivateIdentity(TrafficIdentity{UserID: "u1", DeviceID: "d1", Name: "测试"}, ActivationTotals{
		TotalUpload: 100, TotalDownload: 200, TodayUpload: 10, TodayDownload: 20, Date: "2026-12-09",
	}, t1)
	if err != nil {
		t.Fatal(err)
	}
	store.AddTraffic(50, 75, "JP-01", 5000, t1)
	id, stats := store.Snapshot(t1)
	if id == nil || id.Name != "测试" || stats.TotalUpload != 150 || stats.TotalDownload != 275 || stats.TodayUpload != 60 || stats.TodayDownload != 95 {
		t.Fatalf("unexpected traffic snapshot: id=%+v stats=%+v", id, stats)
	}
	if stats.NodeUsage.MostUsed == nil || stats.NodeUsage.MostUsed.Name != "JP-01" {
		t.Fatalf("missing node usage summary: %+v", stats.NodeUsage)
	}
}

func TestNoticeValidationSecurityBoundary(t *testing.T) {
	future := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	valid := normalizeUserNotice(&UserNotice{Revision: 1, Message: "维护通知", Tone: "info", ExpiresAt: future})
	if valid == nil || valid.Message != "维护通知" {
		t.Fatalf("valid notice rejected: %+v", valid)
	}
	tooLong := strings.Repeat("字", 501)
	if normalizeUserNotice(&UserNotice{Revision: 2, Message: tooLong, Tone: "info", ExpiresAt: future}) != nil {
		t.Fatal("over-500-rune notice was accepted")
	}
	if normalizeUserNotice(&UserNotice{Revision: 3, Message: "hi\x00cmd", Tone: "info", ExpiresAt: future}) != nil {
		t.Fatal("control char notice was accepted")
	}
	if normalizeUserNotice(&UserNotice{Revision: 4, Message: "hi", Tone: "exec", ExpiresAt: future}) != nil {
		t.Fatal("invalid tone notice was accepted")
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
	trace := ParseTraceData("ip=1.2.3.4\nloc=JP\ncolo=NRT\n")
	if trace.IP != "1.2.3.4" || trace.Loc != "JP" || trace.Colo != "NRT" || formatRegionCode(trace.Loc) != "日本" {
		t.Fatalf("unexpected trace parse: %+v", trace)
	}
	st, reach, text := classifyHTTPProbe("flow", 200, "https://labs.google/fx/tools/flow/unsupported-country")
	if st != "blocked" || reach != "blocked" || text != "地区受限" {
		t.Fatalf("unexpected flow classification: %s %s %s", st, reach, text)
	}
	if _, ok := findConnectivityService("tco"); !ok {
		t.Fatal("expected t.co short-link probe service to be registered")
	}
}

func TestCrossNICAndNetworkEventParsing(t *testing.T) {
	if !isDisconnectedNetworkEvent("[]") || !isDisconnectedNetworkEvent(`{"services":[],"uplink":""}`) {
		t.Fatal("disconnected network events were not recognized")
	}
	if isDisconnectedNetworkEvent(`{"services":["ethernet"],"uplink":"en9"}`) {
		t.Fatal("active cross-NIC event misclassified as disconnected")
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

func TestNormalizeISOMillisFixesNanosecondTimestamps(t *testing.T) {
	now := time.Date(2026, 12, 10, 10, 35, 13, 123456789, time.UTC)
	if got := formatISOMillis(now); got != "2026-12-10T10:35:13.123Z" {
		t.Fatalf("formatISOMillis = %q, want millisecond ISO", got)
	}
	if got := normalizeISOMillis("2026-12-10T10:35:13.987654321Z", now); got != "2026-12-10T10:35:13.987Z" {
		t.Fatalf("normalizeISOMillis(nano) = %q", got)
	}
	if got := normalizeISOMillis("invalid", now); got != "2026-12-10T10:35:13.123Z" {
		t.Fatalf("normalizeISOMillis(invalid) = %q", got)
	}
}

func TestSilentBackgroundErrorsDoNotTripLastErrorAndRetryEOF(t *testing.T) {
	// 1. Verify requestJSONWithFallback transparently retries a transient first-attempt EOF.
	var attempts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					_ = conn.Close()
					return
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	status, body, err := requestJSONWithFallback(context.Background(), testCloudTransport(t), http.MethodGet, srv.URL+"/ping", "", nil, "", 1024)
	if err != nil || status != 200 || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("expected transient EOF retry to succeed, got status=%d body=%q err=%v attempts=%d", status, string(body), err, attempts)
	}
	if attempts != 2 {
		t.Fatalf("expected 2 attempts on first-attempt EOF, got %d", attempts)
	}

	// 2. Verify silent wakeRemoteConfig failures log concisely without setting Diagnostics.LastError.
	closedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := closedSrv.URL
	closedSrv.Close()

	dir := t.TempDir()
	resDir := t.TempDir()
	svc, err := NewService(Options{
		Platform: testPlatform(), ResourcesDir: resDir,
		DataDir:    dir,
		AppVersion: "1.8.21",
		Endpoint:   closedURL,
	})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()
	svc.clearLastError()

	callSnapshot(t, svc, "setCloudEnabled", "[true]")
	if _, err := svc.cloud.Load().account.ActivateIdentity(TrafficIdentity{
		UserID:             "u1",
		DeviceID:           "d1",
		Name:               "测试",
		VerificationStatus: "verified",
	}, ActivationTotals{}, time.Now()); err != nil {
		t.Fatalf("ActivateIdentity: %v", err)
	}

	if _, err := svc.Dispatch(context.Background(), "wakeRemoteConfig", []byte("[]")); err != nil {
		t.Fatalf("wakeRemoteConfig returned error: %v", err)
	}
	snap, err := svc.ReadSnapshot(context.Background())
	if err != nil {
		t.Fatalf("ReadSnapshot: %v", err)
	}
	if snap.Diagnostics.LastError != "" {
		t.Fatalf("silent wakeRemoteConfig must not set LastError, got %q", snap.Diagnostics.LastError)
	}
	if len(snap.Diagnostics.Logs) == 0 || !strings.Contains(snap.Diagnostics.Logs[len(snap.Diagnostics.Logs)-1], "后台远程配置同步") {
		t.Fatalf("expected friendly Chinese background log entry, got %v", snap.Diagnostics.Logs)
	}

	// 3. Explicit user-initiated syncRemoteConfig failure MUST still set LastError.
	if _, err := svc.Dispatch(context.Background(), "syncRemoteConfig", []byte("[]")); err == nil {
		t.Fatal("expected explicit syncRemoteConfig to return error on unreachable endpoint")
	}
	snap2, err := svc.ReadSnapshot(context.Background())
	if err != nil {
		t.Fatalf("ReadSnapshot after syncRemoteConfig: %v", err)
	}
	if snap2.Diagnostics.LastError == "" {
		t.Fatal("expected explicit user syncRemoteConfig failure to set LastError")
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
	if svc.rememberConnectivity(ConnectivityResult{Key: "cloudflare", Status: "available", IP: "1.1.1.1", Region: "中国", Chains: []string{"DIRECT"}}) {
		t.Fatal("DIRECT route must not update network overview")
	}
	if svc.rememberConnectivity(ConnectivityResult{Key: "cloudflare", Status: "blocked", IP: "2.2.2.2", Region: "日本", Chains: []string{"节点选择", "JP"}}) {
		t.Fatal("non-available probe must not update network overview")
	}
	if !svc.rememberConnectivity(ConnectivityResult{Key: "cloudflare", Status: "available", IP: "203.0.113.10", Region: "日本", Colo: "NRT", Chains: []string{"节点选择", "JP"}}) {
		t.Fatal("valid proxy trace should update network overview")
	}
	if !svc.rememberConnectivity(ConnectivityResult{Key: "ip", Status: "available", IP: "198.51.100.7", Region: "新加坡", Colo: "", Chains: []string{"节点选择", "SG"}}) {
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
	svc.opMu.Lock()
	_ = svc.stopLocked(context.Background())
	svc.opMu.Unlock()

	stopped, err := svc.ReadSnapshot(context.Background())
	if err != nil {
		t.Fatalf("ReadSnapshot(stopped): %v", err)
	}
	if stopped.Network.PublicIP != "" || stopped.Network.Region != "" || stopped.Network.Colo != "" || stopped.Runtime.UploadPerSecond != 0 || stopped.Runtime.DownloadPerSecond != 0 {
		t.Fatalf("stopped snapshot leaked runtime or network state: runtime=%+v network=%+v", stopped.Runtime, stopped.Network)
	}
}
