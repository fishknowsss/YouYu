package biz

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLiveRouteRecovery(t *testing.T) {
	var attempts, health atomic.Int32
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(gateway.Close)
	offline, _ := url.Parse(gateway.URL)
	finish := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sub":
			fmt.Fprintf(w, `proxies:
  - {name: Stuck, type: http, server: 127.0.0.1, port: %s}
  - {name: Healthy, type: direct}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [Stuck, Healthy]}
rules: ["MATCH,节点选择"]
`, offline.Port())
		case "/check":
			health.Add(1)
			time.Sleep(3 * time.Millisecond)
			w.WriteHeader(204)
		case "/stream":
			fmt.Fprint(w, "before")
			w.(http.Flusher).Flush()
			select {
			case <-finish:
				fmt.Fprint(w, "after")
			case <-r.Context().Done():
			}
		default:
			fmt.Fprint(w, "ok")
		}
	}))
	t.Cleanup(server.Close)
	original := delayTargets
	delayTargets = []string{server.URL + "/check?1", server.URL + "/check?2"}
	t.Cleanup(func() { delayTargets = original })
	s, network := realCore(t, server.URL)
	st := defaultSettings()
	// Global mode exercises the selected outbound even for loopback destinations.
	st.Mode = "global"
	st.LocalSubscriptionURL, st.RuleProfile = server.URL+"/sub", "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	start := callSnapshot(t, s, "start", "[]")
	if start.CurrentNode != "Stuck" || start.Strategy != "auto" {
		t.Fatal("unexpected initial selection", start.CurrentNode, start.Strategy)
	}
	m := s.mihomo
	proxy, _ := url.Parse(s.proxyURL())
	client := http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}, Timeout: 5 * time.Second}
	stats := func() controllerStats {
		t.Helper()
		v, err := m.readStats(t.Context(), true)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	fail := func(n int) {
		t.Helper()
		start := attempts.Load()
		var wg sync.WaitGroup
		for range n {
			wg.Go(func() {
				resp, err := client.Get(server.URL + "/data")
				if err != nil {
					return
				}
				defer resp.Body.Close()
				data, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
				if string(data) == "ok" || resp.StatusCode < 400 {
					t.Errorf("broken route unexpectedly delivered status=%d", resp.StatusCode)
				}
			})
		}
		wg.Wait()
		if attempts.Load()-start < int32(n) {
			t.Fatal("traffic bypassed the failing route")
		}
	}
	if initial := stats(); initial.Selected["GLOBAL"] != SelectorName {
		t.Fatalf("global mode bypasses selected node: %+v", initial.Selected)
	}
	fail(2)
	if v := stats(); v.FailedAt != 0 {
		t.Fatal("counted core retries as separate connections")
	}
	fail(1)
	v := stats()
	if !v.failedRoute("Stuck") || v.FailedAt == 0 || health.Load() != 0 {
		t.Fatalf("missing failure on selected route %+v attempts=%d probes=%d", v, attempts.Load(), health.Load())
	}
	callSnapshot(t, s, "selectNode", `["Stuck"]`)
	before := attempts.Load()
	s.recoverFailedRoute("Stuck", v.FailedAt)
	if attempts.Load() != before || health.Load() != 0 {
		t.Fatal("manual selection caused an unsolicited probe")
	}
	callSnapshot(t, s, "selectStrategy", `["auto"]`)
	// Hold an unrelated working connection while the selected path fails.
	if err := m.setGroup(t.Context(), SelectorName, "Healthy"); err != nil {
		t.Fatal(err)
	}
	stream, err := client.Get(server.URL + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	buf := make([]byte, 6)
	if _, err = io.ReadFull(stream.Body, buf); err != nil || string(buf) != "before" {
		t.Fatal("stream did not open", err)
	}
	// Replay a disconnect on the same uplink around a real in-flight
	// response. Repeated notifications must not cause another rebind.
	networkEvent := s.networkEvents(t.Context())
	networkEvent("ethernet")
	networkEvent("[]")
	networkEvent("[]")
	if network.rebound.Load() != 0 {
		t.Fatal("attempted a rebind while offline")
	}
	networkEvent("ethernet")
	if network.rebound.Swap(0) != int32(m.Ports().MixedPort) || network.claims.Load() != 1 {
		t.Fatal("missed recovery on the same network or reclaimed proxy settings")
	}
	networkEvent("ethernet")
	if network.rebound.Load() != 0 {
		t.Fatal("duplicate notification repeated network work")
	}
	if stats().FailedAt != 0 {
		t.Fatal("working connection did not clear previous failure")
	}
	if err = m.setGroup(t.Context(), SelectorName, "Stuck"); err != nil {
		t.Fatal(err)
	}
	fail(3)
	failed := stats()
	if err = s.tracker.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(3 * time.Second); ; {
		m.cacheMu.Lock()
		expiry := m.failover.avoidUntil["Stuck"]
		m.cacheMu.Unlock()
		if expiry.After(time.Now().Add(14 * time.Minute)) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no failover after %+v, hits=%d, checks=%d", failed, attempts.Load(), health.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}
	close(finish)
	tail, err := io.ReadAll(stream.Body)
	if err != nil || string(tail) != "after" {
		t.Fatal("background switch interrupted an existing stream", err)
	}
	snap := callSnapshot(t, s, "getSnapshot", "[]")
	if snap.CurrentNode != "Healthy" || snap.Strategy != "auto" || health.Load() == 0 {
		t.Fatal("not on replacement", snap.CurrentNode, snap.Strategy, health.Load())
	}
	resp, err := client.Get(server.URL + "/data")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || string(data) != "ok" {
		t.Fatal("new streams not using replacement", err)
	}
	// A remote site can fail even while the active route is healthy.
	beforeHealth := health.Load()
	m.cacheMu.Lock()
	m.failover.nextCheck = time.Time{}
	m.cacheMu.Unlock()
	s.recoverFailedRoute("Healthy", time.Now().UnixMilli())
	if health.Load() == beforeHealth || stats().Selected[SelectorName] != "Healthy" {
		t.Fatal("a working route was not independently confirmed")
	}
	t.Logf("three failed TCP connections, %d requests on the good candidate, prior stream still open, new request delivered", beforeHealth)
}

func TestRouteRecoveryPolicy(t *testing.T) {
	stats := controllerStats{FailedGroup: "GLOBAL", Selected: map[string]string{"GLOBAL": "Auto", "Auto": "node", "Other": "elsewhere"}}
	if !stats.failedRoute("node") || stats.failedRoute("elsewhere") || stats.failedRoute("DIRECT") {
		t.Fatal("mismatched failed group")
	}
	stats.Selected["Auto"] = "GLOBAL"
	if stats.failedRoute("node") {
		t.Fatal("cyclic group")
	}
	m := &MihomoProcess{}
	now := time.Now()
	at := now.UnixMilli()
	if m.recoveryCandidates("node", at-16000, now) != nil || m.recoveryCandidates("node", at, now) == nil {
		t.Fatal("freshness")
	}
	m.markFailed(m.generation, "node")
	if m.recoveryCandidates("other", at+29000, now.Add(29*time.Second)) != nil {
		t.Fatal("no cooldown")
	}
	if avoid := m.recoveryCandidates("other", at+31000, now.Add(31*time.Second)); !avoid["other"] || !avoid["node"] {
		t.Fatal("recent failures were not excluded")
	}
	if avoid := m.recoveryCandidates("other", at+960000, now.Add(16*time.Minute)); !avoid["other"] || avoid["node"] {
		t.Fatal("failure never expired")
	}
	m.resetNodes()
	m.markFailed(m.generation-1, "obsolete")
	if len(m.failover.avoidUntil) != 0 || !m.failover.nextCheck.IsZero() {
		t.Fatal("carried stale failure into a new network")
	}
}
