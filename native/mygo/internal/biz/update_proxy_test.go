package biz

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestUpdateProxyBoundaries(t *testing.T) {
	t.Parallel()
	s := cloudTestService(t, t.TempDir(), "")
	if s.CheckUpdateProxy() == nil {
		t.Fatal("accepted stopped proxy")
	}
	var calls atomic.Int32
	started := make(chan struct{})
	controller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "POST" || r.URL.Path != "/proxies/GLOBAL/update" || r.Header.Get("Authorization") != "Bearer local-test" {
			t.Errorf("unexpected controller request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(400)
			return
		}
		switch r.Header.Get("YouYu-Update-Host") {
		case "youyu.fishknowsss.com":
			http.Error(w, "private upstream failure", http.StatusBadGateway)
		case "github.com":
			http.Redirect(w, r, "/unexpected", http.StatusTemporaryRedirect)
		case "dl.fishknowsss.com":
			close(started)
			<-r.Context().Done()
		case "fishknowsss.github.io":
			s.mihomo.resetNodes()
			w.Header().Set("Connection", "Upgrade")
			w.Header().Set("Upgrade", "youyu-update")
			w.WriteHeader(101)
		default:
			t.Error("unexpected target")
			w.WriteHeader(400)
		}
	}))
	defer controller.Close()
	attachMockRunningCore(t, s, controller, "")
	m := s.mihomo
	m.mu.Lock()
	m.liveMode, m.secret = "direct", "local-test"
	m.mu.Unlock()
	if s.CheckUpdateProxy() == nil {
		t.Fatal("accepted direct mode")
	}
	if _, err := s.DialUpdateProxy(t.Context(), "tcp", "github.com:443"); err == nil {
		t.Fatal("dialed in direct mode")
	}
	m.mu.Lock()
	m.liveMode = "global"
	m.mu.Unlock()
	for _, addr := range []string{"localhost:443", "github.com:80", "[github.com]:443", "github.com.invalid:443", "sub@github.com:443", "github.com:0443"} {
		if _, err := s.DialUpdateProxy(t.Context(), "tcp", addr); err == nil {
			t.Fatalf("accepted %s", addr)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("invalid request reached controller")
	}
	if _, err := s.DialUpdateProxy(t.Context(), "tcp", "youyu.fishknowsss.com:443"); err != errUpdateTarget {
		t.Fatal("expected a sanitized upstream dial error", err)
	}
	for _, addr := range []string{"github.com:443", "fishknowsss.github.io:443"} {
		if _, err := s.DialUpdateProxy(t.Context(), "tcp", addr); err == nil || err == errUpdateTarget {
			t.Fatal("accepted redirect or changed session")
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := s.DialUpdateProxy(ctx, "tcp", "dl.fishknowsss.com:443")
		done <- err
	}()
	select {
	case <-started:
		cancel()
	case <-time.After(2 * time.Second):
		t.Fatal("missing request")
	}
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) || calls.Load() != 4 {
			t.Fatal("unexpected cancellation", err, calls.Load())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("handshake did not stop")
	}
}

// Stop at a local CONNECT endpoint. No DNS lookup, outgoing proxy or TLS
// credentials are needed to exercise the full packaged controller route.
func TestLiveUpdateProxy(t *testing.T) {
	t.Parallel()
	closed := make(chan struct{}, 2)
	probe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || r.Host != "release-assets.githubusercontent.com:443" {
			t.Error("unexpected target", r.Host)
			w.WriteHeader(400)
			return
		}
		conn, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		fmt.Fprint(conn, "HTTP/1.1 200 Connection established\r\n\r\n")
		if b, err := rw.ReadByte(); err != nil || b != 42 {
			t.Error("missing probe", b, err)
			return
		}
		_, _ = conn.Write([]byte{43})
		if _, err := rw.ReadByte(); err == io.EOF {
			closed <- struct{}{}
		}
	}))
	t.Cleanup(probe.Close)
	host, port, _ := net.SplitHostPort(probe.Listener.Addr().String())
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `proxies:
  - {name: test, type: http, server: %s, port: %s}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [test]}
rules: ["MATCH,REJECT"]
`, host, port)
	}))
	t.Cleanup(sub.Close)
	svc, _ := realCore(t, sub.URL)
	st := defaultSettings()
	st.LocalSubscriptionURL = sub.URL + "/list"
	st.RuleProfile, st.Strategy, st.SelectedNode = "subscription", "manual", "test"
	if err := svc.settings.save(st); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, svc, "start", "[]")
	for _, mode := range []string{"rule", "global"} {
		if mode == "global" {
			callSnapshot(t, svc, "setMode", `["global"]`)
		}
		conn, err := svc.DialUpdateProxy(t.Context(), "tcp", "release-assets.githubusercontent.com:443")
		if err != nil {
			t.Fatalf("mode %s: %v", mode, err)
		}
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		_, err = conn.Write([]byte{42})
		var data [1]byte
		_, readErr := io.ReadFull(conn, data[:])
		conn.Close()
		if err != nil || readErr != nil || data[0] != 43 {
			t.Fatal("incorrect relay", err, readErr, data[0])
		}
		select {
		case <-closed:
		case <-time.After(2 * time.Second):
			t.Fatal("proxy was left open")
		}
	}
}
