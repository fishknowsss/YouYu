package biz

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

type repairTestNetwork struct {
	*privateNetwork
	failRestore atomic.Bool
}

func (p *repairTestNetwork) RestoreSystemProxy(context.Context, string) error {
	if p.failRestore.Load() {
		return errors.New("无法恢复系统代理")
	}
	return nil
}

func TestLiveRepair(t *testing.T) {
	t.Parallel()
	var requests atomic.Int32
	finish := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/stream" {
			fmt.Fprint(w, "before")
			w.(http.Flusher).Flush()
			select {
			case <-finish:
				fmt.Fprint(w, "after")
			case <-r.Context().Done():
			}
			return
		}
		requests.Add(1)
		fmt.Fprint(w, "proxies:\n  - {name: Local, type: direct}\nproxy-groups:\n  - {name: 节点选择, type: select, proxies: [Local]}\nrules: [\"MATCH,节点选择\"]\n")
	}))
	t.Cleanup(server.Close)
	s, base := realCore(t, server.URL)
	p := &repairTestNetwork{privateNetwork: base}
	s.platform, s.opts.Platform = p, p
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = server.URL+"/sub", "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, s, "start", "[]")
	m := s.mihomo
	before := m.tunnelTarget()
	proxy, _ := url.Parse(s.proxyURL())
	client := http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}, Timeout: 5 * time.Second}
	resp, err := client.Get(server.URL + "/stream")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	chunk := make([]byte, 6)
	if _, err = io.ReadFull(resp.Body, chunk); err != nil || string(chunk) != "before" {
		t.Fatal("missing start", err)
	}
	s.recordError(errors.New("DNS 解析失败"))
	start := time.Now()
	snap := callSnapshot(t, s, "repair", "[]")
	elapsed := time.Since(start)
	close(finish)
	tail, err := io.ReadAll(resp.Body)
	if err != nil || string(tail) != "after" || before != m.tunnelTarget() || requests.Load() != 1 || p.claims.Load() != 1 || snap.Diagnostics.LastError != "" {
		t.Fatal("live repair disturbed session", err)
	}
	t.Logf("DNS repair %s, stream uninterrupted, core, ports and subscription unchanged", elapsed.Round(time.Microsecond))
	s.recordError(errors.New("订阅不可用"))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = s.Dispatch(ctx, "repair", []byte("[]")); !errors.Is(err, context.Canceled) || requests.Load() != 1 {
		t.Fatal("canceled repair changed state", err)
	}
	callSnapshot(t, s, "repair", "[]")
	if requests.Load() != 2 || before != m.tunnelTarget() {
		t.Fatal("subscription repair restarted core or skipped refresh")
	}

	// Invalidate only this test client's controller credentials. A failure of
	// the running controller triggers a restart from the accepted local copy.
	m.mu.Lock()
	m.secret = "invalid-local-fixture"
	m.mu.Unlock()
	snap = callSnapshot(t, s, "repair", "[]")
	if snap.Status != "running" || before.ProcessID == m.tunnelTarget().ProcessID || requests.Load() != 2 || p.claims.Load() != 2 {
		t.Fatal("offline restart did not recover the core")
	}
	if err := s.CloseForRepair(); err != nil {
		t.Fatal(err)
	}
	again, err := NewService(s.opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		p.failRestore.Store(false)
		if err := again.Close(); err != nil {
			t.Error(err)
		}
	})
	if err = again.ResumeAfterRestart(t.Context()); err != nil || !again.isRunning() || requests.Load() != 2 || p.claims.Load() != 3 {
		t.Fatal("resume after manual relaunch", err)
	}
	if _, err = os.Stat(again.resumeFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("reusable restart record", err)
	}
	p.failRestore.Store(true)
	if _, err = again.Dispatch(t.Context(), "stop", []byte("[]")); err == nil || !again.mihomo.IsRunning() {
		t.Fatal("stopped a still-owned listener")
	}
	again.checkNetworkHealth(t.Context(), true)
	if p.claims.Load() != 3 || !again.mihomo.IsRunning() {
		t.Fatal("wake changed network ownership during pending restore")
	}
	if _, err = again.Dispatch(t.Context(), "start", []byte("[]")); err == nil {
		t.Fatal("restarted over a failed restore")
	}
	p.failRestore.Store(false)
	if snap = callSnapshot(t, again, "repair", "[]"); snap.Status != "stopped" || again.isRunning() || p.claims.Load() != 3 {
		t.Fatal("repair reconnected against a prior stop")
	}
	t.Log("subscription refreshed in place, unavailable controller replaced offline, relaunch resumed once, failed stop repaired without reacquiring proxy")
}
