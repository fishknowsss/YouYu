package tunwin

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"golang.org/x/sys/windows"
)

const Argument = "--youyu-tun-session"

var errNotReady = errors.New("TUN 未就绪，请检查系统权限")
var errDenied = errors.New("未获 TUN 授权，请重试")

type launchHelper func(context.Context, string) (windows.Handle, error)

// The renderer never receives the session id, handle, or the helper API.
type Controller struct {
	OnUnexpectedExit func()
	generation       uint64
	mu               sync.Mutex
	pipe, process    windows.Handle
	target           biz.TunnelTarget
}

func (c *Controller) Call(ctx context.Context, op string, target biz.TunnelTarget) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch op {
	case "stop":
		return c.stop()
	case "status":
		if c.pipe == 0 || target != c.target || !alive(c.process) {
			return errNotReady
		}
		return nil
	case "authorize":
		// Defer any UAC request until the local core is ready.
		return ctx.Err()
	case "start":
		if c.process != 0 {
			return errors.New("上次 TUN 会话尚未退出")
		}
		return c.start(ctx, target, launchSession)
	default:
		return errors.New("不支持的 TUN 操作")
	}
}

func encodeTarget(target biz.TunnelTarget) ([12]byte, error) {
	var frame [12]byte
	if target.ProcessID == 0 || target.MixedPort < 1024 || target.MixedPort > 65535 || target.DNSPort < 1024 || target.DNSPort > 65535 || target.MixedPort == target.DNSPort {
		return frame, errPeer
	}
	binary.LittleEndian.PutUint32(frame[:], target.ProcessID)
	binary.LittleEndian.PutUint32(frame[4:], uint32(target.MixedPort))
	binary.LittleEndian.PutUint32(frame[8:], uint32(target.DNSPort))
	return frame, nil
}

func (c *Controller) start(ctx context.Context, target biz.TunnelTarget, launch launchHelper) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	frame, err := encodeTarget(target)
	if err != nil {
		return err
	}
	server, id, err := createPipe()
	if err != nil {
		return errors.New("无法创建 TUN 会话")
	}
	keep := false
	defer func() {
		if !keep {
			_ = windows.CloseHandle(server)
		}
	}()
	prompt, cancel := context.WithTimeout(ctx, 60*time.Second)
	process, err := launch(prompt, id)
	cancel()
	if err != nil {
		return err
	}
	defer func() {
		if !keep {
			_ = windows.CloseHandle(process)
		}
	}()
	handshake, done := context.WithTimeout(ctx, handshakeTimeout)
	defer done()
	if err = pipeIO(handshake, server, connect, nil); err != nil {
		return errNotReady
	}
	var peer uint32
	pid, err := windows.GetProcessId(process)
	if err != nil || windows.GetNamedPipeClientProcessId(server, &peer) != nil || pid == 0 || pid != peer || !alive(process) {
		return errPeer
	}
	var ack [1]byte
	if pipeIO(handshake, server, send, frame[:]) != nil || pipeIO(handshake, server, receive, ack[:]) != nil || ack[0] != 1 || !alive(process) {
		return errNotReady
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if callback := c.OnUnexpectedExit; callback != nil {
		var watch windows.Handle
		self := windows.CurrentProcess()
		if windows.DuplicateHandle(self, process, self, &watch, windows.SYNCHRONIZE, false, 0) != nil {
			return errNotReady
		}
		c.generation++
		generation := c.generation
		go func() {
			defer windows.CloseHandle(watch)
			if status, err := windows.WaitForSingleObject(watch, windows.INFINITE); err != nil || status != windows.WAIT_OBJECT_0 {
				return
			}
			c.mu.Lock()
			current := c.generation == generation && c.process == process && c.pipe != 0
			c.mu.Unlock()
			if current {
				callback()
			}
		}()
	}
	c.pipe, c.process, c.target = server, process, target
	keep = true
	return nil
}

func (c *Controller) stop() error {
	if c.pipe != 0 {
		_ = windows.CloseHandle(c.pipe)
		c.pipe = 0
	}
	if c.process == 0 {
		return nil
	}
	if status, err := windows.WaitForSingleObject(c.process, 5000); err != nil || status != windows.WAIT_OBJECT_0 {
		return errors.New("TUN 正在关闭，请稍后重试")
	}
	windows.CloseHandle(c.process)
	c.process = 0
	c.target = biz.TunnelTarget{}
	return nil
}

// SHELLEXECUTEINFOW for the only supported Windows target, x64.
type shellExecuteInfo struct {
	Size, Mask                        uint32
	Window                            windows.HWND
	Verb, File, Parameters, Directory *uint16
	Show                              int32
	Instance, IDList, Class, ClassKey uintptr
	HotKey                            uint32
	Icon                              uintptr
	Process                           windows.Handle
}

var shellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

func launchSession(ctx context.Context, id string) (windows.Handle, error) {
	return launchForToken(ctx, id, windows.GetCurrentProcessToken().IsElevated())
}

func launchForToken(ctx context.Context, id string, elevated bool) (windows.Handle, error) {
	if _, err := pipePath(id); err != nil {
		return 0, err
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	exe, err := os.Executable()
	if err != nil || !filepath.IsAbs(exe) {
		return 0, errPeer
	}
	file, _ := windows.UTF16PtrFromString(exe)
	dir, _ := windows.UTF16PtrFromString(filepath.Dir(exe))
	if elevated {
		// Keep the same isolated helper and handshake, without another runas.
		args, _ := windows.UTF16PtrFromString(windows.ComposeCommandLine([]string{exe, Argument, id}))
		var si windows.StartupInfo
		si.Cb = uint32(unsafe.Sizeof(si))
		var pi windows.ProcessInformation
		if err := windows.CreateProcess(file, args, nil, nil, false, windows.CREATE_NO_WINDOW, nil, dir, &si, &pi); err != nil {
			return 0, errNotReady
		}
		windows.CloseHandle(pi.Thread)
		return pi.Process, nil
	}
	type result struct {
		handle windows.Handle
		err    error
	}
	results := make(chan result)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err == nil || errors.Is(err, windows.Errno(1)) {
			defer windows.CoUninitialize()
		}
		verb, _ := windows.UTF16PtrFromString("runas")
		params, _ := windows.UTF16PtrFromString(Argument + " " + id)
		const keepHandle = 0x40
		const synchronous = 0x100
		const noShellErrors = 0x400
		info := shellExecuteInfo{Mask: keepHandle | synchronous | noShellErrors, Verb: verb, File: file, Directory: dir, Parameters: params}
		info.Size = uint32(unsafe.Sizeof(info))
		if ctx.Err() != nil {
			return
		}
		ok, _, _ := shellExecuteEx.Call(uintptr(unsafe.Pointer(&info)))
		res := result{handle: info.Process}
		if ok == 0 || info.Process == 0 {
			res.err = errDenied
		}
		select {
		case results <- res:
		case <-ctx.Done():
			if info.Process != 0 {
				windows.CloseHandle(info.Process)
			}
		}
	}()
	select {
	case <-ctx.Done():
		return 0, ctx.Err()
	case r := <-results:
		return r.handle, r.err
	}
}
