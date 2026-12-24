package biz

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestStoppedRepairSuppressesLaunchOnce(t *testing.T) {
	opts := Options{DataDir: t.TempDir(), Platform: testPlatform(), AppVersion: "2.3.6"}
	open := func() *Service {
		s, err := NewService(opts)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := s.Close(); err != nil {
				t.Error(err)
			}
		})
		return s
	}
	s := open()
	st := defaultSettings()
	st.AutoConnectOnLaunch = true
	st.LocalSubscriptionURL = "https://example.invalid/sub"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	if err := s.CloseForRepair(); err != nil {
		t.Fatal(err)
	}
	again := open()
	if !again.restartPending {
		t.Fatal("lost repair decision")
	}
	if err := again.ResumeAfterRestart(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := again.AutoConnect(t.Context()); err != nil || again.isRunning() {
		t.Fatal("stopped session reconnected", err)
	}
	if err := again.Close(); err != nil {
		t.Fatal(err)
	}
	if err := writeJSONAtomic(s.resumeFile, restartRecord{Version: "1.0.0"}); err != nil {
		t.Fatal(err)
	}
	if open().restartPending {
		t.Fatal("unrelated restart record suppresses an ordinary launch")
	}
}

func TestUserinfoRetryAfterFailedWriteAndRemoval(t *testing.T) {
	dir := t.TempDir()
	s := newSubscriptionUserinfoStore(dir)
	path := s.filePath
	url := "https://example.invalid/sub"
	info := &SubscriptionUserinfo{Total: new(int64(105))}
	bad := filepath.Join(dir, "blocked")
	if err := os.WriteFile(bad, []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	s.filePath = filepath.Join(bad, "missing")
	if err := s.Set(url, info); err == nil || !userinfoEqual(s.Get(url), info) {
		t.Fatal("failed write dropped pending data", err)
	}
	s.filePath = path
	if err := s.Set(url, info); err != nil || !userinfoEqual(newSubscriptionUserinfoStore(dir).Get(url), info) {
		t.Fatal("identical value not retried", err)
	}
	s.filePath = dir
	if err := s.RetainOnly(); err == nil {
		t.Fatal("failed to simulate removal failure")
	}
	s.filePath = path
	if err := s.Flush(); err != nil || newSubscriptionUserinfoStore(dir).Get(url) != nil {
		t.Fatal("failed removal not retried", err)
	}
}

func TestSubscriptionRemovalRespectsSharedSourcesAndLiveConfig(t *testing.T) {
	m := NewMihomoProcess("", t.TempDir(), testPlatform(), nil, nil)
	dir := m.workDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	old := "https://example.invalid/old"
	next := "https://example.invalid/next"
	link := "ss://YWVzLTI1Ni1nY206cGFzc3dvcmQ@example.invalid:443"
	provider := fmt.Sprintf("provider-%x.txt", sha256.Sum256([]byte(link)))
	previous := AppSettings{LocalSubscriptionURL: old, Subscriptions: []SubscriptionProfile{
		{Kind: "url", URL: old}, {Kind: "url", URL: next}, {Kind: "manual", NodeLinks: link},
	}}
	current := AppSettings{LocalSubscriptionURL: next, RemoteSubscriptionURL: old}
	for name, body := range map[string]string{
		subscriptionCacheName(old): "old", subscriptionCacheName(next): link, provider: link, "config.yaml": provider, "provider-not-managed.txt": "untouched",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	check := func(name string, exists bool) {
		t.Helper()
		_, err := os.Stat(filepath.Join(dir, name))
		if exists && err != nil || !exists && !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s exists=%v: %v", name, exists, err)
		}
	}
	if err := m.pruneSubscriptions(previous, current); err != nil {
		t.Fatal(err)
	}
	check(subscriptionCacheName(old), true)
	check(provider, true)
	check("config.yaml", false)
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(provider), 0600); err != nil {
		t.Fatal(err)
	}
	m.cmd = &exec.Cmd{}
	m.ports.ControllerPort = 12345
	m.loadedSubURL = next
	if err := m.pruneSubscriptions(current, AppSettings{LocalSubscriptionURL: next}); err != nil {
		t.Fatal(err)
	}
	check("config.yaml", true)
	check(subscriptionCacheName(old), false)
	check(subscriptionCacheName(next), true)
	check(provider, true)
	m.cmd = nil
	if err := m.pruneSubscriptions(current, AppSettings{}); err != nil {
		t.Fatal(err)
	}
	check(subscriptionCacheName(next), false)
	check(provider, false)
	check("provider-not-managed.txt", true)
}

func TestLastSampleRetryAndConnectionPreview(t *testing.T) {
	var attempts atomic.Int32
	var connections []ActiveConnection
	for i := range 5000 {
		connections = append(connections, ActiveConnection{ID: fmt.Sprint(i), Upload: int64(i), Download: 10})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/connections/summary":
			if attempts.Add(1) == 1 {
				http.Error(w, "busy", 503)
				return
			}
			fmt.Fprintf(w, `{"uploadTotal":45,"downloadTotal":72,"selected":{%q:"Local"}}`, SelectorName)
		case "/connections":
			_ = json.NewEncoder(w).Encode(map[string]any{"connections": connections})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	m := NewMihomoProcess("", t.TempDir(), testPlatform(), nil, nil)
	m.cmd = &exec.Cmd{}
	m.ports.ControllerPort = server.Listener.Addr().(*net.TCPAddr).Port
	var up, down int64
	tracker := NewTrafficTracker(func(u, d int64, _ string, _ int64, _ time.Time) { up += u; down += d }, m, nil)
	tracker.stopCh = make(chan struct{})
	tracker.lastSampleAt = time.Now().Add(-time.Second)
	tracker.lastUpload = 5
	if err := tracker.finalSample(); err != nil || attempts.Load() != 2 || up != 40 || down != 72 {
		t.Fatalf("up=%d down=%d attempts=%d err=%v", up, down, attempts.Load(), err)
	}
	preview, err := m.readConnections(t.Context(), true)
	if err != nil || len(preview.Connections) != 24 || preview.TotalCount != 5000 || preview.Connections[0].ID != "4999" || preview.Connections[23].ID != "4976" {
		t.Fatal("invalid preview", err)
	}
	all, err := m.ReadConnections(t.Context())
	if err != nil || len(all.Connections) != 5000 || all.Connections[0].ID != "0" {
		t.Fatal("invalid full view", err)
	}
	small, _ := json.Marshal(preview)
	full, _ := json.Marshal(all)
	t.Logf("preview %d bytes, full %d bytes", len(small), len(full))
}
