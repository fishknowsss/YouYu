package biz

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

type privateNetwork struct {
	PlatformAdapter
	claims     atomic.Int32
	rebound    atomic.Int32
	failRebind atomic.Bool
}

func (*privateNetwork) ReadSecretKey(string, bool) ([]byte, error) {
	return make([]byte, 32), nil
}

func testPlatform() *privateNetwork {
	return &privateNetwork{PlatformAdapter: NewDefaultPlatformAdapter("")}
}

func (p *privateNetwork) EnableSystemProxy(context.Context, string, int) error {
	p.claims.Add(1)
	return nil
}

func (p *privateNetwork) RebindSystemProxy(_ context.Context, _ string, port int) error {
	if p.failRebind.Swap(false) {
		return fmt.Errorf("系统代理暂不可用")
	}
	p.rebound.Store(int32(port))
	return nil
}

func (*privateNetwork) RestoreSystemProxy(context.Context, string) error { return nil }
func (*privateNetwork) WatchNetwork(ctx context.Context, _ string, _ func(string)) error {
	<-ctx.Done()
	return nil
}

var liveCoreDir = os.Getenv("YOUYU_MIHOMO_DIR")
var liveCoreDigest = sync.OnceValues(func() (string, error) {
	dir := liveCoreDir
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("expected absolute resource path")
	}
	data, err := os.ReadFile(filepath.Join(dir, "YouYu.json"))
	if !os.IsNotExist(err) {
		if err != nil {
			return "", err
		}
		var manifest struct {
			CoreSHA256 string `json:"coreSha256"`
		}
		if json.Unmarshal(data, &manifest) != nil || len(manifest.CoreSHA256) != sha256.Size*2 {
			return "", fmt.Errorf("invalid test build metadata")
		}
		return manifest.CoreSHA256, nil
	}
	binary := "mihomo"
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	f, err := os.Open(filepath.Join(dir, binary))
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
})

func requireLiveCore(t testing.TB) (string, string) {
	t.Helper()
	if liveCoreDir == "" {
		t.Skip("requires the packaged offline core")
	}
	digest, err := liveCoreDigest()
	if err != nil {
		t.Fatal(err)
	}
	return liveCoreDir, digest
}

func realCore(t testing.TB) (*Service, *privateNetwork) {
	t.Helper()
	resources, digest := requireLiveCore(t)
	platform := &privateNetwork{PlatformAdapter: NewDefaultPlatformAdapter(resources)}
	s, err := NewService(Options{Platform: platform, DataDir: t.TempDir(), ResourcesDir: resources, MihomoSHA256: digest, AppVersion: "2.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	// Parallel isolated cores must not intercept applications configured for 7890.
	s.mihomo.firstAutoPort = 0
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s, platform
}

func isolatedService(t *testing.T, dir string) *Service {
	t.Helper()
	svc, err := NewService(Options{Platform: testPlatform(), DataDir: dir, ResourcesDir: t.TempDir(), AppVersion: "2.3.11"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := svc.Close(); err != nil {
			t.Error(err)
		}
	})
	return svc
}

type countController struct {
	http.RoundTripper
	calls  atomic.Int32
	writes atomic.Int32
}

func (c *countController) RoundTrip(req *http.Request) (*http.Response, error) {
	c.calls.Add(1)
	if req.Method != http.MethodGet && req.Method != http.MethodHead {
		c.writes.Add(1)
	}
	return c.RoundTripper.RoundTrip(req)
}

func callSnapshot(t *testing.T, svc *Service, method, args string) AppSnapshot {
	t.Helper()
	raw, err := svc.Dispatch(context.Background(), method, []byte(args))
	if err != nil {
		t.Fatalf("%s: %v", method, err)
	}
	var snap AppSnapshot
	if err = json.Unmarshal(raw, &snap); err != nil {
		t.Fatal(err)
	}
	return snap
}

func attachMockRunningCore(t *testing.T, svc *Service, controller *httptest.Server, loadedSub string) {
	t.Helper()
	if err := os.MkdirAll(svc.mihomo.workDir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svc.mihomo.workDir(), "config.yaml"), []byte("proxies: [{name: old, type: direct}]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	close(done)
	svc.mihomo.mu.Lock()
	svc.mihomo.cmd = &exec.Cmd{}
	svc.mihomo.done = done
	svc.mihomo.ports = RuntimePorts{
		ControllerPort: controller.Listener.Addr().(*net.TCPAddr).Port,
		MixedPort:      17890,
		DNSPort:        11053,
	}
	svc.mihomo.loadedSubURL = loadedSub
	svc.mihomo.liveMode = "rule"
	svc.mihomo.mu.Unlock()
	svc.stateMu.Lock()
	svc.status = "running"
	svc.stateMu.Unlock()
	t.Cleanup(func() {
		svc.mihomo.mu.Lock()
		svc.mihomo.cmd = nil
		svc.mihomo.ports = RuntimePorts{}
		svc.mihomo.mu.Unlock()
		svc.stateMu.Lock()
		svc.status = "stopped"
		svc.tunnelActive = false
		svc.stateMu.Unlock()
	})
}

func newMockController(t *testing.T, extra func(w http.ResponseWriter, r *http.Request) bool) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	selected := map[string]string{
		SelectorName: "JP-01",
		"自动选择":       "JP-01",
		"GLOBAL":     SelectorName,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if extra != nil && extra(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/group":
			mu.Lock()
			selNow := selected[SelectorName]
			autoNow := selected["自动选择"]
			globalNow := selected["GLOBAL"]
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"proxies": []any{
					map[string]any{"name": SelectorName, "type": "Selector", "now": selNow, "all": []string{"自动选择", "JP-01", "HK-01"}},
					map[string]any{"name": "自动选择", "type": "URLTest", "now": autoNow, "all": []string{"JP-01", "HK-01"}},
					map[string]any{"name": "GLOBAL", "type": "Selector", "now": globalNow, "all": []string{SelectorName}},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/proxies":
			mu.Lock()
			selNow := selected[SelectorName]
			autoNow := selected["自动选择"]
			globalNow := selected["GLOBAL"]
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Groups": map[string]any{
					SelectorName: map[string]any{"type": "Selector", "now": selNow, "all": []string{"自动选择", "JP-01", "HK-01"}},
					"自动选择":       map[string]any{"type": "URLTest", "now": autoNow, "all": []string{"JP-01", "HK-01"}},
					"GLOBAL":     map[string]any{"type": "Selector", "now": globalNow, "all": []string{SelectorName}},
				},
				"Delays": map[string]int{"JP-01": 40, "HK-01": 50},
			})
		case r.Method == http.MethodPut && r.URL.Path == "/configs":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPatch && r.URL.Path == "/configs":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/proxies/"):
			group := strings.TrimPrefix(r.URL.Path, "/proxies/")
			var body struct{ Name string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			selected[group] = body.Name
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/proxies/"):
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/connections/summary":
			_ = json.NewEncoder(w).Encode(map[string]any{"uploadTotal": 0, "downloadTotal": 0, "activeConnections": 0})
		case r.Method == http.MethodPost && r.URL.Path == "/cache/dns/flush":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && r.URL.Path == "/connections":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/connections/desktop":
			_ = json.NewEncoder(w).Encode(map[string]any{"totalCount": 0, "uploadTotal": 0, "downloadTotal": 0, "connections": []any{}})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}
