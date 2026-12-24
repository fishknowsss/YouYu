package biz

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// The OS child process manager and Mihomo are real. Never claim the user's
// proxy or subscribe to physical interface changes in an integration test.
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
func testAccount(t *testing.T, dir string) *TrafficStore {
	t.Helper()
	store, err := openTrafficAccount(dir, testPlatform())
	if err != nil {
		t.Fatal(err)
	}
	return store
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
func (*privateNetwork) WatchNetwork(ctx context.Context, _ func(string)) error {
	<-ctx.Done()
	return nil
}

// Test binaries run against one immutable build. Use its recorded digest,
// as the application does. Each new service still verifies the actual core
// before use. A stand-alone fixture without a manifest is streamed once.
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

func realCore(t testing.TB, endpoint string) (*Service, *privateNetwork) {
	t.Helper()
	resources, digest := requireLiveCore(t)
	platform := &privateNetwork{PlatformAdapter: NewDefaultPlatformAdapter(resources)}
	s, err := NewService(Options{Platform: platform, DataDir: t.TempDir(), ResourcesDir: resources, MihomoSHA256: digest, AppVersion: "2.0.0", Endpoint: endpoint})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s, platform
}

func TestLiveCloudTransitions(t *testing.T) {
	t.Parallel()
	var local, managed, invalid, config atomic.Int32
	var rev atomic.Int32
	paused, resume := make(chan string), make(chan struct{})
	var hold atomic.Bool
	finished := make(chan struct{})
	defer close(finished)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hold.Load() {
			_, _ = io.Copy(io.Discard, r.Body)
			select {
			case <-finished:
				return
			case paused <- r.URL.Path:
			case <-r.Context().Done():
				return
			}
			select {
			case <-resume:
			case <-finished:
				return
			case <-r.Context().Done():
				return
			}
		}
		switch r.URL.Path {
		case "/local", "/managed":
			name := "本机"
			if r.URL.Path == "/local" {
				if local.Add(1) > 1 {
					w.WriteHeader(503)
					return
				}
			} else {
				managed.Add(1)
				name = "托管"
			}
			fmt.Fprintf(w, "proxies: [{name: %[1]s, type: direct}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [%[1]s]}]\nrules: [\"MATCH,节点选择\"]\n", name)
		case "/bad":
			invalid.Add(1)
			fmt.Fprint(w, "proxies: [{name: 失败, type: unsupported}]\n")
		case "/api/activate":
			fmt.Fprint(w, `{"userId":"u","deviceId":"d","name":"验收","traffic":{"date":"2026-12-16"}}`)
		case "/api/config":
			config.Add(1)
			path := "/managed"
			if rev.Load() == 2 {
				path = "/bad"
			}
			cfg := RemoteControlConfig{Version: 1, Enabled: true, CanEditManagedConfig: true, RuleProfile: "subscription", UpdatedAt: fmt.Sprintf("v%d", rev.Load()), SubscriptionURL: "http://" + r.Host + path}
			if rev.Load() == 3 {
				cfg.DirectRules = []string{"DOMAIN,example.test"}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"config": cfg})
		case "/api/traffic/report":
			fmt.Fprint(w, `{"ok":true,"traffic":{"date":"2026-12-16"}}`)
		default:
			t.Error("unexpected path", r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	t.Cleanup(server.Close)
	s, network := realCore(t, server.URL)
	store := defaultSettings()
	store.LocalSubscriptionURL = server.URL + "/local"
	store.RuleProfile = "subscription"
	store.Strategy = "manual"
	if err := s.settings.save(store); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, s, "start", "[]")
	before := s.mihomo.tunnelTarget()
	if before.ProcessID == 0 {
		t.Fatal("no running core")
	}
	check := func(name string) {
		t.Helper()
		snap := callSnapshot(t, s, "getSnapshot", "[]")
		if s.mihomo.tunnelTarget() != before || network.claims.Load() != 1 || snap.Status != "running" || len(snap.Nodes) != 1 || snap.Nodes[0].Name != name {
			t.Fatalf("unexpected core, port or node after transition to %s (%d claims, %d nodes)", name, network.claims.Load(), len(snap.Nodes))
		}
	}
	check("本机")
	callSnapshot(t, s, "setCloudEnabled", "[true]")
	callSnapshot(t, s, "registerTrafficIdentity", `[{"name":"验收","passphrase":"only-test"}]`)
	check("托管")
	if managed.Load() != 1 {
		t.Fatal("expected one managed download")
	}
	sync := func() error {
		s.opMu.Lock()
		defer s.opMu.Unlock()
		return s.syncCloudLocked(t.Context(), s.cloud.Load(), cloudScheduled)
	}
	path := filepath.Join(s.opts.DataDir, "cloud", remoteConfigFileName)
	rev.Store(1)
	if err := sync(); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := sync(); err != nil {
		t.Fatal(err)
	}
	t.Logf("unchanged cloud config %s", time.Since(start).Round(time.Microsecond))
	current, err := os.Stat(path)
	if err != nil || !os.SameFile(fi, current) || managed.Load() != 1 {
		t.Fatal("unchanged response wrote the cache or redownloaded subscription")
	}
	rev.Store(2)
	if err = sync(); err == nil || invalid.Load() != 1 {
		t.Fatal("bad candidate was accepted")
	}
	current, err = os.Stat(path)
	if err != nil || !os.SameFile(fi, current) || s.cloud.Load().active().Config.SubscriptionURL != server.URL+"/managed" {
		t.Fatal("failed change replaced current profile")
	}
	check("托管")
	rev.Store(3)
	callSnapshot(t, s, "saveCloudConfig", `[{"ruleProfile":"subscription"}]`)
	check("托管")
	raw, readErr := os.ReadFile(filepath.Join(s.mihomo.workDir(), "config.yaml"))
	if readErr != nil || !bytes.Contains(raw, []byte("DOMAIN,example.test,DIRECT")) {
		t.Fatal("running rule edit not persisted")
	}
	if managed.Load() != 1 {
		t.Fatal("rule edit refetched the subscription")
	}
	// Pause each real HTTP step independently. None of these transfers
	// should block a local mode change or publish unaccepted settings.
	s.recordTraffic(17, 21, "托管", 100, time.Now())
	hold.Store(true)
	op, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() { _, err := s.Dispatch(op, "syncRemoteConfig", []byte("[]")); result <- err }()
	for i, path := range []string{"/api/traffic/report", "/api/config", "/managed"} {
		select {
		case got := <-paused:
			if got != path {
				t.Fatal("unexpected transfer", got, path)
			}
		case err := <-result:
			t.Fatal("sync ended too early", err)
		case <-time.After(2 * time.Second):
			t.Fatal("missing transfer", path)
		}
		localMode := []string{"global", "rule", "direct"}[i]
		changed := make(chan error, 1)
		start := time.Now()
		go func() { _, err := s.Dispatch(op, "setMode", []byte(fmt.Sprintf(`[%q]`, localMode))); changed <- err }()
		select {
		case err := <-changed:
			if err != nil {
				t.Fatal(err)
			}
			t.Log("mode during "+path, time.Since(start))
		case <-time.After(time.Second):
			t.Fatal("mode change blocked by " + path)
		}
		select {
		case resume <- struct{}{}:
		case <-time.After(time.Second):
			t.Fatal("transfer interrupted", path)
		}
	}
	hold.Store(false)
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	if snap := callSnapshot(t, s, "getSnapshot", "[]"); snap.Mode != "direct" || snap.Traffic.PendingUpload != 0 {
		t.Fatal("mode or report lost during sync", snap.Mode, snap.Traffic.PendingUpload)
	}
	check("托管")
	callSnapshot(t, s, "setCloudEnabled", "[false]")
	check("本机")
	s.prepareSleep(t.Context())
	s.checkNetworkHealth(t.Context(), true)
	if network.rebound.Load() != int32(before.MixedPort) || network.claims.Load() != 1 || s.mihomo.tunnelTarget() != before {
		t.Fatal("wake lost the active listener or repeated system takeover")
	}
	if local.Load() != 1 || config.Load() != 6 || managed.Load() != 2 {
		t.Fatalf("unexpected fetch counts local=%d remote=%d config=%d", local.Load(), managed.Load(), config.Load())
	}
	t.Log("registration, metadata, rejected candidate, rule edit and offline return preserved the same process and listeners")
}

// Two nested selectors and 256 offline targets exercise the real controller
// without any connectivity probes, external network traffic or OS takeover.
func BenchmarkLiveController(b *testing.B) {
	benchmarkController(b, 256, SelectorName, 0)
}

// Raw subscriptions commonly refer to one selector from many rule groups.
// Do not assume every subscription has a group literally named 节点选择.
func BenchmarkLiveSharedGroups(b *testing.B) {
	benchmarkController(b, 1024, "主代理", 18)
}

func BenchmarkLiveLargeCatalog(b *testing.B) {
	benchmarkController(b, 4096, SelectorName, 0)
}

func benchmarkController(b *testing.B, count int, selector string, references int) {
	var subscription strings.Builder
	subscription.WriteString("proxies:\n")
	names := make([]string, count)
	for i := range names {
		names[i] = fmt.Sprintf("local-%03d", i)
		fmt.Fprintf(&subscription, "  - {name: %s, type: direct}\n", names[i])
	}
	fmt.Fprintf(&subscription, "proxy-groups:\n  - {name: %s, type: select, proxies: [local]}\n  - {name: local, type: select, proxies: [%s]}\n", selector, strings.Join(names, ","))
	for i := 0; i < references; i++ {
		fmt.Fprintf(&subscription, "  - {name: site-%d, type: select, proxies: [%s, DIRECT]}\n", i, selector)
	}
	fmt.Fprintf(&subscription, "rules: [\"MATCH,%s\"]\n", selector)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, subscription.String()) }))
	b.Cleanup(server.Close)
	s, _ := realCore(b, server.URL)
	meter := &countController{RoundTripper: s.mihomo.httpClient.Transport}
	s.mihomo.httpClient.Transport = meter
	st := defaultSettings()
	st.LocalSubscriptionURL = server.URL + "/sub"
	st.RuleProfile = "subscription"
	st.Strategy = "manual"
	st.SelectedNode = names[42]
	if err := s.settings.save(st); err != nil {
		b.Fatal(err)
	}
	if _, err := s.Dispatch(b.Context(), "start", []byte("[]")); err != nil {
		b.Fatal(err)
	}
	b.Run("CurrentNode", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if cur, err := s.mihomo.GetCurrentNode(b.Context()); err != nil || cur != names[42] {
				b.Fatal(cur, err)
			}
		}
	})
	b.Run("ConnectedSnapshot", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if snap, err := s.ReadSnapshot(b.Context()); err != nil || len(snap.Nodes) != len(names) {
				b.Fatal(len(snap.Nodes), err)
			}
		}
	})

	for _, run := range []string{"SwitchNode", "SameNode"} {
		b.Run(run, func(b *testing.B) {
			pos := 0
			requests := [2][]byte{[]byte(`["local-042"]`), []byte(`["local-043"]`)}
			if _, err := s.Dispatch(b.Context(), "selectNode", requests[0]); err != nil {
				b.Fatal(err)
			}
			meter.calls.Store(0)
			meter.writes.Store(0)
			b.ReportAllocs()
			for b.Loop() {
				if run == "SwitchNode" {
					pos ^= 1
				}
				if _, err := s.Dispatch(b.Context(), "selectNode", requests[pos]); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(meter.calls.Load())/float64(b.N), "requests/op")
			b.ReportMetric(float64(meter.writes.Load())/float64(b.N), "mutations/op")
		})
	}
}

type countController struct {
	http.RoundTripper
	calls, writes atomic.Int64
}

func (c *countController) RoundTrip(r *http.Request) (*http.Response, error) {
	c.calls.Add(1)
	if r.Method != http.MethodGet {
		c.writes.Add(1)
	}
	return c.RoundTripper.RoundTrip(r)
}

func (c *countController) CloseIdleConnections() {
	c.RoundTripper.(*http.Transport).CloseIdleConnections()
}
