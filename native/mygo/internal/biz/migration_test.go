package biz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func saveFixture(t *testing.T, dir, name string, v any) {
	t.Helper()
	if err := writeJSONAtomic(filepath.Join(dir, name), v); err != nil {
		t.Fatal(err)
	}
}

func readFixture(t *testing.T, dir, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestProfileMigrationAndRollbackInputs(t *testing.T) {
	base := t.TempDir()
	ts := time.Date(2026, 12, 13, 18, 1, 0, 0, time.UTC)
	day := BeijingDateKey(ts)
	applied, missing, batch := newUUID(), newUUID(), newUUID()
	seed := newUUID()
	identity := legacyTrafficIdentity{UserID: "u", DeviceID: "device", Name: "A", VerificationStatus: "verified"}
	ledger := trafficFile{Version: 4, DeviceSeed: seed, Identity: &identity,
		TotalUpload: 50, TotalDownload: 100, PendingUpload: 20, PendingDownload: 40,
		PendingReport:     &pendingTrafficReport{ID: batch, Upload: 10, Download: 11, ReportedAt: formatISOMillis(ts)},
		AppliedJournalIDs: []string{applied}, Daily: map[string]trafficDay{day: {Upload: 50, Download: 100}}}
	saveFixture(t, base, "traffic.json", ledger)
	saveFixture(t, base, "traffic-journal.json", trafficJournal{Version: 1, Entries: []journalEntry{
		{ID: applied, Upload: 50, Download: 100, RecordedAt: ts},
		{ID: missing, Upload: 5, Download: 7, NodeName: "node", Duration: 2000, RecordedAt: ts},
	}})
	saveFixture(t, base, "remote-config.json", legacyRemoteConfigCache{SchemaVersion: 1, Config: RemoteControlConfig{Enabled: true, SubscriptionURL: "https://cloud-rescued.invalid/sub"}})
	saveFixture(t, base, "settings.json.bak", map[string]any{"settingsVersion": 6, "subscriptionUrl": "https://local.invalid/list", "remoteSubscriptionUrl": "https://cloud.invalid/old", "controllerSecret": "not-shared-old-secret", "mode": "global", "ruleProfile": "subscription", "petWindow": map[string]int{"x": -150, "y": 333}})
	if err := os.WriteFile(filepath.Join(base, "settings.json"), []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	saveFixture(t, base, "cloud.json", map[string]any{"version": 1, "enabled": true})
	saveFixture(t, base, "not-allowed.json", true)
	files, err := os.ReadDir(base)
	if err != nil {
		t.Fatal(err)
	}
	original := map[string][]byte{}
	for _, e := range files {
		original[e.Name()] = readFixture(t, base, e.Name())
	}
	dir, err := PrepareProfile(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"cloud.json", "not-allowed.json", "cloud/traffic.json", "cloud/remote-config.json", "traffic-journal.json", "settings.json.bak"} {
		if _, err = os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatalf("imported %s", name)
		}
	}
	var record migrationRecord
	if err = json.Unmarshal(readFixture(t, dir, "migration.json"), &record); err != nil || record.JournalEntries != 1 || len(record.Recovered) != 1 {
		t.Fatal("migration record", err)
	}
	localRaw := readFixture(t, dir, "local-usage.json")
	if bytes.Contains(localRaw, []byte(seed)) || bytes.Contains(localRaw, []byte(batch)) {
		t.Fatal("account secret in local ledger")
	}
	var local trafficFile
	if json.Unmarshal(localRaw, &local) != nil || local.TotalUpload != 55 || local.TotalDownload != 107 || local.PendingUpload != 0 || local.NodeUsage["node"].DurationMs != 2000 || local.Daily[day].Download != 107 {
		t.Fatal("incorrect local history")
	}
	var pos PetWindowPosition
	if json.Unmarshal(readFixture(t, dir, "pet-position.json"), &pos) != nil || pos.X != -150 || pos.Y != 333 {
		t.Fatal("pet position")
	}
	settings, err := NewSettingsStore(dir).Read()
	if err != nil || settings.SubscriptionURL != "https://cloud-rescued.invalid/sub" || settings.Mode != "global" || settings.RuleProfile != "subscription" || settings.ControllerSecret == "not-shared-old-secret" {
		t.Fatalf("settings migration failed: err=%v sub=%q", err, settings.SubscriptionURL)
	}
	s := cloudTestService(t, dir, "")
	snap := callSnapshot(t, s, "getSnapshot", "[]")
	if snap.Traffic.TotalUpload != 55 {
		t.Fatal("unexpected local traffic after migration")
	}
	s.recordTraffic(1, 2, "node", 100, ts)
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := PrepareProfile(context.Background(), base)
	if err != nil || again != dir {
		t.Fatal("reentry", err)
	}
	if json.Unmarshal(readFixture(t, dir, "local-usage.json"), &local) != nil || local.TotalUpload != 56 || local.TotalDownload != 109 {
		t.Fatal("legacy data imported twice")
	}
	for name, data := range original {
		if !bytes.Equal(data, readFixture(t, base, name)) {
			t.Fatalf("old file changed: %s", name)
		}
	}
}

func TestPetPreferencesAreOptional(t *testing.T) {
	base := t.TempDir()
	saveFixture(t, base, "settings.json", map[string]any{"settingsVersion": 6, "subscriptionUrl": "https://local.invalid/nodes"})
	saveFixture(t, base, petFileName, nil)
	dir, err := PrepareProfile(t.Context(), base)
	if err != nil {
		t.Fatal(err)
	}
	var file PetSettings
	prefs, err := file.Load(dir)
	if err != nil || prefs == nil || !prefs.Hidden || string(readFixture(t, base, petFileName)) != "null\n" ||
		!bytes.Contains(readFixture(t, dir, "migration.json"), []byte(`"skippedFiles":["pet-position.json"]`)) ||
		!bytes.Contains(readFixture(t, dir, "settings.json"), []byte("local.invalid/nodes")) {
		t.Fatal("optional position blocked migration or was overwritten", err)
	}
	path := filepath.Join(dir, petFileName)
	if err = os.WriteFile(path, []byte("{truncated"), 0600); err != nil {
		t.Fatal(err)
	}
	if prefs, err = file.Load(dir); err == nil || prefs != nil || string(readFixture(t, dir, petFileName)) != "{truncated" {
		t.Fatal("did not preserve bad position")
	}
	next := PetPreferences{X: -100, Y: 98, Display: "screen"}
	if err = file.Save(next); err != nil {
		t.Fatal(err)
	}
	backups, _ := filepath.Glob(path + ".damaged-*")
	if len(backups) != 1 || string(readFixture(t, dir, filepath.Base(backups[0]))) != "{truncated" {
		t.Fatal("lost original")
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = file.Save(next); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("unchanged prefs rewritten")
	}
	if prefs, err = file.Load(dir); err != nil || prefs == nil || *prefs != next {
		t.Fatal("failed to restore new position")
	}
}

func TestMigrationProtectsPendingCredentialAndLocalOnlyData(t *testing.T) {
	base := t.TempDir()
	seed := newUUID()
	saveFixture(t, base, "settings.json", map[string]any{"subscriptionUrl": "https://local.invalid/old", "ruleProfile": "smart"})
	saveFixture(t, base, "traffic.json", map[string]any{"version": 4, "deviceSeed": seed, "pendingUpload": 42, "identity": map[string]any{"userId": "u", "deviceId": "d", "verificationStatus": "pending", "deviceName": "旧设备"}, "pendingRegistration": map[string]any{"name": "A", "encryptedPassphrase": "opaque-v1-credential", "passphrase": "plaintext-must-not-be-copied"}})
	saveFixture(t, base, "pet-position.json", map[string]any{"X": 1, "Y": 2, "Hidden": true})
	dir, err := PrepareProfile(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "cloud", "traffic.json")); !os.IsNotExist(err) {
		t.Fatal("v1 cloud ledger should not be copied into v2")
	}
	localRaw := readFixture(t, dir, "local-usage.json")
	if bytes.Contains(localRaw, []byte(seed)) || bytes.Contains(localRaw, []byte("opaque-v1-credential")) || bytes.Contains(localRaw, []byte("plaintext-must-not-be-copied")) {
		t.Fatal("credential leaked into local usage")
	}
	if !bytes.Contains(readFixture(t, dir, "pet-position.json"), []byte("true")) {
		t.Fatal("pet hidden state not preserved")
	}
	settings, err := NewSettingsStore(dir).Read()
	if err != nil || settings.RuleProfile != "subscription" {
		t.Fatal("historical smart routing")
	}
	service := cloudTestService(t, dir, "")
	if snap := callSnapshot(t, service, "getSnapshot", "[]"); snap.RuleProfile != "subscription" {
		t.Fatal("unexpected ruleProfile", snap.RuleProfile)
	}
}

func TestRollbackWithActiveLegacyProxy(t *testing.T) {
	base := t.TempDir()
	dir, err := PrepareProfile(t.Context(), base)
	if err != nil {
		t.Fatal(err)
	}
	p := testPlatform()
	s, err := NewService(Options{DataDir: dir, Platform: p})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	path := filepath.Join(base, filepath.Base(s.proxyRec))
	if err := os.WriteFile(path, []byte("older ownership"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.startLocked(t.Context()); !errors.Is(err, errLegacyProxy) {
		t.Fatalf("did not block a legacy claim: %v", err)
	}
	if v, err := os.ReadFile(path); err != nil || string(v) != "older ownership" || p.claims.Load() != 0 {
		t.Fatal("changed legacy proxy")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := s.startLocked(t.Context()); errors.Is(err, errLegacyProxy) {
		t.Fatal("cached stale ownership")
	}
}

func TestMigrationIsAtomicAndRejectsFutureSchema(t *testing.T) {
	for _, name := range []string{"cancel", "newer", "busy", "malformed", "duplicate"} {
		t.Run(name, func(t *testing.T) {
			base := t.TempDir()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			switch name {
			case "cancel":
				cancel()
			case "newer":
				saveFixture(t, base, "settings.json", map[string]int{"settingsVersion": 42})
				saveFixture(t, base, "settings.json.bak", map[string]int{"settingsVersion": 6})
			case "malformed":
				saveFixture(t, base, "traffic.json", map[string]int{"version": 4, "pendingUpload": -1})
			case "busy":
				saveFixture(t, base, "system-proxy-ownership.json", true)
			case "duplicate":
				entry := journalEntry{ID: newUUID(), RecordedAt: time.Now(), Upload: 7}
				saveFixture(t, base, "traffic-journal.json", trafficJournal{Version: 1, Entries: []journalEntry{entry, entry}})
			}
			if _, err := PrepareProfile(ctx, base); err == nil {
				t.Fatal("unsafe import")
			}
			if _, err := os.Stat(filepath.Join(base, "v2")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("partial profile")
			}
			if matches, _ := filepath.Glob(filepath.Join(base, ".v2-import-*")); len(matches) != 0 {
				t.Fatal("partial data left behind")
			}
		})
	}
}
