package biz

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestStrategyBCloudSubscriptionMigrationAndReadOnlyTraffic(t *testing.T) {
	dir := t.TempDir()
	cloudDir := filepath.Join(dir, "cloud")
	if err := os.MkdirAll(cloudDir, 0700); err != nil {
		t.Fatal(err)
	}

	// Legacy v2 state: cloud enabled with remote subscription, old cloud fields in settings.json,
	// and legacy traffic.json on disk that must remain byte-for-byte untouched.
	legacySettings := map[string]any{
		"settingsVersion":       7,
		"subscriptionUrl":       "https://local-backup.example/sub",
		"remoteSubscriptionUrl": "https://legacy-settings-remote.example/sub",
		"cloudEnabled":          true,
		"cloudLegacyFlag":       "ignored",
		"mode":                  "rule",
		"strategy":              "auto",
		"ruleProfile":           "ruleset",
	}
	if err := writeJSONAtomic(filepath.Join(dir, settingsFileName), legacySettings); err != nil {
		t.Fatal(err)
	}
	if err := writeJSONAtomic(filepath.Join(dir, legacyCloudPrefFile), legacyCloudPreference{Version: 1, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	remoteURL := "https://cloud-managed.example/sub"
	if err := writeJSONAtomic(filepath.Join(cloudDir, legacyRemoteConfigFile), legacyRemoteConfigCache{
		SchemaVersion: 1,
		Config: RemoteControlConfig{
			Version:         3,
			Enabled:         true,
			SubscriptionURL: remoteURL,
			RuleProfile:     "subscription",
		},
	}); err != nil {
		t.Fatal(err)
	}
	legacyTrafficPayload := []byte("{\"version\":4,\"deviceSeed\":\"readonly-seed\",\"totalUpload\":999,\"totalDownload\":888}\n")
	if err := os.WriteFile(filepath.Join(cloudDir, "traffic.json"), legacyTrafficPayload, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "traffic.json"), legacyTrafficPayload, 0600); err != nil {
		t.Fatal(err)
	}

	svc := cloudTestService(t, dir, "")
	snap := callSnapshot(t, svc, "getSnapshot", "[]")
	if snap.SubscriptionURL != remoteURL {
		t.Fatalf("Strategy B did not rescue cloud subscription: got %q, want %q", snap.SubscriptionURL, remoteURL)
	}
	if snap.RuleProfile != "subscription" {
		t.Fatalf("Strategy B did not preserve active cloud ruleProfile: got %q", snap.RuleProfile)
	}
	foundCloudProfile := false
	for _, p := range snap.Subscriptions {
		if p.Kind == "url" && p.URL == remoteURL && p.Name == migratedCloudProfileName && p.ID == snap.ActiveSubscriptionID {
			foundCloudProfile = true
		}
	}
	if !foundCloudProfile {
		t.Fatalf("expected active migrated cloud profile in subscriptions: %+v", snap.Subscriptions)
	}

	// Verify legacy cloud RPCs are rejected and zero cloud endpoints are called.
	for _, method := range []string{"setCloudEnabled", "saveCloudConfig", "registerTrafficIdentity", "acknowledgeUserNotice", "wakeRemoteConfig", "syncRemoteConfig"} {
		if _, err := svc.Dispatch(context.Background(), method, []byte("[]")); err == nil {
			t.Errorf("retired cloud RPC %s was unexpectedly accepted", method)
		}
	}

	// Verify persisted settings.json dropped remoteSubscriptionUrl and kept clean local subscriptions.
	rawSettings, err := os.ReadFile(filepath.Join(dir, settingsFileName))
	if err != nil {
		t.Fatal(err)
	}
	var persisted map[string]any
	if err := json.Unmarshal(rawSettings, &persisted); err != nil {
		t.Fatal(err)
	}
	if _, exists := persisted["remoteSubscriptionUrl"]; exists {
		t.Fatalf("settings.json still serialized remoteSubscriptionUrl: %s", rawSettings)
	}

	// User deletes the migrated profile; restarting must NOT re-add it (idempotent marker).
	snap = callSnapshot(t, svc, "deleteSubscriptionProfile", `["`+snap.ActiveSubscriptionID+`"]`)
	if snap.SubscriptionURL == remoteURL {
		t.Fatal("failed to delete migrated subscription")
	}
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}

	reopened := cloudTestService(t, dir, "")
	snap2 := callSnapshot(t, reopened, "getSnapshot", "[]")
	for _, p := range snap2.Subscriptions {
		if p.URL == remoteURL {
			t.Fatalf("migrated subscription resurrected after user deletion: %+v", snap2.Subscriptions)
		}
	}

	// Verify both cloud/traffic.json and traffic.json stayed byte-for-byte untouched.
	afterCloudTraffic, err := os.ReadFile(filepath.Join(cloudDir, "traffic.json"))
	if err != nil || !bytes.Equal(afterCloudTraffic, legacyTrafficPayload) {
		t.Fatalf("cloud/traffic.json was modified: err=%v", err)
	}
	afterRootTraffic, err := os.ReadFile(filepath.Join(dir, "traffic.json"))
	if err != nil || !bytes.Equal(afterRootTraffic, legacyTrafficPayload) {
		t.Fatalf("traffic.json was modified: err=%v", err)
	}
}

func TestTrafficCoalescedFlush60sAndImmediateTriggers(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "local-usage.json")
	s := &TrafficStore{localOnly: true, filePath: path}
	if err := s.loadLocal(); err != nil {
		t.Fatal(err)
	}

	baseTime := time.Date(2026, 12, 26, 10, 0, 0, 0, beijingZone)
	// Samples within 60s under 10 MiB coalesce in memory with zero disk writes.
	for i := range 5 {
		if err := s.AddTraffic(100*1024, 200*1024, "NodeA", 10_000, baseTime.Add(time.Duration(i)*10*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected zero disk writes within 60s window for small samples, stat err=%v", err)
	}
	// In-memory snapshot reflects all 5 samples immediately.
	snap := s.Snapshot(baseTime.Add(40 * time.Second))
	if snap.TotalUpload != 500*1024 || snap.TotalDownload != 1000*1024 {
		t.Fatalf("in-memory snapshot mismatch: %+v", snap)
	}

	// Sample at +60s triggers coalesced flush to disk.
	if err := s.AddTraffic(10*1024, 20*1024, "NodeA", 10_000, baseTime.Add(60*time.Second)); err != nil {
		t.Fatal(err)
	}
	reloaded := &TrafficStore{localOnly: true, filePath: path}
	if err := reloaded.loadLocal(); err != nil {
		t.Fatal(err)
	}
	if reloaded.cached.TotalUpload != 510*1024 || reloaded.cached.TotalDownload != 1020*1024 {
		t.Fatalf("60s coalesced flush missed bytes: %+v", reloaded.cached)
	}

	// Single delta > 10 MiB flushes immediately even 5s after last checkpoint.
	bigDown := int64(11 << 20)
	if err := s.AddTraffic(1024, bigDown, "NodeA", 5_000, baseTime.Add(65*time.Second)); err != nil {
		t.Fatal(err)
	}
	reloaded2 := &TrafficStore{localOnly: true, filePath: path}
	if err := reloaded2.loadLocal(); err != nil {
		t.Fatal(err)
	}
	if reloaded2.cached.TotalDownload != 1020*1024+bigDown {
		t.Fatalf(">10MiB delta did not flush immediately: got %d", reloaded2.cached.TotalDownload)
	}

	// Explicit Flush (used by node switch, mode switch, sleep, stop, exit) writes coalesced delta immediately.
	if err := s.AddTraffic(42, 84, "NodeA", 10_000, baseTime.Add(75*time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := s.Flush(); err != nil {
		t.Fatal(err)
	}
	reloaded3 := &TrafficStore{localOnly: true, filePath: path}
	if err := reloaded3.loadLocal(); err != nil {
		t.Fatal(err)
	}
	if reloaded3.cached.TotalUpload != 510*1024+1024+42 || reloaded3.cached.TotalDownload != 1020*1024+bigDown+84 {
		t.Fatalf("explicit Flush missed coalesced bytes: %+v", reloaded3.cached)
	}
}

func TestTrafficModeSwitchFlushesImmediatelyToDisk(t *testing.T) {
	var reads atomic.Int32
	ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PATCH" && r.URL.Path == "/configs" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.URL.Path == "/connections/summary" {
			step := reads.Add(1)
			_, _ = w.Write([]byte(`{"uploadTotal":` + string(rune('0'+step)) + `00,"downloadTotal":` + string(rune('0'+step)) + `000,"selected":{"节点选择":"NodeA"}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer ctrl.Close()

	dir := t.TempDir()
	svc := cloudTestService(t, dir, "")
	attachMockRunningCore(t, svc, ctrl, "https://sub.invalid")
	svc.tracker.Start()
	defer svc.tracker.Stop()

	if err := svc.mihomo.SetMode(t.Context(), "global"); err != nil {
		t.Fatal(err)
	}
	reloaded := &TrafficStore{localOnly: true, filePath: filepath.Join(dir, "local-usage.json")}
	if err := reloaded.loadLocal(); err != nil {
		t.Fatal(err)
	}
	if reloaded.cached.TotalUpload == 0 || reloaded.cached.TotalDownload == 0 {
		t.Fatalf("mode switch did not immediately flush local-usage.json: %+v", reloaded.cached)
	}
}

func TestFullLocalSubscriptionListRetriesCloudMigration(t *testing.T) {
	dir := t.TempDir()
	st := defaultSettings()
	for i := range maxSubscriptionProfiles {
		st.Subscriptions = append(st.Subscriptions, SubscriptionProfile{ID: fmt.Sprintf("sub-%d", i), Name: fmt.Sprintf("Local %d", i), Kind: "url", URL: fmt.Sprintf("https://local.example/%d", i)})
	}
	st.ActiveSubscriptionID = st.Subscriptions[0].ID
	st.LocalSubscriptionURL = st.Subscriptions[0].URL
	if err := NewSettingsStore(dir).save(st); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "cloud"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeJSONAtomic(filepath.Join(dir, legacyCloudPrefFile), legacyCloudPreference{Version: 1, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	const url = "https://legacy.example/list"
	if err := writeJSONAtomic(filepath.Join(dir, "cloud", legacyRemoteConfigFile), legacyRemoteConfigCache{SchemaVersion: 1, Config: RemoteControlConfig{Enabled: true, Version: 3, SubscriptionURL: url}}); err != nil {
		t.Fatal(err)
	}
	s := cloudTestService(t, dir, "")
	if s.hasCloudMigrationMarker() {
		t.Fatal("premature completion")
	}
	st.Subscriptions = st.Subscriptions[:len(st.Subscriptions)-1]
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	again := cloudTestService(t, dir, "")
	snap := callSnapshot(t, again, "getSnapshot", "[]")
	if snap.SubscriptionURL != url || len(snap.Subscriptions) != maxSubscriptionProfiles || !again.hasCloudMigrationMarker() {
		t.Fatal("migration was not retried")
	}
}
