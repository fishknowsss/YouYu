// Package tunwin implements an app-lifecycle reusable Windows TUN broker.
// One authenticated elevated helper serves framed start/stop commands for the
// parent YouYu.exe process and exits immediately on pipe EOF or parent exit.
package tunwin

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func pipePath(id string) (*uint16, error) {
	if len(id) != 48 {
		return nil, errPeer
	}
	if _, err := hex.DecodeString(id); err != nil {
		return nil, errPeer
	}
	return windows.UTF16PtrFromString(`\\.\pipe\YouYu.Tunnel.` + id)
}

func createPipe() (windows.Handle, string, error) {
	var random [24]byte
	if _, err := rand.Read(random[:]); err != nil {
		return 0, "", err
	}
	id := hex.EncodeToString(random[:])
	path, err := pipePath(id)
	if err != nil {
		return 0, "", err
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return 0, "", err
	}
	// A single local instance for this account. Both ends independently
	// validate the connected process handle and interactive session.
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return 0, "", err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	pipe, err := windows.CreateNamedPipe(path,
		windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
		windows.PIPE_TYPE_BYTE|windows.PIPE_WAIT|windows.PIPE_REJECT_REMOTE_CLIENTS,
		1, 64, 64, 1000, &sa)
	if err != nil {
		return 0, "", err
	}
	return pipe, id, nil
}

func openPipe(id string) (windows.Handle, error) {
	path, err := pipePath(id)
	if err != nil {
		return 0, err
	}
	return windows.CreateFile(path, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING,
		windows.FILE_FLAG_OVERLAPPED|windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IDENTIFICATION, 0)
}

type pipeOp int

const (
	connect pipeOp = iota
	send
	receive
)

// The buffer and OVERLAPPED must stay alive until the operation completes,
// including on timeout. Do not let an absent peer hold the desktop lock.
func pipeIO(ctx context.Context, h windows.Handle, op pipeOp, buffer []byte) error {
	if op == connect {
		return pipeIOOnce(ctx, h, connect, nil)
	}
	for len(buffer) > 0 {
		n, err := pipeIOTransfer(ctx, h, op, buffer)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrUnexpectedEOF
		}
		buffer = buffer[n:]
	}
	return nil
}

func pipeIOOnce(ctx context.Context, h windows.Handle, op pipeOp, buffer []byte) error {
	_, err := pipeIOTransfer(ctx, h, op, buffer)
	return err
}

func pipeIOTransfer(ctx context.Context, h windows.Handle, op pipeOp, buffer []byte) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(event)
	ov := &windows.Overlapped{HEvent: event}
	defer runtime.KeepAlive(buffer)
	var n uint32
	switch op {
	case connect:
		err = windows.ConnectNamedPipe(h, ov)
		if errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
			return 0, nil
		}
	case send:
		err = windows.WriteFile(h, buffer, &n, ov)
	case receive:
		err = windows.ReadFile(h, buffer, &n, ov)
	default:
		return 0, errors.New("TUN 会话操作无效")
	}
	if errors.Is(err, windows.ERROR_IO_PENDING) {
		// Wake on cancellation without a polling timer while the user is connected.
		finished := make(chan struct{})
		stop := context.AfterFunc(ctx, func() { _ = windows.CancelIoEx(h, ov); close(finished) })
		err = windows.GetOverlappedResult(h, ov, &n, true)
		if !stop() {
			<-finished
		}
		if ctx.Err() != nil {
			return 0, ctx.Err()
		}
	}
	if err != nil {
		return 0, err
	}
	return int(n), nil
}

func alive(h windows.Handle) bool {
	if h == 0 || h == windows.InvalidHandle {
		return false
	}
	status, err := windows.WaitForSingleObject(h, 0)
	return err == nil && status == uint32(windows.WAIT_TIMEOUT)
}

func peerProcess(id uint32, expected string) (windows.Handle, error) {
	if id == 0 || expected == "" {
		return 0, errPeer
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, id)
	if err != nil {
		return 0, errPeer
	}
	if !alive(h) || !sameLogin(h, id) || !sameExecutable(h, expected) {
		windows.CloseHandle(h)
		return 0, errPeer
	}
	return h, nil
}

func sameLogin(peer windows.Handle, pid uint32) bool {
	var ours, theirs uint32
	if windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &ours) != nil ||
		windows.ProcessIdToSessionId(pid, &theirs) != nil || ours != theirs {
		return false
	}
	var token windows.Token
	if windows.OpenProcessToken(peer, windows.TOKEN_QUERY, &token) != nil {
		return false
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	me, myErr := windows.GetCurrentProcessToken().GetTokenUser()
	return err == nil && myErr == nil && me.User.Sid.Equals(user.User.Sid)
}

const (
	handshakeTimeout = 15 * time.Second
	stopTimeout      = 5 * time.Second
)
