package biz

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestMacTunnelMonitorRestoresWithoutWindow(t *testing.T) {
	t.Parallel()
	var statuses, starts atomic.Int32
	restored := make(chan struct{})
	s, err := NewService(Options{
		DataDir: t.TempDir(), ResourcesDir: t.TempDir(), Platform: darwinTestPlatform{testPlatform()},
		TunnelCall: func(_ context.Context, op string, _ TunnelTarget) error {
			switch op {
			case "status":
				switch statuses.Add(1) {
				case 1:
					return errors.New("lost helper")
				case 2:
					close(restored)
				}
			case "start":
				starts.Add(1)
			case "stop":
			default:
				t.Error("unexpected interactive request", op)
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	attachMockRunningCore(t, s, newMockController(t, nil), "https://local.invalid")
	s.lifecycleMu.Lock()
	err = s.changeTunnel(t.Context(), true)
	s.lifecycleMu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-restored:
	case <-time.After(tunnelHealthCheckInterval + 3*time.Second):
		t.Fatal("hidden app did not detect, recover and verify tunnel")
	}
	s.prepareSleep(t.Context())
	if s.tunWatchStop != nil || !s.isRunning() || starts.Load() != 2 {
		t.Fatal("monitor not suspended or recovery disturbed core", starts.Load())
	}
	s.checkNetworkHealth(t.Context(), true)
	if s.tunWatchStop == nil || statuses.Load() != 3 {
		t.Fatal("wake did not restore monitoring", statuses.Load())
	}
	s.lifecycleMu.Lock()
	err = s.changeTunnel(t.Context(), false)
	s.lifecycleMu.Unlock()
	if err != nil || s.tunWatchStop != nil {
		t.Fatal("monitor survived TUN disable", err)
	}
}

func TestLiveUpdateCanceledDuringOwnershipCheckPreservesWatch(t *testing.T) {
	t.Parallel()
	s, _ := localDelivery(t)
	gate := &updateGate{restartNetwork: &restartNetwork{repairTestNetwork: &repairTestNetwork{privateNetwork: testPlatform()}, fingerprint: "local"}, checking: make(chan struct{}), proceed: make(chan struct{})}
	s.platform, s.opts.Platform = gate, gate
	callSnapshot(t, s, "start", "[]")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.prepareUpdate(ctx, "2.5.0") }()
	select {
	case <-gate.checking:
	case <-time.After(3 * time.Second):
		t.Fatal("missing ownership check")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) || !s.isRunning() {
		t.Fatal("update interrupted live connection", err)
	}
	s.opsMu.Lock()
	watching := s.watchStop != nil
	s.opsMu.Unlock()
	if !watching {
		t.Fatal("canceled update detached network observer")
	}
}

func TestLiveResumeRetriesOnSameNetwork(t *testing.T) {
	s, f := localDelivery(t)
	network := s.platform.(*privateNetwork)
	callSnapshot(t, s, "start", "[]")
	port := s.MixedPort()
	emit := s.networkEvents(t.Context())
	const route = `{"uplink":"Wi-Fi","route":"same"}`
	emit(route)
	for _, newer := range []bool{false, true} {
		callSnapshot(t, s, "prepareSleep", "[]")
		network.failRebind.Store(true)
		callSnapshot(t, s, "resumeNetwork", "[]")
		if network.failRebind.Load() || callSnapshot(t, s, "getSnapshot", "[]").Diagnostics.LastError == "" {
			t.Fatal("missing transient wake failure")
		}
		want := ""
		if newer {
			want = "订阅更新失败"
			s.recordError(errors.New(want))
		}
		emit(route)
		if network.rebound.Swap(0) != int32(port) || network.claims.Load() != 1 {
			t.Error("same route after failed wake skipped recovery or reclaimed the proxy")
		}
		if got := callSnapshot(t, s, "getSnapshot", "[]").Diagnostics.LastError; got != want {
			t.Errorf("unexpected diagnostic after recovery: got %q, want %q", got, want)
		}
		emit(route)
		if network.rebound.Load() != 0 {
			t.Error("repeated successful recovery")
		}
		f.forward(t, s)
	}
}

func TestLiveUnexpectedExitAllowsRetry(t *testing.T) {
	t.Parallel()
	s, _ := localDelivery(t)
	callSnapshot(t, s, "start", "[]")
	s.mihomo.mu.Lock()
	err := s.mihomo.cmd.Process.Kill()
	s.mihomo.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.After(5 * time.Second)
	for {
		s.stateMu.Lock()
		stopped := s.status == "stopped" && !s.systemProxyActive && !s.recoveryNeeded
		s.stateMu.Unlock()
		if stopped {
			break
		}
		select {
		case <-s.DesktopChanges():
		case <-deadline:
			t.Fatal("failed to release owned proxy after crash")
		}
	}
	if snap := callSnapshot(t, s, "start", "[]"); snap.Status != "running" || s.MixedPort() == 0 {
		t.Fatal("could not restart", snap.Status)
	}
}

type blockingRebindPlatform struct {
	PlatformAdapter
	rebindEntered  chan struct{}
	rebindCanceled chan struct{}
	watchEntered   chan struct{}
	watchCanceled  chan struct{}
}

func (p *blockingRebindPlatform) RebindSystemProxy(ctx context.Context, _ string, _ int) error {
	select {
	case p.rebindEntered <- struct{}{}:
	default:
	}
	<-ctx.Done()
	select {
	case p.rebindCanceled <- struct{}{}:
	default:
	}
	return ctx.Err()
}

func (p *blockingRebindPlatform) WatchNetwork(ctx context.Context, _ string, _ func(string)) error {
	select {
	case p.watchEntered <- struct{}{}:
	default:
	}
	<-ctx.Done()
	select {
	case p.watchCanceled <- struct{}{}:
	default:
	}
	return ctx.Err()
}

func TestCancelAllOpsInterruptsWatchStopAndRebindLocked(t *testing.T) {
	plat := &blockingRebindPlatform{
		PlatformAdapter: testPlatform(),
		rebindEntered:   make(chan struct{}, 1),
		rebindCanceled:  make(chan struct{}, 1),
		watchEntered:    make(chan struct{}, 1),
		watchCanceled:   make(chan struct{}, 1),
	}
	svc, err := NewService(Options{
		Platform:     plat,
		ResourcesDir: t.TempDir(),
		DataDir:      t.TempDir(),
		AppVersion:   "2.1.1",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	ctrl := newMockController(t, nil)
	attachMockRunningCore(t, svc, ctrl, "https://sub.invalid")

	svc.startNetworkWatch()
	select {
	case <-plat.watchEntered:
	case <-time.After(time.Second):
		t.Fatal("network watch did not start")
	}

	rebindDone := make(chan error, 1)
	go func() {
		svc.lifecycleMu.Lock()
		err := svc.rebindLocked(context.Background())
		svc.lifecycleMu.Unlock()
		rebindDone <- err
	}()
	select {
	case <-plat.rebindEntered:
	case <-time.After(time.Second):
		t.Fatal("rebindLocked did not enter RebindSystemProxy")
	}

	svc.cancelAllOps()

	for name, ch := range map[string]chan struct{}{"watch": plat.watchCanceled, "rebind": plat.rebindCanceled} {
		select {
		case <-ch:
		case <-time.After(time.Second):
			t.Fatalf("cancelAllOps did not interrupt %s", name)
		}
	}
	if err := <-rebindDone; !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled from rebindLocked, got %v", err)
	}
	svc.stateMu.Lock()
	lastErr := svc.lastError
	svc.stateMu.Unlock()
	if lastErr != "" {
		t.Fatalf("canceled rebindLocked recorded LastError: %q", lastErr)
	}
}

func TestStopLockedCancelsInFlightSampleAndTryCheckTunnelHealthIsCancelable(t *testing.T) {
	// 1. stopLocked cancels an in-flight TrafficTracker sample before running bounded Flush.
	entered := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)
	var blockFirst atomic.Bool
	ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if blockFirst.CompareAndSwap(false, true) {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-r.Context().Done()
			select {
			case canceled <- struct{}{}:
			default:
			}
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{}`)
	}))
	defer ctrl.Close()

	svc, err := NewService(Options{
		Platform:     testPlatform(),
		ResourcesDir: t.TempDir(),
		DataDir:      t.TempDir(),
		AppVersion:   "2.1.1",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	attachMockRunningCore(t, svc, ctrl, "https://sub.invalid")

	svc.tracker.Start()
	select {
	case svc.mihomo.routeHint <- struct{}{}:
	default:
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("background tracker sample did not start")
	}
	stopDone := make(chan error, 1)
	go func() {
		svc.lifecycleMu.Lock()
		err := svc.stopLocked(context.Background())
		svc.lifecycleMu.Unlock()
		stopDone <- err
	}()
	select {
	case <-canceled:
	case <-time.After(time.Second):
		t.Fatal("stopLocked did not cancel in-flight tracker sample before Flush")
	}
	select {
	case <-stopDone:
	case <-time.After(3 * time.Second):
		t.Fatal("stopLocked stalled waiting for tracker Flush")
	}

	// 2. tryCheckTunnelHealth wraps withOperation so cancelAllOps interrupts a blocked TunnelCall.
	tunEntered := make(chan struct{}, 1)
	tunCanceled := make(chan struct{}, 1)
	svc2, err := NewService(Options{
		Platform:     darwinTestPlatform{testPlatform()},
		ResourcesDir: t.TempDir(),
		DataDir:      t.TempDir(),
		AppVersion:   "2.1.1",
		TunnelCall: func(ctx context.Context, op string, _ TunnelTarget) error {
			if op == "status" {
				select {
				case tunEntered <- struct{}{}:
				default:
				}
				<-ctx.Done()
				select {
				case tunCanceled <- struct{}{}:
				default:
				}
				return ctx.Err()
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc2.Close() })
	attachMockRunningCore(t, svc2, ctrl, "https://sub.invalid")
	svc2.stateMu.Lock()
	svc2.tunnelActive = true
	svc2.stateMu.Unlock()

	checkDone := make(chan struct{})
	go func() {
		defer close(checkDone)
		svc2.tryCheckTunnelHealth(context.Background())
	}()
	select {
	case <-tunEntered:
	case <-time.After(time.Second):
		t.Fatal("tryCheckTunnelHealth did not call TunnelCall(status)")
	}
	svc2.cancelAllOps()
	select {
	case <-tunCanceled:
	case <-time.After(time.Second):
		t.Fatal("cancelAllOps did not interrupt tryCheckTunnelHealth")
	}
	<-checkDone
}

func TestLiveDNSAndServiceHandoff(t *testing.T) {
	s, f := localDelivery(t)
	p := s.platform.(*privateNetwork)
	callSnapshot(t, s, "start", "[]")
	port := s.MixedPort()
	emit := s.networkEvents(t.Context())
	emit(`{"services":["wifi"],"uplink":"en0","route":"a","dns":"old"}`)
	emit(`{"services":["wifi"],"uplink":"en0","route":"a","dns":"new"}`)
	if p.rebound.Load() != 0 {
		t.Fatal("DNS-only update reclaimed proxy")
	}
	emit(`{"services":["work"],"uplink":"en0","route":"a","dns":"work"}`)
	if p.rebound.Swap(0) != int32(port) {
		t.Fatal("service handoff mistaken for DNS-only change")
	}
	emit(`{"services":["work"],"uplink":"en0","route":"b","dns":"work"}`)
	if p.rebound.Load() != int32(port) || p.claims.Load() != 1 || s.MixedPort() != port {
		t.Fatal("lost address change or restarted proxy")
	}
	f.forward(t, s)
}
