package biz

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type launchCounter struct {
	PlatformAdapter
	launches atomic.Int32
}

func (p *launchCounter) StartChildProcess(cmd *exec.Cmd) (func(), error) {
	p.launches.Add(1)
	return p.PlatformAdapter.StartChildProcess(cmd)
}

func TestLiveBootAdmission(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Add(1) == 1 {
			fmt.Fprint(w, "proxies: [{name: valid, type: direct}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [valid]}]\nrules: [\"MATCH,节点选择\"]\n")
		} else {
			fmt.Fprint(w, "proxies: [{name: private-rejection-text, type: unsupported}]\n")
		}
	}))
	t.Cleanup(server.Close)
	s, p := realCore(t, server.URL)
	counter := &launchCounter{PlatformAdapter: s.mihomo.platform}
	s.mihomo.platform = counter
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = server.URL+"/first", "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	m := s.mihomo
	callSnapshot(t, s, "start", "[]")
	if counter.launches.Load() != 1 || p.claims.Load() != 1 {
		t.Fatal("cold start used a separate validator")
	}
	callSnapshot(t, s, "stop", "[]")
	callSnapshot(t, s, "start", "[]")
	if counter.launches.Load() != 2 || requests.Load() != 1 {
		t.Fatal("reconnect redownloaded a current subscription")
	}
	callSnapshot(t, s, "stop", "[]")
	m.mu.Lock()
	m.lastFetchedAt = time.Now().Add(-25 * time.Hour)
	m.mu.Unlock()
	snap := callSnapshot(t, s, "start", "[]")
	if snap.CurrentNode != "valid" || requests.Load() != 2 || p.claims.Load() != 3 || counter.launches.Load() != 4 {
		t.Fatalf("fallback did not restore accepted bytes: attempts %d, launches %d, claims %d", requests.Load(), counter.launches.Load(), p.claims.Load())
	}
	callSnapshot(t, s, "stop", "[]")
	config := filepath.Join(m.workDir(), "config.yaml")
	good, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	st.LocalSubscriptionURL = server.URL + "/new"
	if err = s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Dispatch(t.Context(), "start", []byte("[]")); !errors.Is(err, errRejectedConfig) {
		t.Fatalf("unexpected failure: %v", err)
	}
	raw, err := os.ReadFile(config)
	if err != nil || !bytes.Equal(good, raw) || requests.Load() != 3 || p.claims.Load() != 3 || counter.launches.Load() != 5 || m.IsRunning() || m.Ports().ControllerPort != 0 {
		t.Fatal("rejected startup replaced a previous config or claimed a listener")
	}
	for _, line := range s.logs.GetLogs(200) {
		if strings.Contains(line, "private-rejection-text") {
			t.Fatal("kernel rejected untrusted config into logs")
		}
	}
}

type canceledClaim struct {
	PlatformAdapter
	cancel   context.CancelFunc
	restored bool
}

func (p *canceledClaim) EnableSystemProxy(context.Context, string, int) error { p.cancel(); return nil }
func (p *canceledClaim) RestoreSystemProxy(context.Context, string) error {
	p.restored = true
	return nil
}

func TestLiveEasyStart(t *testing.T) {
	var gets atomic.Int32
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gets.Add(1)
		fmt.Fprint(w, "proxies: [{name: local, type: direct}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [local]}]\nrules: [\"MATCH,节点选择\"]\n")
	}))
	t.Cleanup(sub.Close)
	s, _ := realCore(t, sub.URL)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile, st.SubscriptionRefreshIntervalHours = sub.URL+"/sub", "subscription", 0
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	args := `[{"mode":"rule","strategy":"auto","selectedNode":null},"easy-start",{"requestId":"easy-start-test"}]`
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	original := s.platform
	platform := &canceledClaim{PlatformAdapter: original, cancel: cancel}
	s.platform = platform
	_, err := s.Dispatch(ctx, "saveSettings", []byte(args))
	if !errors.Is(err, context.Canceled) || s.isRunning() || s.mihomo.IsRunning() || !platform.restored {
		t.Fatal("cancellation during proxy acquisition left a live service", err)
	}
	s.platform = original
	snap := callSnapshot(t, s, "saveSettings", args)
	if snap.Status != "running" || snap.CurrentNode != "local" || snap.Features.SubscriptionRefreshIntervalHours != 0 || gets.Load() != 1 {
		t.Fatal("easy start did not supply final state", snap.Status, snap.CurrentNode, gets.Load())
	}
}

func TestLiveStoppedRefresh(t *testing.T) {
	var gets atomic.Int32
	var invalid atomic.Bool
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gets.Add(1)
		if invalid.Load() {
			fmt.Fprint(w, "proxies: [{name: broken, type: unsupported}]\n")
			return
		}
		fmt.Fprint(w, "proxies: [{name: accepted, type: direct}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [accepted]}]\nrules: [\"MATCH,节点选择\"]\n")
	}))
	t.Cleanup(sub.Close)
	s, p := realCore(t, sub.URL)
	m := s.mihomo
	counter := &launchCounter{PlatformAdapter: m.platform}
	m.platform = counter
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = sub.URL, "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	refresh := func() { t.Helper(); callSnapshot(t, s, "updateSubscription", "[]") }
	refresh()
	cache := filepath.Join(m.workDir(), subscriptionCacheName(sub.URL))
	file, err := os.Stat(cache)
	if err != nil {
		t.Fatal(err)
	}
	refresh()
	same, err := os.Stat(cache)
	if err != nil || !os.SameFile(file, same) || counter.launches.Load() != 1 || gets.Load() != 2 {
		t.Fatal("unchanged refresh skipped the server, replaced the file or relaunched a validator")
	}
	st.SnifferEnabled = !st.SnifferEnabled
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	refresh()
	if counter.launches.Load() != 2 {
		t.Fatal("changed settings must be validated")
	}
	invalid.Store(true)
	if _, err := s.Dispatch(t.Context(), "updateSubscription", []byte("[]")); !errors.Is(err, errRejectedConfig) {
		t.Fatal("invalid revision was accepted", err)
	}
	invalid.Store(false)
	refresh()
	if counter.launches.Load() != 3 || gets.Load() != 5 || p.claims.Load() != 0 || m.IsRunning() {
		t.Fatal("rejected content displaced previous stage")
	}
	raw, err := os.ReadFile(cache)
	if err != nil || !bytes.Contains(raw, []byte("accepted")) {
		t.Fatal("lost valid subscription")
	}
	if err = os.WriteFile(cache, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	refresh()
	saved, err := os.ReadFile(cache)
	if err != nil || !bytes.Equal(raw, saved) {
		t.Fatal("fresh accepted response did not repair cache")
	}
	// Reusing a staged response must never authorize a new process.
	m.binaryPath = filepath.Join(t.TempDir(), "untrusted")
	if err = os.WriteFile(m.binaryPath, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, op := range []string{"updateSubscription", "start"} {
		if _, err = s.Dispatch(t.Context(), op, []byte("[]")); err == nil || !strings.Contains(err.Error(), "内核校验失败") {
			t.Fatalf("%s: %v", op, err)
		}
	}
	if counter.launches.Load() != 3 || gets.Load() != 6 || p.claims.Load() != 0 {
		t.Fatal("launched or contacted source with modified executable")
	}
}

func BenchmarkLiveSubscription(b *testing.B) {
	var downloads, revision atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		downloads.Add(1)
		n := revision.Load()
		fmt.Fprintf(w, "proxies: [{name: node-%d, type: direct}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [node-%d]}]\nrules: [\"MATCH,节点选择\"]\n", n, n)
	}))
	b.Cleanup(server.Close)
	s, _ := realCore(b, server.URL)
	counter := &launchCounter{PlatformAdapter: s.mihomo.platform}
	s.mihomo.platform = counter
	st := defaultSettings()
	st.RuleProfile = "subscription"
	save := func() {
		st.LocalSubscriptionURL = fmt.Sprintf("%s/local/%d", server.URL, revision.Add(1))
		if err := s.settings.save(st); err != nil {
			b.Fatal(err)
		}
	}
	call := func(ctx context.Context, name string) {
		if _, err := s.Dispatch(ctx, name, []byte("[]")); err != nil {
			b.Fatal(name, err)
		}
	}
	save()
	for _, name := range []string{"NewSource", "Reconnect", "Changed", "StoppedUnchanged"} {
		b.Run(name, func(b *testing.B) {
			if name == "StoppedUnchanged" {
				call(b.Context(), "stop")
				call(b.Context(), "updateSubscription")
			} else if name != "NewSource" {
				call(b.Context(), "start")
				if name == "Reconnect" {
					call(b.Context(), "stop")
				}
			}
			downloads.Store(0)
			counter.launches.Store(0)
			b.ReportAllocs()
			for b.Loop() {
				if name == "StoppedUnchanged" {
					call(b.Context(), "updateSubscription")
				} else if name == "Changed" {
					revision.Add(1)
					call(b.Context(), "updateSubscription")
				} else {
					b.StopTimer()
					if name == "NewSource" {
						save()
					}
					b.StartTimer()
					call(b.Context(), "start")
					b.StopTimer()
					call(b.Context(), "stop")
					b.StartTimer()
				}
			}
			b.ReportMetric(float64(downloads.Load())/float64(b.N), "fetch/op")
			b.ReportMetric(float64(counter.launches.Load())/float64(b.N), "exe/op")
		})
	}
}
