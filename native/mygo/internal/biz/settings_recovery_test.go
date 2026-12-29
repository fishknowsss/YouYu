package biz

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestWriteFileAtomicRetriesTransientWindowsErrors(t *testing.T) {
	origRename, origDelays, origSleep := atomicRenameFn, atomicRenameDelays, atomicSleepFn
	t.Cleanup(func() {
		atomicRenameFn = origRename
		atomicRenameDelays = origDelays
		atomicSleepFn = origSleep
	})
	atomicRenameDelays = []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	var sleeps atomic.Int32
	atomicSleepFn = func(time.Duration) { sleeps.Add(1) }

	transient := errors.New("sharing violation")
	var attempts atomic.Int32
	atomicRenameFn = func(src, dst string) error {
		if attempts.Add(1) <= 2 {
			return transient
		}
		return os.Rename(src, dst)
	}

	dir := t.TempDir()
	dst := filepath.Join(dir, "settings.json")
	tmp := filepath.Join(dir, "tmp-file")
	if err := os.WriteFile(tmp, []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := renameFileAtomic(tmp, dst, func(err error) bool { return errors.Is(err, transient) }); err != nil {
		t.Fatalf("renameFileAtomic did not recover after transient errors: %v", err)
	}
	if attempts.Load() != 3 || sleeps.Load() != 2 {
		t.Fatalf("unexpected retry counts: attempts=%d sleeps=%d", attempts.Load(), sleeps.Load())
	}
	if data, err := os.ReadFile(dst); err != nil || string(data) != "ok" {
		t.Fatalf("target file content mismatch: %q err=%v", string(data), err)
	}

	// Existing directory target must fail fast without retrying.
	attempts.Store(0)
	sleeps.Store(0)
	if err := os.WriteFile(tmp, []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := renameFileAtomic(tmp, dir, func(err error) bool { return errors.Is(err, transient) }); err == nil {
		t.Fatal("expected error renaming onto directory")
	}
	if attempts.Load() != 1 || sleeps.Load() != 0 {
		t.Fatalf("directory target should not retry: attempts=%d sleeps=%d", attempts.Load(), sleeps.Load())
	}

	// Reverse Windows restore field order.
	if got := windowsProxyRestoreFields(3); !slices.Equal(got, []string{"ProxyEnable", "ProxyOverride", "ProxyServer"}) {
		t.Fatalf("windowsProxyRestoreFields(3) = %v", got)
	}
	if got := windowsProxyRestoreFields(2); !slices.Equal(got, []string{"ProxyOverride", "ProxyServer"}) {
		t.Fatalf("windowsProxyRestoreFields(2) = %v", got)
	}
	if got := windowsProxyRestoreFields(1); !slices.Equal(got, []string{"ProxyServer"}) {
		t.Fatalf("windowsProxyRestoreFields(1) = %v", got)
	}
}

func TestLegacySettingsWithRemovedGroupSelectionsLoadsCleanly(t *testing.T) {
	dataDir := t.TempDir()
	legacyJSON := `{
  "settingsVersion": 6,
  "subscriptionUrl": "https://sub.example.invalid/profile.yaml",
  "controllerSecret": "0123456789abcdef0123456789abcdef",
  "mode": "rule",
  "strategy": "manual",
  "ruleProfile": "ruleset",
  "selectedNode": "JP-01",
  "adBlockEnabled": false,
  "favoriteNodes": ["JP-01", "US-01"],
  "userRules": [
    {"id": "rule-1", "type": "DOMAIN-SUFFIX", "value": "example.org", "action": "DIRECT"}
  ],
  "policyGroupSelections": {"AI": "US-01", "国际媒体": "DIRECT"},
  "groupSelections": {"AI": "Node A"}
}`
	if err := os.WriteFile(filepath.Join(dataDir, "settings.json"), []byte(legacyJSON), 0600); err != nil {
		t.Fatal(err)
	}

	store := NewSettingsStore(dataDir)
	loaded, err := store.Read()
	if err != nil {
		t.Fatalf("legacy settings.json with removed group selection keys failed to load: %v", err)
	}
	if loaded.SubscriptionURL != "https://sub.example.invalid/profile.yaml" ||
		loaded.Mode != "rule" ||
		loaded.Strategy != "manual" ||
		loaded.RuleProfile != "ruleset" ||
		loaded.SelectedNode != "JP-01" ||
		loaded.AdBlockEnabled != false ||
		!slices.Equal(loaded.FavoriteNodes, []string{"JP-01", "US-01"}) ||
		len(loaded.UserRules) != 1 || loaded.UserRules[0].Value != "example.org" {
		t.Fatalf("legacy settings fields were not preserved cleanly: %+v", loaded)
	}

	svc, err := NewService(Options{DataDir: dataDir, ResourcesDir: t.TempDir(), Platform: testPlatform()})
	if err != nil {
		t.Fatalf("NewService failed with legacy settings.json: %v", err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	snap := callSnapshot(t, svc, "getSnapshot", "[]")
	if snap.RuleProfile != "ruleset" || snap.Features.AdBlockEnabled != false || len(snap.UserRules) != 1 {
		t.Fatalf("snapshot mismatch after loading legacy settings.json: %+v", snap)
	}
}

func TestResetSettingsPreservesUserAssetsAndHandlesCloudLockAndRunningRollback(t *testing.T) {
	dir := t.TempDir()
	var notifiedMu sync.Mutex
	var notified []AppSettings
	svc, err := NewService(Options{
		DataDir:      dir,
		ResourcesDir: t.TempDir(),
		AppVersion:   "2.3.5",
		Platform:     testPlatform(),
		OnSettingsChanged: func(st AppSettings) {
			notifiedMu.Lock()
			notified = append(notified, st)
			notifiedMu.Unlock()
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()

	// Seed rich user assets and non-default preferences.
	callSnapshot(t, svc, "saveSubscriptionProfile", `[{"name":"主力","kind":"url","url":"https://sub.example/main","activate":true}]`)
	callSnapshot(t, svc, "saveSubscriptionProfile", `[{"name":"备用","kind":"url","url":"https://sub.example/backup","activate":false}]`)
	callSnapshot(t, svc, "toggleFavoriteNode", `["日本 01"]`)
	callSnapshot(t, svc, "addUserRule", `[{"type":"DOMAIN-SUFFIX","value":"openai.com","action":"PROXY"}]`)
	if err := svc.traffic.AddTraffic(1234, 5678, "日本 01", 1000, time.Now()); err != nil {
		t.Fatal(err)
	}
	st, _ := svc.settings.Read()
	st.Strategy = "manual"
	st.SelectedNode = "日本 01"
	if err := svc.settings.save(st); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, svc, "saveSettings", `[{"mode":"global","ruleProfile":"subscription","systemProxyEnabled":false,"adBlockEnabled":false,"allowLan":true,"customMixedPort":17899,"closeConnectionsOnNodeSwitch":false,"autoConnectOnLaunch":true,"desktopPetEnabled":false,"closeBehavior":"quit","menuBarDisplay":"speed","themePreference":"dark","subscriptionRefreshIntervalHours":24,"delayTestTarget":"cloudflare","delayTestTimeoutMs":5000},"advanced-save"]`)

	beforeReset := callSnapshot(t, svc, "getSnapshot", "[]")
	if beforeReset.Features.DesktopPetEnabled || beforeReset.Features.DelayTestTarget != "cloudflare" || beforeReset.Features.DelayTestTimeoutMs != 5000 {
		t.Fatalf("non-default settings not applied before reset: %+v", beforeReset.Features)
	}

	// Reset settings while stopped.
	afterReset := callSnapshot(t, svc, "resetSettings", `[]`)
	def := defaultFeatureSettings()
	if afterReset.Mode != "rule" || afterReset.RuleProfile != "ruleset" || afterReset.Features != def {
		t.Fatalf("resetSettings did not restore defaults: mode=%q rule=%q features=%+v want=%+v", afterReset.Mode, afterReset.RuleProfile, afterReset.Features, def)
	}
	if len(afterReset.Subscriptions) != 2 || afterReset.ActiveSubscriptionID != beforeReset.ActiveSubscriptionID || afterReset.SubscriptionURL != "https://sub.example/main" {
		t.Fatalf("resetSettings altered subscriptions: %+v", afterReset.Subscriptions)
	}
	if !slices.Equal(afterReset.FavoriteNodes, []string{"日本 01"}) || len(afterReset.UserRules) != 1 {
		t.Fatalf("resetSettings altered favorites or userRules: fav=%v rules=%+v", afterReset.FavoriteNodes, afterReset.UserRules)
	}
	if afterReset.Strategy != "manual" || afterReset.CurrentNode != "日本 01" {
		t.Fatalf("resetSettings altered selection: strategy=%q current=%q", afterReset.Strategy, afterReset.CurrentNode)
	}
	if afterReset.Traffic.TotalUpload != 1234 || afterReset.Traffic.TotalDownload != 5678 {
		t.Fatalf("resetSettings altered traffic ledger: %+v", afterReset.Traffic)
	}
	notifiedMu.Lock()
	lastNotified := notified[len(notified)-1]
	notifiedMu.Unlock()
	if !lastNotified.DesktopPetEnabled {
		t.Fatal("resetSettings did not notify DesktopPetEnabled=true via OnSettingsChanged")
	}
	targets, timeoutMs := svc.mihomo.delayTestConfig()
	if len(targets) != 2 || timeoutMs != 2000 {
		t.Fatalf("resetSettings did not reset mihomo delay test config: targets=%v timeout=%d", targets, timeoutMs)
	}

	// Verify running hot reset + rollback when controller rejects PATCH /configs.
	var failPatch atomic.Bool
	var lastPatchedMode atomic.Value
	ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPatch && r.URL.Path == "/configs" {
			if failPatch.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				return true
			}
			var body struct{ Mode string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			lastPatchedMode.Store(body.Mode)
			w.WriteHeader(http.StatusNoContent)
			return true
		}
		return false
	})
	defer ctrl.Close()
	attachMockRunningCore(t, svc, ctrl, "https://sub.example/main")
	callSnapshot(t, svc, "saveSettings", `[{"mode":"direct","desktopPetEnabled":false,"delayTestTarget":"gstatic","delayTestTimeoutMs":3000},"advanced-save"]`)

	// Failing PATCH /configs must roll back resetSettings cleanly without modifying saved settings.
	failPatch.Store(true)
	if _, err := svc.Dispatch(context.Background(), "resetSettings", []byte("[]")); err == nil {
		t.Fatal("expected resetSettings to fail when controller PATCH fails")
	}
	rolledBack := callSnapshot(t, svc, "getSnapshot", "[]")
	if rolledBack.Mode != "direct" || rolledBack.Features.DesktopPetEnabled || rolledBack.Features.DelayTestTarget != "gstatic" {
		t.Fatalf("failed running resetSettings did not roll back: mode=%q features=%+v", rolledBack.Mode, rolledBack.Features)
	}

	// Succeeding running resetSettings applies mode=rule hot and resets preferences.
	failPatch.Store(false)
	liveReset := callSnapshot(t, svc, "resetSettings", `[]`)
	if liveReset.Mode != "rule" || !liveReset.Features.DesktopPetEnabled || liveReset.Features.DelayTestTarget != "auto" || liveReset.Features.DelayTestTimeoutMs != 2000 {
		t.Fatalf("running resetSettings did not apply: mode=%q features=%+v", liveReset.Mode, liveReset.Features)
	}
	if got, _ := lastPatchedMode.Load().(string); got != "rule" {
		t.Fatalf("running resetSettings did not patch mode=rule on controller: got %q", got)
	}
}

func TestLegacyHiddenPetMigratesToDesktopPetDisabled(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, settingsFileName), []byte(`{"settingsVersion":6,"mode":"rule","subscriptionUrl":"","ruleProfile":"subscription"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, petFileName), []byte(`{"Hidden":true,"X":100,"Y":100}`), 0600); err != nil {
		t.Fatal(err)
	}
	store := NewSettingsStore(dir)
	st, err := store.Read()
	if err != nil {
		t.Fatal(err)
	}
	if st.DesktopPetEnabled {
		t.Fatal("expected legacy hidden pet-position.json to migrate desktopPetEnabled=false")
	}
	// Reloading after disk persistence must keep desktopPetEnabled=false even if pet-position.json changes.
	reloaded, err := NewSettingsStore(dir).Read()
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.DesktopPetEnabled {
		t.Fatal("expected migrated desktopPetEnabled=false to persist on disk")
	}

	// Visible legacy pet or fresh profile still defaults to true.
	freshDir := t.TempDir()
	fresh, err := NewSettingsStore(freshDir).Read()
	if err != nil || !fresh.DesktopPetEnabled {
		t.Fatalf("expected fresh profile desktopPetEnabled=true, got %+v err=%v", fresh, err)
	}

	// PrepareProfile migration from legacy root -> v2 must preserve pet-position.json Hidden=true.
	migBase := t.TempDir()
	if err := os.WriteFile(filepath.Join(migBase, settingsFileName), []byte(`{"settingsVersion":6,"mode":"rule","subscriptionUrl":"","ruleProfile":"subscription"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(migBase, petFileName), []byte(`{"Hidden":true,"X":100,"Y":100}`), 0600); err != nil {
		t.Fatal(err)
	}
	v2Dir, err := PrepareProfile(t.Context(), migBase)
	if err != nil {
		t.Fatal(err)
	}
	migrated, err := NewSettingsStore(v2Dir).Read()
	if err != nil {
		t.Fatal(err)
	}
	if migrated.DesktopPetEnabled {
		t.Fatalf("PrepareProfile lost legacy Hidden=true pet state: %+v", migrated.FeatureSettings)
	}
}
