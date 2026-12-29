package biz

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A CONNECT endpoint stops the test at the local TLS boundary. Nothing is
// forwarded. The TLS and byte-count success path runs in the upstream module.
func TestLiveBandwidthIsolation(t *testing.T) {
	t.Parallel()
	var attempts, regions atomic.Int32
	started, closed := make(chan struct{}, 1), make(chan struct{}, 1)
	probe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "CONNECT" && r.Host == "www.cloudflare.com:443" {
			regions.Add(1)
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		if r.Method != "CONNECT" || r.Host != "speed.cloudflare.com:443" {
			t.Error("unexpected target")
			w.WriteHeader(400)
			return
		}
		if attempts.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		conn, buf, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(6 * time.Second))
		fmt.Fprint(conn, "HTTP/1.1 200 Connection established\r\n\r\n")
		if _, err := buf.ReadByte(); err != nil {
			t.Error(err)
			return
		}
		started <- struct{}{}
		_, _ = io.Copy(io.Discard, buf)
		closed <- struct{}{}
	}))
	t.Cleanup(probe.Close)
	host, port, _ := net.SplitHostPort(probe.Listener.Addr().String())
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `proxies:
  - {name: local, type: direct}
  - {name: "东京 A", type: http, server: %s, port: %s}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [local, "东京 A"]}
rules: ["MATCH,节点选择"]
`, host, port)
	}))
	t.Cleanup(server.Close)
	svc, _ := realCore(t, server.URL)
	m := svc.mihomo
	st := defaultSettings()
	st.LocalSubscriptionURL = server.URL + "/list"
	st.RuleProfile, st.Strategy, st.SelectedNode = "subscription", "manual", "local"
	if err := svc.settings.save(st); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, svc, "start", "[]")
	ctx := t.Context()
	expectLocal := func() {
		t.Helper()
		if node, err := m.GetCurrentNode(ctx); err != nil || node != "local" {
			t.Fatalf("selection changed: %s, %v", node, err)
		}
	}
	expectLocal()
	if _, err := m.exitRegion(ctx, "东京 A"); err == nil || regions.Load() != 1 {
		t.Fatal("failed region probe accepted", err, regions.Load())
	}
	expectLocal()
	res := m.TestNodeBandwidth(ctx, "东京 A", 3)
	if res.Error == "" || res.Bytes != 0 || attempts.Load() != 1 {
		t.Fatalf("failed request %+v, attempts %d", res, attempts.Load())
	}
	expectLocal()
	for _, current := range []bool{false, true} {
		raw := `["东京 A",5,{"requestId":"probe-named"}]`
		if current {
			if snap := callSnapshot(t, svc, "selectNode", `["东京 A"]`); snap.CurrentNode != "东京 A" {
				t.Fatal("unexpected route", snap.CurrentNode)
			}
			raw = `[null,null,{"requestId":"probe-current"}]`
		}
		args, err := ParseWindowRequest("testNodeBandwidth", json.RawMessage(raw))
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan NodeBandwidthResult, 1)
		go func() {
			res, err := svc.Execute(ctx, "testNodeBandwidth", args)
			if err != nil {
				t.Error(err)
				done <- NodeBandwidthResult{}
				return
			}
			done <- res.(NodeBandwidthResult)
		}()
		select {
		case <-started:
		case res := <-done:
			t.Fatal("probe never reached chosen node", res)
		case <-time.After(3 * time.Second):
			t.Fatal("probe stalled")
		}
		if !current {
			expectLocal()
		}
		if res := m.TestNodeBandwidth(ctx, "东京 A", 3); res.Error != "已有节点在测速" {
			t.Fatal("second download started")
		}
		at := time.Now()
		if current {
			if !svc.CancelOperation("probe-current") {
				t.Fatal("missing cancellable operation")
			}
		} else {
			m.resetNodes()
		}
		select {
		case res := <-done:
			if res.Error != "测速已取消" {
				t.Fatal(res)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("cancellation stalled")
		}
		select {
		case <-closed:
		case <-time.After(2 * time.Second):
			t.Fatal("TLS connection still open")
		}
		t.Logf("current=%t canceled and disconnected in %s", current, time.Since(at))
		if !current {
			expectLocal()
		}
	}
	if attempts.Load() != 3 {
		t.Fatal("unexpected download count", attempts.Load())
	}
}

func TestBandwidthRouteAndRate(t *testing.T) {
	paths := make(chan string, 5)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" && r.URL.Path == "/proxies" {
			fmt.Fprintf(w, `{"providerVersion":3,"providers":[{"name":"source","nodes":["A","B"]}],
				"groups":{%q:{"all":["balance"],"now":"balance"},"balance":{"all":["A","B"]}}}`, SelectorName)
			return
		}
		if r.Method != "POST" {
			t.Error("unexpected route mutation", r.Method, r.URL)
			http.Error(w, "unexpected", 400)
			return
		}
		paths <- r.URL.Path + "?" + r.URL.RawQuery
		switch r.URL.Path {
		case "/proxies/DIRECT/bandwidth":
			fmt.Fprint(w, `{"nodeName":"DIRECT","bytes":104096,"sampleBytes":100000,"durationMs":2000,"setupMs":100}`)
		case "/proxies/invalid/bandwidth":
			fmt.Fprint(w, `{"nodeName":"invalid","bytes":10000001,"sampleBytes":9999999,"durationMs":2000}`)
		default:
			fmt.Fprint(w, `{"nodeName":"B","bytes":10000000,"sampleBytes":9999000,"durationMs":249.975,"setupMs":1024}`)
		}
	}))
	defer server.Close()
	svc := cloudTestService(t, t.TempDir(), "")
	attachMockRunningCore(t, svc, server, "https://sub.invalid")
	m := svc.mihomo
	m.cacheMu.Lock()
	m.hasProviders = true
	m.cacheMu.Unlock()
	for _, tc := range []struct{ mode, name, path string }{
		{"rule", "", "/proxies/" + SelectorName},
		{"global", "", "/proxies/GLOBAL"},
		{"direct", "B", "/providers/proxies/source/B"},
		{"direct", "", "/proxies/DIRECT"},
		{"rule", "invalid", "/proxies/invalid"},
	} {
		m.mu.Lock()
		m.liveMode = tc.mode
		m.mu.Unlock()
		result := m.TestNodeBandwidth(t.Context(), tc.name, 0)
		select {
		case path := <-paths:
			if path != tc.path+"/bandwidth?seconds=4" {
				t.Fatal("wrong outbound", path)
			}
		default:
			t.Fatal("missing request", tc)
		}
		switch {
		case tc.name == "invalid":
			if result.Error == "" || result.Mbps != 0 {
				t.Fatal("over-budget response accepted", result)
			}
		case tc.mode == "direct" && tc.name == "":
			if result.NodeName != "DIRECT" || result.Mbps != 0.4 || result.ShortSample {
				t.Fatal("invalid direct sample", result)
			}
		default:
			if result.Error != "" || result.NodeName != "B" || result.Mbps != 320 || result.BytesPerSecond != 40_000_000 || result.SetupMs != 1024 || !result.ShortSample {
				t.Fatal("setup or buffered bytes affected rate", result)
			}
		}
	}
}

func TestBandwidthSessionAfterTestingAnotherNode(t *testing.T) {
	ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method != "POST" {
			return false
		}
		switch r.URL.Path {
		case "/proxies/JP-01/bandwidth", "/proxies/HK-01/bandwidth":
			fmt.Fprintf(w, `{"nodeName":%q,"bytes":5000000,"sampleBytes":4700000,"durationMs":800}`, strings.Split(r.URL.Path, "/")[2])
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		return true
	})
	start := func(strategy string) *Service {
		t.Helper()
		s := cloudTestService(t, t.TempDir(), "")
		callSnapshot(t, s, "saveSettings", `[{"strategy":"`+strategy+`","selectedNode":"removed"},"advanced-save"]`)
		attachMockRunningCore(t, s, ctrl, "https://sub.invalid")
		if snap := callSnapshot(t, s, "getSnapshot", "[]"); snap.CurrentNode != "JP-01" || snap.Strategy != strategy {
			t.Fatal(snap.CurrentNode, snap.Strategy)
		}
		return s
	}
	s := start("manual")
	probe := func(args string) map[string]NodeBandwidthResult {
		t.Helper()
		if _, err := s.Dispatch(t.Context(), "testNodeBandwidth", []byte(args)); err != nil {
			t.Fatal(err)
		}
		return s.testSession("bandwidth").Bandwidth
	}
	if v := probe(`["JP-01"]`); v["JP-01"].Mbps != 47 {
		t.Fatal(v)
	}
	if v := probe(`[null]`); v[""].Error == "" {
		t.Fatal(v)
	}
	if v := probe(`["HK-01"]`); v[""].Error == "" || v["HK-01"].Mbps != 47 {
		t.Fatal("other node erased route failure", v)
	}
	if v := probe(`["JP-01"]`); v[""].Error != "" || v["JP-01"].Mbps != 47 {
		t.Error("current node measurement did not replace route failure", v)
	}
	s = start("auto")
	if v := probe(`[null]`); v[""].Error == "" {
		t.Fatal(v)
	}
	if snap := callSnapshot(t, s, "selectNode", `["JP-01"]`); snap.CurrentNode != "JP-01" || snap.Strategy != "manual" {
		t.Fatal(snap.CurrentNode, snap.Strategy)
	}
	if v := s.testSession("bandwidth").Bandwidth; v[""].Error != "" {
		t.Fatal("pinning the current node kept auto failure", v)
	}
}
