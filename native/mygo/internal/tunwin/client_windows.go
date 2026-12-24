package tunwin

import (
	"context"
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
	active           bool
	target           biz.TunnelTarget
	stopWaitOverride time.Duration
	terminateHook    func(windows.Handle) error
}

func (c *Controller) Call(ctx context.Context, op string, target biz.TunnelTarget) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	switch op {
	case "stop":
		return c.stop(ctx)
	case "status":
		if !c.active || c.pipe == 0 || target != c.target || !alive(c.process) {
			return errNotReady
		}
		return nil
	case "authorize":
		// Defer any UAC request until the local core is ready.
		return ctx.Err()
	case "resume":
		return c.startLocked(ctx, target, nil)
	case "start":
		return c.startLocked(ctx, target, launchSession)
	default:
		return errors.New("不支持的 TUN 操作")
	}
}

// Close terminates the reusable elevated TUN helper process and releases all
// session handles. Call it on application exit so no helper lingers.
func (c *Controller) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.closeLocked()
}

func (c *Controller) start(ctx context.Context, target biz.TunnelTarget, launch launchHelper) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.startLocked(ctx, target, launch)
}

func (c *Controller) startLocked(ctx context.Context, target biz.TunnelTarget, launch launchHelper) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	frame, err := encodeStartFrame(target)
	if err != nil {
		return err
	}
	if c.active {
		if c.pipe != 0 && alive(c.process) {
			return errors.New("上次 TUN 会话尚未退出")
		}
		c.resetDeadLocked()
	}

	// Drain any lingering helper process left after a prior close timeout before starting anew.
	if c.pipe == 0 && c.process != 0 {
		if !alive(c.process) {
			c.resetDeadLocked()
		} else if closeErr := c.closeLocked(); closeErr != nil {
			return closeErr
		}
	}

	// Reuse the already authenticated helper process without another UAC prompt.
	if c.pipe != 0 && c.process != 0 {
		if !alive(c.process) {
			c.resetDeadLocked()
		} else {
			handshake, done := context.WithTimeout(ctx, handshakeTimeout)
			ack, ioErr := exchangeCommand(handshake, c.pipe, frame[:])
			done()
			if ioErr == nil && alive(c.process) {
				if ack != respOK {
					return errNotReady
				}
				if err := ctx.Err(); err != nil {
					stopCtx, cancel := context.WithTimeout(context.Background(), stopTimeout)
					stopFrame := encodeStopFrame()
					if stopAck, stopErr := exchangeCommand(stopCtx, c.pipe, stopFrame[:]); stopErr != nil || stopAck != respOK {
						_ = c.closeLocked()
					}
					cancel()
					return err
				}
				c.active = true
				c.target = target
				return nil
			}
			// Pipe framing may be out of sync or helper died while idle; tear down before rebuilding.
			if closeErr := c.closeLocked(); closeErr != nil {
				return closeErr
			}
			if err := ctx.Err(); err != nil {
				return err
			}
		}
	}

	if launch == nil {
		return errors.New("请手动连接，以确认 TUN 权限")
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
	ack, ioErr := exchangeCommand(handshake, server, frame[:])
	if ioErr != nil || ack != respOK || !alive(process) {
		return errNotReady
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c.generation++
	generation := c.generation
	if callback := c.OnUnexpectedExit; callback != nil {
		var watch windows.Handle
		self := windows.CurrentProcess()
		if windows.DuplicateHandle(self, process, self, &watch, windows.SYNCHRONIZE, false, 0) != nil {
			return errNotReady
		}
		go func() {
			defer windows.CloseHandle(watch)
			if status, err := windows.WaitForSingleObject(watch, windows.INFINITE); err != nil || status != windows.WAIT_OBJECT_0 {
				return
			}
			c.mu.Lock()
			notify := c.generation == generation && c.process == process && c.pipe != 0 && c.active
			c.mu.Unlock()
			if notify {
				callback()
			}
		}()
	}
	c.pipe, c.process, c.target, c.active = server, process, target, true
	keep = true
	return nil
}

func (c *Controller) stop(ctx context.Context) error {
	if !c.active {
		if c.process != 0 {
			if !alive(c.process) {
				c.resetDeadLocked()
			} else if c.pipe == 0 {
				return c.closeLocked()
			}
		}
		return nil
	}
	if c.pipe == 0 || c.process == 0 || !alive(c.process) {
		c.resetDeadLocked()
		return nil
	}
	baseCtx := ctx
	if baseCtx == nil || baseCtx.Err() != nil {
		baseCtx = context.Background()
	}
	stopCtx, cancel := context.WithTimeout(baseCtx, stopTimeout)
	stopFrame := encodeStopFrame()
	ack, err := exchangeCommand(stopCtx, c.pipe, stopFrame[:])
	cancel()
	if err == nil && ack == respOK && alive(c.process) {
		c.active = false
		c.target = biz.TunnelTarget{}
		return nil
	}
	return c.closeLocked()
}

func (c *Controller) stopWait() time.Duration {
	if c.stopWaitOverride > 0 {
		return c.stopWaitOverride
	}
	return stopTimeout
}

func (c *Controller) closeLocked() error {
	c.generation++
	c.active = false
	c.target = biz.TunnelTarget{}
	if c.pipe != 0 {
		_ = windows.CloseHandle(c.pipe)
		c.pipe = 0
	}
	if c.process == 0 {
		return nil
	}
	status, err := windows.WaitForSingleObject(c.process, uint32(c.stopWait()/time.Millisecond))
	if err == nil && status == windows.WAIT_OBJECT_0 {
		_ = windows.CloseHandle(c.process)
		c.process = 0
		return nil
	}
	if err != nil {
		_ = windows.CloseHandle(c.process)
		c.process = 0
		return errors.New("TUN 正在关闭，请稍后重试")
	}
	terminate := c.terminateHook
	if terminate == nil {
		terminate = func(h windows.Handle) error { return windows.TerminateProcess(h, 1) }
	}
	if terminate(c.process) == nil {
		if st, e := windows.WaitForSingleObject(c.process, 1000); e == nil && st == windows.WAIT_OBJECT_0 {
			_ = windows.CloseHandle(c.process)
			c.process = 0
			return nil
		}
	}
	if !alive(c.process) {
		_ = windows.CloseHandle(c.process)
		c.process = 0
		return nil
	}
	return errors.New("TUN 正在关闭，请稍后重试")
}

func (c *Controller) resetDeadLocked() {
	c.generation++
	c.active = false
	c.target = biz.TunnelTarget{}
	if c.pipe != 0 {
		_ = windows.CloseHandle(c.pipe)
		c.pipe = 0
	}
	if c.process != 0 {
		_ = windows.CloseHandle(c.process)
		c.process = 0
	}
}

func exchangeCommand(ctx context.Context, pipe windows.Handle, request []byte) (byte, error) {
	if err := pipeIO(ctx, pipe, send, request); err != nil {
		return respErr, err
	}
	var ack [1]byte
	if err := pipeIO(ctx, pipe, receive, ack[:]); err != nil {
		return respErr, err
	}
	return ack[0], nil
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

func currentTokenElevationType() (uint32, error) {
	var elevationType uint32
	var outLen uint32
	err := windows.GetTokenInformation(
		windows.GetCurrentProcessToken(),
		windows.TokenElevationType,
		(*byte)(unsafe.Pointer(&elevationType)),
		uint32(unsafe.Sizeof(elevationType)),
		&outLen,
	)
	return elevationType, err
}

func checkCurrentTokenForTUN() error {
	elevated := windows.GetCurrentProcessToken().IsElevated()
	elevationType, err := currentTokenElevationType()
	return checkElevationEligibility(elevated, elevationType, err)
}

func launchSession(ctx context.Context, id string) (windows.Handle, error) {
	if err := checkCurrentTokenForTUN(); err != nil {
		return 0, err
	}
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
	workDir := filepath.Dir(exe)
	if parent := filepath.Dir(workDir); parent != "" && parent != workDir {
		workDir = parent
	}
	dir, _ := windows.UTF16PtrFromString(workDir)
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
