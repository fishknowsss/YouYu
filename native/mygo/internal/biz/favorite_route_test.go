package biz

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func favoriteCore(t *testing.T, sub string, favorites []string, selected string) (*Service, *probeCount) {
	t.Helper()
	s, _ := realCore(t, sub)
	m := s.mihomo
	calls := &probeCount{RoundTripper: &responseMeter{RoundTripper: m.httpClient.Transport}}
	m.httpClient.Transport = calls
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = sub, "subscription"
	st.AutoFavoritesOnly, st.FavoriteNodes, st.SelectedNode = true, favorites, selected
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	return s, calls
}

func checkFavorite(t *testing.T, s *Service, snap AppSnapshot, want string) {
	t.Helper()
	groups, err := s.mihomo.readGroups(t.Context())
	if err != nil || routeLeaf(groups, SelectorName) != want || routeLeaf(groups, "GLOBAL") != want || snap.CurrentNode != want || snap.Strategy != "auto" {
		t.Fatalf("expected %q in both selectors and snapshot, got %q, %q, %q (%s), err %v", want, routeLeaf(groups, SelectorName), routeLeaf(groups, "GLOBAL"), snap.CurrentNode, snap.Strategy, err)
	}
}

func TestLiveAutoFavoriteLifecycle(t *testing.T) {
	t.Parallel()
	var phase atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintln(w, "proxies:\n - {name: other, type: direct}")
		switch phase.Load() {
		case 0:
			fmt.Fprintln(w, " - {name: east, type: direct}\n - {name: west, type: direct}")
		case 1:
			fmt.Fprintln(w, " - {name: north, type: direct}")
		}
	}))
	t.Cleanup(srv.Close)
	s, calls := favoriteCore(t, srv.URL, []string{"east", "west", "north"}, "west")
	checkFavorite(t, s, callSnapshot(t, s, "start", "[]"), "west")
	checkFavorite(t, s, callSnapshot(t, s, "toggleFavoriteNode", `["west"]`), "east")
	if _, err := s.Dispatch(t.Context(), "toggleFavoriteNode", []byte(`["east"]`)); err == nil || !strings.Contains(err.Error(), "收藏") {
		t.Fatal("removed last available favorite", err)
	}
	kept := callSnapshot(t, s, "getSnapshot", "[]")
	if !slices.Contains(kept.FavoriteNodes, "east") {
		t.Fatal("favorite removal committed despite failure")
	}
	checkFavorite(t, s, kept, "east")
	phase.Store(1)
	checkFavorite(t, s, callSnapshot(t, s, "updateSubscription", "[]"), "north")
	phase.Store(2)
	if _, err := s.Dispatch(t.Context(), "updateSubscription", []byte("[]")); err == nil || !strings.Contains(err.Error(), "收藏") {
		t.Fatal("empty update was accepted", err)
	}
	checkFavorite(t, s, callSnapshot(t, s, "getSnapshot", "[]"), "north")
	callSnapshot(t, s, "selectNode", `["other"]`)
	manual := callSnapshot(t, s, "toggleFavoriteNode", `["north"]`)
	if manual.CurrentNode != "other" || manual.Strategy != "manual" {
		t.Fatal("manual selection changed")
	}
	callSnapshot(t, s, "stop", "[]")
	if snap := callSnapshot(t, s, "start", "[]"); snap.CurrentNode != "other" || snap.Strategy != "manual" {
		t.Fatal("lost manual selection")
	}
	if calls.calls.Load() != 0 {
		t.Fatal("restoration launched probes", calls.calls.Load())
	}
}

func TestLiveAutoFavoriteMixedProvider(t *testing.T) {
	t.Parallel()
	var phase atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sub" {
			fmt.Fprintf(w, "proxies: [{name: other, type: direct}, {name: inline, type: direct}]\nproxy-providers:\n  local: {type: http, url: 'http://%s/list'}\nproxy-groups:\n  - {name: 节点选择, type: select, proxies: [other, inline], use: [local]}\nrules: [\"MATCH,节点选择\"]", r.Host)
			return
		}
		fmt.Fprintf(w, "proxies:\n - {name: node-%d, type: direct}\n", phase.Load())
	}))
	t.Cleanup(srv.Close)
	s, calls := favoriteCore(t, srv.URL+"/sub", []string{"node-0", "node-1", "inline"}, "node-0")
	checkFavorite(t, s, callSnapshot(t, s, "start", "[]"), "node-0")
	phase.Store(1)
	checkFavorite(t, s, callSnapshot(t, s, "updateSubscription", "[]"), "node-1")
	phase.Store(2)
	if err := s.mihomo.ctrlRequest(t.Context(), http.MethodPut, "/providers/proxies/local", nil, nil); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(2 * time.Second); ; {
		snap := callSnapshot(t, s, "getSnapshot", "[]")
		if snap.CurrentNode == "inline" || time.Now().After(deadline) {
			checkFavorite(t, s, snap, "inline")
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if calls.calls.Load() != 0 {
		t.Fatal("provider change launched probes", calls.calls.Load())
	}
}

func TestLiveAutoFavoritePolicyChange(t *testing.T) {
	t.Parallel()
	s, nodes, calls, _ := liveProvider(t, 3, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	callSnapshot(t, s, "toggleFavoriteNode", `["香港 002"]`)
	checkFavorite(t, s, callSnapshot(t, s, "saveSettings", `[{"autoFavoritesOnly":true}]`), nodes[2].Name)
	manual := callSnapshot(t, s, "selectNode", `["香港 001"]`)
	if manual.CurrentNode != nodes[1].Name || manual.Strategy != "manual" {
		t.Fatal("restricted manual choice")
	}
	callSnapshot(t, s, "toggleFavoriteNode", `["香港 002"]`)
	if _, err := s.Dispatch(t.Context(), "selectStrategy", []byte(`["auto"]`)); err == nil || !strings.Contains(err.Error(), "收藏") {
		t.Fatal("switched with no eligible favorites", err)
	}
	if snap := callSnapshot(t, s, "getSnapshot", "[]"); snap.Strategy != "manual" || snap.CurrentNode != nodes[1].Name {
		t.Fatal("failed auto transition lost manual choice")
	}
	callSnapshot(t, s, "toggleFavoriteNode", `["香港 000"]`)
	if calls.calls.Load() != 0 {
		t.Fatal("preference change triggered tests")
	}
	checkFavorite(t, s, callSnapshot(t, s, "selectBestAutoNode", "[]"), nodes[0].Name)
	checkFavorite(t, s, callSnapshot(t, s, "selectBestAutoNode", "[]"), nodes[0].Name)
	if calls.calls.Load() == 0 {
		t.Fatal("explicit selection did not run tests")
	}
	before := calls.calls.Load()
	checkFavorite(t, s, callSnapshot(t, s, "toggleFavoriteNode", `["香港 002"]`), nodes[0].Name)
	callSnapshot(t, s, "stop", "[]")
	checkFavorite(t, s, callSnapshot(t, s, "start", "[]"), nodes[0].Name)
	callSnapshot(t, s, "saveSettings", `[{"autoFavoritesOnly":false}]`)
	manual = callSnapshot(t, s, "selectNode", `["香港 001"]`)
	if manual.CurrentNode != nodes[1].Name || calls.calls.Load() != before {
		t.Fatal("disabled restriction was retained or restarted probes")
	}
}

func TestLiveAutoFavoriteExactFilter(t *testing.T) {
	t.Parallel()
	const name = "HK.*[12]|`"
	var lost atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sub" {
			fmt.Fprintf(w, "proxies: [{name: other, type: direct}]\nproxy-providers:\n  local: {type: http, url: 'http://%s/list'}\nproxy-groups:\n  - {name: 节点选择, type: select, proxies: [other], use: [local]}\nrules: [\"MATCH,节点选择\"]", r.Host)
			return
		}
		fmt.Fprintln(w, "proxies:\n - {name: HK1, type: direct}")
		fmt.Fprintf(w, " - {name: '%sx', type: direct}\n", name)
		if !lost.Load() {
			fmt.Fprintf(w, " - {name: '%s', type: direct}\n", name)
		}
	}))
	t.Cleanup(srv.Close)
	s, calls := favoriteCore(t, srv.URL+"/sub", []string{name}, "")
	checkFavorite(t, s, callSnapshot(t, s, "start", "[]"), name)
	groups, err := s.mihomo.readGroups(t.Context())
	if err != nil || !slices.Equal(groups[favoriteGroup].All, []string{name}) {
		t.Fatal("regex expanded favorites", groups[favoriteGroup], err)
	}
	lost.Store(true)
	if err := s.mihomo.ctrlRequest(t.Context(), http.MethodPut, "/providers/proxies/local", nil, nil); err != nil {
		t.Fatal(err)
	}
	groups, err = s.mihomo.readGroups(t.Context())
	if err != nil || groups[favoriteGroup].Now != "REJECT" || groups[SelectorName].Now != favoriteGroup {
		t.Fatal("provider loss escaped before next app poll", groups[favoriteGroup], err)
	}
	if err = s.tracker.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(2 * time.Second); ; {
		_, lastErr, _, _ := s.snapshotStatus()
		if !s.isRunning() && strings.Contains(lastErr, "收藏") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("lost provider did not stop session", lastErr)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if calls.calls.Load() != 0 {
		t.Fatal("implicit route probes")
	}
}

func TestLiveAutoFavoriteCustomPrimary(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sub" {
			w.WriteHeader(204)
			return
		}
		fmt.Fprintf(w, `proxies: [{name: other, type: direct}, {name: allowed, type: direct}]
proxy-groups:
  - {name: 节点选择, type: url-test, proxies: [other, allowed], url: "http://%s/test", interval: 1800, lazy: true}
rules: ["MATCH,节点选择"]`, r.Host)
	}))
	t.Cleanup(srv.Close)
	s, calls := favoriteCore(t, srv.URL+"/sub", []string{"allowed"}, "")
	checkFavorite(t, s, callSnapshot(t, s, "start", "[]"), "allowed")
	if calls.calls.Load() != 0 {
		t.Fatal("selected automatically on startup")
	}
}
