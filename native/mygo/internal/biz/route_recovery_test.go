package biz

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestReleaseSamples(t *testing.T) {
	start := time.UnixMilli(100000)
	for _, tc := range []struct {
		name                 string
		seconds, first, last int64
		want                 bool
	}{
		{"sustained", 18, 128, 512, true},
		{"initial", 11, 12, 32, false},
		{"idle", 18, 128, 128, false},
		{"tiny", 18, 12, 24, false},
		{"caught up", 18, 128, 768, false},
		{"fast overall", 18, 1024, 1152, false},
		{"old", 36, 128, 512, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var r releaseRecovery
			at := start.Add(time.Duration(tc.seconds) * time.Second)
			x := releaseTransfer{Node: "A", Started: start.UnixMilli(), Bytes: tc.first << 10}
			if r.observe(x, at.Add(-10*time.Second)) {
				t.Fatal("first sample")
			}
			x.Bytes = tc.last << 10
			if r.observe(x, at) != tc.want {
				t.Fatal("wrong decision")
			}
		})
	}
	var r releaseRecovery
	x := releaseTransfer{Node: "A", Started: start.UnixMilli(), Bytes: 64 << 10}
	r.observe(x, start.Add(5*time.Second))
	x.Node, x.Bytes = "B", 96<<10
	if r.observe(x, start.Add(15*time.Second)) {
		t.Fatal("compared different nodes")
	}
	x.Started++
	x.Bytes += 32 << 10
	if r.observe(x, start.Add(22*time.Second)) {
		t.Fatal("compared different transfers")
	}
	r.nextCheck = start.Add(time.Minute)
	x.Bytes += 32 << 10
	if r.observe(x, start.Add(30*time.Second)) {
		t.Fatal("ignored cooldown")
	}
}

func TestReleaseRouteScope(t *testing.T) {
	const rule = "DOMAIN,release-assets.githubusercontent.com," + releaseGroup
	for _, tc := range []struct {
		profile, subscription string
		want                  bool
	}{
		{"ruleset", "", true},
		{"ruleset", "proxies: [{name: A, type: direct}]", true},
		{"subscription", "proxies: [{name: A, type: direct}]", false},
		{"ruleset", "proxies: [{name: A, type: direct}]\nrules: [\"MATCH,A\"]", false},
		{"ruleset", "proxies: [{name: A, type: direct}]\nproxy-groups: [{name: " + releaseGroup + ", type: select, proxies: [A]}]", false},
	} {
		cfg, err := BuildMihomoConfig(MihomoConfigInput{RuleProfile: tc.profile, SubscriptionConfigText: tc.subscription})
		if err != nil || strings.Contains(cfg, rule) != tc.want {
			t.Fatal(tc, err)
		}
	}
}

func TestLiveReleaseRecovery(t *testing.T) {
	t.Parallel()
	// Both CONNECT peers terminate locally. No DNS, TLS or public CDN access.
	chunk := strings.Repeat("s", 16<<10)
	finish := make(chan struct{})
	var once sync.Once
	var primaryOffline, backupOffline atomic.Bool
	end := func() { once.Do(func() { close(finish) }) }
	defer end()
	gateway := func(name string, offline *atomic.Bool) string {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if offline.Load() {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			if r.Method != "CONNECT" {
				t.Errorf("unexpected method %s", r.Method)
				return
			}
			conn, rw, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(35 * time.Second))
			fmt.Fprint(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
			req, err := http.ReadRequest(rw.Reader)
			if err != nil {
				return
			}
			defer req.Body.Close()
			switch req.URL.Path {
			case "/check":
				time.Sleep(4 * time.Millisecond)
				fmt.Fprint(conn, "HTTP/1.1 204 No Content\r\n\r\n")
			case "/stream":
				fmt.Fprint(conn, "HTTP/1.1 200 OK\r\nConnection: close\r\n\r\n")
				for {
					if _, err := io.WriteString(conn, chunk); err != nil {
						return
					}
					select {
					case <-finish:
						fmt.Fprint(conn, "complete")
						return
					case <-time.After(time.Second):
					}
				}
			default:
				fmt.Fprintf(conn, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\n\r\n%s", len(name), name)
			}
		}))
		t.Cleanup(server.Close)
		u, _ := url.Parse(server.URL)
		return u.Port()
	}
	slow, fast := gateway("Slow", &primaryOffline), gateway("Fast", &backupOffline)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `proxies:
  - {name: Slow, type: http, server: 127.0.0.1, port: %s}
  - {name: Fast, type: http, server: 127.0.0.1, port: %s}
  - {name: Private, type: http, server: 127.0.0.1, port: %s}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [Slow, Fast]}
rules: ["MATCH,节点选择"]
`, slow, fast, slow)
	}))
	t.Cleanup(server.Close)
	s, _ := realCore(t)
	s.mihomo.customDelayTargets = []string{server.URL + "/check?1", server.URL + "/check?2"}
	m := s.mihomo
	dir := filepath.Join(m.workDir(), "rulesets")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, rule := range ruleSetDefs {
		payload := testMinimalDomainMRS
		if rule.Behavior == "ipcidr" {
			payload = testMinimalIPCIDRMRS
		}
		if err := os.WriteFile(filepath.Join(dir, rule.Name+".mrs"), payload, 0600); err != nil {
			t.Fatal(err)
		}
	}
	st := defaultSettings()
	st.LocalSubscriptionURL = server.URL + "/sub"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	if snap := callSnapshot(t, s, "start", "[]"); snap.CurrentNode != "Slow" || snap.Strategy != "auto" {
		t.Fatal("unexpected primary", snap.CurrentNode)
	}
	proxy, _ := url.Parse(s.proxyURL())
	client := http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}, Timeout: 32 * time.Second}
	const cdn = "http://release-assets.githubusercontent.com"
	expect := func(host, node string) {
		t.Helper()
		resp, err := client.Get(host + "/which")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || string(body) != node {
			t.Fatalf("%s got %q, expected %s: %v", host, body, node, err)
		}
	}
	expect(cdn, "Slow")
	avoid := map[string]bool{"Slow": true}
	if err := m.limitReleaseCandidates(t.Context(), "Slow", avoid); err != nil || !avoid["Private"] || avoid["Fast"] {
		t.Fatal("candidate outside the original group", avoid, err)
	}
	if err := m.switchRelease(t.Context(), "Slow", "Private"); err == nil {
		t.Fatal("escaped original group")
	}
	begin := time.Now()
	stream, err := client.Get(cdn + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	if _, err = io.CopyN(io.Discard, stream.Body, int64(len(chunk))); err != nil {
		t.Fatal(err)
	}
	stats, err := m.readStats(t.Context(), true)
	if err != nil || stats.Release == nil || stats.Release.Node != "Slow" {
		t.Fatalf("missing download sample %+v, groups=%v, err=%v", stats.Release, stats.Selected, err)
	}
	if current, err := m.readStats(t.Context(), false); err != nil || current.Release != nil {
		t.Fatal("exposed private sample", err)
	}
	waitForRoute := func(group, want string, deadline time.Time) {
		t.Helper()
		for {
			groups, err := m.readGroups(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if groups[group].Now == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("wanted %s on %s, got %+v", want, group, groups[group])
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	waitForRoute(releaseGroup, "Fast", begin.Add(28*time.Second))
	t.Log("passive recovery after", time.Since(begin))
	expect(cdn, "Fast")
	expect("http://github.com", "Slow")
	expect("http://api.githubcopilot.com", "Slow")
	end()
	tail, err := io.ReadAll(stream.Body)
	if err != nil || !strings.HasSuffix(string(tail), "complete") {
		t.Fatal("interrupted stream", err)
	}
	if snap := callSnapshot(t, s, "getSnapshot", "[]"); snap.CurrentNode != "Slow" || snap.Strategy != "auto" {
		t.Fatal("primary changed")
	}
	failDials := func(offline *atomic.Bool) {
		t.Helper()
		offline.Store(true)
		for range 3 {
			if resp, err := client.Get(cdn + "/which"); err == nil {
				resp.Body.Close()
				if resp.StatusCode < 400 {
					t.Fatal("failed gateway succeeded")
				}
			}
		}
	}
	failDials(&backupOffline)
	waitForRoute(releaseGroup, SelectorName, time.Now().Add(3*time.Second))
	expect(cdn, "Slow")
	backupOffline.Store(false)
	if err := m.switchRelease(t.Context(), "Slow", "Fast"); err != nil {
		t.Fatal(err)
	}
	expect(cdn, "Fast")
	callSnapshot(t, s, "selectNode", `["Slow"]`)
	m.cacheMu.Lock()
	m.failover.downloads = releaseRecovery{last: *stats.Release}
	m.cacheMu.Unlock()
	s.recoverRelease(*stats.Release, 0)
	expect(cdn, "Slow")
	m.cacheMu.Lock()
	manualProbe := !m.failover.downloads.nextCheck.IsZero()
	m.cacheMu.Unlock()
	if manualProbe {
		t.Fatal("manual choice triggered recovery")
	}

	// Only the CDN is active. With no override, these failures must still
	// trigger the original independent health check and primary recovery.
	callSnapshot(t, s, "selectStrategy", `["auto"]`)
	expect(cdn, "Slow")
	failDials(&primaryOffline)
	waitForRoute(SelectorName, "Fast", time.Now().Add(3*time.Second))
	expect(cdn, "Fast")
	expect("http://github.com", "Fast")
}

func TestLiveRouteRecovery(t *testing.T) {
	t.Parallel()
	var attempts, health atomic.Int32
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(gateway.Close)
	offline, _ := url.Parse(gateway.URL)
	checkpoint, finish := make(chan struct{}), make(chan struct{})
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
			case <-checkpoint:
				fmt.Fprint(w, "during")
				w.(http.Flusher).Flush()
			case <-r.Context().Done():
				return
			}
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
	s, network := realCore(t)
	s.mihomo.customDelayTargets = []string{server.URL + "/check?1", server.URL + "/check?2"}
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
	// Client.Timeout includes time the server deliberately holds the body.
	// Verify the same stream across two independently bounded phases.
	streamCtx, cancelStream := context.WithCancel(t.Context())
	defer cancelStream()
	req, err := http.NewRequestWithContext(streamCtx, http.MethodGet, server.URL+"/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	opened := time.Now()
	streamLimit := time.AfterFunc(client.Timeout, cancelStream)
	defer streamLimit.Stop()
	stream, err := client.Transport.RoundTrip(req)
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
	deadline := since.Add(3 * time.Second)
	close(checkpoint)
	if _, err := io.ReadFull(stream.Body, buf); err != nil || string(buf) != "during" || !streamLimit.Stop() {
		t.Fatalf("held stream before recovery: %q after %s: %v", buf, time.Since(opened), err)
	}
	streamLimit.Reset(time.Until(deadline))
	for {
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
	t.Logf("held before third failure=%s, third failure to new response=%s, health probes=%d", since.Sub(opened), elapsed, health.Load())
	if elapsed > 3*time.Second {
		t.Errorf("delivery took %s", elapsed)
	}
	close(finish)
	tail, err := io.ReadAll(stream.Body)
	if err != nil || string(tail) != "after" || time.Now().After(deadline) {
		t.Fatalf("held stream after recovery: %q after %s: %v", tail, time.Since(since), err)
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

func TestManualNodeJitterWarningWithoutAutoSwitch(t *testing.T) {
	s := isolatedService(t, t.TempDir())
	ctrl := newMockController(t, nil)
	attachMockRunningCore(t, s, ctrl, "https://example.invalid/sub")
	st, err := s.settings.Read()
	if err != nil {
		t.Fatal(err)
	}
	st.Strategy = "manual"
	st.SelectedNode = "JP-01"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	s.stateMu.Lock()
	s.lastNode = "JP-01"
	s.stateMu.Unlock()

	now := time.Now().UnixMilli()
	s.publishSample(controllerStats{
		FailedGroup: SelectorName,
		FailedAt:    now,
		FailedCount: 4,
		FailedTotal: 6,
		FailedBurst: false,
		Selected:    map[string]string{SelectorName: "JP-01"},
	}, "JP-01")

	snap, err := s.ReadSnapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if snap.CurrentNode != "JP-01" || snap.Strategy != "manual" {
		t.Fatalf("manual node unexpectedly switched: node=%q strategy=%q", snap.CurrentNode, snap.Strategy)
	}
	if snap.NodeHealth.RouteWarning != routeJitterWarningText {
		t.Fatalf("expected gentle route warning on manual node, got %+v", snap.NodeHealth)
	}

	// Recovery clears the warning cleanly.
	s.publishSample(controllerStats{
		Selected: map[string]string{SelectorName: "JP-01"},
	}, "JP-01")
	snap, err = s.ReadSnapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if snap.NodeHealth.RouteWarning != "" {
		t.Fatalf("route warning did not clear after recovery: %+v", snap.NodeHealth)
	}
}

func TestLiveNodeTrafficBoundary(t *testing.T) {
	t.Parallel()
	subscription, names := localSubscription(2)
	replacement, _ := localSubscription(1)
	var refresh atomic.Bool
	payload := strings.Repeat("x", 32<<10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sub":
			if refresh.Load() {
				_, _ = w.Write(replacement)
			} else {
				_, _ = w.Write(subscription)
			}
		case "/first":
			_, _ = io.WriteString(w, payload)
		case "/second":
			_, _ = io.WriteString(w, payload[:4096])
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	s, _ := realCore(t)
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
	order := s.mihomo.usageSequence.Add(1)
	earlier, err := s.mihomo.readDesktopCatalog(t.Context(), "&groups=1", true)
	if err != nil || earlier.Runtime == nil {
		t.Fatal("missing usage", err)
	}
	get("/second", 4096)
	if err = s.tracker.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.tracker.beforeNodeChange(names[0])(order, earlier.Groups, earlier.Runtime)
	get("/second", 4096)
	refresh.Store(true)
	if next := callSnapshot(t, s, "updateSubscription", "[]"); next.CurrentNode != names[0] {
		t.Fatal("reload retained a removed node", next.CurrentNode)
	}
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
	if first.Download < int64(len(payload)) || second.Download < 8192 || switched.Traffic.TotalDownload != first.Download ||
		first.Download+second.Download != total.TotalDownload || first.Upload+second.Upload != total.TotalUpload ||
		total.TotalDownload != stoppedCounters.DownloadTotal || total.TotalUpload != stoppedCounters.UploadTotal ||
		total.NodeUsage.MostUsed == nil || total.NodeUsage.MostUsed.Name != names[0] {
		t.Fatal("usage moved to another node or counted twice")
	}
}

func TestLiveModeTrafficBoundary(t *testing.T) {
	t.Parallel()
	const size = 32 << 10
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list":
			fmt.Fprintf(w, `proxies:
  - {name: A, type: direct}
  - {name: B, type: direct}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [A, B, 负载均衡]}
  - {name: 负载均衡, type: load-balance, strategy: round-robin, proxies: [A, B], url: "http://%s/health", interval: 3600}
rules: ["MATCH,节点选择"]
`, r.Host)
		case "/data":
			_, _ = io.WriteString(w, strings.Repeat("x", size))
		case "/health":
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	s, _ := realCore(t)
	st := defaultSettings()
	st.LocalSubscriptionURL = srv.URL + "/list"
	st.Mode, st.RuleProfile, st.Strategy, st.SelectedNode = "global", "subscription", "manual", "A"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, s, "start", "[]")
	proxy, _ := url.Parse(s.proxyURL())
	client := http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}, Timeout: 3 * time.Second}
	transfer := func() {
		t.Helper()
		resp, err := client.Get(srv.URL + "/data")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if n, err := io.Copy(io.Discard, resp.Body); err != nil || n != size || resp.StatusCode != 200 {
			t.Fatal(n, err, resp.StatusCode)
		}
	}
	transfer()
	first := callSnapshot(t, s, "setMode", `["direct"]`).Traffic.TotalDownload
	transfer()
	direct := callSnapshot(t, s, "setMode", `["global"]`).Traffic.TotalDownload
	callSnapshot(t, s, "selectStrategy", `["load-balance"]`)
	transfer()
	manual := callSnapshot(t, s, "selectNode", `["B"]`).Traffic.TotalDownload
	transfer()
	total := callSnapshot(t, s, "stop", "[]").Traffic.TotalDownload
	s.traffic.mu.Lock()
	defer s.traffic.mu.Unlock()
	nodes := s.traffic.cached.NodeUsage
	t.Log("after A, direct, balanced, B:", first, direct, manual, total, "assigned:", nodes)
	if first < size || direct-first < size || manual-direct < size || total-manual < size ||
		len(nodes) != 2 || nodes["A"].Download != first || nodes["B"].Download != total-manual {
		t.Fatal("ambiguous traffic attributed to a node")
	}
}

func TestLiveFinalSessionRecovery(t *testing.T) {
	t.Parallel()
	// Plain HTTP on the two AnyTLS ports rejects new TLS sessions immediately.
	broken := httptest.NewServer(nil)
	t.Cleanup(broken.Close)
	u, _ := url.Parse(broken.URL)
	var probes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sub":
			fmt.Fprintf(w, `proxies:
  - {name: First, type: anytls, server: 127.0.0.1, port: %[1]s, password: local}
  - {name: Stale, type: anytls, server: 127.0.0.1, port: %[1]s, password: local}
  - {name: Working, type: direct}
proxy-groups:
  - {name: Final, type: select, proxies: [First, Stale, Working]}
rules: ["MATCH,Final"]
`, u.Port())
		case "/check":
			probes.Add(1)
			w.WriteHeader(204)
		default:
			fmt.Fprint(w, "ok")
		}
	}))
	t.Cleanup(srv.Close)
	s, _ := realCore(t)
	m := s.mihomo
	m.customDelayTargets = []string{srv.URL + "/check?1", srv.URL + "/check?2"}
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile, st.Mode = srv.URL+"/sub", "subscription", "global"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	if snap := callSnapshot(t, s, "start", "[]"); snap.CurrentNode != "First" || snap.Strategy != "auto" {
		t.Fatal("unexpected starting policy", snap.CurrentNode, snap.Strategy)
	}
	m.cacheMu.Lock()
	m.delayCache["Stale"] = nodeDelay{ms: 1, successes: 2, targets: 2, checkedAt: time.Now().UnixNano()}
	m.cacheMu.Unlock()
	client, err := newProxiedHTTPClient(s.proxyURL(), 7*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() {
			if resp, err := client.Get(srv.URL + "/data"); err == nil {
				resp.Body.Close()
				if resp.StatusCode < 400 {
					t.Errorf("unexpected success on broken route")
				}
			}
		})
	}
	wg.Wait()
	deadline := time.Now().Add(3 * time.Second)
	for {
		stats, err := m.readStats(t.Context(), true)
		if err != nil {
			t.Fatal(err)
		}
		if stats.Selected["Final"] == "Working" && probes.Load() >= 2 {
			break
		}
		if stats.Selected["Final"] == "Stale" || time.Now().After(deadline) {
			t.Fatalf("incorrect recovery: selected=%v dials=%+v probes=%d", stats.Selected, stats.Dials, probes.Load())
		}
		time.Sleep(15 * time.Millisecond)
	}
	resp, err := client.Get(srv.URL + "/data")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if data, err := io.ReadAll(resp.Body); err != nil || string(data) != "ok" {
		t.Fatalf("new request failed: %q %v", data, err)
	}
}
