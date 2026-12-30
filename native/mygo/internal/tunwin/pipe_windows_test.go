package tunwin

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"golang.org/x/sys/windows"
)

var testPipeID string

func TestMain(m *testing.M) {
	// The same-token launch starts this test executable with the production
	// helper arguments. Only run the pipe fixture in the child.
	if len(os.Args) == 3 && os.Args[1] == Argument {
		testPipeID = os.Args[2]
		os.Args = []string{os.Args[0], "-test.run=^TestTunnelPipeBoundary$"}
	}
	os.Exit(m.Run())
}

func runPipeHelperFixture(t *testing.T, id string) {
	// No UAC, device, routing change or privileged command in this fixture.
	pipe, err := openPipe(id)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(pipe)
	var parent uint32
	if err = windows.GetNamedPipeServerProcessId(pipe, &parent); err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = peerProcess(parent, filepath.Join(filepath.Dir(exe), "other.exe")); !errors.Is(err, errPeer) {
		t.Fatal("accepted other executable")
	}
	peer, err := peerProcess(parent, exe)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(peer)
	if !isChild(uint32(os.Getpid()), parent) {
		t.Fatal("missing parent relationship")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	var opBuf [1]byte
	for {
		err = pipeIO(ctx, pipe, receive, opBuf[:])
		if errors.Is(err, windows.ERROR_BROKEN_PIPE) {
			return
		}
		if err != nil {
			t.Fatal("unexpected pipe read error:", err)
		}
		switch opBuf[0] {
		case opStart:
			var payload [targetFrameSize]byte
			if err = pipeIO(ctx, pipe, receive, payload[:]); err != nil {
				t.Fatal(err)
			}
			target, err := decodeTarget(payload)
			if err != nil {
				t.Fatal("invalid start payload:", err)
			}
			if target.ProcessID != parent {
				t.Fatalf("unexpected target pid=%d want=%d", target.ProcessID, parent)
			}
			status := respOK
			switch target.MixedPort {
			case 49999:
				status = respErr
			case 49998:
				status = 0xff // unrecognized acknowledgement
			case 49997:
				status = respDiscoveryWarning
			}
			if err = pipeIO(ctx, pipe, send, []byte{status}); err != nil {
				t.Fatal(err)
			}
		case opStop:
			if err = pipeIO(ctx, pipe, send, []byte{respOK}); err != nil {
				t.Fatal(err)
			}
		default:
			t.Fatalf("unexpected opcode %d", opBuf[0])
		}
	}
}

func TestTunnelPipeBoundary(t *testing.T) {
	if id := testPipeID; id != "" {
		runPipeHelperFixture(t, id)
		return
	}
	if unsafe.Sizeof(shellExecuteInfo{}) != 112 {
		t.Fatal("incorrect x64 shell structure")
	}

	launches := 0
	launch := func(ctx context.Context, id string) (windows.Handle, error) {
		launches++
		// Exercise the direct path without requesting or changing privileges.
		return launchForToken(ctx, id, true)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	lost := make(chan struct{}, 2)
	c := Controller{OnUnexpectedExit: func() { lost <- struct{}{} }}
	defer c.Close()

	first := biz.TunnelTarget{ProcessID: uint32(os.Getpid()), MixedPort: 40019, DNSPort: 42019}
	second := biz.TunnelTarget{ProcessID: uint32(os.Getpid()), MixedPort: 40029, DNSPort: 42029}
	rejected := biz.TunnelTarget{ProcessID: uint32(os.Getpid()), MixedPort: 49999, DNSPort: 42039}

	if err := c.Call(ctx, "authorize", first); err != nil || c.process != 0 || c.pipe != 0 {
		t.Fatal("preflight must accept the current token without starting a session", err)
	}
	if err := c.Call(ctx, "resume", first); err == nil || c.process != 0 || c.pipe != 0 {
		t.Fatal("background resume without a verified helper must fail before launch", err)
	}
	if err := c.start(ctx, first, launch); err != nil {
		t.Fatal(err)
	}
	if launches != 1 {
		t.Fatalf("expected 1 launch, got %d", launches)
	}
	firstHelperPID, err := windows.GetProcessId(c.process)
	if err != nil || firstHelperPID == 0 {
		t.Fatal("missing helper pid", err)
	}
	if err := c.Call(ctx, "status", first); err != nil {
		t.Fatal(err)
	}
	another := first
	another.MixedPort++
	if err := c.Call(ctx, "status", another); err == nil {
		t.Fatal("stale peer accepted")
	}
	// Duplicate start while active must fail without spawning another helper.
	if err := c.start(ctx, second, launch); err == nil || launches != 1 {
		t.Fatalf("active double-start should fail without relaunch: err=%v launches=%d", err, launches)
	}

	var helper windows.Handle
	self := windows.CurrentProcess()
	if err := windows.DuplicateHandle(self, c.process, self, &helper, windows.PROCESS_QUERY_LIMITED_INFORMATION, false, 0); err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(helper)

	// Stop releases active TUN state but preserves the authenticated helper for zero-UAC reuse.
	if err := c.Call(ctx, "stop", biz.TunnelTarget{}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-lost:
		t.Fatal("normal stop reported as a crash")
	default:
	}
	if err := c.Call(ctx, "status", first); err == nil {
		t.Fatal("stopped session still reported active")
	}
	if c.process == 0 || c.pipe == 0 || !alive(c.process) {
		t.Fatal("reusable helper was closed on normal stop")
	}

	// A rejected opStart returns errNotReady while keeping the healthy idle helper reusable.
	if err := c.start(ctx, rejected, launch); !errors.Is(err, errNotReady) || launches != 1 {
		t.Fatalf("rejected start should not trigger relaunch: err=%v launches=%d", err, launches)
	}

	// Second start with new ports reuses the exact same helper process (zero extra UAC).
	if err := c.Call(ctx, "resume", second); err != nil {
		t.Fatal(err)
	}
	if launches != 1 {
		t.Fatalf("expected helper reuse with 1 launch, got %d", launches)
	}
	secondHelperPID, err := windows.GetProcessId(c.process)
	if err != nil || secondHelperPID != firstHelperPID {
		t.Fatalf("helper pid changed on reuse: got %d want %d", secondHelperPID, firstHelperPID)
	}
	if err := c.Call(ctx, "status", second); err != nil {
		t.Fatal(err)
	}

	// Close terminates the helper cleanly with exit code 0 and zero handle leaks.
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	var code uint32
	if err := windows.GetExitCodeProcess(helper, &code); err != nil || code != 0 {
		t.Fatal("helper did not exit cleanly on Close", code, err)
	}
	select {
	case <-lost:
		t.Fatal("normal Close reported as a crash")
	default:
	}
	if c.process != 0 || c.pipe != 0 || c.active {
		t.Fatal("handle leak after Close")
	}

	// Unexpected helper death while active triggers OnUnexpectedExit and allows rebuild.
	if err := c.start(ctx, first, launch); err != nil {
		t.Fatal(err)
	}
	if launches != 2 {
		t.Fatalf("expected 2nd launch after Close, got %d", launches)
	}
	if err := windows.TerminateProcess(c.process, 1); err != nil {
		t.Fatal(err)
	}
	select {
	case <-lost:
	case <-time.After(2 * time.Second):
		t.Fatal("missed helper death")
	}
	if err := c.Call(ctx, "stop", biz.TunnelTarget{}); err != nil {
		t.Fatal(err)
	}

	// Unexpected helper death while idle must NOT trigger OnUnexpectedExit, and next start rebuilds.
	if err := c.start(ctx, first, launch); err != nil {
		t.Fatal(err)
	}
	if launches != 3 {
		t.Fatalf("expected 3rd launch after crash recovery, got %d", launches)
	}
	if err := c.Call(ctx, "stop", biz.TunnelTarget{}); err != nil {
		t.Fatal(err)
	}
	if err := windows.TerminateProcess(c.process, 1); err != nil {
		t.Fatal(err)
	}
	_, _ = windows.WaitForSingleObject(c.process, 2000)
	time.Sleep(80 * time.Millisecond)
	select {
	case <-lost:
		t.Fatal("idle helper death reported as active crash")
	default:
	}
	if err := c.start(ctx, second, launch); err != nil {
		t.Fatal("failed to rebuild after idle helper death:", err)
	}
	if launches != 4 {
		t.Fatalf("expected 4th launch to rebuild dead idle helper, got %d", launches)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTunnelFirstStartRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	c := Controller{}
	defer c.Close()
	launches := 0
	launch := func(ctx context.Context, id string) (windows.Handle, error) {
		launches++
		return launchForToken(ctx, id, true)
	}
	target := biz.TunnelTarget{ProcessID: uint32(os.Getpid()), MixedPort: 49999, DNSPort: 42019}
	if err := c.start(ctx, target, launch); !errors.Is(err, errNotReady) || c.active || !alive(c.process) {
		t.Fatal("a refused first relay must leave an authenticated idle helper", err)
	}
	process := c.process
	if err := c.Call(ctx, "stop", biz.TunnelTarget{}); err != nil {
		t.Fatal(err)
	}
	target.MixedPort = 40019
	if err := c.start(ctx, target, launch); err != nil || c.process != process || !c.active || launches != 1 {
		t.Fatal("retry lost authorization", err, launches)
	}
	if err := c.Call(ctx, "stop", biz.TunnelTarget{}); err != nil {
		t.Fatal(err)
	}
	target.MixedPort = 49997
	if err := c.start(ctx, target, launch); !errors.Is(err, biz.ErrTunnelDiscovery) || c.Call(ctx, "status", target) != nil || c.process != process {
		t.Fatal("discovery warning must preserve the active tunnel", err)
	}
	if err := c.Call(ctx, "stop", biz.TunnelTarget{}); err != nil {
		t.Fatal(err)
	}
	target.MixedPort = 49998
	for _, want := range []int{1, 2} {
		if err := c.start(ctx, target, launch); !errors.Is(err, errNotReady) || c.active || c.pipe != 0 || c.process != 0 || launches != want {
			t.Fatal("uncertain reply left a session or restarted automatically", err, launches)
		}
		if err := c.Call(ctx, "resume", target); err == nil {
			t.Fatal("resumed an unverified session")
		}
	}
}

func TestTunnelRejectsOtherPipeClientAndCancellation(t *testing.T) {
	for _, id := range []string{"", "..", "bad", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA/"} {
		if _, err := pipePath(id); err == nil {
			t.Fatal("accepted invalid pipe path")
		}
	}
	pipe, _, err := createPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(pipe)
	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	if err = pipeIO(ctx, pipe, connect, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("connect did not cancel: %v", err)
	}
	c := Controller{}
	launch := func(context.Context, string) (windows.Handle, error) {
		t.Fatal("unexpected UAC request")
		return 0, nil
	}
	if err = c.start(ctx, biz.TunnelTarget{}, launch); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("ignored cancellation")
	}
	if err = c.Call(ctx, "authorize", biz.TunnelTarget{}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("ignored canceled authorization", err)
	}
	if err = c.start(context.Background(), biz.TunnelTarget{}, launch); !errors.Is(err, errPeer) {
		t.Fatal("invalid request accepted")
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		if err = Serve("invalid", ""); !errors.Is(err, errDenied) {
			t.Fatal("unprivileged invocation accepted")
		}
	}

	// A different process handle cannot complete the rendezvous, even if it
	// can guess the ephemeral pipe name and open it under this same account.
	ctx, cancel = context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var client windows.Handle
	defer func() {
		if client != 0 {
			windows.CloseHandle(client)
		}
	}()
	wrongPeer := func(ctx context.Context, id string) (windows.Handle, error) {
		client, err = openPipe(id)
		if err != nil {
			return 0, err
		}
		return windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(os.Getppid()))
	}
	target := biz.TunnelTarget{ProcessID: uint32(os.Getpid()), MixedPort: 40019, DNSPort: 42019}
	if err = c.start(ctx, target, wrongPeer); !errors.Is(err, errPeer) {
		t.Fatal("accepted wrong process", err)
	}
}

func TestCloseLockedTimeoutConsistencyAndNoHandleLeak(t *testing.T) {
	// Simulate a lingering helper process (our own process handle duplicated with SYNCHRONIZE)
	// where TerminateProcess is denied (mimicking an elevated helper unwinding under UAC).
	var dup windows.Handle
	self := windows.CurrentProcess()
	if err := windows.DuplicateHandle(self, self, self, &dup, windows.SYNCHRONIZE, false, 0); err != nil {
		t.Fatal(err)
	}
	pipe, _, err := createPipe()
	if err != nil {
		_ = windows.CloseHandle(dup)
		t.Fatal(err)
	}
	terminateCalls := 0
	c := Controller{
		pipe:             pipe,
		process:          dup,
		active:           true,
		stopWaitOverride: 40 * time.Millisecond,
		terminateHook: func(windows.Handle) error {
			terminateCalls++
			return windows.ERROR_ACCESS_DENIED
		},
	}
	if err := c.Close(); err == nil {
		t.Fatal("expected timeout error while helper is still alive")
	}
	if c.pipe != 0 || c.active || c.process != dup || terminateCalls != 1 {
		t.Fatalf("unexpected state after timeout: pipe=%v active=%v process=%v calls=%d", c.pipe, c.active, c.process, terminateCalls)
	}
	// Starting again while pipe==0 && process!=0 must NOT launch a second helper or overwrite c.process.
	launched := false
	target := biz.TunnelTarget{ProcessID: uint32(os.Getpid()), MixedPort: 40019, DNSPort: 42019}
	if err := c.start(context.Background(), target, func(context.Context, string) (windows.Handle, error) {
		launched = true
		return 0, nil
	}); err == nil || launched {
		t.Fatalf("expected lingering helper to block new launch without leaking handle: err=%v launched=%v", err, launched)
	}
	// Once terminate succeeds (or the helper exits), Close reaps and clears c.process cleanly.
	_ = windows.CloseHandle(dup)
	c.process = 0
}
