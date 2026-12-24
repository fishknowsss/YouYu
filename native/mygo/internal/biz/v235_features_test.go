package biz

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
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

	// switchCloseTargets includes both 自动节点 and 自动选择.
	svc := &Service{}
	closeTargets := svc.switchCloseTargets(legacyProxies, "JP-01")
	if !slices.Contains(closeTargets, "自动节点") || !slices.Contains(closeTargets, "自动选择") {
		t.Fatalf("switchCloseTargets missing auto targets: %v", closeTargets)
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
	if !errSnap.NodeListUnavailable || errSnap.CurrentNode != "日本 东京 02" {
		t.Fatalf("proxyErr snapshot lost manual node: unavailable=%t current=%q", errSnap.NodeListUnavailable, errSnap.CurrentNode)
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

func TestSubscriptionUserinfoPersistenceLocalAndCloud(t *testing.T) {
	dir := t.TempDir()
	var subAUserinfo atomic.Value
	subAUserinfo.Store("upload=100; download=200; total=1000; expire=1900000000")
	var subAETag atomic.Value
	subAETag.Store(`"etag-a-1"`)
	var subAOmitHeaderOn304 atomic.Bool

	subServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/subA":
			etag := subAETag.Load().(string)
			w.Header().Set("ETag", etag)
			if r.Header.Get("If-None-Match") == etag {
				if !subAOmitHeaderOn304.Load() {
					w.Header().Set("Subscription-Userinfo", subAUserinfo.Load().(string))
				}
				w.WriteHeader(http.StatusNotModified)
				return
			}
			w.Header().Set("Subscription-Userinfo", subAUserinfo.Load().(string))
			_, _ = w.Write([]byte("proxies:\n  - {name: JP-A, type: direct}\n"))
		case "/subB":
			w.Header().Set("Subscription-Userinfo", "upload=50; download=150; total=5000; expire=1950000000")
			_, _ = w.Write([]byte("proxies:\n  - {name: HK-B, type: direct}\n"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer subServer.Close()

	svc, err := NewService(Options{
		DataDir:      dir,
		ResourcesDir: t.TempDir(),
		AppVersion:   "2.3.5",
		Platform:     testPlatform(),
	})
	if err != nil {
		t.Fatal(err)
	}

	urlA := subServer.URL + "/subA"
	urlB := subServer.URL + "/subB"

	// Create two local URL subscriptions A (active) and B.
	snap := callSnapshot(t, svc, "saveSubscriptionProfile", fmt.Sprintf(`[{"name":"订阅A","kind":"url","url":%q,"activate":true}]`, urlA))
	subAID := snap.ActiveSubscriptionID
	snap = callSnapshot(t, svc, "saveSubscriptionProfile", fmt.Sprintf(`[{"name":"订阅B","kind":"url","url":%q,"activate":false}]`, urlB))
	var subBID string
	for _, p := range snap.Subscriptions {
		if p.URL == urlB {
			subBID = p.ID
		}
	}
	if subAID == "" || subBID == "" {
		t.Fatalf("failed to create profiles: %+v", snap.Subscriptions)
	}

	// Simulate fetching both subscriptions and recording accepted metadata.
	respA, err := fetchSubscription(context.Background(), urlA, nil, "")
	if err != nil || respA.userinfo == nil {
		t.Fatalf("fetch subA failed: %v %+v", err, respA)
	}
	svc.mihomo.mu.Lock()
	svc.mihomo.lastAcceptedMeta = &subscriptionAcceptedMeta{sourceKey: urlA, userinfo: respA.userinfo, nodeCount: 1, fetched: true, at: time.Now()}
	svc.mihomo.mu.Unlock()
	st, _ := svc.CurrentSettings()
	svc.recordAcceptedSubscriptionMetadata(st)

	respB, err := fetchSubscription(context.Background(), urlB, nil, "")
	if err != nil || respB.userinfo == nil {
		t.Fatalf("fetch subB failed: %v %+v", err, respB)
	}
	svc.mihomo.mu.Lock()
	svc.mihomo.lastAcceptedMeta = &subscriptionAcceptedMeta{sourceKey: urlB, userinfo: respB.userinfo, nodeCount: 1, fetched: true, at: time.Now()}
	svc.mihomo.mu.Unlock()
	svc.recordAcceptedSubscriptionMetadata(st)

	// Switch to B -> immediately returns B's cached userinfo.
	snap = callSnapshot(t, svc, "selectSubscriptionProfile", fmt.Sprintf(`[%q]`, subBID))
	if snap.SubscriptionUserinfo == nil || *snap.SubscriptionUserinfo.Total != 5000 || *snap.SubscriptionUserinfo.Download != 150 {
		t.Fatalf("switching to subB did not expose cached userinfo: %+v", snap.SubscriptionUserinfo)
	}

	// Close & recreate Service (disconnected) -> immediately shows subB's cached userinfo.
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
	snap = callSnapshot(t, reopened, "getSnapshot", "[]")
	if snap.SubscriptionUserinfo == nil || *snap.SubscriptionUserinfo.Total != 5000 {
		t.Fatalf("reopened disconnected snapshot missing subB userinfo: %+v", snap.SubscriptionUserinfo)
	}

	// Switch back to A -> immediately shows A's cached userinfo.
	snap = callSnapshot(t, reopened, "selectSubscriptionProfile", fmt.Sprintf(`[%q]`, subAID))
	if snap.SubscriptionUserinfo == nil || *snap.SubscriptionUserinfo.Total != 1000 || *snap.SubscriptionUserinfo.Download != 200 {
		t.Fatalf("switching back to subA lost cached userinfo: %+v", snap.SubscriptionUserinfo)
	}

	// Simulate 304 Not Modified without Subscription-Userinfo header -> preserves cached userinfo.
	subAOmitHeaderOn304.Store(true)
	reopened.mihomo.mu.Lock()
	reopened.mihomo.lastAcceptedMeta = &subscriptionAcceptedMeta{sourceKey: urlA, userinfo: nil, fetched: true, at: time.Now()}
	reopened.mihomo.mu.Unlock()
	st, _ = reopened.CurrentSettings()
	reopened.recordAcceptedSubscriptionMetadata(st)
	snap = callSnapshot(t, reopened, "getSnapshot", "[]")
	if snap.SubscriptionUserinfo == nil || *snap.SubscriptionUserinfo.Total != 1000 || *snap.SubscriptionUserinfo.Download != 200 {
		t.Fatalf("304 without header wiped cached userinfo: %+v", snap.SubscriptionUserinfo)
	}

	// Refresh updates cached userinfo on disk.
	subAUserinfo.Store("upload=300; download=450; total=2000; expire=1900000000")
	subAETag.Store(`"etag-a-2"`)
	respA2, err := fetchSubscription(context.Background(), urlA, nil, "")
	if err != nil || respA2.userinfo == nil {
		t.Fatalf("second fetch subA failed: %v", err)
	}
	reopened.mihomo.mu.Lock()
	reopened.mihomo.lastAcceptedMeta = &subscriptionAcceptedMeta{sourceKey: urlA, userinfo: respA2.userinfo, nodeCount: 1, fetched: true, at: time.Now()}
	reopened.mihomo.mu.Unlock()
	reopened.recordAcceptedSubscriptionMetadata(st)
	snap = callSnapshot(t, reopened, "getSnapshot", "[]")
	if snap.SubscriptionUserinfo == nil || *snap.SubscriptionUserinfo.Total != 2000 || *snap.SubscriptionUserinfo.Download != 450 {
		t.Fatalf("refresh did not update cached userinfo: %+v", snap.SubscriptionUserinfo)
	}
	if fresh := newSubscriptionUserinfoStore(dir).Get(urlA); fresh == nil || *fresh.Total != 2000 {
		t.Fatalf("updated userinfo not persisted to subscription-userinfo.json: %+v", fresh)
	}

	// Delete subB -> cleans up subB cache while keeping subA cache.
	callSnapshot(t, reopened, "deleteSubscriptionProfile", fmt.Sprintf(`[%q]`, subBID))
	if got := newSubscriptionUserinfoStore(dir).Get(urlB); got != nil {
		t.Fatalf("deleted subB userinfo cache not pruned: %+v", got)
	}
	if got := newSubscriptionUserinfoStore(dir).Get(urlA); got == nil || *got.Total != 2000 {
		t.Fatalf("deleting subB affected subA userinfo cache: %+v", got)
	}

	// Change subA's URL to a new URL -> cleans up old urlA cache and clears displayed userinfo.
	urlC := subServer.URL + "/subC"
	snap = callSnapshot(t, reopened, "saveSubscriptionProfile", fmt.Sprintf(`[{"id":%q,"name":"订阅A","kind":"url","url":%q,"activate":true}]`, subAID, urlC))
	if snap.SubscriptionUserinfo != nil {
		t.Fatalf("changing URL left stale userinfo in snapshot: %+v", snap.SubscriptionUserinfo)
	}
	if got := newSubscriptionUserinfoStore(dir).Get(urlA); got != nil {
		t.Fatalf("changing URL did not prune old urlA cache: %+v", got)
	}

	// Clearing default single subscription URL via saveSettings cleans up its cache too.
	clearDir := t.TempDir()
	clearSvc, err := NewService(Options{DataDir: clearDir, ResourcesDir: t.TempDir(), AppVersion: "2.3.5", Platform: testPlatform()})
	if err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, clearSvc, "saveSettings", fmt.Sprintf(`[{"subscriptionUrl":%q},"advanced-save"]`, urlA))
	clearSvc.mihomo.mu.Lock()
	clearSvc.mihomo.lastAcceptedMeta = &subscriptionAcceptedMeta{sourceKey: urlA, userinfo: respA.userinfo, nodeCount: 1, fetched: true, at: time.Now()}
	clearSvc.mihomo.mu.Unlock()
	cst, _ := clearSvc.CurrentSettings()
	clearSvc.recordAcceptedSubscriptionMetadata(cst)
	if got := newSubscriptionUserinfoStore(clearDir).Get(urlA); got == nil {
		t.Fatal("expected cached userinfo before clearing subscriptionUrl")
	}
	snap = callSnapshot(t, clearSvc, "saveSettings", `[{"subscriptionUrl":""},"advanced-save"]`)
	if snap.SubscriptionUserinfo != nil {
		t.Fatalf("clearing subscriptionUrl left userinfo in snapshot: %+v", snap.SubscriptionUserinfo)
	}
	if got := newSubscriptionUserinfoStore(clearDir).Get(urlA); got != nil {
		t.Fatalf("clearing subscriptionUrl did not clean up cache: %+v", got)
	}
	_ = clearSvc.Close()

	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}

	// Cloud subscription persistence across restart + cleanup on URL change & disable.
	cloudDir := t.TempDir()
	var cloudSubURL atomic.Value
	cloudSubURL.Store("https://cloud.example/sub-v1?token=supersecret")
	cloudSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/activate":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"userId": "u-1", "deviceId": "d-1", "name": "测试用户",
				"traffic": map[string]any{"totalUpload": 0, "totalDownload": 0, "todayUpload": 0, "todayDownload": 0, "date": "2026-12-24"},
			})
		case "/api/config":
			if r.Method == http.MethodPost {
				var body struct {
					SubscriptionURL *string `json:"subscriptionUrl"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				if body.SubscriptionURL != nil {
					cloudSubURL.Store(*body.SubscriptionURL)
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"config": map[string]any{
					"version": 1, "enabled": true, "ruleProfile": "ruleset",
					"canEditManagedConfig": true, "configSource": "user",
					"subscriptionUrl": cloudSubURL.Load().(string),
					"directRules":     []string{}, "proxyRules": []string{},
				},
			})
		case "/api/traffic/report":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer cloudSrv.Close()

	cloudSvc := cloudTestService(t, cloudDir, cloudSrv.URL)
	callSnapshot(t, cloudSvc, "setCloudEnabled", `[true]`)
	callSnapshot(t, cloudSvc, "registerTrafficIdentity", `[{"name":"测试用户","passphrase":"secret"}]`)

	cloudInfo := parseSubscriptionUserinfo("upload=1024; download=2048; total=10485760; expire=1999999999")
	firstCloudURL := cloudSubURL.Load().(string)
	cloudSvc.mihomo.mu.Lock()
	cloudSvc.mihomo.lastAcceptedMeta = &subscriptionAcceptedMeta{sourceKey: firstCloudURL, userinfo: cloudInfo, fetched: true, at: time.Now()}
	cloudSvc.mihomo.mu.Unlock()
	eff, _ := cloudSvc.CurrentSettings()
	cloudSvc.recordAcceptedSubscriptionMetadata(eff)

	// Verify raw cloud subscription URL is NEVER stored in plaintext in subscription-userinfo.json.
	cacheRaw, err := os.ReadFile(filepath.Join(cloudDir, subscriptionUserinfoCacheFile))
	if err != nil {
		t.Fatalf("missing subscription-userinfo.json: %v", err)
	}
	if strings.Contains(string(cacheRaw), "supersecret") || strings.Contains(string(cacheRaw), "cloud.example") {
		t.Fatalf("subscription-userinfo.json leaked raw subscription URL: %s", string(cacheRaw))
	}

	// Reopen cloud Service (disconnected!) -> ReadSnapshot immediately exposes cached cloud userinfo.
	if err := cloudSvc.Close(); err != nil {
		t.Fatal(err)
	}
	cloudReopened := cloudTestService(t, cloudDir, cloudSrv.URL)
	snap = callSnapshot(t, cloudReopened, "getSnapshot", "[]")
	if !snap.CloudEnabled || snap.RemoteSubscriptionURL != firstCloudURL {
		t.Fatalf("reopened cloud snapshot lost remote URL: %+v", snap)
	}
	if snap.SubscriptionUserinfo == nil || *snap.SubscriptionUserinfo.Total != 10485760 || *snap.SubscriptionUserinfo.Download != 2048 {
		t.Fatalf("reopened disconnected cloud snapshot missing cached userinfo: %+v", snap.SubscriptionUserinfo)
	}

	// Changing cloud subscription URL cleans up the old cloud URL cache.
	secondCloudURL := "https://cloud.example/sub-v2"
	snap = callSnapshot(t, cloudReopened, "saveCloudConfig", fmt.Sprintf(`[{"subscriptionUrl":%q}]`, secondCloudURL))
	if snap.SubscriptionUserinfo != nil {
		t.Fatalf("changing cloud URL left old userinfo: %+v", snap.SubscriptionUserinfo)
	}
	if got := newSubscriptionUserinfoStore(cloudDir).Get(firstCloudURL); got != nil {
		t.Fatalf("old cloud URL cache not cleaned up: %+v", got)
	}

	// Record userinfo for v2 then disable cloud -> cleans up cloud cache completely.
	cloudSvc2Info := parseSubscriptionUserinfo("upload=10; download=20; total=99999")
	cloudReopened.mihomo.mu.Lock()
	cloudReopened.mihomo.lastAcceptedMeta = &subscriptionAcceptedMeta{sourceKey: secondCloudURL, userinfo: cloudSvc2Info, fetched: true, at: time.Now()}
	cloudReopened.mihomo.mu.Unlock()
	eff2, _ := cloudReopened.CurrentSettings()
	cloudReopened.recordAcceptedSubscriptionMetadata(eff2)
	callSnapshot(t, cloudReopened, "setCloudEnabled", `[false]`)
	if got := newSubscriptionUserinfoStore(cloudDir).Get(secondCloudURL); got != nil {
		t.Fatalf("disabling cloud left cloud userinfo cache on disk: %+v", got)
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

	// Verify cloud-locked RuleProfile is smoothly preserved without error on resetSettings.
	cloudDir := t.TempDir()
	cloudSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/activate":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"userId": "u-lock", "deviceId": "d-lock", "name": "云端用户",
				"traffic": map[string]any{"totalUpload": 0, "totalDownload": 0, "todayUpload": 0, "todayDownload": 0, "date": "2026-12-24"},
			})
		case "/api/config":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"config": map[string]any{
					"version": 1, "enabled": true, "ruleProfile": "subscription",
					"canEditManagedConfig": false, "configSource": "managed",
					"subscriptionUrl": "https://cloud.example/locked",
					"directRules":     []string{}, "proxyRules": []string{},
				},
			})
		case "/api/traffic/report":
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer cloudSrv.Close()

	cloudSvc := cloudTestService(t, cloudDir, cloudSrv.URL)
	callSnapshot(t, cloudSvc, "setCloudEnabled", `[true]`)
	callSnapshot(t, cloudSvc, "registerTrafficIdentity", `[{"name":"云端用户","passphrase":"pw"}]`)
	callSnapshot(t, cloudSvc, "saveSettings", `[{"themePreference":"dark","desktopPetEnabled":false,"delayTestTimeoutMs":5000},"advanced-save"]`)

	cloudReset := callSnapshot(t, cloudSvc, "resetSettings", `[]`)
	if !cloudReset.CloudEnabled || cloudReset.TrafficIdentity == nil || cloudReset.TrafficIdentity.UserID != "u-lock" {
		t.Fatalf("resetSettings broke cloud binding: %+v", cloudReset.TrafficIdentity)
	}
	if cloudReset.RuleProfile != "subscription" || cloudReset.CloudRuleProfile != "subscription" {
		t.Fatalf("resetSettings failed to preserve cloud-locked ruleProfile: rule=%q cloudRule=%q", cloudReset.RuleProfile, cloudReset.CloudRuleProfile)
	}
	if cloudReset.Features.ThemePreference != "system" || !cloudReset.Features.DesktopPetEnabled || cloudReset.Features.DelayTestTimeoutMs != 2000 {
		t.Fatalf("resetSettings did not reset local preferences under cloud lock: %+v", cloudReset.Features)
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
