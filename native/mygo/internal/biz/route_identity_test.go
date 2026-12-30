package biz

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

func seedRouteResults(t *testing.T, s *Service, snap AppSnapshot) {
	t.Helper()
	result := ConnectivityResult{Key: "ip", IP: "203.0.113.8", Status: "available", Chains: []string{snap.CurrentNode, SelectorName}}
	s.rememberConnectivity(result)
	scope := s.mihomo.availabilityScope(snap.ActiveSubscriptionID)
	if err := s.health.SaveAvailability(scope, snap.CurrentNode, []ConnectivityResult{result}); err != nil {
		t.Fatal(err)
	}
	s.tests.mu.Lock()
	s.tests.sites = map[string]ConnectivityResult{"ip": result}
	s.tests.mu.Unlock()
	s.rememberMeasurements(t.Context(), []NodeDelayResult{{Name: snap.CurrentNode, Delay: 30, TestState: "tested"}}, nil)
	if old := callSnapshot(t, s, "getSnapshot", "[]"); old.Network.PublicIP == "" || old.NodeHealth.Availability.Status != "measured" {
		t.Fatal("missing prior exit", old.Network, old.NodeHealth)
	}
}

func assertRouteReplaced(t *testing.T, s *Service, before, after AppSnapshot) {
	t.Helper()
	if before.CurrentNode != after.CurrentNode || after.Network.PublicIP != "" || after.NodeHealth.Availability.Status == "measured" || len(s.testSession("sites").Sites) > 0 || before.TestEpoch == after.TestEpoch {
		t.Fatalf("stale exit after replacement %s -> %s, epoch %d -> %d, ip %q, availability %s", before.CurrentNode, after.CurrentNode, before.TestEpoch, after.TestEpoch, after.Network.PublicIP, after.NodeHealth.Availability.Status)
	}
}

func TestLiveSubscriptionRouteIdentity(t *testing.T) {
	var changed atomic.Bool
	var traces, revalidated atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/trace" {
			traces.Add(1)
			fmt.Fprint(w, "ip=203.0.113.8\nloc=JP\ncolo=NRT\n")
			return
		}
		if !changed.Load() {
			w.Header().Set("ETag", `"one"`)
			if r.Header.Get("If-None-Match") == `"one"` && revalidated.Add(1) == 2 {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
		leaf := "type: direct"
		if changed.Load() {
			leaf = "type: http, server: 127.0.0.1, port: 12746"
		}
		fmt.Fprintf(w, "proxies: [{name: same, %s}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [same]}]\nrules: [\"MATCH,节点选择\"]", leaf)
	}))
	t.Cleanup(srv.Close)
	original := connectivityServices
	connectivityServices = []connectivityServiceDef{{Key: "cloudflare", ProbeURL: srv.URL + "/trace", Kind: "trace"}}
	t.Cleanup(func() { connectivityServices = original })
	s, _ := realCore(t)
	s.opts.ProbeExit = true
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile, st.Mode = srv.URL+"/sub", "subscription", "global"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	before := callSnapshot(t, s, "start", "[]")
	for deadline := time.Now().Add(3 * time.Second); ; {
		s.stateMu.Lock()
		done := s.exitCancel == nil
		s.stateMu.Unlock()
		if done {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("initial exit probe did not finish")
		}
		time.Sleep(5 * time.Millisecond)
	}
	seedRouteResults(t, s, before)
	same := before
	for range 2 {
		same = callSnapshot(t, s, "updateSubscription", "[]")
		if same.TestEpoch != before.TestEpoch || same.RouteEpoch != before.RouteEpoch || len(s.testSession("sites").Sites) != 1 {
			t.Errorf("unchanged refresh discarded tests: epoch %d -> %d, route %d -> %d", before.TestEpoch, same.TestEpoch, before.RouteEpoch, same.RouteEpoch)
		}
	}
	if revalidated.Load() != 2 || same.SubscriptionRevision <= before.SubscriptionRevision {
		t.Fatal("identical body and 304 must both finish refresh", revalidated.Load())
	}
	s.stateMu.Lock()
	restarted := s.exitCancel != nil
	s.stateMu.Unlock()
	if restarted || traces.Load() != 1 || same.Network.PublicIP == "" || same.NodeHealth.Availability.Status != "measured" {
		t.Fatal("identical refresh restarted probe or lost valid exit", traces.Load(), same.Network)
	}
	changed.Store(true)
	s.stateMu.Lock()
	s.opts.ProbeExit = false
	s.stateMu.Unlock()
	seedRouteResults(t, s, same)
	after := callSnapshot(t, s, "updateSubscription", "[]")
	assertRouteReplaced(t, s, same, after)
}

func TestLiveProviderRouteIdentity(t *testing.T) {
	t.Parallel()
	var phase atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sub" {
			fmt.Fprintf(w, "# revision %d\n", min(phase.Load(), 1))
			fmt.Fprintf(w, "proxy-providers:\n  local: {type: http, url: 'http://%s/list'}\nproxy-groups:\n  - {name: 节点选择, type: select, use: [local]}\nrules: [\"MATCH,节点选择\"]", r.Host)
			return
		}
		n := min(phase.Load(), 3)
		fmt.Fprintf(w, "proxies:\n  - {name: same, type: http, server: 127.0.0.1, port: %d, tls: %t}\n  - {name: node-%d, type: direct}\n", 13001+n, phase.Load() == 4, n)
	}))
	t.Cleanup(srv.Close)
	s, _ := realCore(t)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = srv.URL+"/sub", "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	snap := callSnapshot(t, s, "start", "[]")
	seedRouteResults(t, s, snap)
	if same := callSnapshot(t, s, "updateSubscription", "[]"); same.TestEpoch != snap.TestEpoch || len(s.testSession("sites").Sites) != 1 {
		t.Error("identical provider refresh discarded measurements")
	}
	// The last update changes only TLS, not the visible name or address.
	for idx := range 4 {
		seedRouteResults(t, s, snap)
		phase.Add(1)
		var next AppSnapshot
		if idx != 1 {
			next = callSnapshot(t, s, "updateSubscription", "[]")
		} else {
			if err := s.mihomo.ctrlRequest(t.Context(), http.MethodPut, "/providers/proxies/local", nil, nil); err != nil {
				t.Fatal(err)
			}
			next = callSnapshot(t, s, "getSnapshot", "[]")
		}
		assertRouteReplaced(t, s, snap, next)
		if id, known := s.mihomo.providerIdentity(); !known || id != s.history.active.Current.Provider || len(s.history.active.Current.Quality) != 0 {
			t.Fatal("stale quality scope")
		}
		if diff := next.SubscriptionDiff; diff == nil || !diff.CanRestore {
			t.Fatal("provider update lost previous verified document", idx, diff)
		}
		snap = next
	}
	offline := callSnapshot(t, s, "stop", "[]")
	if !slices.ContainsFunc(offline.Nodes, func(n ProxyNode) bool { return n.Name == "node-3" }) {
		t.Fatal("stale offline provider", offline.Nodes)
	}
}

func TestLiveDirectRouteEpoch(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "proxies: [{name: direct, type: direct}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [direct, DIRECT]}]\nrules: [\"MATCH,节点选择\"]")
	}))
	t.Cleanup(srv.Close)
	s, _ := realCore(t)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = srv.URL, "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, s, "start", "[]")
	before := callSnapshot(t, s, "selectNode", `["direct"]`)
	seedRouteResults(t, s, before)
	if err := s.tracker.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	if stable := callSnapshot(t, s, "getSnapshot", "[]"); stable.CurrentNode != "direct" || stable.RouteEpoch != before.RouteEpoch || stable.Network.PublicIP == "" {
		t.Fatal("named route mistaken for DIRECT", stable.CurrentNode, stable.RouteEpoch, before.RouteEpoch)
	}
	if err := s.mihomo.setGroup(t.Context(), SelectorName, "DIRECT"); err != nil {
		t.Fatal(err)
	}
	if err := s.tracker.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	after := s.testSession("sites")
	if before.RouteEpoch == after.RouteEpoch || len(after.Sites) != 0 {
		t.Fatal("direct route retained prior tests", after)
	}
	snap := callSnapshot(t, s, "getSnapshot", "[]")
	if snap.CurrentNode != "DIRECT" || snap.RouteEpoch != after.RouteEpoch || snap.Network.PublicIP != "" {
		t.Fatal("invalid direct observation", snap.CurrentNode, snap.RouteEpoch, after.RouteEpoch, snap.Network.PublicIP)
	}
}
