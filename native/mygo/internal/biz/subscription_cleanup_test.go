package biz

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSubscriptionCleanupProtectsScopedAndUnmanagedFiles(t *testing.T) {
	m := NewMihomoProcess("", t.TempDir(), testPlatform(), nil, nil)
	dir := m.workDir()
	const address = "https://example.org/sub?token=shared"
	st := AppSettings{LocalSubscriptionURL: address}
	write := func(path, body string) {
		t.Helper()
		if err := writeFileAtomic(filepath.Join(dir, path), []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	check := func(path string, exists bool) {
		t.Helper()
		_, err := os.Lstat(filepath.Join(dir, path))
		if exists && err != nil || !exists && !os.IsNotExist(err) {
			t.Fatalf("%s expected exists=%v, got %v", path, exists, err)
		}
	}
	const raw = "proxy-providers: {one: {type: http, url: 'https://example.org/one'}}\nrule-providers: {two: {type: http, format: mrs, url: 'https://example.org/two'}}\nrules: []\n"
	cfg := parseSubscription([]byte(raw))
	scopeProxyProviders(cfg, address, "")
	scopeRuleProviders(cfg, address)
	proxy := cfg["proxy-providers"].(map[string]any)["one"].(map[string]any)["path"].(string)
	rule := cfg["rule-providers"].(map[string]any)["two"].(map[string]any)["path"].(string)
	live := "rule-providers/youyu-" + strings.Repeat("a", 64) + ".txt"
	write(subscriptionCacheName(address), raw)
	for _, path := range []string{proxy, rule, live, "providers/personal.yaml", "rule-providers/managed.mrs"} {
		write(path, "fixture")
	}
	write("config.yaml", live)
	m.cmd = &exec.Cmd{}
	m.ports.ControllerPort = 12345
	m.loadedSubURL = address
	if err := m.pruneSubscriptions(st, st); err != nil {
		t.Fatal(err)
	}
	check(proxy, true)
	check(rule, true)
	write(subscriptionCacheName(address), "proxies: [{name: next, type: direct}]")
	if err := m.pruneSubscriptions(st, st); err != nil {
		t.Fatal(err)
	}
	check(proxy, false)
	check(rule, false)
	check(live, true)
	m.uncertainConfig = true
	write(proxy, "rollback pending")
	if err := m.pruneSubscriptions(st, AppSettings{}); err != nil {
		t.Fatal(err)
	}
	check(proxy, true)
	check(subscriptionCacheName(address), true)
	m.cmd = nil
	if err := m.pruneSubscriptions(AppSettings{}, AppSettings{}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{proxy, rule, live, "config.yaml", subscriptionCacheName(address)} {
		check(path, false)
	}
	check("providers/personal.yaml", true)
	check("rule-providers/managed.mrs", true)
}

func TestLiveSubscriptionDraftFailureRefreshAndRollback(t *testing.T) {
	t.Parallel()
	var body atomic.Value
	old, next, bad := "socks5://u:old@127.0.0.1:1#A", "socks5://u:next@127.0.0.1:1#B", "socks5://u:rejected@127.0.0.1:1#C"
	body.Store(old)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body.Load()) }))
	defer server.Close()
	s, platform := realCore(t)
	dir := s.mihomo.workDir()
	address := server.URL + "/first?token=private"
	cache := subscriptionCacheName(address)
	provider := func(raw string) string { return fmt.Sprintf("provider-%x.txt", sha256.Sum256([]byte(raw))) }
	check := func(path, want string) {
		t.Helper()
		got, err := os.ReadFile(filepath.Join(dir, path))
		if want == "" && !os.IsNotExist(err) || want != "" && (err != nil || !bytes.Contains(got, []byte(want))) {
			t.Fatalf("unexpected contents for %s, error %v", path, err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.platform = &canceledClaim{PlatformAdapter: platform, cancel: cancel}
	rule := "subscription"
	draft := AppSettingsInput{SubscriptionURL: &address, RuleProfile: &rule}
	if _, err := s.saveSettings(ctx, draft, "easy-start"); !errors.Is(err, context.Canceled) {
		t.Fatal("claim was not canceled", err)
	}
	check(cache, "")
	check("config.yaml", "")
	check(provider(old), "")
	s.platform = platform
	if _, err := s.saveSettings(t.Context(), draft, "easy-start"); err != nil {
		t.Fatal(err)
	}
	check(cache, old)
	check(provider(old), old)
	body.Store(next)
	callSnapshot(t, s, "updateSubscription", "[]")
	check(cache, next)
	check("config.yaml", provider(next))
	check(provider(next), next)
	check(provider(old), "")

	st, err := s.CurrentSettings()
	if err != nil {
		t.Fatal(err)
	}
	body.Store(bad)
	refused := errors.New("settings unavailable")
	s.lifecycleMu.Lock()
	err = s.reloadSubscription(t.Context(), st, refreshSubscription, func() error { return refused }, nil)
	s.lifecycleMu.Unlock()
	if !errors.Is(err, refused) || !s.isRunning() {
		t.Fatal("rejected transaction failed to roll back", err)
	}
	check(cache, next)
	check("config.yaml", provider(next))
	check(provider(next), next)
	check(provider(bad), "")
	callSnapshot(t, s, "deleteSubscriptionProfile", fmt.Sprintf("[%q]", st.ActiveSubscriptionID))
	check(cache, "")
	check("config.yaml", "")
	check(provider(next), "")
}

func TestQuotaRecoversFromEitherWriteFailureAndCannotTrapExit(t *testing.T) {
	dir := t.TempDir()
	open := func(deferInstall bool) *Service {
		t.Helper()
		s, err := NewService(Options{DataDir: dir, Platform: testPlatform(), DeferSettingsUpgrade: deferInstall})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := s.Close(); err != nil {
				t.Error(err)
			}
		})
		return s
	}
	address := "https://example.org/sub?token=private"
	s := open(false)
	st, err := s.settings.Update(AppSettingsInput{SubscriptionURL: &address})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	accept := func(total int64) {
		t.Helper()
		s.mihomo.lastAcceptedMeta = &subscriptionAcceptedMeta{sourceKey: address, userinfo: &SubscriptionUserinfo{Total: &total}, fetched: true, at: at}
		s.recordAcceptedSubscriptionMetadata(st)
	}
	check := func(total int64) {
		t.Helper()
		snap := callSnapshot(t, s, "getSnapshot", "[]")
		if len(snap.Subscriptions) != 1 || !userinfoEqual(snap.SubscriptionUserinfo, &SubscriptionUserinfo{Total: &total}) || !userinfoEqual(snap.SubscriptionUserinfo, snap.Subscriptions[0].Userinfo) {
			t.Fatal("home and settings must both use the latest quota")
		}
	}
	accept(1)
	blocked := filepath.Join(dir, "not-a-directory")
	if err = os.WriteFile(blocked, nil, 0600); err != nil {
		t.Fatal(err)
	}
	s.userinfoCache.filePath = filepath.Join(blocked, "userinfo")
	accept(2)
	check(2)
	if err = s.Close(); err != nil {
		t.Fatal("failed optional cache write blocked exit", err)
	}
	s = open(false)
	check(2)
	s.settings.filePath = filepath.Join(blocked, "settings")
	accept(3)
	check(3)
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s = open(true)
	check(3)
	checkDisk := func(total int64) {
		stored, err := NewSettingsStore(dir).Read()
		if err != nil || !userinfoEqual(stored.Subscriptions[0].Userinfo, &SubscriptionUserinfo{Total: &total}) {
			t.Fatal("wrong persisted quota", total, err)
		}
	}
	checkDisk(2)
	if err = s.ConfirmInstallation(); err != nil {
		t.Fatal(err)
	}
	checkDisk(3)
}

func TestSubscriptionStopsWhenControllerRollbackIsUncertain(t *testing.T) {
	var puts atomic.Int32
	ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != http.MethodPut || r.URL.Path != "/configs" {
			return false
		}
		puts.Add(1)
		http.Error(w, "controller interrupted", http.StatusServiceUnavailable)
		return true
	})
	s := isolatedService(t, t.TempDir())
	callSnapshot(t, s, "saveSettings", `[{"subscriptionUrl":"https://example.org/old","ruleProfile":"subscription"},"advanced-save"]`)
	attachMockRunningCore(t, s, ctrl, "https://example.org/old")
	links := "socks5://u:rejected@127.0.0.1:1#new"
	_, err := s.saveSubscriptionProfile(t.Context(), SubscriptionProfileInput{Name: "new", Kind: "manual", NodeLinks: links, Activate: true})
	if err == nil || puts.Load() != 2 || s.mihomo.IsRunning() {
		t.Fatal("failed rollback left a live unknown configuration", err, puts.Load())
	}
	for _, name := range []string{"config.yaml", fmt.Sprintf("provider-%x.txt", sha256.Sum256([]byte(links)))} {
		if _, err := os.Lstat(filepath.Join(s.mihomo.workDir(), name)); !os.IsNotExist(err) {
			t.Fatal("uncommitted configuration survived stop", err)
		}
	}
}

func TestSubscriptionCleanupAfterInterruptedRemoval(t *testing.T) {
	dir := t.TempDir()
	s := isolatedService(t, dir)
	const old = "https://example.org/old?token=private"
	const keep = "https://example.org/keep"
	before := callSnapshot(t, s, "saveSubscriptionProfile", fmt.Sprintf(`[{"kind":"url","name":"A","url":%q,"activate":true}]`, old))
	callSnapshot(t, s, "saveSubscriptionProfile", fmt.Sprintf(`[{"kind":"url","name":"B","url":%q}]`, keep))
	quota := &SubscriptionUserinfo{Total: new(int64(42))}
	work := s.mihomo.workDir()
	for _, url := range []string{old, keep} {
		if err := writeFileAtomic(filepath.Join(work, subscriptionCacheName(url)), []byte("fixture")); err != nil {
			t.Fatal(err)
		}
		if _, err := s.userinfoCache.Set(url, quota, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	// Simulate a locked storage location on both operating systems.
	if err := os.Rename(work, work+".locked"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(work, nil, 0600); err != nil {
		t.Fatal(err)
	}
	s.userinfoCache.filePath = filepath.Join(work, "userinfo")
	if _, err := s.deleteSubscriptionProfile(t.Context(), before.ActiveSubscriptionID); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(work); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(work+".locked", work); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(work, subscriptionCacheName(old))
	if _, err := os.Stat(path); err != nil {
		t.Fatal("fixture did not block cleanup", err)
	}
	reopened := isolatedService(t, dir)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("orphaned original retained", err)
	}
	if _, err := os.Stat(filepath.Join(work, subscriptionCacheName(keep))); err != nil {
		t.Fatal("surviving subscription removed", err)
	}
	cache := newSubscriptionUserinfoStore(dir)
	if cache.Get(old) != nil || !userinfoEqual(cache.Get(keep), quota) {
		t.Fatal("cache cleanup missed or crossed source boundaries")
	}
	again := callSnapshot(t, reopened, "saveSubscriptionProfile", fmt.Sprintf(`[{"kind":"url","name":"C","url":%q,"activate":true}]`, old))
	if again.SubscriptionUserinfo != nil {
		t.Fatal("re-adding a deleted URL resurrected its old quota")
	}
}

func TestSubscriptionCleanupWaitsForKnownOwnersAndInstallation(t *testing.T) {
	dir := t.TempDir()
	const source = "https://example.org/managed"
	path := filepath.Join(dir, "mihomo", subscriptionCacheName(source))
	if err := writeFileAtomic(path, []byte("fixture")); err != nil {
		t.Fatal(err)
	}
	if _, err := newSubscriptionUserinfoStore(dir).Set(source, &SubscriptionUserinfo{Total: new(int64(12))}, time.Now()); err != nil {
		t.Fatal(err)
	}
	check := func(keep bool) {
		t.Helper()
		_, err := os.Stat(path)
		if keep && err != nil || !keep && !os.IsNotExist(err) || (newSubscriptionUserinfoStore(dir).Get(source) != nil) != keep {
			t.Fatal("wrong cleanup decision", keep, err)
		}
	}
	s, err := NewService(Options{DataDir: dir, Platform: testPlatform(), DeferSettingsUpgrade: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	check(true)
	if err = s.ConfirmInstallation(); err != nil {
		t.Fatal(err)
	}
	check(false)
}

func TestSubscriptionLimitDoesNotTruncateExistingProfiles(t *testing.T) {
	dir := t.TempDir()
	st := defaultSettings()
	const known = "https://example.org/existing"
	st.Subscriptions = []SubscriptionProfile{{ID: "url", Name: "url", Kind: "url", URL: known}}
	for i := 1; i < maxSubscriptionProfiles; i++ {
		st.Subscriptions = append(st.Subscriptions, SubscriptionProfile{ID: fmt.Sprint(i), Name: fmt.Sprint(i), Kind: "manual", NodeLinks: "socks5://127.0.0.1:1#local"})
	}
	st.ActiveSubscriptionID = "1"
	settings := NewSettingsStore(dir)
	if err := settings.save(st); err != nil {
		t.Fatal(err)
	}
	address := "https://example.org/new"
	if _, err := settings.Update(AppSettingsInput{SubscriptionURL: &address}); err == nil {
		t.Fatal("accepted an extra profile")
	}
	loaded, err := NewSettingsStore(dir).Read()
	if err != nil || !settingsEqual(loaded, st) {
		t.Fatal("over-limit request changed existing data", err)
	}
	selected, err := settings.Update(AppSettingsInput{SubscriptionURL: new(known)})
	if err != nil || selected.ActiveSubscriptionID != "url" || len(selected.Subscriptions) != maxSubscriptionProfiles {
		t.Fatal("failed to reuse saved URL", err)
	}
	st.Subscriptions = append(st.Subscriptions, SubscriptionProfile{ID: "legacy", Name: "legacy", Kind: "url", URL: address})
	if err = settings.save(st); err != nil {
		t.Fatal(err)
	}
	s := isolatedService(t, dir)
	reset, err := s.resetSettings(t.Context())
	if err != nil || !profilesEqual(st.Subscriptions, reset.Subscriptions) {
		t.Fatal("lost a legacy source when opening or resetting preferences", err)
	}
}

func TestQuotaSnapshotsDuringRefresh(t *testing.T) {
	s := isolatedService(t, t.TempDir())
	const source = "https://example.org/concurrent"
	st, err := s.settings.Update(AppSettingsInput{SubscriptionURL: new(source)})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	accept := func(total int64) {
		s.lifecycleMu.Lock()
		defer s.lifecycleMu.Unlock()
		s.mihomo.mu.Lock()
		s.mihomo.lastAcceptedMeta = &subscriptionAcceptedMeta{sourceKey: source, userinfo: &SubscriptionUserinfo{Total: &total}, fetched: true, at: at}
		s.mihomo.mu.Unlock()
		s.recordAcceptedSubscriptionMetadata(st)
	}
	accept(1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := int64(2); i <= 10; i++ {
			accept(i)
		}
	}()
	defer func() { <-done }()
	var seen int64
	for range 32 {
		snap, err := s.ReadSnapshot(t.Context())
		if err != nil || len(snap.Subscriptions) != 1 || snap.SubscriptionUserinfo == nil || snap.SubscriptionUserinfo.Total == nil ||
			!userinfoEqual(snap.SubscriptionUserinfo, snap.Subscriptions[0].Userinfo) || *snap.SubscriptionUserinfo.Total < seen {
			t.Fatal("inconsistent quota during refresh", err)
		}
		seen = *snap.SubscriptionUserinfo.Total
		*snap.SubscriptionUserinfo.Total = -1
		if *snap.Subscriptions[0].Userinfo.Total != seen {
			t.Fatal("home and settings shared a mutable quota")
		}
	}
	<-done
	latest, err := s.settings.Read()
	if err != nil || !userinfoEqual(latest.Subscriptions[0].Userinfo, &SubscriptionUserinfo{Total: new(int64(10))}) ||
		!userinfoEqual(latest.Subscriptions[0].Userinfo, newSubscriptionUserinfoStore(s.opts.DataDir).Get(source)) {
		t.Fatal("final accepted quota was not persisted", err)
	}
}

func TestLiveColdStartKeepsLastWorkingSubscription(t *testing.T) {
	t.Parallel()
	cfg := func(name string) string {
		return fmt.Sprintf("proxies: [{name: %s, type: direct}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [%s]}]\nrules: [\"MATCH,节点选择\"]\n", name, name)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, cfg("new")) }))
	defer server.Close()
	s, platform := realCore(t)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = server.URL+"/sub", "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(s.mihomo.workDir(), subscriptionCacheName(st.LocalSubscriptionURL))
	if err := writeFileAtomic(cache, []byte(cfg("old"))); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.platform = &canceledClaim{PlatformAdapter: platform, cancel: cancel}
	_, err := s.Dispatch(ctx, "start", []byte("[]"))
	if !errors.Is(err, context.Canceled) || s.mihomo.IsRunning() {
		t.Fatal("claim not canceled", err)
	}
	server.Close()
	s.platform = platform
	if raw, err := os.ReadFile(cache); err != nil || string(raw) != cfg("old") || s.mihomo.lastAutoPort() != 0 || s.mihomo.lastAcceptedConfig(nil, false) != nil {
		t.Error("failed start published candidate", err)
	}
	if snap := callSnapshot(t, s, "start", "[]"); snap.CurrentNode != "old" {
		t.Fatal("offline start lost prior route", snap.CurrentNode)
	}
}
