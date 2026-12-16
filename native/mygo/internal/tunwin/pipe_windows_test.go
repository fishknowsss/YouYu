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

func TestTunnelPipeBoundary(t *testing.T) {
	if id := testPipeID; id != "" {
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
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		var frame [12]byte
		if err = pipeIO(ctx, pipe, receive, frame[:]); err != nil {
			t.Fatal(err)
		}
		expected, _ := encodeTarget(biz.TunnelTarget{ProcessID: parent, MixedPort: 40019, DNSPort: 42019})
		if frame != expected {
			t.Fatal("unexpected data in request")
		}
		if err = pipeIO(ctx, pipe, send, []byte{1}); err != nil {
			t.Fatal(err)
		}
		err = pipeIO(ctx, pipe, receive, frame[:1])
		if !errors.Is(err, windows.ERROR_BROKEN_PIPE) {
			t.Fatal("did not see pipe closure", err)
		}
		return
	}
	if unsafe.Sizeof(shellExecuteInfo{}) != 112 {
		t.Fatal("incorrect x64 shell structure")
	}
	launch := func(ctx context.Context, id string) (windows.Handle, error) {
		// Exercise the direct path without requesting or changing privileges.
		return launchForToken(ctx, id, true)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	lost := make(chan struct{}, 1)
	c := Controller{OnUnexpectedExit: func() { lost <- struct{}{} }}
	defer c.Call(ctx, "stop", biz.TunnelTarget{})
	target := biz.TunnelTarget{ProcessID: uint32(os.Getpid()), MixedPort: 40019, DNSPort: 42019}
	if err := c.Call(ctx, "authorize", target); err != nil || c.process != 0 || c.pipe != 0 {
		t.Fatal("preflight must accept the current token without starting a session", err)
	}
	if err := c.start(ctx, target, launch); err != nil {
		t.Fatal(err)
	}
	if err := c.Call(ctx, "status", target); err != nil {
		t.Fatal(err)
	}
	another := target
	another.MixedPort++
	if err := c.Call(ctx, "status", another); err == nil {
		t.Fatal("stale peer accepted")
	}
	var helper windows.Handle
	self := windows.CurrentProcess()
	if err := windows.DuplicateHandle(self, c.process, self, &helper, windows.PROCESS_QUERY_LIMITED_INFORMATION, false, 0); err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(helper)
	if err := c.Call(ctx, "stop", biz.TunnelTarget{}); err != nil {
		t.Fatal(err)
	}
	var code uint32
	if err := windows.GetExitCodeProcess(helper, &code); err != nil || code != 0 {
		t.Fatal("helper did not exit cleanly", code, err)
	}
	select {
	case <-lost:
		t.Fatal("normal stop reported as a crash")
	default:
	}
	if err := c.Call(ctx, "status", target); err == nil || c.process != 0 || c.pipe != 0 {
		t.Fatal("handle leak after stop")
	}
	if err := c.start(ctx, target, launch); err != nil {
		t.Fatal(err)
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
