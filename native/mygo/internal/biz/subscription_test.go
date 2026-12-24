package biz

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

// Substitutes a file of known bytes and forbids running it. Real execution is
// tested separately with the checked offline binary on each platform.
type noLaunchAdapter struct {
	PlatformAdapter
	launches atomic.Int32
}

func (p *noLaunchAdapter) StartChildProcess(*exec.Cmd) (func(), error) {
	p.launches.Add(1)
	return nil, errors.New("unexpected process launch")
}

func subscriptionService(t *testing.T, url string) (*Service, *noLaunchAdapter) {
	t.Helper()
	s := cloudTestService(t, t.TempDir(), "")
	noLaunch := &noLaunchAdapter{PlatformAdapter: s.platform}
	s.mihomo.platform = noLaunch
	binary := []byte("fixture, never execute")
	if err := os.WriteFile(s.mihomo.binaryPath, binary, 0600); err != nil {
		t.Fatal(err)
	}
	s.mihomo.expectedHash = fmt.Sprintf("%x", sha256.Sum256(binary))
	if _, err := s.settings.Update(AppSettingsInput{SubscriptionURL: &url}); err != nil {
		t.Fatal(err)
	}
	return s, noLaunch
}

func TestDownloadSubscriptionFallsBackToSystemProxy(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.String() != "http://subscription.invalid/config.yaml" {
			t.Fatalf("proxy received %q", r.URL.String())
		}
		w.Header().Set("ETag", `"proxy-fixture"`)
		_, _ = io.WriteString(w, "proxies: [{name: proxy, type: direct}]\n")
	}))
	defer proxy.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	response, err := downloadSubscription(ctx, "http://subscription.invalid/config.yaml", "", proxy.URL)
	if err != nil {
		t.Fatal(err)
	}
	if response == nil || !bytes.Contains(response.body, []byte("name: proxy")) {
		t.Fatalf("proxy response was not accepted: %#v", response)
	}
}

func TestStopCancelsPendingStart(t *testing.T) {
	started := make(chan struct{})
	aborted := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-r.Context().Done():
			close(aborted)
		case <-time.After(5 * time.Second):
		}
	}))
	defer server.Close()
	s, adapter := subscriptionService(t, server.URL)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	finished := make(chan error, 1)
	go func() { _, err := s.Dispatch(ctx, "start", []byte("[]")); finished <- err }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("did not request subscription")
	}
	if _, err := s.Dispatch(ctx, "stop", []byte("[]")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-aborted:
	case <-ctx.Done():
		t.Fatal("did not close in-flight request")
	}
	if err := <-finished; !errors.Is(err, context.Canceled) {
		t.Fatalf("start after stop: %v", err)
	}
	if adapter.launches.Load() != 0 || s.isRunning() {
		t.Fatal("launched after cancellation")
	}
	if _, err := os.Stat(s.proxyRec); !os.IsNotExist(err) {
		t.Fatal("proxy ownership acquired")
	}
}

func TestBinaryIntegrityBeforeGeneration(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer server.Close()
	s, adapter := subscriptionService(t, server.URL)
	if err := os.WriteFile(s.mihomo.binaryPath, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"start", "updateSubscription"} {
		if _, err := s.Dispatch(context.Background(), action, []byte("[]")); err == nil || !strings.Contains(err.Error(), "内核校验失败") {
			t.Fatalf("%s did not verify binary: %v", action, err)
		}
	}
	if calls.Load() != 0 || adapter.launches.Load() != 0 {
		t.Fatal("accessed network or launched unverified binary")
	}
	if _, err := os.Stat(filepath.Join(s.mihomo.workDir(), "config.yaml")); !os.IsNotExist(err) {
		t.Fatal("wrote config")
	}
}

func TestFailedSubscriptionNeverReplacesCache(t *testing.T) {
	var content atomic.Value
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, content.Load().(string)) }))
	defer server.Close()
	s, adapter := subscriptionService(t, server.URL)
	if err := os.MkdirAll(s.mihomo.workDir(), 0700); err != nil {
		t.Fatal(err)
	}
	cache := filepath.Join(s.mihomo.workDir(), fmt.Sprintf("subscription-cache-%x.yaml", sha256.Sum256([]byte(server.URL))))
	original := []byte("proxies: [{name: old, type: direct}]\n")
	if err := os.WriteFile(cache, original, 0600); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"<html>login</html>", "proxies: [{name: new, type: unsupported}]"} {
		content.Store(text)
		if _, err := s.Dispatch(context.Background(), "updateSubscription", []byte("[]")); err == nil {
			t.Fatal("failed refresh reported success")
		}
		if cur, err := os.ReadFile(cache); err != nil || !bytes.Equal(original, cur) {
			t.Fatal("lost last validated subscription")
		}
	}
	if adapter.launches.Load() != 1 || s.subRevision != 0 {
		t.Fatal("unexpected validation count or revision")
	}
}

func TestInvalidPreferencesAreRejectedWithoutPartialWrites(t *testing.T) {
	dir := t.TempDir()
	store := NewSettingsStore(dir)
	if _, err := store.Read(); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "settings.json")
	orig, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	bad := "unknown"
	interval := 2
	badURL := "http://example.invalid/plain"
	enabled := true
	for _, input := range []AppSettingsInput{{Mode: &bad}, {Strategy: &bad}, {RuleProfile: &bad}, {SubscriptionRefreshIntervalHours: &interval}, {SubscriptionURL: &badURL}} {
		input.TUNEnabled = &enabled
		if _, err := store.Update(input); err == nil {
			t.Fatal("accepted invalid input")
		}
		if data, err := os.ReadFile(file); err != nil || !bytes.Equal(data, orig) {
			t.Fatal("invalid input changed local settings")
		}
	}
}

func TestOnlyLocalOrVerifiedSubscriptionCacheMigrates(t *testing.T) {
	base := t.TempDir()
	sub := "https://local.invalid/old?token=private"
	saveFixture(t, base, "settings.json", map[string]any{"settingsVersion": 6, "subscriptionUrl": sub, "remoteSubscriptionUrl": "https://other.invalid"})
	if err := os.MkdirAll(filepath.Join(base, "mihomo"), 0700); err != nil {
		t.Fatal(err)
	}
	original := []byte("proxies: [{name: old, type: direct}]\n")
	for _, url := range []string{sub, "https://other.invalid"} {
		if err := os.WriteFile(filepath.Join(base, "mihomo", subscriptionCacheName(url)), original, 0600); err != nil {
			t.Fatal(err)
		}
	}
	dir, err := PrepareProfile(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	files, err := os.ReadDir(filepath.Join(dir, "mihomo"))
	if err != nil || len(files) != 1 || files[0].Name() != subscriptionCacheName(sub) {
		t.Fatal("copied unrelated files")
	}
	if data := readFixture(t, dir, "migration.json"); bytes.Contains(data, []byte("private")) {
		t.Fatal("logged subscription credential")
	}
	for _, d := range []string{dir, base} {
		if !bytes.Equal(original, readFixture(t, d, filepath.Join("mihomo", subscriptionCacheName(sub)))) {
			t.Fatal("changed cache content")
		}
	}
}

func TestSubscriptionRedirectDoesNotLeakSourceOrDowngrade(t *testing.T) {
	source, _ := http.NewRequest("GET", "https://sub.invalid/private", nil)
	for _, url := range []string{"http://not-secure.invalid", "http://127.0.0.1", "https://127.0.0.1", "https://user:secret@invalid.example"} {
		req, _ := http.NewRequest("GET", url, nil)
		if err := subscriptionRedirect(req, []*http.Request{source}); err == nil {
			t.Fatalf("accepted redirect to %s", req.URL.Host)
		}
	}
	req, _ := http.NewRequest("GET", "https://cdn.invalid/sub", nil)
	req.Header.Set("Referer", source.URL.String())
	req.Header.Set("If-None-Match", "\"private\"")
	if err := subscriptionRedirect(req, []*http.Request{source}); err != nil || req.Header.Get("Referer") != "" || req.Header.Get("If-None-Match") != "" {
		t.Fatal("leaked source URL")
	}
}

func TestParseWindowsProxyServer(t *testing.T) {
	valid := []struct {
		raw  string
		want string
	}{
		{"127.0.0.1:7890", "http://127.0.0.1:7890"},
		{"http=127.0.0.1:7890;https=127.0.0.1:7891", "http://127.0.0.1:7891"},
		{"http=127.0.0.1:7890;socks=127.0.0.1:7892", "http://127.0.0.1:7890"},
		{"socks=127.0.0.1:7892", "socks5://127.0.0.1:7892"},
		{"socks5=socks5://[::1]:1080", "socks5://[::1]:1080"},
		{"https=http://proxy.example.com:8080/", "http://proxy.example.com:8080"},
		{"[::1]:7897", "http://[::1]:7897"},
	}
	for _, tc := range valid {
		got, err := parseWindowsProxyServer(tc.raw)
		if err != nil || got != tc.want {
			t.Errorf("parseWindowsProxyServer(%q) = (%q, %v), want (%q, nil)", tc.raw, got, err, tc.want)
		}
	}
	for _, bad := range []string{"", "   ", "ftp=127.0.0.1:21", "127.0.0.1:0", "127.0.0.1:70000", "user:pass@127.0.0.1:7890", "127.0.0.1:7890/path", "127.0.0.1:7890?a=1"} {
		if got, err := parseWindowsProxyServer(bad); err == nil {
			t.Errorf("parseWindowsProxyServer(%q) unexpectedly accepted %q", bad, got)
		}
	}
}

func TestDownloadSubscriptionRespectsCancelDuringFallback(t *testing.T) {
	entered := make(chan struct{})
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-r.Context().Done()
	}))
	defer proxy.Close()

	// Closed loopback listener forces fast direct failure before entering proxy fallback.
	dead := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	deadURL := dead.URL
	dead.Close()

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := downloadSubscription(ctx, deadURL+"/sub.yaml", "", proxy.URL)
		done <- err
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		cancel()
		t.Fatal("proxy fallback was not reached")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled on canceled fallback, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("downloadSubscription did not exit after cancel")
	}
}

func TestHTTPTimeoutBudgetsStayBounded(t *testing.T) {
	if subscriptionTotalBudget >= 15*time.Second || subscriptionDirectSplitBudget >= subscriptionTotalBudget {
		t.Fatalf("subscription budgets inverted: total=%v direct=%v", subscriptionTotalBudget, subscriptionDirectSplitBudget)
	}
	if cloudDirectSplitBudget >= cloudRequestBudget || cloudRequestBudget > 15*time.Second {
		t.Fatalf("cloud budgets inverted: total=%v direct=%v", cloudRequestBudget, cloudDirectSplitBudget)
	}

	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer slow.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, _, err := requestJSONWithFallback(ctx, testCloudTransport(t), http.MethodGet, slow.URL+"/slow", "", nil, "", 1024)
	if err == nil {
		t.Fatal("expected deadline error on slow server")
	}
	if elapsed := time.Since(start); elapsed > 1500*time.Millisecond {
		t.Fatalf("requestJSONWithFallback exceeded caller budget: %v", elapsed)
	}
}

func TestSubscriptionAddressContract(t *testing.T) {
	raw, err := os.ReadFile("testdata/subscription-addresses.json")
	if err != nil {
		t.Fatal(err)
	}
	var addresses struct{ Valid, Invalid []string }
	if err = json.Unmarshal(raw, &addresses); err != nil {
		t.Fatal(err)
	}
	for _, address := range addresses.Valid {
		if err := validateSubscriptionAddress(address, false); err != nil {
			t.Errorf("rejected %q: %v", address, err)
		}
	}
	for _, address := range addresses.Invalid {
		if err := validateSubscriptionAddress(address, false); err == nil {
			t.Errorf("accepted %q", address)
		}
	}
}
