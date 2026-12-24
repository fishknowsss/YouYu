package biz

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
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
	done := make(chan NodeBandwidthResult, 1)
	go func() { done <- m.TestNodeBandwidth(ctx, "东京 A", 5) }()
	select {
	case <-started:
	case res := <-done:
		t.Fatal("probe never reached chosen node", res)
	case <-time.After(3 * time.Second):
		t.Fatal("probe stalled")
	}
	expectLocal()
	if res := m.TestNodeBandwidth(ctx, "东京 A", 3); res.Error != "已有节点在测速" {
		t.Fatal("second download started")
	}
	m.resetNodes()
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
	expectLocal()
}
