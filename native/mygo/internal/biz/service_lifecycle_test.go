package biz

import (
	"context"
	"errors"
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
