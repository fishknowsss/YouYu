package biz

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func cloudTestService(t *testing.T, dir, endpoint string) *Service {
	t.Helper()
	svc, err := NewService(Options{Platform: testPlatform(), DataDir: dir, ResourcesDir: t.TempDir(), Endpoint: endpoint, AppVersion: "2.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := svc.Close(); err != nil {
			t.Error(err)
		}
	})
	return svc
}

func callSnapshot(t *testing.T, svc *Service, method, args string) AppSnapshot {
	t.Helper()
	raw, err := svc.Dispatch(context.Background(), method, []byte(args))
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	var snap AppSnapshot
	if err = json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	return snap
}

func TestLocalFirstWithoutCloudRequests(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(403) }))
	defer server.Close()
	dir := t.TempDir()
	// Even an existing account, a cached remote URL and pending bytes cannot grant consent.
	if err := writeJSONAtomic(filepath.Join(dir, "settings.json"), map[string]any{
		"settingsVersion": 6, "subscriptionUrl": "https://local.invalid/sub", "remoteSubscriptionUrl": "https://stale.invalid/sub",
	}); err != nil {
		t.Fatal(err)
	}
	cloudDir := filepath.Join(dir, "cloud")
	if err := writeJSONAtomic(filepath.Join(cloudDir, "traffic.json"), map[string]any{
		"version": 4, "deviceSeed": "stored-device", "identity": map[string]any{"userId": "u", "deviceId": "d", "name": "stored"}, "pendingUpload": 8192,
	}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(filepath.Join(cloudDir, "traffic.json"))
	svc := cloudTestService(t, dir, server.URL)
	snap := callSnapshot(t, svc, "getSnapshot", "[]")
	if snap.CloudEnabled || snap.TrafficIdentity != nil || snap.UserNotice != nil || snap.SubscriptionURL != "https://local.invalid/sub" || snap.RemoteSubscriptionURL != "" || snap.ConfigSource != "local" || snap.Traffic.PendingUpload != 0 {
		t.Fatal("disabled cloud affected the local snapshot")
	}
	for _, tc := range []struct{ method, args string }{
		{"registerTrafficIdentity", `[{"name":"x","passphrase":"test"}]`}, {"syncRemoteConfig", "[]"}, {"acknowledgeUserNotice", "[1]"},
		{"saveCloudConfig", `[{"subscriptionUrl":"https://disabled.invalid"}]`}, {"setCloudEnabled", "[]"}, {"setCloudEnabled", "[null]"}, {"setCloudEnabled", `["true"]`}, {"setCloudEnabled", "[true, false]"},
		{"saveSettings", `[{"remoteSubscriptionUrl":"https://stale.invalid/sub"}]`},
	} {
		if _, err := svc.Dispatch(context.Background(), tc.method, []byte(tc.args)); err == nil {
			t.Errorf("unexpectedly allowed %s", tc.method)
		}
	}
	if _, err := svc.Dispatch(context.Background(), "wakeRemoteConfig", []byte("[]")); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Dispatch(context.Background(), "updateSubscription", []byte("[]")); err == nil || !strings.Contains(err.Error(), "内核") {
		t.Fatalf("expected a local binary check without cloud consent, got %v", err)
	}
	snap = callSnapshot(t, svc, "saveSettings", `[{"subscriptionUrl":"","ruleProfile":"subscription"}]`)
	if snap.SubscriptionURL != "" || snap.RuleProfile != "subscription" {
		t.Fatal("local editing failed")
	}
	if _, err := svc.Dispatch(context.Background(), "start", []byte("[]")); err == nil || !strings.Contains(err.Error(), "订阅") {
		t.Fatalf("expected subscription prompt, got %v", err)
	}
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(cloudDir, "traffic.json"))
	if string(before) != string(after) || calls.Load() != 0 {
		t.Fatalf("dormant account touched, requests=%d", calls.Load())
	}
}

func TestCloudConsentRoundTripAndLocalLedger(t *testing.T) {
	var calls, reports, connections atomic.Int32
	closed := make(chan struct{}, 8)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		switch r.URL.Path {
		case "/api/activate":
			fmt.Fprintf(w, `{"userId":"u","deviceId":"d","name":"验收","traffic":{"date":"%s"}}`, BeijingDateKey(time.Now()))
		case "/api/config":
			fmt.Fprintf(w, `{"config":{"version":1,"enabled":true,"configSource":"user","subscriptionUrl":"https://cloud.invalid/managed","ruleProfile":"subscription"},"notice":{"revision":1,"tone":"info","message":"验收","expiresAt":"%s","updatedAt":"%s"}}`, time.Now().Add(time.Hour).UTC().Format(time.RFC3339), time.Now().UTC().Format(time.RFC3339))
		case "/api/traffic/report":
			var v struct{ UploadDelta, DownloadDelta int64 }
			if err := json.NewDecoder(r.Body).Decode(&v); err != nil || v.UploadDelta != 7 || v.DownloadDelta != 9 {
				t.Error("report includes traffic outside consent")
			}
			reports.Add(1)
			fmt.Fprintf(w, `{"ok":true,"traffic":{"date":"%s","totalUpload":7,"totalDownload":9}}`, BeijingDateKey(time.Now()))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		switch state {
		case http.StateNew:
			connections.Add(1)
		case http.StateClosed:
			closed <- struct{}{}
		}
	}
	server.StartTLS()
	defer server.Close()
	trustFixture := func(s *Service) {
		s.cloud.Load().reporter.transport.TLSClientConfig.RootCAs = server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs
	}
	expectReleased := func() {
		t.Helper()
		select {
		case <-closed:
		case <-time.After(2 * time.Second):
			t.Fatal("cloud connection still open")
		}
	}
	dir := t.TempDir()
	svc := cloudTestService(t, dir, server.URL)
	callSnapshot(t, svc, "saveSettings", `[{"subscriptionUrl":"https://local.invalid/mine","ruleProfile":"ruleset"}]`)
	svc.recordTraffic(100, 200, "local", 0, time.Now())
	if _, err := os.Stat(filepath.Join(dir, "cloud")); !os.IsNotExist(err) {
		t.Fatal("account storage created while off")
	}
	snap := callSnapshot(t, svc, "setCloudEnabled", "[true]")
	if !snap.CloudEnabled || snap.TrafficIdentity != nil || calls.Load() != 0 {
		t.Fatal("activation must require an explicit registration")
	}
	trustFixture(svc)
	svc.recordTraffic(1, 2, "unregistered", 0, time.Now())
	snap = callSnapshot(t, svc, "registerTrafficIdentity", `[{"name":"验收","passphrase":"test-only"}]`)
	if snap.TrafficIdentity == nil || !snap.RemoteConfigReady || snap.SubscriptionURL != "https://cloud.invalid/managed" || snap.RuleProfile != "subscription" || snap.UserNotice == nil {
		t.Fatal("identity or config not applied")
	}
	if _, err := svc.Dispatch(context.Background(), "saveSettings", []byte(`[{"subscriptionUrl":"https://forbidden.invalid"}]`)); err == nil {
		t.Fatal("read-only config was replaced")
	}
	svc.recordTraffic(7, 9, "account", 0, time.Now())
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	expectReleased()
	svc = cloudTestService(t, dir, server.URL)
	if !callSnapshot(t, svc, "getSnapshot", "[]").CloudEnabled {
		t.Fatal("explicit choice not retained")
	}
	snap = callSnapshot(t, svc, "setCloudEnabled", "[false]")
	if snap.CloudEnabled || snap.UserNotice != nil || snap.TrafficIdentity != nil || snap.RemoteSubscriptionURL != "" || snap.SubscriptionURL != "https://local.invalid/mine" || snap.RuleProfile != "ruleset" || snap.Traffic.PendingUpload != 0 {
		t.Fatal("local state not restored")
	}
	n := calls.Load()
	svc.recordTraffic(300, 400, "local-again", 0, time.Now())
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	svc = cloudTestService(t, dir, server.URL)
	if _, err := svc.Dispatch(context.Background(), "wakeRemoteConfig", []byte("[]")); err != nil {
		t.Fatal(err)
	}
	if callSnapshot(t, svc, "getSnapshot", "[]").CloudEnabled || calls.Load() != n {
		t.Fatal("background request while disabled")
	}
	snap = callSnapshot(t, svc, "setCloudEnabled", "[true]")
	if snap.TrafficIdentity == nil || snap.Traffic.PendingUpload != 7 || snap.Traffic.PendingDownload != 9 {
		t.Fatal("account ledger not preserved")
	}
	trustFixture(svc)
	callSnapshot(t, svc, "syncRemoteConfig", "[]")
	callSnapshot(t, svc, "setCloudEnabled", "[false]")
	expectReleased()
	t.Logf("%d HTTPS requests over %d loopback connections", calls.Load(), connections.Load())
	if connections.Load() != 2 {
		t.Fatal("session did not share its TLS connection")
	}
	if reports.Load() != 1 {
		t.Fatal("pending data not synced exactly once")
	}
}

func TestCloudInvalidConsentFailsClosed(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "cloud.json"), []byte(`{"enabled":true`), 0600); err != nil {
		t.Fatal(err)
	}
	svc := cloudTestService(t, dir, "")
	if callSnapshot(t, svc, "getSnapshot", "[]").CloudEnabled {
		t.Fatal("corrupt preference treated as consent")
	}
}

func TestDisableCancelsRunningCloudRequests(t *testing.T) {
	for _, method := range []string{"syncRemoteConfig", "saveCloudConfig", "registerTrafficIdentity"} {
		t.Run(method, func(t *testing.T) {
			started, canceled := make(chan struct{}), make(chan struct{})
			forceClose := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewDecoder(r.Body).Decode(&struct{}{})
				close(started)
				select {
				case <-r.Context().Done():
					close(canceled)
				case <-forceClose:
				}
			}))
			defer server.Close()
			defer close(forceClose)
			dir := t.TempDir()
			input := "[]"
			if method == "registerTrafficIdentity" {
				input = `[{"name":"test","passphrase":"test"}]`
			} else {
				account := testAccount(t, filepath.Join(dir, "cloud"))
				if _, err := account.ActivateIdentity(TrafficIdentity{UserID: "u", DeviceID: "d", Name: "previous"}, ActivationTotals{}, time.Now()); err != nil {
					t.Fatal(err)
				}
				saveFixture(t, filepath.Join(dir, "cloud"), "remote-config.json", remoteConfigCache{SchemaVersion: 1, Identity: remoteConfigIdentity{"u", "d"}, Config: RemoteControlConfig{Version: 1, Enabled: true, CanEditManagedConfig: true}})
				if method == "saveCloudConfig" {
					input = `[{"ruleProfile":"subscription"}]`
				}
			}
			s := cloudTestService(t, dir, server.URL)
			callSnapshot(t, s, "setCloudEnabled", "[true]")
			finished := make(chan error, 1)
			go func() { _, err := s.Dispatch(context.Background(), method, []byte(input)); finished <- err }()
			select {
			case <-started:
			case err := <-finished:
				t.Fatalf("ended early: %v", err)
			case <-time.After(2 * time.Second):
				t.Fatal("operation did not start")
			}
			disabled := make(chan error, 1)
			go func() {
				_, err := s.Dispatch(context.Background(), "setCloudEnabled", []byte("[false]"))
				disabled <- err
			}()
			select {
			case err := <-disabled:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("did not interrupt operation")
			}
			select {
			case <-canceled:
			case <-time.After(2 * time.Second):
				t.Fatal("inflight HTTP not canceled")
			}
			if err := <-finished; err == nil {
				t.Fatal("canceled write succeeded")
			}
			snap := callSnapshot(t, s, "getSnapshot", "[]")
			if snap.CloudEnabled || snap.TrafficIdentity != nil || snap.Diagnostics.LastError != "" {
				t.Fatal("cloud state leaked to local profile")
			}
		})
	}
}

func TestExitCancelsRegistrationWithNoRequestID(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&struct{}{})
		close(started)
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer server.Close()
	defer close(release)
	s := cloudTestService(t, t.TempDir(), server.URL)
	callSnapshot(t, s, "setCloudEnabled", "[true]")
	finished := make(chan error, 1)
	go func() {
		_, err := s.Dispatch(context.Background(), "registerTrafficIdentity", []byte("[{\"name\":\"test\",\"passphrase\":\"test\"}]"))
		finished <- err
	}()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("registration did not start")
	}
	stopped := make(chan error, 1)
	go func() { stopped <- s.Close() }()
	select {
	case err := <-stopped:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("exit blocked on cloud")
	}
	if err := <-finished; err == nil {
		t.Fatal("accepted canceled registration")
	}
}

func TestMigratedAccountCanSwitchWithNoUnreportedBytes(t *testing.T) {
	dir := t.TempDir()
	saveFixture(t, filepath.Join(dir, "cloud"), "traffic.json", map[string]any{"version": 4, "deviceSeed": "fixture", "identity": map[string]string{"userId": "old", "deviceId": "old-device", "name": "old", "verificationStatus": "verified"}})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/activate":
			fmt.Fprint(w, "{\"userId\":\"new\",\"deviceId\":\"device\",\"name\":\"next\",\"traffic\":{\"date\":\"2026-12-16\"}}")
		case "/api/config":
			fmt.Fprint(w, "{\"config\":{\"version\":1,\"enabled\":true}}")
		default:
			t.Error("unexpected request", r.URL.Path)
		}
	}))
	defer server.Close()
	s := cloudTestService(t, dir, server.URL)
	callSnapshot(t, s, "setCloudEnabled", "[true]")
	snap := callSnapshot(t, s, "registerTrafficIdentity", "[{\"name\":\"next\",\"passphrase\":\"test\"}]")
	if snap.TrafficIdentity == nil || snap.TrafficIdentity.UserID != "new" {
		t.Fatal("stuck on old identity without pending usage")
	}
}

func TestOptOutNeverResumesCloudOnDiskFailure(t *testing.T) {
	dir := t.TempDir()
	s := cloudTestService(t, dir, "https://disabled.invalid")
	callSnapshot(t, s, "setCloudEnabled", "[true]")
	c := s.cloud.Load()
	if c.started {
		t.Fatal("background work before registration")
	}
	account := c.account
	now := time.Now()
	if _, err := account.ActivateIdentity(TrafficIdentity{UserID: "u", DeviceID: "d", Name: "本人"}, ActivationTotals{}, now); err != nil {
		t.Fatal(err)
	}
	s.startCloudTasks(c)
	if !c.started {
		t.Fatal("verified session never started")
	}
	original := account.filePath
	account.filePath = dir
	if err := account.AddTraffic(47, 31, "local", 1, now); err == nil {
		t.Fatal("expected a local write failure")
	}
	// Both opt-out preference and final ledger write fail in this call.
	s.opts.DataDir = original
	_, err := s.Dispatch(t.Context(), "setCloudEnabled", []byte("[false]"))
	s.opts.DataDir = dir
	account.filePath = original
	if err == nil || s.cloud.Load() != nil || c.ctx.Err() == nil || !s.optOutPending || s.unsavedAccount != account {
		t.Fatal("opt-out did not isolate the failed writes")
	}
	if snap := callSnapshot(t, s, "getSnapshot", "[]"); snap.CloudEnabled || snap.TrafficIdentity != nil {
		t.Fatal("enabled after failed persistence")
	}
	if _, err = s.Dispatch(t.Context(), "syncRemoteConfig", []byte("[]")); err == nil {
		t.Fatal("sync after opt-out")
	}
	s.recordTraffic(3, 5, "offline", 1, now)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := cloudTestService(t, dir, "https://disabled.invalid")
	if reopened.cloud.Load() != nil {
		t.Fatal("shutdown did not save the preference")
	}
	callSnapshot(t, reopened, "setCloudEnabled", "[true]")
	_, stats := reopened.Usage()
	if stats.PendingUpload != 47 || stats.PendingDownload != 31 {
		t.Fatal("pending local-only or lost usage", stats)
	}
}

func testCloudTransport(t *testing.T) *http.Transport {
	t.Helper()
	transport := newCloudTransport()
	t.Cleanup(transport.CloseIdleConnections)
	return transport
}

func TestCloudRefreshLeavesLocalActionsAvailable(t *testing.T) {
	first, release, canceled := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var gets atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if gets.Add(1) == 1 {
			close(first)
			select {
			case <-r.Context().Done():
				close(canceled)
			case <-release:
			}
			return
		}
		fmt.Fprint(w, `{"config":{"version":2,"enabled":true,"ruleProfile":"subscription"}}`)
	}))
	defer server.Close()
	defer close(release)
	s := cloudTestService(t, t.TempDir(), server.URL)
	callSnapshot(t, s, "setCloudEnabled", "[true]")
	if _, err := s.cloud.Load().account.ActivateIdentity(TrafficIdentity{UserID: "u", DeviceID: "d", Name: "local"}, ActivationTotals{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	send := func(method, input string) <-chan error {
		done := make(chan error, 1)
		go func() { _, err := s.Dispatch(t.Context(), method, []byte(input)); done <- err }()
		return done
	}
	wait := func(done <-chan error, action string) {
		t.Helper()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(action, err)
			}
		case <-time.After(time.Second):
			t.Fatal(action, "blocked by background GET")
		}
	}
	bg := send("wakeRemoteConfig", "[]")
	select {
	case <-first:
	case <-time.After(time.Second):
		t.Fatal("background GET not started")
	}
	start := time.Now()
	wait(send("setMode", `["global"]`), "local mode change")
	t.Log("local mode changed in", time.Since(start))
	wait(send("wakeRemoteConfig", "[]"), "duplicate wake")
	if gets.Load() != 1 {
		t.Fatal("duplicate GET")
	}
	wait(send("syncRemoteConfig", "[]"), "manual sync")
	wait(bg, "background cleanup")
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("old GET remained active")
	}
	snap := callSnapshot(t, s, "getSnapshot", "[]")
	if gets.Load() != 2 || snap.Mode != "global" || !snap.RemoteConfigReady || snap.RuleProfile != "subscription" {
		t.Fatal("lost local mode or current config")
	}
}

func TestBackgroundReportInterruptedByOptOut(t *testing.T) {
	sent := make(chan string, 2)
	release, canceled := make(chan struct{}), make(chan struct{})
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/config" {
			fmt.Fprint(w, `{"config":{"version":1}}`)
			return
		}
		var body struct {
			ReportID string `json:"reportId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
			return
		}
		sent <- body.ReportID
		if requests.Add(1) == 1 {
			select {
			case <-r.Context().Done():
				close(canceled)
			case <-release:
			}
			return
		}
		fmt.Fprint(w, `{"ok":true,"traffic":{"totalUpload":17,"totalDownload":21}}`)
	}))
	defer server.Close()
	defer close(release)
	s := cloudTestService(t, t.TempDir(), server.URL)
	callSnapshot(t, s, "setCloudEnabled", "[true]")
	c := s.cloud.Load()
	if _, err := c.account.ActivateIdentity(TrafficIdentity{UserID: "u", DeviceID: "d"}, ActivationTotals{}, time.Now()); err != nil {
		t.Fatal(err)
	}
	s.recordTraffic(17, 21, "local", 100, time.Now())
	done := make(chan struct{})
	go func() {
		s.opMu.Lock()
		s.reportCloudLocked(c.ctx, c)
		s.opMu.Unlock()
		close(done)
	}()
	var id string
	select {
	case id = <-sent:
	case <-time.After(time.Second):
		t.Fatal("usage was not sent")
	}
	action := make(chan error, 1)
	go func() { _, err := s.Dispatch(t.Context(), "setMode", []byte(`["direct"]`)); action <- err }()
	select {
	case err := <-action:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("mode blocked by report")
	}
	callSnapshot(t, s, "setCloudEnabled", "[false]")
	for _, event := range []chan struct{}{done, canceled} {
		select {
		case <-event:
		case <-time.After(time.Second):
			t.Fatal("report did not stop on opt-out")
		}
	}
	snap := callSnapshot(t, s, "setCloudEnabled", "[true]")
	if snap.Traffic.PendingUpload != 17 || snap.Traffic.PendingDownload != 21 {
		t.Fatal("lost interrupted batch")
	}
	snap = callSnapshot(t, s, "syncRemoteConfig", "[]")
	if id == "" || requests.Load() != 2 || <-sent != id || snap.Traffic.PendingUpload != 0 || snap.Traffic.PendingDownload != 0 {
		t.Fatal("interrupted report did not resume using its original ID")
	}
}
