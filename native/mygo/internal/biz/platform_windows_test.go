package biz

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func testWindowsPlatform(t *testing.T) (*windowsPlatformAdapter, registry.Key) {
	t.Helper()
	path := `Software\YouYuTest_` + newUUID()
	k, exists, err := registry.CreateKey(registry.CURRENT_USER, path, registry.ALL_ACCESS)
	if err != nil || exists {
		t.Fatalf("create sandbox key: %t %v", exists, err)
	}
	t.Cleanup(func() {
		k.Close()
		if err := registry.DeleteKey(registry.CURRENT_USER, path); err != nil {
			t.Error(err)
		}
	})
	return &windowsPlatformAdapter{proxyKey: path, notify: func() error { return nil }, writeProxy: writeProxyValue}, k
}

func TestWindowsSubscriptionViaHTTPSProxy(t *testing.T) {
	p, key := testWindowsPlatform(t)
	proxy := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || !r.URL.IsAbs() || r.URL.Path != "/subscription" {
			t.Error("expected an HTTP proxy request over TLS")
		}
		fmt.Fprint(w, "loopback")
	}))
	defer proxy.Close()
	ca := filepath.Join(t.TempDir(), "proxy.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: proxy.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSL_CERT_FILE", ca)
	if err := key.SetDWordValue("ProxyEnable", 1); err != nil {
		t.Fatal(err)
	}
	if err := key.SetStringValue("ProxyServer", "https="+proxy.URL); err != nil {
		t.Fatal(err)
	}
	endpoint, err := p.SystemProxyURL(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	direct := httptest.NewServer(http.NotFoundHandler())
	defer direct.Close()
	got, err := downloadSubscription(t.Context(), direct.URL+"/subscription", "", endpoint)
	if err != nil || string(got.body) != "loopback" {
		t.Fatalf("subscription fallback through %q: %v", endpoint, err)
	}
}

func TestWindowsCredentialBoundToProfile(t *testing.T) {
	p, _ := testWindowsPlatform(t)
	dir := t.TempDir()
	key, err := p.ReadSecretKey(dir, true)
	if err != nil || len(key) != 32 {
		t.Fatal(err)
	}
	again, err := p.ReadSecretKey(dir, false)
	if err != nil || !bytes.Equal(key, again) {
		t.Fatal("DPAPI roundtrip failed", err)
	}
	path := filepath.Join(dir, "device-key.json")
	original, err := os.ReadFile(path)
	if err != nil || bytes.Contains(original, key) {
		t.Fatal("unprotected key", err)
	}
	if err = os.WriteFile(path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = p.ReadSecretKey(dir, false); err == nil {
		t.Fatal("invalid key was replaced")
	}
	if data, _ := os.ReadFile(path); string(data) != "{" {
		t.Fatal("original damaged")
	}
}

func TestWindowsProxyRestoresOnlyOwnedFields(t *testing.T) {
	p, k := testWindowsPlatform(t)
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "owner.json")
	if err := p.RestoreSystemProxy(ctx, path); err != nil {
		t.Fatal(err)
	}
	if err := k.SetExpandStringValue("ProxyOverride", "%USERDOMAIN%"); err != nil {
		t.Fatal(err)
	}
	if err := k.SetStringValue("AutoConfigURL", "unchanged"); err != nil {
		t.Fatal(err)
	}
	if err := p.EnableSystemProxy(ctx, path, 50432); err != nil {
		t.Fatal(err)
	}
	if err := p.verifyOwnedProxy(ctx, path, 50432); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := k.GetStringValue("ProxyServer"); got != "127.0.0.1:50432" {
		t.Fatal("incorrect destination")
	}
	if err := p.RestoreSystemProxy(ctx, path); err != nil {
		t.Fatal(err)
	}
	if _, _, err := k.GetStringValue("ProxyServer"); !errors.Is(err, registry.ErrNotExist) {
		t.Fatal("server not removed")
	}
	if _, _, err := k.GetIntegerValue("ProxyEnable"); !errors.Is(err, registry.ErrNotExist) {
		t.Fatal("enable not removed")
	}
	if val, kind, _ := k.GetStringValue("ProxyOverride"); kind != registry.EXPAND_SZ || val != "%USERDOMAIN%" {
		t.Fatal("type lost")
	}
	if err := p.EnableSystemProxy(ctx, path, 50433); err != nil {
		t.Fatal(err)
	}
	if err := k.SetStringValue("ProxyServer", "user-selected"); err != nil {
		t.Fatal(err)
	}
	if err := p.verifyOwnedProxy(ctx, path, 50433); err == nil {
		t.Fatal("reported success after user switched proxy")
	}
	if err := p.RestoreSystemProxy(ctx, path); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := k.GetStringValue("ProxyServer"); got != "user-selected" {
		t.Fatal("manual proxy lost")
	}
	if got, _, _ := k.GetIntegerValue("ProxyEnable"); got != 1 {
		t.Fatal("manual proxy disabled")
	}
	if got, _, _ := k.GetStringValue("AutoConfigURL"); got != "unchanged" {
		t.Fatal("PAC modified")
	}
	if err := os.WriteFile(path, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := p.EnableSystemProxy(ctx, path, 50433); err == nil {
		t.Fatal("clobbered broken recovery record")
	}
}

func TestWindowsProxyRebindOnlyRefreshesOwnedSettings(t *testing.T) {
	p, key := testWindowsPlatform(t)
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "owner.json")
	const port = 50432
	if err := key.SetStringValue("AutoConfigURL", "https://previous.invalid/proxy.pac"); err != nil {
		t.Fatal(err)
	}
	if err := p.EnableSystemProxy(ctx, path, port); err != nil {
		t.Fatal(err)
	}
	p.writeProxy = func(registry.Key, string, proxyValue) error {
		t.Fatal("network change rewrote proxy settings")
		return nil
	}
	var calls int
	failure := errors.New("refresh failed")
	p.notify = func() error {
		calls++
		switch calls {
		case 1:
			return failure
		case 3:
			return key.SetStringValue("AutoConfigURL", "https://manual.invalid/proxy.pac")
		}
		return nil
	}
	if err := p.RebindSystemProxy(ctx, path, port+1); err == nil || calls != 0 {
		t.Fatal("refreshed a different endpoint")
	}
	if err := p.RebindSystemProxy(ctx, path, port); !errors.Is(err, failure) {
		t.Fatal("lost refresh failure", err)
	}
	if err := p.RebindSystemProxy(ctx, path, port); err != nil || calls != 2 {
		t.Fatal("refresh retry", err, calls)
	}
	if err := p.RebindSystemProxy(ctx, path, port); err == nil {
		t.Fatal("missed manual change during notification")
	}
	if err := p.RebindSystemProxy(ctx, path, port); err == nil || calls != 3 {
		t.Fatal("refreshed after external change")
	}
	p.writeProxy = writeProxyValue
	if err := p.RestoreSystemProxy(ctx, path); err != nil {
		t.Fatal(err)
	}
	if value, _, err := key.GetStringValue("AutoConfigURL"); err != nil || value != "https://manual.invalid/proxy.pac" {
		t.Fatal("overwrote user PAC", err)
	}
}

func TestHostedWindowsProxyNotifications(t *testing.T) {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" {
		t.Skip("only broadcast on a disposable Windows runner")
	}
	// Refresh existing settings only. All registry writes use sandbox keys.
	if err := notifyWinINET(); err != nil {
		t.Fatal(err)
	}
}

func TestWindowsProxyOnlyClaimsChangedFields(t *testing.T) {
	p, k := testWindowsPlatform(t)
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "owner.json")
	if err := k.SetDWordValue("ProxyEnable", 1); err != nil {
		t.Fatal(err)
	}
	if err := k.SetStringValue("ProxyOverride", proxyTarget(50431)["ProxyOverride"].Text); err != nil {
		t.Fatal(err)
	}
	if err := p.EnableSystemProxy(ctx, path, 50431); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	var rec proxyJournal
	if err != nil || json.Unmarshal(data, &rec) != nil || rec.Claimed != 1 {
		t.Fatal("unchanged settings caused extra claims")
	}
	if err := p.RestoreSystemProxy(ctx, path); err != nil {
		t.Fatal(err)
	}
	if got, _, err := k.GetIntegerValue("ProxyEnable"); err != nil || got != 1 {
		t.Fatal("changed previous enable flag")
	}
}

// A missing parent leaves the Windows job closed and the ownership record
// on disk. Even an unrelated profile error must not strand that endpoint.
func TestWindowsRecoveryPrecedesLocalLedger(t *testing.T) {
	p, k := testWindowsPlatform(t)
	dir := t.TempDir()
	owner := filepath.Join(dir, "system-proxy-ownership.json")
	if err := k.SetStringValue("ProxyServer", "previous.invalid:4567"); err != nil {
		t.Fatal(err)
	}
	if err := p.EnableSystemProxy(t.Context(), owner, 50432); err != nil {
		t.Fatal(err)
	}
	if err := k.SetStringValue("ProxyOverride", "user-defined"); err != nil {
		t.Fatal(err)
	}
	ledger := filepath.Join(dir, "local-usage.json")
	if err := os.WriteFile(ledger, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if service, err := NewService(Options{DataDir: dir, Platform: p}); err == nil {
		_ = service.Close()
		t.Fatal("a damaged ledger was accepted")
	}
	if got, _, _ := k.GetStringValue("ProxyServer"); got != "previous.invalid:4567" {
		t.Fatal("left the dead endpoint active")
	}
	if _, _, err := k.GetIntegerValue("ProxyEnable"); !errors.Is(err, registry.ErrNotExist) {
		t.Fatal("left the proxy enabled")
	}
	if got, _, _ := k.GetStringValue("ProxyOverride"); got != "user-defined" {
		t.Fatal("lost a manual change")
	}
	if got, err := os.ReadFile(ledger); err != nil || string(got) != "{" {
		t.Fatal("changed the damaged ledger")
	}
	if _, err := os.Stat(owner); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("stale ownership record")
	}
}

func TestLiveWindowsCoreExitDuringProxyTakeover(t *testing.T) {
	p, key := testWindowsPlatform(t)
	s, f := localDelivery(t)
	s.platform = p
	if err := key.SetStringValue("ProxyServer", "previous.invalid:3128"); err != nil {
		t.Fatal(err)
	}
	var killed atomic.Bool
	p.notify = func() error {
		if killed.Swap(true) {
			return nil
		}
		s.mihomo.mu.Lock()
		process, done := s.mihomo.cmd.Process, s.mihomo.done
		s.mihomo.mu.Unlock()
		if err := process.Kill(); err != nil {
			t.Fatal(err)
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("core did not exit")
		}
		return nil
	}
	args := fmt.Sprintf(`[{"subscriptionUrl":%q,"mode":"rule","strategy":"auto","selectedNode":null},"easy-start"]`, f.server.URL+"/same")
	_, err := s.Dispatch(t.Context(), "saveSettings", []byte(args))
	if !killed.Load() || err == nil {
		t.Error("accepted a dead core during proxy takeover", err)
	}
	if st, err := s.CurrentSettings(); err != nil || st.LocalSubscriptionURL != f.server.URL+"/good" || st.SelectedNode != "chosen" {
		t.Error("failed takeover committed the replacement subscription or selection", err)
	}
	if got, _, err := key.GetStringValue("ProxyServer"); err != nil || got != "previous.invalid:3128" || s.hasProxyOwnershipRecord() {
		t.Fatal("failed takeover did not restore the previous server", err)
	}
	callSnapshot(t, s, "start", "[]")
	f.forward(t, s)
}

func TestWindowsNetworkNotificationsAreReleased(t *testing.T) {
	p, _ := testWindowsPlatform(t)
	if name, _, err := p.defaultUplink(); err == nil {
		if _, err = ValidatePhysicalInterface(name); err != nil {
			t.Fatal(err)
		}
		t.Log("active uplink identified")
	} else {
		t.Log("no physical default route")
	}
	for _, name := range []string{"以太网 2", "Wi-Fi", "Ethernet 4", "USB & LAN", "Wi-Fi [2]", "Ethernet+"} {
		if _, err := ValidatePhysicalInterface(name); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"YouYu", "tun0", "Ethernet 1/2", "bad\nname", "C:\\root"} {
		if _, err := ValidatePhysicalInterface(name); err == nil {
			t.Fatal("unexpected interface accepted")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	delivered := false
	if err := p.WatchNetwork(ctx, "", func(_ string) { delivered = true; cancel() }); err != nil || !delivered {
		t.Fatal("no network observation", err)
	}
	if lenListeners := countNetworkListeners(); lenListeners != 0 {
		t.Fatal("leaked listeners", lenListeners)
	}
}

type interruptedListener struct {
	PlatformAdapter
	stop    context.CancelFunc
	samples int
	err     error
}

func (p *interruptedListener) WatchNetwork(ctx context.Context, journal string, emit func(string)) error {
	attempt, cancel := context.WithCancel(ctx)
	defer cancel()
	p.err = p.PlatformAdapter.WatchNetwork(attempt, journal, func(line string) {
		p.samples++
		emit(line)
		// First registration exits without an error. The second one is
		// canceled by the service. Both use the actual Windows notifications.
		if p.samples == 1 {
			cancel()
		} else {
			p.stop()
		}
	})
	if p.err != nil {
		p.stop()
	}
	return p.err
}

func TestWindowsListenerRecovery(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 4*time.Second)
	defer stop()
	p := &interruptedListener{PlatformAdapter: NewDefaultPlatformAdapter(""), stop: stop}
	s := &Service{platform: p, logs: NewDiagnosticLogBuffer()}
	s.watchNetwork(ctx, "")
	if p.err != nil || p.samples != 2 || countNetworkListeners() != 0 {
		t.Fatalf("listener recovery: samples=%d registered=%d err=%v", p.samples, countNetworkListeners(), p.err)
	}
}

func countNetworkListeners() int {
	n := 0
	networkListeners.Range(func(_, _ any) bool { n++; return true })
	return n
}

func TestWindowsJobChild(t *testing.T) {
	switch os.Getenv("YOUYU_JOB_FIXTURE") {
	case "parent":
		child := exec.Command(os.Args[0], "-test.run=^TestWindowsJobChild$")
		child.Env = append(os.Environ(), "YOUYU_JOB_FIXTURE=child")
		if _, err := NewDefaultPlatformAdapter("").StartChildProcess(child); err != nil {
			t.Fatal(err)
		}
		fmt.Println(child.Process.Pid)
		_, _ = io.ReadAll(os.Stdin)
		os.Exit(0) // deliberately bypass release to simulate parent loss
	case "child":
		time.Sleep(15 * time.Second)
	}
}

func TestWindowsJobClosesWithParent(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	parent := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWindowsJobChild$")
	parent.Env = append(os.Environ(), "YOUYU_JOB_FIXTURE=parent")
	stdout, err := parent.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := parent.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = parent.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = stdin.Close(); _ = parent.Process.Kill(); _ = parent.Wait() }()
	buf := make([]byte, 128)
	n, err := stdout.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(buf[:n])))
	if err != nil {
		t.Fatal(err)
	}
	child, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(child)
	if status, _ := windows.WaitForSingleObject(child, 0); status != uint32(windows.WAIT_TIMEOUT) {
		t.Fatal("child exited early")
	}
	if err = parent.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if status, err := windows.WaitForSingleObject(child, 3000); err != nil || status != windows.WAIT_OBJECT_0 {
		t.Fatal("orphaned child", err)
	}
}

func TestWindowsMihomoLoopback(t *testing.T) {
	resources, digest := requireLiveCore(t)
	p, k := testWindowsPlatform(t)
	dir := t.TempDir()
	restoreFailure := atomic.Bool{}
	p.notify = func() error {
		if restoreFailure.Load() {
			return errors.New("simulated notification failure")
		}
		return nil
	}
	s, err := NewService(Options{DataDir: dir, ResourcesDir: resources, MihomoSHA256: digest, AppVersion: "2.0.0", Platform: p})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		restoreFailure.Store(false)
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	}()
	var subscriptions atomic.Int32
	var variation atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/subscription" {
			subscriptions.Add(1)
			switch variation.Load() {
			case 1:
				fmt.Fprint(w, "proxies: [{ name: 本地三, type: direct }]\nproxy-groups: [{ name: 节点选择, type: select, proxies: [本地三] }]\nrules: [\"MATCH,节点选择\"]\n")
				return
			case 2:
				fmt.Fprint(w, "proxies: [{ name: 失败, type: unsupported }]\n")
				return
			case 3:
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			fmt.Fprint(w, `proxies:
  - { name: "本地一", type: direct }
  - { name: "本地二", type: direct }
proxy-groups:
  - { name: "节点选择", type: select, proxies: ["本地一", "本地二"] }
rules:
  - MATCH,节点选择
`)
			return
		}
		fmt.Fprint(w, "loopback-only")
	}))
	defer target.Close()
	settings := defaultSettings()
	settings.LocalSubscriptionURL = target.URL + "/subscription"
	settings.RuleProfile = "subscription"
	settings.Strategy = "manual"
	settings.SelectedNode = "本地一"
	if err = s.settings.writeLocked(settings); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	_ = callSnapshot(t, s, "updateSubscription", "[]")
	if subscriptions.Load() != 1 || s.isRunning() {
		t.Fatal("offline refresh changed local state")
	}
	if _, err = os.Stat(s.proxyRec); !os.IsNotExist(err) {
		t.Fatal("refresh acquired proxy while stopped")
	}
	start := time.Now()
	if _, err = s.Dispatch(ctx, "start", []byte("[]")); err != nil {
		t.Fatal(err)
	}
	t.Logf("startup including validation and controller %s", time.Since(start).Round(time.Millisecond))
	if subscriptions.Load() != 1 || !s.isRunning() {
		t.Fatal("just refreshed subscription was downloaded twice or failed to start")
	}
	ports := s.mihomo.Ports()
	if s.MixedPort() != ports.MixedPort || s.MixedPort() <= 0 {
		t.Fatal("missing tray port")
	}
	if got, _, _ := k.GetStringValue("ProxyServer"); got != fmt.Sprintf("127.0.0.1:%d", ports.MixedPort) {
		t.Fatal("unmanaged proxy")
	}
	proxy, err := url.Parse(s.proxyURL())
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}}
	verify := func() {
		resp, err := client.Get(target.URL + "/content")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || string(body) != "loopback-only" {
			t.Fatalf("proxy transfer failed %d %v", resp.StatusCode, err)
		}
	}
	verify()
	if err := s.mihomo.FlushDNSCache(ctx); err != nil {
		t.Fatalf("Mihomo DNS cache: %v", err)
	}
	resp, err := newDirectHTTPClient(3 * time.Second).Get(fmt.Sprintf("http://127.0.0.1:%d/proxies", ports.ControllerPort))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated controller response %d", resp.StatusCode)
	}
	snapshot := callSnapshot(t, s, "getSnapshot", "[]")
	if len(snapshot.Nodes) != 2 {
		t.Fatalf("visible nodes %v", snapshot.Nodes)
	}
	if err = s.mihomo.SelectNode(ctx, "本地二"); err != nil {
		t.Fatal(err)
	}
	if got, err := s.mihomo.GetCurrentNode(ctx); err != nil || got != "本地二" {
		t.Fatalf("selected %q %v", got, err)
	}
	callSnapshot(t, s, "prepareSleep", "[]")
	callSnapshot(t, s, "resumeNetwork", "[]")
	verify()
	if _, _, uplinkErr := p.defaultUplink(); uplinkErr == nil {
		// Real configuration reload and data transfer, with an isolated
		// rejection at the final native authorization boundary. No UAC.
		var attempts, compensations int
		denied := errors.New("test user declined")
		s.opts.TunnelCall = func(ctx context.Context, op string, target TunnelTarget) error {
			switch op {
			case "authorize":
				return nil
			case "start":
				attempts++
				if target.ProcessID == 0 || target.MixedPort != ports.MixedPort || target.DNSPort != ports.DNSPort {
					t.Fatal("wrong tunnel target")
				}
				return denied
			case "stop":
				compensations++
				if attempts != 1 || ctx.Err() != nil || target.ProcessID != 0 {
					t.Fatal("invalid cleanup after failed TUN start")
				}
			default:
				t.Fatalf("unexpected call %s", op)
			}
			return nil
		}
		enabled := true
		requests := subscriptions.Load()
		before := s.mihomo.tunnelTarget()
		_, err = s.saveSettings(ctx, AppSettingsInput{TUNEnabled: &enabled}, "")
		if !errors.Is(err, denied) || attempts != 1 || compensations != 1 {
			t.Fatalf("expected one rejected start and one compensating stop, got %d/%d: %v", attempts, compensations, err)
		}
		current, err := s.settings.Read()
		if err != nil || current.TUNEnabled || s.mihomo.tunnelTarget() != before || subscriptions.Load() != requests {
			t.Fatal("authorization failure changed current connection")
		}
		verify()
		t.Log("TUN rejection retained connection, process, ports and preferences without another download")
	} else {
		t.Log("No physical default route, TUN rejection subcase unavailable")
	}
	variation.Store(1)
	refreshed := callSnapshot(t, s, "updateSubscription", "[]")
	if len(refreshed.Nodes) != 1 || refreshed.Nodes[0].Name != "本地三" || s.mihomo.Ports() != ports {
		t.Fatalf("reload did not update in place: %+v", refreshed.Nodes)
	}
	verify()
	start = time.Now()
	if _, err = s.Dispatch(ctx, "updateSubscription", []byte("[]")); err != nil {
		t.Fatal("unchanged subscription", err)
	}
	t.Logf("unchanged refresh and snapshot %s", time.Since(start).Round(time.Microsecond))
	// Saving a URL that fails validation must preserve both the working
	// controller and the on-disk configuration, including other edits.
	variation.Store(2)
	before, err := s.settings.Read()
	if err != nil {
		t.Fatal(err)
	}
	invalid := target.URL + "/subscription?variant=bad"
	changedMode := "global"
	if _, err = s.saveSettings(ctx, AppSettingsInput{SubscriptionURL: &invalid, Mode: &changedMode}, ""); err == nil {
		t.Fatal("invalid subscription saved")
	}
	after, err := s.settings.Read()
	if err != nil || after.Mode != before.Mode || after.SubscriptionURL != before.SubscriptionURL || s.mihomo.Ports() != ports {
		t.Fatal("failed settings change perturbed active state")
	}
	verify()
	if _, err = s.Dispatch(ctx, "updateSubscription", []byte("[]")); err == nil {
		t.Fatal("invalid update accepted")
	}
	verify()
	if got, err := s.mihomo.GetCurrentNode(ctx); err != nil || got != "本地三" {
		t.Fatalf("lost selection: %q %v", got, err)
	}
	variation.Store(0)
	staged := before
	staged.SubscriptionURL = target.URL + "/subscription?variant=other"
	diskFailure := errors.New("settings storage unavailable")
	if err = s.mihomo.reload(ctx, staged, refreshSubscription, func() error { return diskFailure }, nil); !errors.Is(err, diskFailure) {
		t.Fatal("missed settings persistence failure", err)
	}
	if _, e := os.Stat(filepath.Join(s.mihomo.workDir(), subscriptionCacheName(staged.SubscriptionURL))); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("uncommitted settings left a subscription on disk")
	}
	if got, err := s.mihomo.GetCurrentNode(ctx); err != nil || got != "本地三" {
		t.Fatalf("failed rollback: %q %v", got, err)
	}
	verify()
	// Kill only this test's own Job-contained core, then check that proxy
	// ownership is reconciled before a cached restart.
	s.mihomo.mu.Lock()
	child := s.mihomo.cmd.Process
	s.mihomo.mu.Unlock()
	if err = child.Kill(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(4 * time.Second); ; {
		if _, err = os.Stat(s.proxyRec); os.IsNotExist(err) && !s.mihomo.IsRunning() {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("crash left proxy ownership behind")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Expire the in-session fetch so recovery exercises a real 503.
	s.mihomo.mu.Lock()
	s.mihomo.lastFetchedAt = time.Now().Add(-25 * time.Hour)
	s.mihomo.mu.Unlock()
	beforeFailure := subscriptions.Load()
	variation.Store(3)
	resumed := callSnapshot(t, s, "start", "[]")
	if subscriptions.Load() != beforeFailure+1 || len(resumed.Nodes) != 1 || resumed.Nodes[0].Name != "本地三" {
		t.Fatal("last usable subscription not restored")
	}
	ports = s.mihomo.Ports()
	proxy, err = url.Parse(s.proxyURL())
	if err != nil {
		t.Fatal(err)
	}
	client.Transport = &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}
	verify()
	restoreFailure.Store(true)
	if err = s.Close(); err == nil {
		t.Fatal("ignored failed proxy restoration")
	}
	if !s.mihomo.IsRunning() || s.closing.Load() {
		t.Fatal("controller stopped before restore acknowledgement")
	}
	if _, err = os.Stat(s.proxyRec); err != nil {
		t.Fatal("lost journal")
	}
	verify()
	restoreFailure.Store(false)
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if s.mihomo.IsRunning() {
		t.Fatal("core left running")
	}
	if _, err = os.Stat(s.proxyRec); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("journal left after restore")
	}
	if resp, err := client.Get(target.URL + "/content"); err == nil {
		resp.Body.Close()
		t.Fatal("proxy still accepts connections")
	}
}

func TestWindowsCoreHandleLifetime(t *testing.T) {
	s, platform := subscriptionService(t, "https://example.invalid/")
	m := s.mihomo
	if err := m.verifyBinary(); err != nil {
		t.Fatal(err)
	}
	first := m.verifiedCore
	if err := m.verifyBinary(); err != nil || first == nil || m.verifiedCore != first {
		t.Fatal("did not reuse protected core", err)
	}
	if f, err := os.OpenFile(m.binaryPath, os.O_WRONLY, 0600); err == nil {
		f.Close()
		t.Fatal("writable handle accepted while verified")
	}
	if err := os.Rename(m.binaryPath, m.binaryPath+".moved"); err == nil {
		t.Fatal("rename accepted while verified")
	}
	other := filepath.Join(t.TempDir(), "other.exe")
	if err := os.WriteFile(other, []byte("untrusted"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.startCoreProcess(exec.Command(other)); !errors.Is(err, errCoreIntegrity) || platform.launches.Load() != 0 {
		t.Fatal("launched a different file", err)
	}
	if err := m.verifyBinary(); err != nil {
		t.Fatal(err)
	}
	if err := s.prepareUpdate(t.Context(), "2.0.1"); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(m.binaryPath)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(m.binaryPath, bytes.Repeat([]byte{'x'}, len(original)), 0600); err != nil {
		t.Fatal("update blocked", err)
	}
	if err = s.cancelUpdate(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = m.verifyBinary(); !errors.Is(err, errCoreIntegrity) {
		t.Fatal("stale handle survived update", err)
	}
	if err = os.WriteFile(m.binaryPath, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err = m.verifyBinary(); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(m.binaryPath, m.binaryPath+".moved"); err != nil {
		t.Fatal("file remained locked after exit", err)
	}
}

func TestWindowsLegacyProfileAccess(t *testing.T) {
	base := t.TempDir()
	lock := filepath.Join(base, "lockfile")
	legacy := trafficFile{Version: 4, DeviceSeed: newUUID(), Identity: &legacyTrafficIdentity{UserID: "account", DeviceID: "device"}, TotalUpload: 20, TotalDownload: 10, PendingUpload: 7, PendingDownload: 3}
	saveFixture(t, base, "traffic.json", legacy)
	before := readFixture(t, base, "traffic.json")
	hold := func(run func()) {
		t.Helper()
		name, err := windows.UTF16PtrFromString(lock)
		if err != nil {
			t.Fatal(err)
		}
		h, err := windows.CreateFile(name, windows.GENERIC_WRITE, windows.FILE_SHARE_READ, nil,
			windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_DELETE_ON_CLOSE, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer windows.CloseHandle(h)
		run()
	}
	hold(func() {
		if _, err := PrepareProfile(t.Context(), base); !errors.Is(err, errLegacyBusy) {
			t.Fatal("expected a busy profile", err)
		}
		if _, err := os.Stat(filepath.Join(base, "v2")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("partially migrated a live profile")
		}
	})
	dir, err := PrepareProfile(t.Context(), base)
	if err != nil {
		t.Fatal(err)
	}
	hold(func() {
		// An already isolated v2 starts without opening or waiting on v1.
		if _, err := PrepareProfile(t.Context(), base); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(before, readFixture(t, base, "traffic.json")) {
			t.Fatal("legacy data changed")
		}
	})
	local := &TrafficStore{localOnly: true, filePath: filepath.Join(dir, "local-usage.json")}
	if err := local.loadLocal(); err != nil || local.cached.TotalUpload != 20 || local.cached.TotalDownload != 10 {
		t.Fatalf("local-usage.json migration failed: err=%v cached=%+v", err, local.cached)
	}
}

func TestWindowsRetryableRenameErrorsAndReverseRestoreOrder(t *testing.T) {
	for _, err := range []error{
		windows.ERROR_ACCESS_DENIED,
		windows.ERROR_SHARING_VIOLATION,
		windows.ERROR_LOCK_VIOLATION,
		os.ErrPermission,
	} {
		if !isRetryableRenameError(err) {
			t.Errorf("expected %v to be retryable on Windows", err)
		}
	}
	if isRetryableRenameError(os.ErrNotExist) {
		t.Fatal("ErrNotExist must not be retried")
	}
	got := windowsProxyRestoreFields(3)
	if len(got) != 3 || got[0] != "ProxyEnable" || got[1] != "ProxyOverride" || got[2] != "ProxyServer" {
		t.Fatalf("unexpected reverse restore order: %v", got)
	}
	override := proxyTarget(7890)["ProxyOverride"].Text
	for _, mustKeep := range []string{"localhost", "127.*", "192.168.*", "*.local", "<local>"} {
		if !strings.Contains(override, mustKeep) {
			t.Fatalf("ProxyOverride missing local bypass %q: %s", mustKeep, override)
		}
	}
	for _, forbidden := range []string{"*.cn", "*.bilibili.com", "*.qq.com", "*.taobao.com"} {
		if strings.Contains(override, forbidden) {
			t.Fatalf("ProxyOverride must not bypass public domain %q: %s", forbidden, override)
		}
	}
	for _, virt := range []string{"vEthernet (WSL)", "VMware Network Adapter VMnet8", "Tailscale", "ZeroTier One", "YouYu"} {
		if !isVirtualLANInterface(virt) {
			t.Fatalf("expected virtual interface %q to be filtered", virt)
		}
	}
	for _, phys := range []string{"以太网", "WLAN", "Ethernet 2"} {
		if isVirtualLANInterface(phys) {
			t.Fatalf("physical interface %q was misclassified as virtual", phys)
		}
	}
}

func TestWindowsProxyPartialClaimRollsBackWithFreshContext(t *testing.T) {
	for _, failAt := range []string{"ProxyServer", "ProxyOverride", "ProxyEnable", "notify"} {
		t.Run(failAt, func(t *testing.T) {
			p, key := testWindowsPlatform(t)
			s := &Service{platform: p, proxyRec: filepath.Join(t.TempDir(), "owner.json")}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			before, err := p.proxyFingerprint(ctx)
			if err != nil {
				t.Fatal(err)
			}
			fault := errors.New("fault after write")
			inject := func(step string) error {
				if step == failAt && ctx.Err() == nil {
					cancel()
					return fault
				}
				return nil
			}
			p.writeProxy = func(k registry.Key, name string, v proxyValue) error {
				if err := writeProxyValue(k, name, v); err != nil {
					return err
				}
				return inject(name)
			}
			p.notify = func() error { return inject("notify") }
			if err := s.enableSystemProxy(ctx, 50432, true); !errors.Is(err, fault) {
				t.Fatal("missed partial claim", err)
			}
			after, err := p.proxyFingerprint(t.Context())
			if err != nil || before != after || s.hasProxyOwnershipRecord() || s.recoveryNeeded || s.systemProxyActive {
				state, _ := readProxyState(key)
				t.Fatalf("rollback failed after %s: %+v %v", failAt, state, err)
			}
		})
	}
}

func TestWindowsProxyRestoreRetryProtectsDisabledServerAndUserEdits(t *testing.T) {
	p, key := testWindowsPlatform(t)
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "owner.json")
	if err := key.SetStringValue("ProxyServer", "disabled.invalid:8000"); err != nil {
		t.Fatal(err)
	}
	before, err := p.proxyFingerprint(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.EnableSystemProxy(ctx, path, 50432); err != nil {
		t.Fatal(err)
	}
	fault := errors.New("simulated failure")
	p.notify = func() error { return fault }
	if err := p.verifyOwnedProxy(ctx, path, 50432); err != nil {
		t.Fatalf("read-only check attempted a notification: %v", err)
	}
	p.writeProxy = func(k registry.Key, name string, v proxyValue) error {
		if name == "ProxyEnable" {
			return fault
		}
		return writeProxyValue(k, name, v)
	}
	if err := p.RestoreSystemProxy(ctx, path); !errors.Is(err, fault) {
		t.Fatal(err)
	}
	if got, _, err := key.GetStringValue("ProxyServer"); err != nil || got != "127.0.0.1:50432" {
		t.Fatal("re-enabled a previously disabled destination", got, err)
	}
	if _, _, err := key.GetStringValue("ProxyOverride"); !errors.Is(err, registry.ErrNotExist) {
		t.Fatal("blocked independent override restore", err)
	}
	p.writeProxy = writeProxyValue
	if err := p.RestoreSystemProxy(ctx, path); !errors.Is(err, fault) {
		t.Fatal(err)
	}
	rec, err := readProxyJournal(path)
	if err != nil || !rec.NotifyPending {
		t.Fatal("missing notification retry", err)
	}
	if got, err := p.proxyFingerprint(ctx); err != nil || got != before {
		t.Fatal("registry not restored", err)
	}
	// A user can choose this same bypass list after our writes succeeded.
	override := proxyTarget(50432)["ProxyOverride"].Text
	if err := key.SetStringValue("ProxyOverride", override); err != nil {
		t.Fatal(err)
	}
	p.notify = func() error { return nil }
	if err := p.RestoreSystemProxy(ctx, path); err != nil {
		t.Fatal(err)
	}
	if got, _, err := key.GetStringValue("ProxyOverride"); err != nil || got != override {
		t.Fatal("lost user edit", err)
	}
	if _, err := p.proxyFingerprint(ctx); err == nil {
		t.Fatal("restart accepted a manual edit during restore")
	}
	if err := p.EnableSystemProxy(context.WithValue(ctx, proxyFingerprintKey{}, before), path, 50432); err == nil {
		t.Fatal("restart reclaimed changed proxy")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("stale journal", err)
	}
}

func TestWindowsRetryReleasesCompletedFields(t *testing.T) {
	p, key := testWindowsPlatform(t)
	path := filepath.Join(t.TempDir(), "proxy.json")
	if err := p.EnableSystemProxy(t.Context(), path, 50432); err != nil {
		t.Fatal(err)
	}
	p.writeProxy = func(k registry.Key, name string, v proxyValue) error {
		if name == "ProxyServer" {
			return nil
		} // acknowledged without changing the registry
		return writeProxyValue(k, name, v)
	}
	if err := p.RestoreSystemProxy(t.Context(), path); err == nil {
		t.Fatal("lost a pending destination after failed readback")
	}
	override := proxyTarget(50432)["ProxyOverride"].Text
	if err := key.SetStringValue("ProxyOverride", override); err != nil {
		t.Fatal(err)
	}
	p.writeProxy = writeProxyValue
	if err := p.RestoreSystemProxy(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	if got, _, err := key.GetStringValue("ProxyOverride"); err != nil || got != override {
		t.Fatal("reclaimed user bypass list", got, err)
	}
	if _, _, err := key.GetStringValue("ProxyServer"); !errors.Is(err, registry.ErrNotExist) {
		t.Fatal("destination not restored", err)
	}
}

func holdRecoveryFile(t *testing.T, path string, delay time.Duration) {
	t.Helper()
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { time.Sleep(delay); windows.CloseHandle(h); close(done) }()
	t.Cleanup(func() { <-done })
}

func TestWindowsRecoverySharingViolation(t *testing.T) {
	dir := t.TempDir()
	store := NewSettingsStore(dir)
	if _, err := store.Read(); err != nil {
		t.Fatal(err)
	}
	holdRecoveryFile(t, store.filePath, 75*time.Millisecond)
	if _, err := NewSettingsStore(dir).Read(); err != nil {
		t.Error(err)
	}
	p, key := testWindowsPlatform(t)
	path := filepath.Join(dir, "system-proxy-ownership.json")
	if err := key.SetStringValue("ProxyServer", "original.invalid:3128"); err != nil {
		t.Fatal(err)
	}
	if err := p.EnableSystemProxy(t.Context(), path, 13579); err != nil {
		t.Fatal(err)
	}
	holdRecoveryFile(t, path, 75*time.Millisecond)
	if err := p.RestoreSystemProxy(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := key.GetStringValue("ProxyServer"); got != "original.invalid:3128" {
		t.Fatal(got)
	}
}

func TestWindowsPersistentRecoveryLock(t *testing.T) {
	p, key := testWindowsPlatform(t)
	path := filepath.Join(t.TempDir(), "system-proxy-ownership.json")
	if err := p.EnableSystemProxy(t.Context(), path, 13579); err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	err = p.RestoreSystemProxy(t.Context(), path)
	windows.CloseHandle(h)
	if err == nil {
		t.Fatal("reported success despite unreadable journal")
	}
	if n, _, e := key.GetIntegerValue("ProxyEnable"); e != nil || n != 1 {
		t.Fatal("proxy changed before ownership verification", e)
	}
	if err = p.RestoreSystemProxy(t.Context(), path); err != nil {
		t.Fatal(err)
	}
}

func TestWindowsEndSessionSlowTunnel(t *testing.T) {
	p, key := testWindowsPlatform(t)
	dir := t.TempDir()
	s, err := NewService(Options{DataDir: dir, ResourcesDir: dir, Platform: p, AppVersion: "2.5.6"})
	if err != nil {
		t.Fatal(err)
	}
	if err = p.EnableSystemProxy(t.Context(), s.proxyRec, 13579); err != nil {
		t.Fatal(err)
	}
	s.tunnelActive, s.systemProxyActive = true, true
	slow := errors.New("tunnel stop pending")
	s.opts.TunnelCall = func(_ context.Context, op string, _ TunnelTarget) error {
		if op != "stop" {
			t.Fatal(op)
		}
		if n, _, _ := key.GetIntegerValue("ProxyEnable"); n != 0 {
			t.Error("still enabled while waiting for tunnel")
		}
		return slow
	}
	if err = s.CloseForEndSession(); !errors.Is(err, slow) {
		t.Fatal(err)
	}
	s.opts.TunnelCall = func(context.Context, string, TunnelTarget) error { return nil }
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestWindowsProxyRecoveryWithoutWebView(t *testing.T) {
	p, key := testWindowsPlatform(t)
	base := t.TempDir()
	dir := filepath.Join(base, "v2")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "system-proxy-ownership.json")
	if err := p.EnableSystemProxy(t.Context(), path, 13579); err != nil {
		t.Fatal(err)
	}
	if err := p.recoverProfileProxy(t.Context(), "."); err == nil {
		t.Fatal("relative profile accepted")
	}
	if err := p.recoverProfileProxy(t.Context(), base); err != nil {
		t.Fatal(err)
	}
	if n, _, _ := key.GetIntegerValue("ProxyEnable"); n != 0 {
		t.Fatal("proxy still on")
	}
	if err := key.SetStringValue("ProxyServer", "manual.invalid:8080"); err != nil {
		t.Fatal(err)
	}
	if err := p.RestoreSystemProxy(t.Context(), path); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := key.GetStringValue("ProxyServer"); got != "manual.invalid:8080" {
		t.Fatal(got)
	}
	if _, err := p.proxyFingerprint(t.Context()); err == nil {
		t.Fatal("lost original fingerprint")
	}
}

func TestWindowsSubscriptionPAC(t *testing.T) {
	p, key := testWindowsPlatform(t)
	script := "https://pac.invalid/enterprise.pac"
	if err := key.SetStringValue("AutoConfigURL", script); err != nil {
		t.Fatal(err)
	}
	p.inet = &winINETOptions{read: func() (proxyValue, error) { return proxyValue{Number: proxyScript, Text: pacDigest(script)}, nil }}
	if p.subscriptionPAC() == nil {
		t.Fatal("missing configured PAC")
	}
	req, _ := http.NewRequestWithContext(t.Context(), "GET", "https://first.example/", nil)
	local := subscriptionFallback(t.Context(), p, "http://127.0.0.1:18081", false)
	if u, err := local(req); err != nil || u.Host != "127.0.0.1:18081" {
		t.Fatal("PAC superseded running core", u, err)
	}
	if subscriptionFallback(t.Context(), p, "", true) != nil {
		t.Fatal("local import unexpectedly used PAC")
	}
	var calls atomic.Int32
	proxy := pacProxy(script, func(s, origin string) (string, error) {
		calls.Add(1)
		if s != script || !strings.HasSuffix(origin, ".example/") {
			t.Error("unexpected PAC URL")
		}
		if origin == "https://first.example/" {
			return "127.0.0.1:18080", nil
		}
		return "DIRECT", nil
	})
	for _, host := range []string{"first.example", "redirect.example", "127.0.0.1"} {
		req, _ := http.NewRequestWithContext(t.Context(), "GET", "https://"+host+"/private?token=secret", nil)
		u, e := proxy(req)
		if host == "first.example" {
			if e != nil || u.String() != "http://127.0.0.1:18080" {
				t.Fatal(u, e)
			}
		} else if u != nil || e == nil {
			t.Fatal("redirect or private destination reused proxy")
		}
	}
	if calls.Load() != 2 {
		t.Fatal("unexpected PAC evaluations", calls.Load())
	}
}

func TestWindowsLockedMirrorKeepsValidSettings(t *testing.T) {
	dir := t.TempDir()
	store := NewSettingsStore(dir)
	original, err := store.Read()
	if err != nil {
		t.Fatal(err)
	}
	mirror := store.filePath + ".recovery"
	future := []byte("{\"settingsVersion\":99999}")
	if err = os.WriteFile(mirror, future, 0600); err != nil {
		t.Fatal(err)
	}
	name, err := windows.UTF16PtrFromString(mirror)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	next := NewSettingsStore(dir)
	got, err := next.Read()
	windows.CloseHandle(h)
	if err != nil || !settingsEqual(got, original) {
		t.Fatal("healthy primary blocked by backup", err)
	}
	got.AdBlockEnabled = !got.AdBlockEnabled
	if err = next.save(got); !errors.Is(err, errNewerProfile) {
		t.Fatal("unread mirror not rechecked", err)
	}
	if b, err := os.ReadFile(mirror); err != nil || !bytes.Equal(b, future) {
		t.Fatal("newer backup replaced", err)
	}
}
