package biz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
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
	check(84, "", c)
	check(91, c.ID, c)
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
	for osName, proc := range map[string]string{"darwin": "/Applications/ChatGPT.app/Contents/MacOS/ChatGPT", "windows": "ChatGPT.exe"} {
		app := pendingCodex(now, proc)
		app.Metadata.Host = "ws.chatgpt.com"
		if initialCodexHost(app, osName) == "" {
			t.Fatal("ChatGPT was missed")
		}
		*app.Download = 1
		if initialCodexHost(app, osName) != "" {
			t.Fatal("interrupted stream")
		}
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
		func(c *RuntimeConnectionStats) { *c.Upload = 0 },
		func(c *RuntimeConnectionStats) { c.Metadata.Process = "browser.exe" },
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
func TestCodexRecheckAndConditionalClose(t *testing.T) {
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
		seen = append(seen, r.Method+" "+r.URL.RequestURI())
		mu.Unlock()
		if r.URL.RequestURI() == "/connections/summary?sample=1" {
			_ = json.NewEncoder(w).Encode(controllerStats{Waiting: []RuntimeConnectionStats{c}})
			return
		}
		if r.URL.Path == "/connections/session/pending" {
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
	tracker.observeCodexConnections(context.Background(), []RuntimeConnectionStats{c}, now.Add(-codexStall))
	tracker.observeCodexConnections(context.Background(), []RuntimeConnectionStats{c}, now.Add(-50*time.Millisecond))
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
	if !slices.Equal(seen, []string{"GET /connections/summary?sample=1", "DELETE /connections/session/pending?upload=8192"}) {
		t.Fatal(seen)
	}
	if tracker.recheck != nil || tracker.recovery.tracked != nil {
		t.Fatal("retained recheck")
	}
}

// Use a real mixed port and an isolated CONNECT peer. Strict process lookup
// used to skip the domain rule and leave Waiting empty until a process rule ran.
func TestLiveOpenAIWaitingSample(t *testing.T) {
	t.Parallel()
	received := make(chan struct{}, 1)
	gate := make(chan struct{})
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || r.Host != "ws.chatgpt.com:443" {
			w.WriteHeader(400)
			return
		}
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(8 * time.Second))
		fmt.Fprint(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
		if b, err := rw.Reader.ReadByte(); err != nil || b != 22 {
			return
		}
		received <- struct{}{}
		<-gate

	}))
	t.Cleanup(peer.Close)
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "proxies:\n  - {name: Local, type: http, server: 127.0.0.1, port: %d}\nproxy-groups:\n  - {name: 节点选择, type: select, proxies: [Local]}\nrules: [\"MATCH,节点选择\"]\n", peer.Listener.Addr().(*net.TCPAddr).Port)
	}))
	t.Cleanup(sub.Close)
	svc, _ := realCore(t, sub.URL)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile, st.Strategy, st.SelectedNode = sub.URL+"/sub", "subscription", "manual", "Local"
	if err := svc.settings.save(st); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, svc, "start", "[]")
	proxy, err := url.Parse(svc.proxyURL())
	if err != nil || proxy.Hostname() != "127.0.0.1" {
		t.Fatal("expected isolated proxy")
	}
	transport := &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	defer close(gate)
	done := make(chan error, 1)
	go func() {
		client := http.Client{Transport: transport, Timeout: 8 * time.Second}
		res, err := client.Get("https://ws.chatgpt.com/fixture")
		if res != nil {
			res.Body.Close()
		}
		done <- err
	}()
	select {
	case <-received:
	case err := <-done:
		t.Fatalf("unexpected early reply: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("missing loopback request")
	}
	stats, err := svc.mihomo.readStats(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range stats.Waiting {
		if row.Metadata == nil || row.Metadata.Host != "ws.chatgpt.com" || row.Upload == nil || *row.Upload <= 0 {
			continue
		}
		if row.Metadata.Process != "" {
			if row.Metadata.PendingHTTPS || initialCodexHost(row, runtime.GOOS) != "" {
				t.Fatal("test process treated as ChatGPT")
			}
		} else if !row.Metadata.PendingHTTPS || initialCodexHost(row, runtime.GOOS) == "" {
			t.Fatal("no local TLS confirmation")
		}
		t.Logf("captured pending TLS request, process available=%t", row.Metadata.Process != "")
		request := func(n int64) error {
			return svc.mihomo.ctrlRequest(t.Context(), http.MethodDelete, fmt.Sprintf("/connections/%s/pending?upload=%d", row.ID, n), nil, nil)
		}
		if err := request(*row.Upload + 1); !errors.Is(err, controllerStatus(http.StatusConflict)) {
			t.Fatal("stale close accepted", err)
		}
		if err := request(*row.Upload); err != nil {
			t.Fatal("stable close failed", err)
		}
		select {
		case err := <-done:
			if err == nil {
				t.Fatal("expected interrupted handshake")
			}
		case <-time.After(3 * time.Second):
			t.Fatal("pending socket not closed")
		}
		if err := request(*row.Upload); !errors.Is(err, controllerStatus(http.StatusConflict)) {
			t.Fatal("stale id accepted", err)
		}
		return
	}
	t.Fatal("missing pending OpenAI request")
}

func TestUnidentifiedOpenAIGate(t *testing.T) {
	now := time.Now()
	c := pendingCodex(now, "")
	c.Metadata.Host = "ws.chatgpt.com"
	if initialCodexHost(c, "darwin") != "" {
		t.Fatal("unverified transport")
	}
	c.Metadata.PendingHTTPS = true
	c.Metadata.Host = "assets.chatgpt.com"
	if initialCodexHost(c, "darwin") != "" {
		t.Fatal("unverified endpoint")
	}
	c.Metadata.Host = "chatgpt.com"
	*c.Upload = 1000
	r := codexRecovery{}
	r.observe([]RuntimeConnectionStats{c}, now, "darwin")
	*c.Upload = 2000
	if got, _ := r.observe([]RuntimeConnectionStats{c}, now.Add(10*time.Second), "darwin"); got != "" {
		t.Fatal("closed moving upload")
	}
	if got, _ := r.observe([]RuntimeConnectionStats{c}, now.Add(18*time.Second), "darwin"); got != c.ID {
		t.Fatal("stalled local connection not recovered")
	}
}

func TestCodexIdleConnectionStartsTimerOnFirstUpload(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	up, down := int64(0), int64(0)
	c := RuntimeConnectionStats{
		ID:       "preconnect",
		Start:    now.Format(time.RFC3339Nano),
		Upload:   &up,
		Download: &down,
		Metadata: &RuntimeConnectionMetadata{Process: "/Applications/Codex.app/Contents/MacOS/Codex", Network: "TCP", Host: "api.openai.com"},
	}
	r := codexRecovery{}
	if got, _ := r.observe([]RuntimeConnectionStats{c}, now.Add(12*time.Second), "darwin"); got != "" {
		t.Fatalf("closed idle pre-connected socket: %q", got)
	}
	// First upload arrives 12s after socket open; timer must start at now+12s, not c.Start.
	*c.Upload = 4096
	if got, next := r.observe([]RuntimeConnectionStats{c}, now.Add(12*time.Second), "darwin"); got != "" || !next.Equal(now.Add(20*time.Second)) {
		t.Fatalf("expected 8s grace from first upload, got closed=%q next=%v", got, next)
	}
	if got, _ := r.observe([]RuntimeConnectionStats{c}, now.Add(19*time.Second), "darwin"); got != "" {
		t.Fatalf("closed before 8s stall window: %q", got)
	}
	if got, _ := r.observe([]RuntimeConnectionStats{c}, now.Add(20*time.Second), "darwin"); got != c.ID {
		t.Fatalf("failed to recover after 8s stall window: %q", got)
	}
}

func TestCodexLateFirstObservation(t *testing.T) {
	now := time.Now()
	c := pendingCodex(now.Add(-time.Minute), "codex")
	r := codexRecovery{}
	for _, offset := range []time.Duration{0, 100 * time.Millisecond, codexStall - time.Millisecond} {
		if id, next := r.observe([]RuntimeConnectionStats{c}, now.Add(offset), "darwin"); id != "" || !next.Equal(now.Add(codexStall)) {
			t.Fatal("counted pre-connect time as stall", id, next)
		}
	}
	*c.Download = 1
	if id, next := r.observe([]RuntimeConnectionStats{c}, now.Add(codexStall), "darwin"); id != "" || !next.IsZero() {
		t.Fatal("interrupted active stream")
	}
}

func TestLiveFirstReplyProtectsStream(t *testing.T) {
	t.Parallel()
	m, _ := activeSessions(t, 1)
	snapshot, err := m.ReadConnections(t.Context())
	if err != nil || len(snapshot.Connections) != 1 {
		t.Fatal("missing active connection", err)
	}
	row := snapshot.Connections[0]
	if row.Upload == 0 || row.Download == 0 {
		t.Fatal("expected two-way traffic")
	}
	// Model a recheck sent while a first reply was in flight.
	pending := fmt.Sprintf("/connections/%s/pending?upload=%d", row.ID, row.Upload)
	if err := m.ctrlRequest(t.Context(), http.MethodDelete, pending, nil, nil); !errors.Is(err, controllerStatus(http.StatusConflict)) {
		t.Fatal("closed after first reply", err)
	}
	after, err := m.ReadConnections(t.Context())
	if err != nil || len(after.Connections) != 1 || after.Connections[0].ID != row.ID {
		t.Fatal("interrupted stream", err)
	}
}
