package biz

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type trackingDarwinPlatform struct {
	PlatformAdapter
	enableCalls  atomic.Int32
	resumeCalls  atomic.Int32
	rebindCalls  atomic.Int32
	refreshCalls atomic.Int32
	restoreCalls atomic.Int32
	sysProxyURLs atomic.Int32
	failEnable   atomic.Bool
	failRestore  atomic.Bool
}

func (p *trackingDarwinPlatform) PlatformName() string { return "darwin" }
func (p *trackingDarwinPlatform) ResolvePhysicalUplink(context.Context) (string, error) {
	return "en0", nil
}
func (p *trackingDarwinPlatform) SystemProxyURL(context.Context) (string, error) {
	p.sysProxyURLs.Add(1)
	return "", errors.New("系统代理未开启")
}
func (p *trackingDarwinPlatform) EnableSystemProxy(_ context.Context, recordPath string, _ int) error {
	p.enableCalls.Add(1)
	if p.failEnable.Load() {
		if err := os.WriteFile(recordPath, []byte("partial"), 0600); err != nil {
			return err
		}
		return errors.New("模拟写入一部分后失败")
	}
	return os.WriteFile(recordPath, []byte("owned"), 0600)
}
func (p *trackingDarwinPlatform) resumeSystemProxy(_ context.Context, recordPath string, _ int) error {
	p.resumeCalls.Add(1)
	return os.WriteFile(recordPath, []byte("owned"), 0600)
}
func (p *trackingDarwinPlatform) RebindSystemProxy(context.Context, string, int) error {
	p.rebindCalls.Add(1)
	return nil
}
func (p *trackingDarwinPlatform) verifyOwnedProxy(context.Context, string, int) error {
	p.refreshCalls.Add(1)
	return nil
}
func (p *trackingDarwinPlatform) RestoreSystemProxy(_ context.Context, recordPath string) error {
	p.restoreCalls.Add(1)
	if p.failRestore.Load() {
		return errors.New("模拟系统代理恢复失败")
	}
	_ = os.Remove(recordPath)
	return nil
}

func TestSystemProxyEnabledToggleAndDarwinTUNOnlyAvoidsRedundantCalls(t *testing.T) {
	plat := &trackingDarwinPlatform{PlatformAdapter: testPlatform()}
	var tunOps []string
	var tunMu sync.Mutex
	var ctrlCalls atomic.Int32

	ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctrlCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/cache/dns/flush":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && r.URL.Path == "/connections":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/proxies":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Groups": map[string]any{
					SelectorName: map[string]any{"type": "Selector", "now": "JP-01", "all": []string{"JP-01"}},
				},
				"Delays": map[string]int{"JP-01": 25},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/connections/summary":
			_ = json.NewEncoder(w).Encode(map[string]any{"uploadTotal": 0, "downloadTotal": 0})
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer ctrl.Close()

	svc, err := NewService(Options{
		Platform:     plat,
		ResourcesDir: t.TempDir(),
		DataDir:      t.TempDir(),
		AppVersion:   "2.1.5",
		TunnelCall: func(_ context.Context, op string, _ TunnelTarget) error {
			tunMu.Lock()
			tunOps = append(tunOps, op)
			tunMu.Unlock()
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	// Reset NewService crash-recovery restore call counter.
	plat.restoreCalls.Store(0)

	// Configure macOS TUN-only mode: TUNEnabled=true, SystemProxyEnabled=false.
	snap := callSnapshot(t, svc, "saveSettings", `[{"subscriptionUrl":"https://sub.example.com/sub","tunEnabled":true,"systemProxyEnabled":false},"advanced-save"]`)
	if !snap.Features.TUNEnabled || snap.Features.SystemProxyEnabled || !snap.Features.AdBlockEnabled {
		t.Fatalf("unexpected saved features: %+v", snap.Features)
	}
	if !snap.Features.DNSEnhanced || !snap.Features.SnifferEnabled || !snap.Features.StrictRouteEnabled {
		t.Fatalf("fixed-on flags must stay true: %+v", snap.Features)
	}

	tunMu.Lock()
	authorized := slices.Contains(tunOps, "authorize") || slices.Contains(tunOps, "start")
	tunMu.Unlock()
	if authorized {
		t.Fatal("saving disconnected TUN preferences prompted for authorization")
	}

	// Simulate running TUN-only session without system proxy.
	svc.mihomo.mu.Lock()
	svc.mihomo.cmd = &exec.Cmd{}
	svc.mihomo.ports = RuntimePorts{
		ControllerPort: ctrl.Listener.Addr().(*net.TCPAddr).Port,
		MixedPort:      18990,
		DNSPort:        11053,
	}
	svc.mihomo.loadedSubURL = "https://sub.example.com/sub"
	svc.mihomo.mu.Unlock()
	svc.stateMu.Lock()
	svc.status = "running"
	svc.tunnelActive = true
	svc.systemProxyActive = false
	svc.stateMu.Unlock()

	// rebindProxy, verifyOwnedProxy, wake health check, and repair must NOT touch SystemConfiguration.
	if err := svc.rebindProxy(context.Background()); err != nil {
		t.Fatalf("rebindProxy failed: %v", err)
	}
	if err := svc.verifyOwnedProxy(context.Background()); err != nil {
		t.Fatalf("verifyOwnedProxy failed: %v", err)
	}
	svc.checkNetworkHealth(context.Background(), true)
	// The simulated session has no signed core. Repair must detect this without touching system proxies.
	if _, err := svc.repair(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "内核") {
		t.Fatalf("repair did not detect missing core: %v", err)
	}
	if plat.enableCalls.Load() != 0 || plat.resumeCalls.Load() != 0 || plat.rebindCalls.Load() != 0 || plat.refreshCalls.Load() != 0 || plat.restoreCalls.Load() != 0 {
		t.Fatalf("macOS TUN-only touched system proxy: enable=%d resume=%d rebind=%d refresh=%d restore=%d",
			plat.enableCalls.Load(), plat.resumeCalls.Load(), plat.rebindCalls.Load(), plat.refreshCalls.Load(), plat.restoreCalls.Load())
	}

	// Live toggle SystemProxyEnabled: false -> true calls EnableSystemProxy; true -> false calls RestoreSystemProxy.
	snap = callSnapshot(t, svc, "saveSettings", `[{"systemProxyEnabled":true},"advanced-save"]`)
	if !snap.Features.SystemProxyEnabled || plat.enableCalls.Load() != 1 {
		t.Fatalf("live enable system proxy failed: enabled=%v calls=%d", snap.Features.SystemProxyEnabled, plat.enableCalls.Load())
	}
	if err := svc.rebindProxy(context.Background()); err != nil || plat.rebindCalls.Load() != 1 {
		t.Fatalf("rebindProxy with SystemProxyEnabled=true failed: err=%v calls=%d", err, plat.rebindCalls.Load())
	}
	if err := svc.verifyOwnedProxy(context.Background()); err != nil || plat.refreshCalls.Load() != 1 {
		t.Fatalf("verifyOwnedProxy with SystemProxyEnabled=true failed: err=%v calls=%d", err, plat.refreshCalls.Load())
	}

	snap = callSnapshot(t, svc, "saveSettings", `[{"systemProxyEnabled":false},"advanced-save"]`)
	if snap.Features.SystemProxyEnabled || plat.restoreCalls.Load() != 1 {
		t.Fatalf("live disable system proxy failed: enabled=%v restoreCalls=%d", snap.Features.SystemProxyEnabled, plat.restoreCalls.Load())
	}

	// Failed enable must leave SystemProxyEnabled=false intact.
	plat.failEnable.Store(true)
	if _, err := svc.Dispatch(context.Background(), "saveSettings", []byte(`[{"systemProxyEnabled":true},"advanced-save"]`)); err == nil {
		t.Fatal("expected failed EnableSystemProxy to reject saveSettings")
	}
	if svc.hasProxyOwnershipRecord() {
		t.Fatal("partial takeover not rolled back")
	}
	plat.failEnable.Store(false)
	if st, _ := svc.CurrentSettings(); st.SystemProxyEnabled {
		t.Fatal("failed EnableSystemProxy mutated persisted SystemProxyEnabled")
	}

	// Stop in TUN-only mode stops TUN and skips redundant RestoreSystemProxy.
	beforeStopRestore := plat.restoreCalls.Load()
	svc.mihomo.mu.Lock()
	svc.mihomo.cmd = nil
	svc.mihomo.ports = RuntimePorts{}
	svc.mihomo.mu.Unlock()
	svc.lifecycleMu.Lock()
	err = svc.stopLocked(context.Background())
	svc.lifecycleMu.Unlock()
	if err != nil {
		t.Fatalf("stopLocked in TUN-only mode failed: %v", err)
	}
	if plat.restoreCalls.Load() != beforeStopRestore {
		t.Fatalf("stopLocked in TUN-only mode made redundant RestoreSystemProxy call: %d -> %d", beforeStopRestore, plat.restoreCalls.Load())
	}
	tunMu.Lock()
	stoppedTUN := slices.Contains(tunOps, "stop")
	tunMu.Unlock()
	if !stoppedTUN {
		t.Fatalf("stopLocked did not stop TUN: ops=%v", tunOps)
	}
}

func TestTUNOnlySubscriptionFallbackPrefersLocalMihomoProxy(t *testing.T) {
	origLookup := subscriptionLookupNetIP
	t.Cleanup(func() { subscriptionLookupNetIP = origLookup })
	subscriptionLookupNetIP = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("198.18.0.8")}, nil
	}

	var localProxyHits atomic.Int32
	localProxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		localProxyHits.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer localProxy.Close()

	plat := &trackingDarwinPlatform{PlatformAdapter: testPlatform()}
	svc, err := NewService(Options{
		Platform:     plat,
		ResourcesDir: t.TempDir(),
		DataDir:      t.TempDir(),
		AppVersion:   "2.1.5",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	svc.mihomo.mu.Lock()
	svc.mihomo.cmd = &exec.Cmd{}
	svc.mihomo.ports = RuntimePorts{
		ControllerPort: 19999,
		MixedPort:      localProxy.Listener.Addr().(*net.TCPAddr).Port,
		DNSPort:        11053,
	}
	svc.mihomo.mu.Unlock()
	svc.stateMu.Lock()
	svc.status = "running"
	svc.stateMu.Unlock()
	t.Cleanup(func() {
		svc.mihomo.mu.Lock()
		svc.mihomo.cmd = nil
		svc.mihomo.ports = RuntimePorts{}
		svc.mihomo.mu.Unlock()
	})

	svc.lifecycleMu.Lock()
	_, _ = svc.fetchSubscriptionLocked(context.Background(), "https://sub.example.com/list", false)
	svc.lifecycleMu.Unlock()

	if localProxyHits.Load() == 0 {
		t.Fatal("TUN-only subscription fetch did not fall back to local running Mihomo proxy")
	}
	if plat.sysProxyURLs.Load() != 0 {
		t.Fatalf("running session unnecessarily queried OS SystemProxyURL (%d times)", plat.sysProxyURLs.Load())
	}
}

type darwinTestPlatform struct{ PlatformAdapter }

func (darwinTestPlatform) PlatformName() string { return "darwin" }

type windowsTestPlatform struct{ PlatformAdapter }

func (windowsTestPlatform) PlatformName() string { return "win32" }

func TestTunnelMonitorUsesAdapterPlatform(t *testing.T) {
	for _, platform := range []PlatformAdapter{darwinTestPlatform{testPlatform()}, windowsTestPlatform{testPlatform()}} {
		t.Run(platform.PlatformName(), func(t *testing.T) {
			s := &Service{platform: platform, tunnelActive: true, status: "running"}
			s.refreshTunnelMonitor()
			watching := s.tunWatchStop != nil
			s.sleeping = true
			s.refreshTunnelMonitor()
			if watching != (platform.PlatformName() == "darwin") || s.tunWatchStop != nil {
				t.Fatalf("unexpected tunnel monitor: active=%t sleeping=%t", watching, s.tunWatchStop != nil)
			}
		})
	}
}

func TestMacTUNMonitorIndependentOfSnapshotAndCancelable(t *testing.T) {
	var tunStatusCalls atomic.Int32
	ctrl := newMockController(t, nil)
	svc, err := NewService(Options{
		Platform:     darwinTestPlatform{testPlatform()},
		ResourcesDir: t.TempDir(),
		DataDir:      t.TempDir(),
		AppVersion:   "2.1.1",
		TunnelCall: func(ctx context.Context, op string, target TunnelTarget) error {
			if op == "status" {
				tunStatusCalls.Add(1)
				if ctx.Err() != nil {
					return ctx.Err()
				}
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	attachMockRunningCore(t, svc, ctrl, "https://sub.invalid")
	svc.stateMu.Lock()
	svc.tunnelActive = true
	svc.stateMu.Unlock()

	// 1. Holding lifecycleMu must not block getSnapshot (TryLock skips health check).
	svc.lifecycleMu.Lock()
	snapDone := make(chan error, 1)
	go func() {
		_, err := svc.Execute(context.Background(), "getSnapshot", nil)
		snapDone <- err
	}()
	select {
	case err := <-snapDone:
		if err != nil {
			svc.lifecycleMu.Unlock()
			t.Fatalf("getSnapshot failed while lifecycleMu held: %v", err)
		}
	case <-time.After(time.Second):
		svc.lifecycleMu.Unlock()
		t.Fatal("getSnapshot blocked waiting for lifecycleMu")
	}
	svc.lifecycleMu.Unlock()
	if tunStatusCalls.Load() != 0 {
		t.Fatalf("TunnelCall ran despite lifecycleMu held: %d", tunStatusCalls.Load())
	}

	// 2. Only the tunnel monitor can initiate a health check.
	callSnapshot(t, svc, "getSnapshot", "[]")
	callSnapshot(t, svc, "getSnapshot", "[]")
	callSnapshot(t, svc, "getSnapshot", "[]")
	if tunStatusCalls.Load() != 0 {
		t.Fatal("snapshot initiated a background check")
	}
	svc.tryCheckTunnelHealth(t.Context())
	if tunStatusCalls.Load() != 1 {
		t.Fatalf("expected 1 independent tunnel status check, got %d", tunStatusCalls.Load())
	}

	// 3. Canceled checkNetworkHealthLocked must not record LastError or stop core.
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	svc.lifecycleMu.Lock()
	_ = svc.checkNetworkHealthLocked(cctx, false)
	svc.lifecycleMu.Unlock()
	svc.stateMu.Lock()
	lastErr := svc.lastError
	svc.stateMu.Unlock()
	if lastErr != "" || !svc.isRunning() {
		t.Fatalf("canceled health check wrote LastError=%q or stopped core running=%v", lastErr, svc.isRunning())
	}
}
