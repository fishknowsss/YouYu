package biz

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func TestSharedGroupMembers(t *testing.T) {
	groups := map[string]mihomoProxyItem{
		"empty": {Type: "URLTest"},
		"small": {Type: "Selector", All: []string{"empty", "a", "a", "DIRECT", "剩余流量：20G"}},
		"large": {Type: "Selector", All: []string{"b", "small", "自动选择", "c"}},
		"自动选择":  {Type: "URLTest", All: []string{"small", "d", "自动选择"}},
		"other": {Type: "Selector", All: []string{"small", "d", "REJECT"}},
	}
	members := groupMembers{groups: groups}
	root, selector, ok := members.selector()
	if !ok || root != "large" {
		t.Fatal("overlap affected ranking", root)
	}
	if got := members.collect(selector.All, groups["other"].All); !slices.Equal(got, []string{"b", "a", "d", "c"}) {
		t.Fatal("membership, deduplication or order", got)
	}
	if got := members.collect(groups["small"].All); !slices.Equal(got, []string{"a"}) {
		t.Fatal("previous group's members leaked", got)
	}
	if got := resolveCurrentNode(groups, mihomoProxyItem{Now: "自动选择"}); got != "a" {
		t.Fatal("wrong first available node", got)
	}
}

func TestCatalogRowsStayImmutable(t *testing.T) {
	m := &MihomoProcess{delayCache: map[string]nodeDelay{}, pendingDelays: map[string]context.Context{}}
	c := &nodeCatalog{rows: []ProxyNode{{Name: "a", Delay: 42}, {Name: "b"}}}
	first := m.catalogRows(c, 1, "a")
	again := m.catalogRows(c, 1, "a")
	second := m.catalogRows(c, 1, "b")
	m.pendingDelays["a"] = t.Context()
	testing := m.catalogRows(c, 0, "b")
	delete(m.pendingDelays, "a")
	canceled := m.catalogRows(c, 1, "b")
	m.delayCache["a"] = nodeDelay{checkedAt: 1}
	failed := m.catalogRows(c, 2, "b")
	if &first[0] != &again[0] || !first[0].Active || second[0].Active || !second[1].Active || &second[0] != &canceled[0] {
		t.Fatal("active row or stable list changed")
	}
	if testing[0].TestState != "testing" || canceled[0].TestState != "" || canceled[0].Delay != 42 || failed[0].TestState != "failed" || failed[0].Delay != 0 {
		t.Fatal("transient progress leaked or new delay lost")
	}
}

func TestLiveRepeatedNodeNames(t *testing.T) {
	t.Parallel()
	const sub = `proxies:
  - {name: HK, type: direct}
  - {name: HK, type: direct}
  - {name: "HK (节点)", type: socks5, server: 127.0.0.1, port: 1, dialer-proxy: 官网}
  - {name: 官网, type: direct}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [HK, HK, "HK (节点)"]}
  - {name: 全部, type: select, include-all-proxies: true, exclude-filter: '^HK$'}
rules: ["MATCH,节点选择"]`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sub" {
			fmt.Fprint(w, sub)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(server.Close)
	s, _ := realCore(t)
	s.mihomo.customDelayTargets = []string{server.URL + "/probe"}
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = server.URL+"/sub", "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	snap := callSnapshot(t, s, "start", "[]")
	if len(snap.Nodes) != 3 {
		t.Fatal("lost duplicate", snap.Nodes)
	}
	groups, err := s.mihomo.readGroups(t.Context())
	if all := groups["全部"].All; err != nil || len(all) != 2 || !slices.Contains(all, "HK (节点)") || !slices.Contains(all, "HK (节点 2)") {
		t.Fatal("unexpected selectable nodes", groups["全部"].All, err)
	}
	const alias = "HK (节点 2)"
	selected := callSnapshot(t, s, "selectNode", `["HK (节点 2)"]`)
	if selected.CurrentNode != alias {
		t.Fatal("wrong selected duplicate", selected.Nodes)
	}
	if _, err := s.testNode(t.Context(), alias, nil); err != nil {
		t.Fatal(err)
	}
	after := callSnapshot(t, s, "getSnapshot", "[]")
	for _, node := range after.Nodes {
		if (node.Name == alias) != (node.TestState == "tested" && node.Delay > 0) {
			t.Fatal("ambiguous probe", after.Nodes)
		}
	}
}

func TestLiveNodeSelection(t *testing.T) {
	t.Parallel()
	var replaced atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/list" {
			w.WriteHeader(204)
			return
		}
		name := "local-a"
		if replaced.Load() {
			name = "local-c"
		}
		fmt.Fprintf(w, `proxies:
  - {name: %s, type: direct}
  - {name: local-b, type: direct}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [local, 自动选择], default-selected: 自动选择}
  - {name: local, type: select, proxies: [%s, local-b]}
  - {name: 自动选择, type: url-test, url: "http://%s/health", proxies: [%s, local-b], interval: 1800, lazy: true}
rules: ["MATCH,节点选择"]
`, name, name, r.Host, name)
	}))
	t.Cleanup(server.Close)
	svc, _ := realCore(t)
	svc.mihomo.customDelayTargets = []string{server.URL + "/a", server.URL + "/b"}
	m := svc.mihomo
	meter := &countController{RoundTripper: m.httpClient.Transport}
	m.httpClient.Transport = meter
	st := defaultSettings()
	st.LocalSubscriptionURL = server.URL + "/list"
	st.RuleProfile = "subscription"
	st.Strategy = "manual"
	st.SelectedNode = "local-a"
	if err := svc.settings.save(st); err != nil {
		t.Fatal(err)
	}
	started := callSnapshot(t, svc, "start", "[]")
	snap := callSnapshot(t, svc, "selectNode", `["local-b"]`)
	meter.calls.Store(0)
	read := callSnapshot(t, svc, "getSnapshot", "[]")
	if read.CurrentNode != "local-b" || len(read.Nodes) != 2 || !read.Nodes[1].Active || meter.calls.Load() != 1 {
		t.Fatalf("live groups and totals: node=%s calls=%d", read.CurrentNode, meter.calls.Load())
	}
	if read.NodesRevision == 0 || read.NodesRevision != snap.NodesRevision || snap.NodesRevision != started.NodesRevision {
		t.Fatal("manual selection invalidated a stable node list")
	}
	if snap.CurrentNode != "local-b" || len(snap.Nodes) != 2 {
		t.Fatal("selection not reflected", snap.CurrentNode)
	}
	select {
	case <-svc.DesktopChanges():
	default:
	}
	meter.writes.Store(0)
	next := callSnapshot(t, svc, "selectNode", `["local-b"]`)
	if next.CurrentNode != snap.CurrentNode || meter.writes.Load() != 0 {
		t.Fatal("duplicate selection disturbed the live connection")
	}
	select {
	case <-svc.DesktopChanges():
		t.Fatal("redundant desktop refresh while already running")
	default:
	}
	groups, err := m.readGroups(t.Context())
	if err != nil || groups["自动选择"].Fixed != "" {
		t.Fatal("manual selection pinned an automatic group", err)
	}
	failure := errors.New("settings not writable")
	// Mode is patched without rewriting the original YAML. The previous
	// runtime therefore includes more than the original payload.
	callSnapshot(t, svc, "setMode", `["global"]`)
	replaced.Store(true)
	candidate := st
	candidate.SubscriptionURL = server.URL + "/list"
	candidate.SelectedNode = "local-c"
	reject := func() error {
		// Neither a snapshot nor a background sample may publish an
		// uncommitted config or selector.
		if err := svc.tracker.Flush(t.Context()); err != nil {
			t.Error(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		before := meter.calls.Load()
		if pending, readErr := svc.ReadSnapshot(ctx); !errors.Is(readErr, context.DeadlineExceeded) || meter.calls.Load() != before {
			t.Errorf("read during replacement returned %q, %d nodes, %d requests, %v", pending.CurrentNode, len(pending.Nodes), meter.calls.Load()-before, readErr)
		}
		return failure
	}
	if e := m.reload(t.Context(), candidate, refreshSubscription, reject, nil); !errors.Is(e, failure) {
		t.Fatal("missing reload failure", e)
	}
	replaced.Store(false)
	var config struct{ Mode string }
	if err = m.ctrlRequest(t.Context(), http.MethodGet, "/configs", nil, &config); err != nil {
		t.Fatal(err)
	}
	restored, err := m.GetCurrentNode(t.Context())
	if err != nil || restored != "local-b" || config.Mode != "global" {
		t.Fatal("failed reload changed the route", restored, config.Mode, err)
	}
	if err = m.setGroup(t.Context(), "自动选择", "local-a"); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, svc, "selectStrategy", `["auto"]`)
	groups, err = m.readGroups(t.Context())
	if err != nil || groups[SelectorName].Now != "自动选择" || groups["自动选择"].Fixed != "" {
		t.Fatal("automatic strategy not released", err)
	}
	m.cacheMu.Lock()
	m.delayCache["local-a"] = nodeDelay{ms: 12, successes: 2, checkedAt: time.Now().UnixNano()}
	m.cacheMu.Unlock()
	auto := callSnapshot(t, svc, "selectBestAutoNode", "[]")
	groups, err = m.readGroups(t.Context())
	if err != nil || auto.Strategy != "auto" || auto.CurrentNode != "local-a" || groups[SelectorName].Now != "自动选择" {
		t.Fatal("automatic choice did not stay in the automatic group", err, auto.Strategy, auto.CurrentNode, groups[SelectorName].Now)
	}
	seedRouteResults(t, svc, auto)
	prev, err := svc.CurrentSettings()
	if err != nil {
		t.Fatal(err)
	}
	nextSettings := prev
	nextSettings.Strategy, nextSettings.SelectedNode = "manual", "local-b"
	plan := buildSettingsPlan(prev, nextSettings, AppSettingsInput{}, "", true, 0)
	svc.lifecycleMu.Lock()
	err = svc.executeSettingsPlanLocked(t.Context(), &plan, nil, reject)
	svc.lifecycleMu.Unlock()
	if !errors.Is(err, failure) {
		t.Fatal("missing settings failure", err)
	}
	restoredAuto := callSnapshot(t, svc, "getSnapshot", "[]")
	groups, err = m.readGroups(t.Context())
	if err != nil || restoredAuto.CurrentNode != auto.CurrentNode || groups["自动选择"].Fixed != "local-a" ||
		restoredAuto.Network.PublicIP == "" || restoredAuto.RouteEpoch != auto.RouteEpoch || len(svc.testSession("sites").Sites) != 1 {
		t.Fatal("rollback lost the automatic choice or its results", err, restoredAuto.CurrentNode, groups["自动选择"].Fixed, restoredAuto.RouteEpoch, auto.RouteEpoch)
	}
	m.cacheMu.Lock()
	m.delayCache["local-b"] = nodeDelay{ms: 42, successes: 1}
	m.cacheMu.Unlock()
	replaced.Store(true)
	snap = callSnapshot(t, svc, "updateSubscription", "[]")
	foundNew := false
	for _, n := range snap.Nodes {
		if n.Name == "local-c" {
			foundNew = true
		}
		if n.Name == "local-a" || n.Name == "local-b" && n.TestState == "tested" {
			t.Fatal("obsolete catalog after reload")
		}
	}
	m.cacheMu.Lock()
	_, oldSample := m.delayCache["local-b"]
	m.cacheMu.Unlock()
	if !foundNew || oldSample || snap.NodesRevision == auto.NodesRevision {
		t.Fatal("old samples or membership survived a subscription change")
	}
}

func TestLivePinnedSelectionRollback(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/list" {
			w.WriteHeader(204)
			return
		}
		fmt.Fprintf(w, `proxies:
  - {name: local-a, type: direct}
  - {name: local-b, type: direct}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [自动选择]}
  - {name: 自动选择, type: url-test, url: "http://%s/health", proxies: [local-a, local-b], interval: 1800, lazy: true}
rules: ["MATCH,节点选择"]
`, r.Host)
	}))
	t.Cleanup(server.Close)
	s, _ := realCore(t)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = server.URL+"/list", "subscription"
	st.Strategy, st.SelectedNode = "manual", "missing"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	if snap := callSnapshot(t, s, "start", "[]"); snap.Strategy != "auto" {
		t.Fatal("missing choice hid the live fallback", snap.Strategy)
	}
	m := s.mihomo
	pinned := callSnapshot(t, s, "selectNode", `["local-b"]`)
	for _, snap := range []AppSnapshot{pinned, callSnapshot(t, s, "getSnapshot", "[]")} {
		if snap.Strategy != "manual" || snap.CurrentNode != "local-b" || slices.ContainsFunc(snap.Strategies, func(g StrategyGroup) bool { return g.Active }) {
			t.Fatalf("manual choice reported as %s on %s: %+v", snap.Strategy, snap.CurrentNode, snap.Strategies)
		}
	}
	s.settings.mu.Lock()
	original := s.settings.filePath
	s.settings.filePath = original + "/blocked"
	s.settings.mu.Unlock()
	_, failure := s.Dispatch(t.Context(), "selectNode", []byte(`["local-a"]`))
	s.settings.mu.Lock()
	s.settings.filePath = original
	s.settings.mu.Unlock()
	if failure == nil {
		t.Fatal("uncommitted change")
	}
	groups, err := m.readGroups(t.Context())
	if err != nil || groups["自动选择"].Fixed != "local-b" || groups["自动选择"].Now != "local-b" {
		t.Fatal("lost the last manual pin during rollback", err)
	}
}

func TestLiveGlobalSelection(t *testing.T) {
	t.Parallel()
	var plain atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "proxies:\n  - {name: local-a, type: direct}\n  - {name: local-b, type: direct}")
		if plain.Load() {
			fmt.Fprintln(w, "rules: [\"MATCH,local-a\"]")
		} else {
			fmt.Fprintln(w, "proxy-groups:\n  - {name: 出口, type: select, proxies: [local-b, local-a]}\nrules: [\"MATCH,出口\"]")
		}
	}))
	t.Cleanup(server.Close)
	s, _ := realCore(t)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile, st.Mode = server.URL+"/list", "subscription", "global"
	st.Strategy, st.SelectedNode = "manual", "removed-node"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	check := func(action string, target, leaf string) {
		t.Helper()
		snap := callSnapshot(t, s, action, "[]")
		stats, err := s.mihomo.readStats(t.Context(), true)
		if err != nil || stats.Selected["GLOBAL"] != target || snap.CurrentNode != leaf {
			t.Fatal(action, stats.Selected, snap.CurrentNode, err)
		}
	}
	check("start", "出口", "local-b")
	plain.Store(true)
	check("updateSubscription", "local-a", "local-a")
	saved, err := s.settings.Read()
	if err != nil || saved.SelectedNode != "removed-node" || saved.Strategy != "manual" {
		t.Fatal("lost manual preference", err)
	}
	plain.Store(false)
	callSnapshot(t, s, "updateSubscription", "[]")
	callSnapshot(t, s, "selectNode", "[\"local-a\"]")
	callSnapshot(t, s, "stop", "[]")
	check("start", "local-a", "local-a")
	callSnapshot(t, s, "stop", "[]")
	callSnapshot(t, s, "selectStrategy", "[\"auto\"]")
	check("start", "出口", "local-b")
}
