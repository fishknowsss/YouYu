package biz

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func TestAutoNodeNamingAndLegacyAutoCompat(t *testing.T) {
	if StrategyTargets["auto"] != "自动节点" || StrategyLabels["auto"] != "自动节点" {
		t.Fatalf("expected 自动节点 target/label, got target=%q label=%q", StrategyTargets["auto"], StrategyLabels["auto"])
	}
	if !IsBlockedSelectableNodeName("自动节点") || !IsBlockedSelectableNodeName("自动选择") {
		t.Fatal("both 自动节点 and 自动选择 must be blocked as selectable leaf names")
	}
	if !strategyTargetSet["自动节点"] || !strategyTargetSet["自动选择"] {
		t.Fatal("strategyTargetSet must include both 自动节点 and 自动选择")
	}
	if !strings.Contains(noticeExcludeFilter, "自动节点") || !strings.Contains(noticeExcludeFilter, "自动选择") {
		t.Fatal("noticeExcludeFilter must exclude both 自动节点 and 自动选择")
	}

	// BuildMihomoConfig for inline proxies generates 自动节点 group.
	cfgText, err := BuildMihomoConfig(MihomoConfigInput{
		SubscriptionURL:        "https://sub.example/inline",
		Secret:                 "0123456789abcdef0123456789abcdef",
		Mode:                   "rule",
		RuleProfile:            "ruleset",
		SubscriptionConfigText: "proxies:\n  - {name: JP-01, type: direct}\n",
		Ports:                  RuntimePorts{MixedPort: 17890, ControllerPort: 19090, DNSPort: 11053},
	})
	if err != nil {
		t.Fatalf("BuildMihomoConfig failed: %v", err)
	}
	if !strings.Contains(cfgText, `"自动节点"`) {
		t.Fatalf("generated config missing 自动节点 group: %s", cfgText)
	}

	// strategiesFromProxies recognizes BOTH 自动节点 and legacy 自动选择 groups.
	newProxies := map[string]mihomoProxyItem{
		SelectorName: {Type: "Selector", Now: "自动节点", All: []string{"自动节点", "JP-01"}},
		"自动节点":       {Type: "URLTest", Now: "JP-01", Delay: 65, All: []string{"JP-01"}},
	}
	newStrats := strategiesFromProxies(newProxies, newProxies[SelectorName], 2000)
	if !newStrats[0].Active || newStrats[0].Target != "自动节点" || newStrats[0].Label != "自动节点" || newStrats[0].Now != "JP-01" || newStrats[0].Delay != 65 {
		t.Fatalf("unexpected 自动节点 strategy: %+v", newStrats[0])
	}

	legacyProxies := map[string]mihomoProxyItem{
		SelectorName: {Type: "Selector", Now: "自动选择", All: []string{"自动选择", "HK-01"}},
		"自动选择":       {Type: "URLTest", Now: "HK-01", Delay: 88, All: []string{"HK-01"}},
	}
	legacyStrats := strategiesFromProxies(legacyProxies, legacyProxies[SelectorName], 2000)
	if !legacyStrats[0].Active || legacyStrats[0].Target != "自动节点" || legacyStrats[0].Label != "自动节点" || legacyStrats[0].Now != "HK-01" || legacyStrats[0].Delay != 88 {
		t.Fatalf("legacy 自动选择 group not recognized: %+v", legacyStrats[0])
	}

	for _, auto := range []string{StrategyTargets["auto"], legacyAutoTarget} {
		change := routeSwitch{before: map[string]mihomoProxyItem{
			SelectorName: {Type: "Selector", Now: auto, All: []string{auto, "JP-01"}},
			auto:         {Type: "URLTest", Now: "HK-01", All: []string{"HK-01"}},
		}, sessions: []switchConnection{{"old", []string{"HK-01", auto, SelectorName}}, {"isolated", []string{"HK-01", auto}}}}
		if ids := change.affectedIDs(map[string]mihomoProxyItem{SelectorName: {Now: "JP-01"}}); !slices.Equal(ids, []string{"old"}) {
			t.Fatalf("%s affected %v", auto, ids)
		}
	}
}

func TestManualNodeMemoryAcrossDisconnectedProxyErrorAndRestart(t *testing.T) {
	dir := t.TempDir()
	svc, err := NewService(Options{
		DataDir:      dir,
		ResourcesDir: t.TempDir(),
		AppVersion:   "2.3.5",
		Platform:     testPlatform(),
	})
	if err != nil {
		t.Fatal(err)
	}
	st := defaultSettings()
	st.LocalSubscriptionURL = "https://sub.example/manual-memory"
	st.Strategy = "manual"
	st.SelectedNode = "日本 东京 02"
	if err := svc.settings.save(st); err != nil {
		t.Fatal(err)
	}

	// 1. Disconnected snapshot must faithfully return settings.SelectedNode (never "自动节点").
	snap := callSnapshot(t, svc, "getSnapshot", "[]")
	if snap.Status != "stopped" || snap.Strategy != "manual" || snap.CurrentNode != "日本 东京 02" {
		t.Fatalf("disconnected snapshot lost manual node: status=%q strategy=%q current=%q", snap.Status, snap.Strategy, snap.CurrentNode)
	}

	// 2. Running snapshot when controller read fails (proxyErr != nil) must also return settings.SelectedNode.
	deadCtrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer deadCtrl.Close()
	attachMockRunningCore(t, svc, deadCtrl, st.LocalSubscriptionURL)
	errSnap := callSnapshot(t, svc, "getSnapshot", "[]")
	if errSnap.Status != "running" || !errSnap.NodeListUnavailable || errSnap.CurrentNode != "日本 东京 02" {
		t.Fatalf("controller failure changed session: status=%s unavailable=%t current=%q", errSnap.Status, errSnap.NodeListUnavailable, errSnap.CurrentNode)
	}

	// 3. Reconstruct a fresh Service from the same DataDir (simulating app quit + relaunch).
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := NewService(Options{
		DataDir:      dir,
		ResourcesDir: t.TempDir(),
		AppVersion:   "2.3.5",
		Platform:     testPlatform(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	reopenedSnap := callSnapshot(t, reopened, "getSnapshot", "[]")
	if reopenedSnap.Status != "stopped" || reopenedSnap.Strategy != "manual" || reopenedSnap.CurrentNode != "日本 东京 02" {
		t.Fatalf("reopened disconnected snapshot lost manual node: %+v", reopenedSnap)
	}

	// 4. Verify restoreSelection faithfully restores the manual node without running delay probes,
	//    and falls back to auto (preserving Strategy/SelectedNode in settings) if the node disappears.
	var mu sync.Mutex
	var delayCalls atomic.Int32
	var putTargets []string
	var nodeExists atomic.Bool
	nodeExists.Store(true)
	selected := map[string]string{
		SelectorName: "自动节点",
		"自动节点":       "香港 01",
		"GLOBAL":     SelectorName,
	}
	ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/delay") || strings.HasSuffix(r.URL.Path, "/healthcheck") {
			delayCalls.Add(1)
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]int{"delay": 30})
			return
		}
		all := []string{"自动节点", "香港 01"}
		autoAll := []string{"香港 01"}
		if nodeExists.Load() {
			all = append(all, "日本 东京 02")
			autoAll = append(autoAll, "日本 东京 02")
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/group":
			mu.Lock()
			selNow, autoNow, globNow := selected[SelectorName], selected["自动节点"], selected["GLOBAL"]
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"proxies": []any{
					map[string]any{"name": SelectorName, "type": "Selector", "now": selNow, "all": all},
					map[string]any{"name": "自动节点", "type": "URLTest", "now": autoNow, "all": autoAll},
					map[string]any{"name": "GLOBAL", "type": "Selector", "now": globNow, "all": []string{SelectorName}},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/proxies":
			mu.Lock()
			selNow, autoNow, globNow := selected[SelectorName], selected["自动节点"], selected["GLOBAL"]
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Groups": map[string]any{
					SelectorName: map[string]any{"type": "Selector", "now": selNow, "all": all},
					"自动节点":       map[string]any{"type": "URLTest", "now": autoNow, "all": autoAll},
					"GLOBAL":     map[string]any{"type": "Selector", "now": globNow, "all": []string{SelectorName}},
				},
				"Delays": map[string]int{"香港 01": 40, "日本 东京 02": 55},
			})
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/proxies/"):
			group, _ := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/proxies/"))
			var body struct{ Name string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			selected[group] = body.Name
			putTargets = append(putTargets, group+"="+body.Name)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer ctrl.Close()

	attachMockRunningCore(t, reopened, ctrl, st.LocalSubscriptionURL)
	savedSettings, _ := reopened.settings.Read()
	if err := reopened.mihomo.restoreSelection(context.Background(), savedSettings, &configurationCandidate{}); err != nil {
		t.Fatalf("restoreSelection failed: %v", err)
	}
	if delayCalls.Load() != 0 {
		t.Fatalf("restoreSelection unexpectedly triggered %d delay probes", delayCalls.Load())
	}
	mu.Lock()
	gotSel := selected[SelectorName]
	mu.Unlock()
	if gotSel != "日本 东京 02" {
		t.Fatalf("restoreSelection picked %q, want 日本 东京 02 (puts=%v)", gotSel, putTargets)
	}

	// Simulate the saved manual node disappearing from the subscription.
	nodeExists.Store(false)
	mu.Lock()
	selected[SelectorName] = "香港 01"
	mu.Unlock()
	if err := reopened.mihomo.restoreSelection(context.Background(), savedSettings, &configurationCandidate{}); err != nil {
		t.Fatalf("restoreSelection fallback failed: %v", err)
	}
	if delayCalls.Load() != 0 {
		t.Fatalf("missing-node fallback unexpectedly triggered %d delay probes", delayCalls.Load())
	}
	mu.Lock()
	fallbackSel := selected[SelectorName]
	mu.Unlock()
	if fallbackSel != "自动节点" {
		t.Fatalf("missing-node fallback selected %q, want 自动节点", fallbackSel)
	}
	afterMissing, _ := reopened.settings.Read()
	if afterMissing.Strategy != "manual" || afterMissing.SelectedNode != "日本 东京 02" {
		t.Fatalf("fallback overwrote user saved preference: strategy=%q node=%q", afterMissing.Strategy, afterMissing.SelectedNode)
	}
}

func TestDelayTestTargetAndTimeoutPropagateToProbes(t *testing.T) {
	var mu sync.Mutex
	var recordedDelayReqs []url.Values
	var recordedCatalogMaxDelays []string

	ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/delay"):
			mu.Lock()
			recordedDelayReqs = append(recordedDelayReqs, r.URL.Query())
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]int{"delay": 45})
		case r.Method == http.MethodGet && r.URL.Path == "/proxies":
			mu.Lock()
			recordedCatalogMaxDelays = append(recordedCatalogMaxDelays, r.URL.Query().Get("maxDelay"))
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Groups": map[string]any{
					SelectorName: map[string]any{"type": "Selector", "now": "自动节点", "all": []string{"自动节点", "JP-01", "HK-01"}},
					"自动节点":       map[string]any{"type": "URLTest", "now": "JP-01", "all": []string{"JP-01", "HK-01"}},
					"GLOBAL":     map[string]any{"type": "Selector", "now": SelectorName, "all": []string{SelectorName}},
				},
				"Delays": map[string]int{"JP-01": 45, "HK-01": 60},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/group":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"proxies": []any{
					map[string]any{"name": SelectorName, "type": "Selector", "now": "自动节点", "all": []string{"自动节点", "JP-01", "HK-01"}},
					map[string]any{"name": "自动节点", "type": "URLTest", "now": "JP-01", "all": []string{"JP-01", "HK-01"}},
					map[string]any{"name": "GLOBAL", "type": "Selector", "now": SelectorName, "all": []string{SelectorName}},
				},
			})
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/proxies/"):
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer ctrl.Close()

	dir := t.TempDir()
	// Pre-populate custom delay test settings before NewService to verify startup wiring.
	store := NewSettingsStore(dir)
	subURL := "https://sub.example/test"
	target := "cloudflare"
	timeout := 3000
	if _, err := store.Update(AppSettingsInput{SubscriptionURL: &subURL, DelayTestTarget: &target, DelayTestTimeoutMs: &timeout}); err != nil {
		t.Fatal(err)
	}

	svc, err := NewService(Options{
		DataDir:      dir,
		ResourcesDir: t.TempDir(),
		AppVersion:   "2.3.5",
		Platform:     testPlatform(),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	attachMockRunningCore(t, svc, ctrl, "https://sub.example/test")

	// 1. Single node test on startup settings: cloudflare + 3000ms.
	testSingle := func(name string) {
		t.Helper()
		raw, err := svc.Dispatch(t.Context(), "testNode", json.RawMessage(fmt.Sprintf(`[%q,{"requestId":"single"}]`, name)))
		var result NodeDelayResult
		if err != nil || json.Unmarshal(raw, &result) != nil || result.Name != name || result.Delay != 45 || result.TestState != "tested" || len(raw) > 128 {
			t.Fatalf("unexpected single result: %s %v", raw, err)
		}
	}
	testSingle("JP-01")
	mu.Lock()
	reads := len(recordedCatalogMaxDelays)
	mu.Unlock()
	if reads != 0 {
		t.Fatalf("single delay re-read node catalog %d times", reads)
	}
	callSnapshot(t, svc, "getSnapshot", "[]")
	mu.Lock()
	reqs := slices.Clone(recordedDelayReqs)
	maxDelays := slices.Clone(recordedCatalogMaxDelays)
	recordedDelayReqs = nil
	recordedCatalogMaxDelays = nil
	mu.Unlock()
	if len(reqs) != 1 || reqs[0].Get("url") != secureCloudflareHealthCheckURL || reqs[0].Get("timeout") != "3000" {
		t.Fatalf("startup testNode did not use cloudflare/3000: %+v", reqs)
	}
	if !slices.Contains(maxDelays, "3000") {
		t.Fatalf("catalog maxDelay did not use 3000: %v", maxDelays)
	}

	// 2. Live settings change to gstatic + 5000ms applies immediately to testAllNodes.
	callSnapshot(t, svc, "saveSettings", `[{"delayTestTarget":"gstatic","delayTestTimeoutMs":5000},"advanced-save"]`)
	mu.Lock()
	recordedDelayReqs = nil
	mu.Unlock()
	callSnapshot(t, svc, "testAllNodes", `[]`)
	mu.Lock()
	reqs = slices.Clone(recordedDelayReqs)
	recordedDelayReqs = nil
	mu.Unlock()
	if len(reqs) != 2 {
		t.Fatalf("gstatic testAllNodes expected 2 probes (1 per node), got %d: %+v", len(reqs), reqs)
	}
	for _, q := range reqs {
		if q.Get("url") != secureHealthCheckURL || q.Get("timeout") != "5000" {
			t.Fatalf("gstatic/5000 mismatch in testAllNodes: %+v", q)
		}
	}

	// 3. Live settings change to auto + 1500ms uses BOTH targets for testNode and auto selection.
	callSnapshot(t, svc, "saveSettings", `[{"delayTestTarget":"auto","delayTestTimeoutMs":1500},"advanced-save"]`)
	svc.mihomo.resetNodes()
	mu.Lock()
	recordedDelayReqs = nil
	mu.Unlock()
	callSnapshot(t, svc, "selectBestAutoNode", `[]`)
	mu.Lock()
	reqs = slices.Clone(recordedDelayReqs)
	recordedDelayReqs = nil
	mu.Unlock()
	if len(reqs) == 0 {
		t.Fatal("selectBestAutoNode issued no probes")
	}
	for _, q := range reqs {
		if q.Get("timeout") != "1500" {
			t.Fatalf("selectBestAutoNode did not use timeout 1500: %+v", q)
		}
	}
	testSingle("HK-01")
	mu.Lock()
	reqs = slices.Clone(recordedDelayReqs)
	mu.Unlock()
	if len(reqs) != 2 {
		t.Fatalf("auto testNode expected 2 targets, got %d: %+v", len(reqs), reqs)
	}
	urls := []string{reqs[0].Get("url"), reqs[1].Get("url")}
	if !slices.Contains(urls, secureHealthCheckURL) || !slices.Contains(urls, secureCloudflareHealthCheckURL) {
		t.Fatalf("auto testNode URLs = %v, want both gstatic and cloudflare", urls)
	}
}

func TestSnapshotRetainsOnlyCurrentCatalogDuringOutage(t *testing.T) {
	s := isolatedService(t, t.TempDir())
	var offline atomic.Bool
	ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
		if offline.Load() && r.URL.Path == "/proxies" {
			w.WriteHeader(http.StatusServiceUnavailable)
			return true
		}
		return false
	})
	attachMockRunningCore(t, s, ctrl, "https://sub.invalid")
	read := func() AppSnapshot { return callSnapshot(t, s, "getSnapshot", "[]") }
	first := read()
	if first.NodeListUnavailable || len(first.Nodes) < 2 {
		t.Fatalf("missing fixture catalog: %+v", first.Nodes)
	}
	offline.Store(true)
	stale := read()
	if !stale.NodeListUnavailable || len(stale.Nodes) != len(first.Nodes) || stale.NodesRevision != 0 {
		t.Fatalf("lost or authoritative stale rows: %+v unavailable=%v revision=%d", stale.Nodes, stale.NodeListUnavailable, stale.NodesRevision)
	}
	for i, row := range stale.Nodes {
		if row.Name != first.Nodes[i].Name || row.Active || row.Delay != first.Nodes[i].Delay {
			t.Fatalf("unexpected stale row: %+v", row)
		}
	}
	s.mihomo.resetNodes()
	if next := read(); !next.NodeListUnavailable || len(next.Nodes) != 0 {
		t.Fatalf("catalog crossed a reset: %+v", next.Nodes)
	}
	offline.Store(false)
	if next := read(); next.NodeListUnavailable || len(next.Nodes) != len(first.Nodes) {
		t.Fatalf("did not recover: %+v", next.Nodes)
	}
}
