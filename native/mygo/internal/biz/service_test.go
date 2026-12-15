package biz

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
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
	if s.SettingsVersion != 6 || s.Mode != "rule" || s.Strategy != "auto" || s.RuleProfile != "ruleset" || len(s.ControllerSecret) < 16 {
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
