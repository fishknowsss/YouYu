package biz

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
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
	callSnapshot(t, s, "selectNode", `["Stuck"]`)
	fail(2)
	if v := stats(); v.FailedAt != 0 {
		t.Fatal("counted core retries as separate connections")
	}
	fail(1)
	v := stats()
	if !v.failedRoute("Stuck") || v.FailedAt == 0 || health.Load() != 0 {
		t.Fatalf("missing failure on selected route %+v attempts=%d probes=%d", v, attempts.Load(), health.Load())
	}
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
	network.failRebind.Store(true)
	networkEvent("ethernet")
	if network.failRebind.Load() || network.rebound.Load() != 0 {
		t.Fatal("did not encounter transient failure")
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
	// The read-only controller observation supplies the time of the third
	// final failure. No desktop refresh, Flush, synthetic traffic or probe
	// may trigger recovery during the measured interval.
	if !failed.failedRoute("Stuck") || failed.FailedAt == 0 {
		t.Fatal("no final failure timestamp")
	}
	since := time.UnixMilli(failed.FailedAt)
	for deadline := since.Add(3 * time.Second); ; {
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
	resp, err := client.Get(server.URL + "/data")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || string(data) != "ok" {
		t.Fatal("new streams not using replacement", err)
	}
	elapsed := time.Since(since)
	t.Logf("third completed TCP failure to first new successful HTTP response: %s, health probes=%d", elapsed, health.Load())
	if elapsed > 3*time.Second {
		t.Errorf("delivery took %s", elapsed)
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
	// A remote site can fail even while the active route is healthy.
	beforeHealth := health.Load()
	m.cacheMu.Lock()
	m.failover.nextCheck = time.Time{}
	m.cacheMu.Unlock()
	s.recoverFailedRoute("Healthy", time.Now().UnixMilli())
	if health.Load() == beforeHealth || stats().Selected[SelectorName] != "Healthy" {
		t.Fatal("a working route was not independently confirmed")
	}
	network.failRebind.Store(true)
	networkEvent("wifi")
	if network.failRebind.Load() || network.rebound.Load() != 0 {
		t.Fatal("failed rebind was treated as complete")
	}
	networkEvent("wifi")
	if network.rebound.Swap(0) != int32(m.Ports().MixedPort) {
		t.Fatal("ignored switch after a transient rebind failure")
	}
	networkEvent("wifi")
	if network.rebound.Load() != 0 || network.claims.Load() != 1 {
		t.Fatal("repeated completed switch")
	}
	s.stateMu.Lock()
	last := s.lastError
	s.stateMu.Unlock()
	if last == "系统代理暂不可用" {
		t.Fatal("successful recovery retained transient error")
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

func TestLiveNodeTrafficBoundary(t *testing.T) {
	subscription, names := localSubscription(2)
	payload := strings.Repeat("x", 32<<10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sub":
			_, _ = w.Write(subscription)
		case "/first":
			_, _ = io.WriteString(w, payload)
		case "/second":
			_, _ = io.WriteString(w, payload[:4096])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	s, _ := realCore(t, server.URL)
	st := defaultSettings()
	st.Mode, st.RuleProfile = "global", "subscription"
	st.Strategy, st.SelectedNode = "manual", names[0]
	st.LocalSubscriptionURL = server.URL + "/sub"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	start := callSnapshot(t, s, "start", "[]")
	if start.CurrentNode != names[0] {
		t.Fatal("initial selection", start.CurrentNode)
	}
	proxy, _ := url.Parse(s.proxyURL())
	client := http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}, Timeout: 5 * time.Second}
	get := func(path string, bytes int64) {
		t.Helper()
		resp, err := client.Get(server.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		n, err := io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		if err != nil || n != bytes || resp.StatusCode != 200 {
			t.Fatal(n, err, resp.StatusCode)
		}
	}
	get("/first", int64(len(payload)))
	switched := callSnapshot(t, s, "selectNode", `["local-001"]`)
	// The pre-switch query can be overtaken by a periodic sample. Use
	// actual controller readings on both sides of another transfer and
	// deliver the earlier one after the new one has reached the ledger.
	at := time.Now()
	earlier, err := s.mihomo.readDesktopCatalog(t.Context(), "&groups=1", true)
	if err != nil || earlier.Runtime == nil {
		t.Fatal("missing usage", err)
	}
	get("/second", 4096)
	if err = s.tracker.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.tracker.beforeNodeChange(names[0])(at, earlier.Groups, *earlier.Runtime)
	stoppedCounters, err := s.mihomo.readStats(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	stopped := callSnapshot(t, s, "stop", "[]")
	s.traffic.mu.Lock()
	first, second := s.traffic.cached.NodeUsage[names[0]], s.traffic.cached.NodeUsage[names[1]]
	s.traffic.mu.Unlock()
	total := stopped.Traffic
	t.Logf("download counted before switch=%d node A=%d node B=%d total=%d", switched.Traffic.TotalDownload, first.Download, second.Download, total.TotalDownload)
	if first.Download < int64(len(payload)) || second.Download < 4096 || switched.Traffic.TotalDownload != first.Download ||
		first.Download+second.Download != total.TotalDownload || first.Upload+second.Upload != total.TotalUpload ||
		total.TotalDownload != stoppedCounters.DownloadTotal || total.TotalUpload != stoppedCounters.UploadTotal ||
		total.NodeUsage.MostUsed == nil || total.NodeUsage.MostUsed.Name != names[0] {
		t.Fatal("usage moved to another node or counted twice")
	}
}
