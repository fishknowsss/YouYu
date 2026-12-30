package biz

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestRecoverSettingsAndRetrySettingsOnlyCloudSource(t *testing.T) {
	dir := t.TempDir()
	const remote = "https://cloud.invalid/once"
	p := persistedSettings{SettingsVersion: 7, RemoteSubscriptionURL: remote, ActiveSubscriptionID: "1", FavoriteNodes: []string{"favorite"}, SelectedNode: "favorite", Strategy: "manual", UserRules: []UserRule{{ID: "local", Type: "DOMAIN", Value: "example.org", Action: "DIRECT"}}}
	for i := range maxSubscriptionProfiles {
		p.Subscriptions = append(p.Subscriptions, SubscriptionProfile{ID: fmt.Sprint(i), Kind: "url", Name: "saved", URL: fmt.Sprintf("https://local.invalid/%d", i)})
	}
	path := filepath.Join(dir, settingsFileName)
	if err := writeJSONAtomic(path, p); err != nil {
		t.Fatal(err)
	}
	s := isolatedService(t, dir)
	if s.hasCloudMigrationMarker() {
		t.Fatal("marked full migration done")
	}
	if _, err := s.deleteSubscriptionProfile(t.Context(), "0"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	again := isolatedService(t, dir)
	snap := callSnapshot(t, again, "getSnapshot", "[]")
	if !again.hasCloudMigrationMarker() || !slices.ContainsFunc(snap.Subscriptions, func(p SubscriptionProfile) bool { return p.URL == remote }) || snap.ActiveSubscriptionID != "1" {
		t.Fatal("missing pending cloud source after recovery")
	}
	if err := again.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{truncated"), 0600); err != nil {
		t.Fatal(err)
	}
	restored, err := NewSettingsStore(dir).Read()
	if err != nil || len(restored.Subscriptions) != maxSubscriptionProfiles || restored.SelectedNode != "favorite" || !slices.Equal(restored.FavoriteNodes, p.FavoriteNodes) || len(restored.UserRules) != 1 {
		t.Fatal("lost selections or rules", err)
	}
	saved, _ := os.ReadFile(path)
	if bytes.Contains(saved, []byte("remoteSubscriptionUrl")) {
		t.Fatal("completed migration kept the legacy input")
	}
	damaged, _ := filepath.Glob(path + ".damaged-*")
	if len(damaged) != 1 {
		t.Fatal("missing damaged original")
	}
}

func checkSavedSources(t *testing.T, dir string, count int) {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "subscriptions", "*.source"))
	if err != nil || len(files) != count {
		t.Fatalf("expected %d saved sources, got %d: %v", count, len(files), err)
	}
}

func TestSubscriptionTransactionAndIsolation(t *testing.T) {
	dir := t.TempDir()
	s := isolatedService(t, dir)
	save := func(id, name string) AppSnapshot {
		t.Helper()
		snap, err := s.saveSubscriptionProfile(t.Context(), SubscriptionProfileInput{ID: id, Kind: "yaml", Name: name, YamlContent: "proxies: [{name: same, type: direct}]", Activate: true})
		if err != nil {
			t.Fatal(err)
		}
		return snap
	}
	a := save("", "A").ActiveSubscriptionID
	callSnapshot(t, s, "toggleFavoriteNode", `["same"]`)
	callSnapshot(t, s, "saveSettings", `[{"strategy":"manual","selectedNode":"same","aiExit":"fixed","aiNode":"same","customMixedPort":43210},"advanced-save"]`)
	st, _ := s.settings.Read()
	path := s.settings.filePath
	s.settings.filePath = dir
	for _, name := range []string{"same", "replacement"} {
		_, err := s.saveSubscriptionProfile(t.Context(), SubscriptionProfileInput{ID: a, Name: "replacement", Kind: "yaml", YamlContent: "proxies: [{name: " + name + ", type: direct}]"})
		if err == nil {
			t.Fatal("ignored rejected preference write")
		}
	}
	s.settings.filePath = path
	checkSavedSources(t, dir, 1)
	disk, _ := NewSettingsStore(dir).Read()
	body, err := readSubscriptionYAML(dir, *disk.ActiveSubscription())
	if err != nil || !settingsEqual(st, disk) || !bytes.Contains(body, []byte("same")) {
		t.Fatal("failed settings commit replaced original", err)
	}
	s.recordTraffic(2, 3, "same", 100, time.Now())
	b := save("", "B").ActiveSubscriptionID
	second, _ := s.settings.Read()
	if second.Strategy != "auto" || second.SelectedNode != "" || len(second.FavoriteNodes) > 0 || second.AIExit != "auto" || second.AINode != "" || second.CustomMixedPort != 43210 {
		t.Fatal("preferences crossed profiles")
	}
	s.recordTraffic(20, 30, "same", 200, time.Now())
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	s = isolatedService(t, dir)
	resumed, err := s.selectSubscriptionProfile(t.Context(), a)
	if err != nil || resumed.Strategy != "manual" || resumed.CurrentNode != "same" || len(resumed.FavoriteNodes) != 1 || resumed.Features.AINode != "same" || resumed.SubscriptionTraffic.TotalUpload != 2 || resumed.SubscriptionTraffic.NodeUsage.LongestUsed.DurationMs != 100 || resumed.Traffic.TotalUpload != 22 {
		t.Fatal("wrong active profile state after restart", err)
	}
	if _, err = s.resetSettings(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err = s.deleteSubscriptionProfile(t.Context(), b); err != nil {
		t.Fatal(err)
	}
	st, _ = s.settings.Read()
	if len(st.SubscriptionPreferences) != 0 || len(st.FavoriteNodes) != 1 || st.AINode != "same" || s.traffic.cached.Subscriptions[b] != nil {
		t.Fatal("deletion retained scoped state or reset erased history")
	}
	if _, err = os.Stat(subscriptionSourcePath(dir, *second.ActiveSubscription())); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("deleted original retained", err)
	}
}

func TestStagedYAMLReplacedBeforeRollback(t *testing.T) {
	dir := t.TempDir()
	s := isolatedService(t, dir)
	body := []byte("proxies: [{name: staged, type: direct}]")
	profile := SubscriptionProfile{ID: "fixture", Kind: "yaml", ContentHash: subscriptionDigest(body)}
	created, err := stageSubscriptionYAML(dir, profile, body)
	if err != nil || !created {
		t.Fatal("could not stage subscription", err)
	}
	path := subscriptionSourcePath(dir, profile)
	if err := writeFileAtomic(path, []byte("replaced")); err != nil {
		t.Fatal(err)
	}
	s.discardStagedYAML(profile)
	if data, err := os.ReadFile(path); err != nil || string(data) != "replaced" {
		t.Fatal("rollback removed unrelated data", err)
	}
}

func TestCanceledYAMLKeepsCommittedOriginal(t *testing.T) {
	dir := t.TempDir()
	s := isolatedService(t, dir)
	st := defaultSettings()
	st.RuleProfile = "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	original := SubscriptionProfileInput{Name: "local", Kind: "yaml", YamlContent: "proxies: [{name: JP-01, type: direct}]"}
	after, cancelAfter := context.WithCancel(t.Context())
	defer cancelAfter()
	s.opts.OnSettingsChanged = func(AppSettings) { cancelAfter() }
	s.mihomo.beginSwitch(false)
	_, err := s.saveSubscriptionProfile(after, original)
	s.mihomo.endSwitch()
	if !errors.Is(err, context.Canceled) {
		t.Fatal("expected cancellation while waiting for snapshot", err)
	}
	st, err = s.CurrentSettings()
	if err != nil || st.ActiveSubscription() == nil {
		t.Fatal("canceled snapshot lost committed settings", err)
	}
	before, cancelBefore := context.WithCancel(t.Context())
	defer cancelBefore()
	attachMockRunningCore(t, s, newMockController(t, func(_ http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPut && r.URL.Path == "/configs" {
			cancelBefore()
		}
		return false
	}), st.EffectiveSourceKey())
	replacement := SubscriptionProfileInput{ID: st.ActiveSubscriptionID, Name: "local", Kind: "yaml", YamlContent: "proxies: [{name: HK-01, type: direct}]"}
	if _, err := s.saveSubscriptionProfile(before, replacement); !errors.Is(err, context.Canceled) {
		t.Fatal("expected cancellation during reload", err)
	}
	data, err := os.ReadFile(subscriptionSourcePath(dir, *st.ActiveSubscription()))
	if err != nil || string(data) != original.YamlContent {
		t.Fatal("lost committed source", err)
	}
	checkSavedSources(t, dir, 1)
}

func TestLiveYAMLReimportOfflineAndRollback(t *testing.T) {
	s, _ := realCore(t)
	st := defaultSettings()
	st.RuleProfile = "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	save := func(id, node string) string {
		t.Helper()
		body := fmt.Sprintf("proxies: [{name: %s, type: direct}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [%s]}]\nrules: [\"MATCH,节点选择\"]", node, node)
		snap, err := s.saveSubscriptionProfile(t.Context(), SubscriptionProfileInput{ID: id, Kind: "yaml", Name: "local", YamlContent: body, Activate: true})
		if err != nil {
			t.Fatal(err)
		}
		return snap.ActiveSubscriptionID
	}
	id := save("", "first")
	if snap := callSnapshot(t, s, "start", "[]"); snap.CurrentNode != "first" {
		t.Fatal("initial selection", snap.CurrentNode)
	}
	s.rememberMeasurements(t.Context(), []NodeDelayResult{{Name: "first", TestState: "tested", Delay: 40}}, &NodeBandwidthResult{NodeName: "first", Mbps: 120})
	snap := callSnapshot(t, s, "stop", "[]")
	if len(snap.Nodes) != 1 || snap.Nodes[0].DelayCheckedAt == "" || snap.Nodes[0].BandwidthMbps != 120 {
		t.Fatal("missing offline measurements", snap.Nodes)
	}
	pre := callSnapshot(t, s, "selectNode", `["first"]`)
	if pre.Status != "stopped" || pre.CurrentNode != "first" || s.mihomo.IsRunning() {
		t.Fatal("offline selection started the core")
	}
	save(id, "second")
	snap = callSnapshot(t, s, "start", "[]")
	diff := snap.SubscriptionDiff
	if diff == nil || !diff.CanRestore || !slices.Equal(diff.Added, []string{"second"}) || !slices.Equal(diff.Removed, []string{"first"}) || diff.PreviousNode != "first" || diff.CurrentNode != "second" {
		t.Fatal("wrong diff", diff)
	}
	before := s.mihomo.Ports()
	const invalid = "proxies: [{name: rejected, type: unsupported}]"
	if _, err := s.saveSubscriptionProfile(t.Context(), SubscriptionProfileInput{ID: id, Name: "local", Kind: "yaml", YamlContent: invalid}); !errors.Is(err, errRejectedConfig) {
		t.Fatal("expected live YAML rejection", err)
	}
	checkSavedSources(t, s.opts.DataDir, 2)
	restored := callSnapshot(t, s, "restoreSubscription", fmt.Sprintf("[%q]", id))
	if restored.Status != "running" || restored.CurrentNode != "first" || before != s.mihomo.Ports() {
		t.Fatal("lost selection or listeners on rollback")
	}
	callSnapshot(t, s, "stop", "[]")
	if _, err := s.deleteSubscriptionProfile(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if files, _ := os.ReadDir(filepath.Join(s.opts.DataDir, "subscriptions")); len(files) != 0 {
		t.Fatal("history artifacts after deletion", len(files))
	}
}

func TestLivePendingLocalVersionAndOfflineChoice(t *testing.T) {
	for _, kind := range []string{"yaml", "manual"} {
		t.Run(kind, func(t *testing.T) {
			s, _ := realCore(t)
			st := defaultSettings()
			st.RuleProfile = "subscription"
			if err := s.settings.save(st); err != nil {
				t.Fatal(err)
			}
			in := SubscriptionProfileInput{Name: "local", Kind: kind, Activate: true}
			save := func(yaml, links string) AppSnapshot {
				t.Helper()
				in.YamlContent, in.NodeLinks = yaml, links
				snap, err := s.saveSubscriptionProfile(t.Context(), in)
				if err != nil {
					t.Fatal(err)
				}
				in.ID = snap.ActiveSubscriptionID
				return snap
			}
			save("proxies: [{name: old, type: direct}]", "socks5://127.0.0.1:1#old")
			callSnapshot(t, s, "start", "[]")
			save(`proxies: [{name: first, type: direct}, {name: choice, type: direct}]
proxy-groups: [{name: 节点选择, type: select, proxies: [first, choice]}]
rules: ["MATCH,节点选择"]`, "socks5://127.0.0.1:1#first\nsocks5://127.0.0.1:2#choice")
			s.rememberMeasurements(t.Context(), []NodeDelayResult{{Name: "choice", TestState: "tested", Delay: 47}}, nil)
			callSnapshot(t, s, "stop", "[]")
			callSnapshot(t, s, "selectNode", `["choice"]`)
			check := func(snap AppSnapshot, pending bool) {
				t.Helper()
				d := snap.SubscriptionDiff
				if d == nil || d.Pending != pending || !d.CanRestore || !pending && !slices.Equal(d.Removed, []string{"old"}) {
					t.Fatal("wrong recovery target", d)
				}
				if snap.Status != "stopped" || snap.CurrentNode != "choice" || !slices.ContainsFunc(snap.Nodes, func(n ProxyNode) bool {
					return n.Active && n.Name == "choice" && n.Delay == 47 && n.DelayCheckedAt != ""
				}) {
					t.Fatal("offline choice or dated measurements lost", snap.Status, snap.CurrentNode, snap.Nodes)
				}
			}
			check(callSnapshot(t, s, "updateSubscription", "[]"), false)
			check(save("proxies: [{name: bad, type: unsupported}]", "socks5://127.0.0.1:3#draft"), true)
			if kind == "yaml" {
				if _, err := s.Dispatch(t.Context(), "start", []byte("[]")); err == nil {
					t.Fatal("invalid YAML unexpectedly loaded")
				}
			}
			s.history.mu.Lock()
			s.history.active = nil
			s.history.mu.Unlock()
			check(callSnapshot(t, s, "getSnapshot", "[]"), true)
			snap := callSnapshot(t, s, "restoreSubscription", fmt.Sprintf("[%q]", in.ID))
			check(snap, false)
			if snap.Subscriptions[0].NodeCount != 2 {
				t.Fatal("draft node count persisted")
			}
			restore := fmt.Sprintf("[%q]", in.ID)
			old := callSnapshot(t, s, "restoreSubscription", restore)
			if old.Status != "stopped" || len(old.Nodes) != 1 || old.Nodes[0].Name != "old" {
				t.Fatalf("offline rollback lost the first catalog: %s %+v", old.Status, old.Nodes)
			}
			check(callSnapshot(t, s, "restoreSubscription", restore), false)
			snap = callSnapshot(t, s, "updateSubscription", `[{"requestId":"op-12345678"},"start"]`)
			if snap.Status != "running" || snap.CurrentNode != "choice" {
				t.Fatal("restored wrong version or lost offline selection", snap.Status, snap.CurrentNode)
			}
		})
	}
}

func TestLiveUnchangedOfflineRefreshPreservesProviderCatalog(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/providers" {
			fmt.Fprint(w, "proxies: [{name: remote, type: socks5, server: 127.0.0.1, port: 1}]")
			return
		}
		fmt.Fprintf(w, `proxies: [{name: local, type: direct}]
proxy-providers:
  routes: {type: http, url: 'http://%s/providers'}
proxy-groups: [{name: 节点选择, type: select, proxies: [local], use: [routes]}]
rules: ["MATCH,节点选择"]`, r.Host)
	}))
	t.Cleanup(server.Close)
	s, _ := realCore(t)
	st := defaultSettings()
	st.RuleProfile, st.LocalSubscriptionURL = "subscription", server.URL
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, s, "start", "[]")
	s.rememberMeasurements(t.Context(), []NodeDelayResult{{Name: "remote", TestState: "tested", Delay: 57}}, nil)
	callSnapshot(t, s, "stop", "[]")
	callSnapshot(t, s, "selectNode", `["remote"]`)
	snap := callSnapshot(t, s, "updateSubscription", "[]")
	if snap.SubscriptionDiff != nil || snap.CurrentNode != "remote" || len(snap.Nodes) != 2 || !slices.ContainsFunc(snap.Nodes, func(n ProxyNode) bool {
		return n.Active && n.Name == "remote" && n.Delay == 57 && n.DelayCheckedAt != ""
	}) {
		t.Fatal("offline validation replaced the provider catalog", snap.CurrentNode, snap.Nodes, snap.SubscriptionDiff)
	}
	if snap = callSnapshot(t, s, "start", "[]"); snap.CurrentNode != "remote" {
		t.Fatal("lost offline provider choice", snap.CurrentNode)
	}
}

func TestLiveURLRollbackRemainsOfflineUntilUpdate(t *testing.T) {
	var version atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := version.Add(1)
		fmt.Fprintf(w, "proxies: [{name: node-%d, type: direct}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [node-%d]}]\nrules: [\"MATCH,节点选择\"]", v, v)
	}))
	defer server.Close()
	s, _ := realCore(t)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = server.URL, "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	a := callSnapshot(t, s, "start", "[]")
	b := callSnapshot(t, s, "updateSubscription", "[]")
	if b.CurrentNode == a.CurrentNode || b.SubscriptionDiff == nil {
		t.Fatal("no update")
	}
	callSnapshot(t, s, "stop", "[]")
	snap := callSnapshot(t, s, "restoreSubscription", fmt.Sprintf("[%q]", b.ActiveSubscriptionID))
	if snap.Status != "stopped" || len(snap.Nodes) != 1 || snap.Nodes[0].Name != a.CurrentNode || version.Load() != 2 {
		t.Fatal("offline rollback connected or fetched")
	}
	snap = callSnapshot(t, s, "start", "[]")
	if snap.CurrentNode != a.CurrentNode || version.Load() != 2 {
		t.Fatal("rolled-back source overwritten on start")
	}
	snap = callSnapshot(t, s, "updateSubscription", "[]")
	if snap.CurrentNode != "node-3" {
		t.Fatal("explicit refresh ignored", snap.CurrentNode)
	}
}

func TestLiveSharedURLRestoreAndDelete(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := requests.Add(1)
		w.Header().Set("Subscription-Userinfo", fmt.Sprintf("total=100; download=%d", n))
		switch n {
		case 1:
			fmt.Fprint(w, "proxies: [{name: old, type: direct}]")
			return
		case 4:
			w.Header().Set("ETag", `"new"`)
		case 5:
			if r.Header.Get("If-None-Match") != `"new"` {
				t.Error("expected conditional request")
			}
			w.WriteHeader(http.StatusNotModified)
			return
		}
		fmt.Fprint(w, "proxies: [{name: new, type: direct}, {name: extra, type: direct}]")
	}))
	t.Cleanup(server.Close)
	s, _ := realCore(t)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = server.URL, "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	first := callSnapshot(t, s, "start", "[]")
	firstID := fmt.Sprintf("[%q]", first.ActiveSubscriptionID)
	callSnapshot(t, s, "updateSubscription", "[]")
	restored := callSnapshot(t, s, "restoreSubscription", firstID)
	other := callSnapshot(t, s, "saveSubscriptionProfile", fmt.Sprintf(`[{"kind":"url","name":"other","url":%q,"activate":true}]`, server.URL))
	pinned := other.Subscriptions[0]
	if pinned.NodeCount != 1 || pinned.UpdatedAt != restored.Subscriptions[0].UpdatedAt || pinned.Userinfo == nil || pinned.Userinfo.Download == nil || *pinned.Userinfo.Download != 3 {
		t.Errorf("wrong pinned version or shared quota: %+v", pinned)
	}
	selected := callSnapshot(t, s, "selectSubscriptionProfile", firstID)
	if len(selected.Nodes) != 1 || selected.CurrentNode != "old" || selected.Subscriptions[1].NodeCount != 2 {
		t.Fatal("wrong restored catalog", selected.Nodes)
	}
	fallback := callSnapshot(t, s, "deleteSubscriptionProfile", firstID)
	if len(fallback.Nodes) != 2 || fallback.ActiveSubscriptionID != other.ActiveSubscriptionID || requests.Load() != 3 {
		t.Fatal("deletion lost latest cache", fallback.Nodes, requests.Load())
	}
	for i, status := range []int{200, 304} {
		snap := callSnapshot(t, s, "saveSubscriptionProfile", fmt.Sprintf(`[{"kind":"url","name":"copy-%d","url":%q,"activate":true}]`, status, server.URL))
		if p := snap.Subscriptions[i+1]; requests.Load() != int32(4+i) || p.ID != snap.ActiveSubscriptionID || p.NodeCount != 2 || len(snap.Nodes) != 2 {
			t.Errorf("HTTP %d: %d requests, profile count %d, live nodes %d", status, requests.Load(), p.NodeCount, len(snap.Nodes))
		}
	}
}

func TestSubscriptionLedgerReplaysDeltaOncePerScope(t *testing.T) {
	dir := t.TempDir()
	store := localLedger(dir)
	if err := store.loadLocal(); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	historicalTraffic(t, store, now)
	for i := range 7 {
		if err := store.addSubscriptionTraffic("A", 1, 2, "same", 1000, now.Add(time.Duration(i)*10*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	store = localLedger(dir)
	if err := store.loadLocal(); err != nil {
		t.Fatal(err)
	}
	if err := store.addSubscriptionTraffic("B", 3, 4, "same", 500, now.Add(80*time.Second)); err != nil {
		t.Fatal(err)
	}
	store = localLedger(dir)
	if err := store.loadLocal(); err != nil {
		t.Fatal(err)
	}
	_, a := store.profileSnapshot(now, "A")
	_, b := store.profileSnapshot(now, "B")
	if a.TotalUpload != 7 || b.TotalUpload != 3 || a.NodeUsage.LongestUsed.DurationMs != 7000 || b.NodeUsage.LongestUsed.DurationMs != 500 {
		t.Fatal("mixed or double-applied subscription usage")
	}
}

func TestLiveOfflineLinkRefresh(t *testing.T) {
	var newer atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "socks5://127.0.0.1:1#A")
		if newer.Load() {
			fmt.Fprintln(w, "socks5://127.0.0.1:3#C")
		} else {
			fmt.Fprintln(w, "socks5://127.0.0.1:2#B")
		}
	}))
	t.Cleanup(server.Close)
	s, _ := realCore(t)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = server.URL, "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	initial := callSnapshot(t, s, "start", "[]")
	callSnapshot(t, s, "stop", "[]")
	newer.Store(true)
	checkPending := func(offline AppSnapshot) {
		t.Helper()
		d := offline.SubscriptionDiff
		if offline.Status != "stopped" || len(offline.Nodes) != 2 || offline.Nodes[1].Name != "B" || d == nil || !d.Pending || !d.CanRestore || len(d.Removed) != 0 {
			t.Fatalf("offline provider refresh: %s, nodes %v, diff %+v", offline.Status, offline.Nodes, d)
		}
	}
	checkPending(callSnapshot(t, s, "updateSubscription", "[]"))
	checkPending(callSnapshot(t, s, "updateSubscription", "[]"))
	s = reopenDelivery(t, s)
	checkPending(callSnapshot(t, s, "getSnapshot", "[]"))
	restored := callSnapshot(t, s, "restoreSubscription", fmt.Sprintf("[%q]", initial.ActiveSubscriptionID))
	if restored.SubscriptionDiff != nil || len(restored.Nodes) != 2 || restored.Nodes[1].Name != "B" {
		t.Fatal("could not discard pending provider revision", restored.Nodes, restored.SubscriptionDiff)
	}
	callSnapshot(t, s, "updateSubscription", "[]")
	live := callSnapshot(t, s, "start", "[]")
	if d := live.SubscriptionDiff; d == nil || d.Pending || !d.CanRestore || !slices.Equal(d.Added, []string{"C"}) || !slices.Equal(d.Removed, []string{"B"}) {
		t.Fatalf("provider diff after connecting: %+v, nodes %+v", d, live.Nodes)
	}
}
