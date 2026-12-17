package biz

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"
)

func pendingCodex(now time.Time, proc string) RuntimeConnectionStats {
	up, down := int64(8192), int64(0)
	return RuntimeConnectionStats{ID: "session", Start: now.Format(time.RFC3339Nano), Upload: &up, Download: &down, Metadata: &RuntimeConnectionMetadata{Process: proc, Network: "TCP", Host: "API.OpenAI.Com."}}
}
func TestCodexConnectionLifetime(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c := pendingCodex(now, `C:\Program Files\Tool\CODEX.EXE`)
	r := codexRecovery{}
	check := func(offset int, want string, list ...RuntimeConnectionStats) time.Time {
		t.Helper()
		id, next := r.observe(list, now.Add(time.Duration(offset)*time.Second), "windows")
		if id != want {
			t.Fatalf("second %d: closed %q, want %q", offset, id, want)
		}
		return next
	}
	if !check(0, "", c, c).Equal(now.Add(8 * time.Second)) {
		t.Fatal("missing deadline")
	}
	check(7, "", c)
	check(8, c.ID, c)
	c.ID = "other"
	check(9, "", c)
	check(37, "", c)
	check(38, c.ID, c)
	check(80, "", c, c)
	check(81, "")
	check(82, "", c)
	c.Metadata.Host = "chatgpt.com"
	check(83, "", c)
	check(84, c.ID, c)
	c.Start = "not a timestamp"
	check(120, "", c)
	check(127, "", c)
	check(128, c.ID, c)
}
func TestCodexConnectionFilters(t *testing.T) {
	now := time.Now()
	mac := pendingCodex(now, "/Applications/Example/Codex")
	if initialCodexHost(mac, "darwin") == "" || initialCodexHost(mac, "windows") != "" {
		t.Fatal("process filter")
	}
	for _, change := range []func(*RuntimeConnectionStats){
		func(c *RuntimeConnectionStats) { c.ID = ".." },
		func(c *RuntimeConnectionStats) { c.Metadata.Process = "other-codex.exe" },
		func(c *RuntimeConnectionStats) { c.Metadata.Network = "udp" },
		func(c *RuntimeConnectionStats) { c.Metadata.Host = "notopenai.com" },
		func(c *RuntimeConnectionStats) { c.Metadata.Host = "openai.com.example.org" },
		func(c *RuntimeConnectionStats) { *c.Upload++ },
		func(c *RuntimeConnectionStats) { *c.Download = 1 },
		func(c *RuntimeConnectionStats) { *c.Upload = -1 },
		func(c *RuntimeConnectionStats) { c.Download = nil },
		func(c *RuntimeConnectionStats) { c.Upload = nil },
	} {
		c := pendingCodex(now, "codex.exe")
		change(&c)
		if initialCodexHost(c, "windows") != "" {
			t.Errorf("unexpected recovery for %+v", c)
		}
	}
}
func TestCodexRecheckAndControllerDNS(t *testing.T) {
	now := time.Now()
	proc := "codex"
	if runtime.GOOS == "windows" {
		proc += ".exe"
	}
	c := pendingCodex(now.Add(-20*time.Second), proc)
	var mu sync.Mutex
	var seen []string
	done := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" {
			w.WriteHeader(401)
			return
		}
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path)
		mu.Unlock()
		if r.URL.RequestURI() == "/connections/summary?sample=1" {
			_ = json.NewEncoder(w).Encode(map[string]any{"waiting": []RuntimeConnectionStats{c}})
			return
		}
		if r.URL.Path == "/cache/dns/flush" {
			done <- struct{}{}
		}
		w.WriteHeader(204)
	}))
	defer server.Close()
	m := NewMihomoProcess("", t.TempDir(), nil, nil, nil)
	m.ports.ControllerPort = server.Listener.Addr().(*net.TCPAddr).Port
	m.secret = "fixture"
	tracker := NewTrafficTracker(nil, m, nil)
	tracker.Start()
	tracker.flushMu.Lock()
	tracker.observeCodexConnections(context.Background(), []RuntimeConnectionStats{c}, now)
	tracker.flushMu.Unlock()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		tracker.Stop()
		t.Fatal("missed confirmation")
	}
	tracker.Stop()
	mu.Lock()
	defer mu.Unlock()
	if !slices.Equal(seen, []string{"GET /connections/summary", "DELETE /connections/session", "POST /cache/dns/flush"}) {
		t.Fatal(seen)
	}
	if tracker.recheck != nil || tracker.recovery.tracked != nil {
		t.Fatal("retained recheck")
	}
}
