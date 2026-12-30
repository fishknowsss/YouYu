package tunwin

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
	"golang.org/x/sys/windows"
)

// No subscription, external controller, remote providers, executable path,
// environment variables or general-purpose commands cross the privilege boundary.
func relayConfig(target biz.TunnelTarget) (string, error) {
	if _, err := encodeTarget(target); err != nil {
		return "", err
	}
	return fmt.Sprintf(`mode: rule
log-level: warning
allow-lan: false
ipv6: true
find-process-mode: off
geo-auto-update: false
tun:
  device: YouYu
  enable: true
  stack: system
  auto-route: true
  auto-detect-interface: true
  strict-route: true
  route-exclude-address: ["224.0.0.0/4", "255.255.255.255/32", "ff00::/8"]
  dns-hijack: ["any:53", "tcp://any:53"]
dns:
  enable: true
  enhanced-mode: redir-host
  nameserver: ["udp://127.0.0.1:%d"]
proxies:
  - { name: Local, type: socks5, server: 127.0.0.1, port: %d, udp: true }
rules:
  - MATCH,Local
`, target.DNSPort, target.MixedPort), nil
}

func privateWorkDir() (string, error) {
	root, err := windows.GetWindowsDirectory()
	if err != nil {
		return "", err
	}
	if err := checkNotReparseDir(root); err != nil {
		return "", err
	}
	return createPrivateWorkDir(filepath.Join(root, "Temp"))
}

func createPrivateWorkDir(tempRoot string) (string, error) {
	if err := checkNotReparseDir(tempRoot); err != nil {
		return "", err
	}
	sd, err := windows.SecurityDescriptorFromString(privateWorkDirSDDL)
	if err != nil {
		return "", err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return "", err
	}
	dir := filepath.Join(tempRoot, "YouYu-"+hex.EncodeToString(random[:]))
	ptr, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return "", err
	}
	if err = windows.CreateDirectory(ptr, &sa); err != nil {
		return "", err
	}
	if err = checkNotReparseDir(dir); err != nil {
		_ = os.Remove(dir)
		return "", err
	}
	return dir, nil
}

func relayReady() bool {
	iface, err := net.InterfaceByName("YouYu")
	if err != nil || iface.Flags&net.FlagUp == 0 {
		return false
	}
	addresses, err := iface.Addrs()
	return err == nil && len(addresses) > 0
}

type activeRelay struct {
	discoveryWarning bool
	lock             *os.File
	owner            windows.Handle
	dir              string
	release          func()
	done             chan struct{}
}

func (r *activeRelay) stop(ctx context.Context, ready func() bool) {
	if r == nil {
		return
	}
	if r.release != nil {
		r.release()
		r.release = nil
	}
	if r.done != nil {
		<-r.done
	}
	r.cleanupResources()
	waitRelayReleased(ctx, ready)
}

func (r *activeRelay) cleanupResources() {
	if r == nil {
		return
	}
	if r.release != nil {
		r.release()
		r.release = nil
	}
	// Release staged binary lock before removing privateWorkDir.
	if r.lock != nil {
		_ = r.lock.Close()
		r.lock = nil
	}
	if r.owner != 0 {
		_ = windows.CloseHandle(r.owner)
		r.owner = 0
	}
	if r.dir != "" {
		removeDirWithRetry(r.dir)
		r.dir = ""
	}
}

func removeDirWithRetry(dir string) {
	for i := 0; i < 6; i++ {
		if err := os.RemoveAll(dir); err == nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func waitRelayReleased(ctx context.Context, ready func() bool) {
	if ready == nil {
		return
	}
	deadline := time.Now().Add(2 * time.Second)
	for ready() && time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
}

type sessionHooks struct {
	start        func(sessionCtx context.Context, target biz.TunnelTarget, cmds <-chan pipeCommand) (relay *activeRelay, fatal bool, err error)
	alive        func(windows.Handle) bool
	ready        func() bool
	pollInterval time.Duration
}

func readPipeCommands(ctx context.Context, pipe windows.Handle) <-chan pipeCommand {
	cmds := make(chan pipeCommand)
	go func() {
		defer close(cmds)
		var opBuf [1]byte
		for {
			if err := pipeIO(ctx, pipe, receive, opBuf[:]); err != nil {
				return
			}
			var cmd pipeCommand
			switch opBuf[0] {
			case opStart:
				readCtx, cancel := context.WithTimeout(ctx, handshakeTimeout)
				var payload [targetFrameSize]byte
				err := pipeIO(readCtx, pipe, receive, payload[:])
				cancel()
				if err != nil {
					return
				}
				target, err := decodeTarget(payload)
				if err != nil {
					return
				}
				cmd = pipeCommand{op: opStart, target: target}
			case opStop:
				cmd = pipeCommand{op: opStop}
			default:
				return
			}
			select {
			case cmds <- cmd:
			case <-ctx.Done():
				return
			}
		}
	}()
	return cmds
}

func sendResponse(ctx context.Context, pipe windows.Handle, status byte) error {
	replyCtx, cancel := context.WithTimeout(ctx, stopTimeout)
	defer cancel()
	return pipeIO(replyCtx, pipe, send, []byte{status})
}

func servePipeSession(parentCtx context.Context, pipe, parent windows.Handle, hooks sessionHooks) error {
	if hooks.alive == nil {
		hooks.alive = alive
	}
	if hooks.ready == nil {
		hooks.ready = relayReady
	}
	if hooks.pollInterval <= 0 {
		hooks.pollInterval = 2 * time.Second
	}

	sessionCtx, cancelSession := context.WithCancel(parentCtx)
	cmds := readPipeCommands(sessionCtx, pipe)
	defer func() {
		cancelSession()
		for range cmds {
		}
	}()

	var active *activeRelay
	defer func() {
		if active != nil {
			active.stop(context.Background(), hooks.ready)
		}
	}()

	for {
		if active == nil {
			select {
			case <-sessionCtx.Done():
				return nil
			case cmd, ok := <-cmds:
				if !ok {
					return nil
				}
				switch cmd.op {
				case opStop:
					if err := sendResponse(sessionCtx, pipe, respOK); err != nil {
						return nil
					}
				case opStart:
					relay, fatal, startErr := hooks.start(sessionCtx, cmd.target, cmds)
					if fatal {
						return startErr
					}
					if startErr != nil {
						if sendResponse(sessionCtx, pipe, respErr) != nil {
							return startErr
						}
						continue
					}
					if relay == nil {
						continue
					}
					status := respOK
					if relay.discoveryWarning {
						status = respDiscoveryWarning
					}
					if err := sendResponse(sessionCtx, pipe, status); err != nil {
						relay.stop(context.Background(), hooks.ready)
						return err
					}
					active = relay
				default:
					return errPeer
				}
			}
			continue
		}

		tick := time.NewTicker(hooks.pollInterval)
		for active != nil {
			select {
			case <-sessionCtx.Done():
				tick.Stop()
				active.stop(context.Background(), hooks.ready)
				active = nil
				return nil
			case cmd, ok := <-cmds:
				tick.Stop()
				if !ok {
					active.stop(context.Background(), hooks.ready)
					active = nil
					return nil
				}
				if cmd.op != opStop {
					active.stop(context.Background(), hooks.ready)
					active = nil
					return errPeer
				}
				active.stop(sessionCtx, hooks.ready)
				active = nil
				if err := sendResponse(sessionCtx, pipe, respOK); err != nil {
					return nil
				}
			case <-active.done:
				tick.Stop()
				active.cleanupResources()
				active = nil
				return errNotReady
			case <-tick.C:
				if !hooks.alive(parent) || (active.owner != 0 && !hooks.alive(active.owner)) || !hooks.ready() {
					tick.Stop()
					active.stop(context.Background(), hooks.ready)
					active = nil
					return errNotReady
				}
			}
		}
	}
}

// Serve is entered before single-instance locking, profile initialization or
// loading any frontend resources. A rejected peer cannot start a child.
func Serve(id, digest string) error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errDenied
	}
	exe, err := os.Executable()
	if err != nil {
		return errPeer
	}
	pipe, err := openPipe(id)
	if err != nil {
		return errPeer
	}
	defer windows.CloseHandle(pipe)
	var parentID uint32
	if windows.GetNamedPipeServerProcessId(pipe, &parentID) != nil || parentID == windows.GetCurrentProcessId() {
		return errPeer
	}
	parent, err := peerProcess(parentID, exe)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(parent)

	stopWatch, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	sessionCtx, cancelSession := context.WithCancel(context.Background())
	parentWatchDone := make(chan struct{})
	go func() {
		defer close(parentWatchDone)
		status, err := windows.WaitForMultipleObjects([]windows.Handle{parent, stopWatch}, false, windows.INFINITE)
		if err == nil && status == windows.WAIT_OBJECT_0 {
			cancelSession()
		}
	}()
	defer func() {
		cancelSession()
		_ = windows.SetEvent(stopWatch)
		<-parentWatchDone
		_ = windows.CloseHandle(stopWatch)
	}()

	binaryPath := filepath.Join(filepath.Dir(exe), "resources", "mihomo.exe")
	return servePipeSession(sessionCtx, pipe, parent, sessionHooks{
		start: func(ctx context.Context, target biz.TunnelTarget, cmds <-chan pipeCommand) (*activeRelay, bool, error) {
			return startRelay(ctx, pipe, parentID, parent, binaryPath, digest, target, cmds)
		},
		alive: alive,
		ready: relayReady,
	})
}

func startRelay(
	sessionCtx context.Context,
	pipe windows.Handle,
	parentID uint32,
	parent windows.Handle,
	binaryPath, digest string,
	target biz.TunnelTarget,
	cmds <-chan pipeCommand,
) (relay *activeRelay, fatal bool, err error) {
	if !alive(parent) || sessionCtx.Err() != nil {
		return nil, true, errPeer
	}
	config, err := relayConfig(target)
	if err != nil {
		return nil, false, err
	}
	if err := checkNotReparseDir(filepath.Dir(filepath.Dir(binaryPath))); err != nil {
		return nil, false, err
	}
	if err := checkNotReparseDir(filepath.Dir(binaryPath)); err != nil {
		return nil, false, err
	}
	owner, err := verifyTarget(parentID, target, binaryPath)
	if err != nil {
		return nil, false, err
	}
	if relayReady() {
		_ = windows.CloseHandle(owner)
		return nil, false, errors.New("TUN 设备已被占用")
	}
	dir, err := privateWorkDir()
	if err != nil {
		_ = windows.CloseHandle(owner)
		return nil, false, err
	}
	stagedExe, lock, err := stageVerifiedCore(binaryPath, dir, digest)
	if err != nil {
		removeDirWithRetry(dir)
		_ = windows.CloseHandle(owner)
		return nil, false, err
	}
	root, err := windows.GetWindowsDirectory()
	if err != nil {
		_ = lock.Close()
		removeDirWithRetry(dir)
		_ = windows.CloseHandle(owner)
		return nil, false, err
	}
	cmd := exec.Command(stagedExe, "-d", dir, "-f", "-")
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(config)
	cmd.Env = []string{"GOMEMLIMIT=32MiB", "GOGC=50", "SystemRoot=" + root, "WINDIR=" + root, "TEMP=" + dir, "TMP=" + dir, "USERPROFILE=" + dir, "LOCALAPPDATA=" + dir}
	adapter := biz.NewDefaultPlatformAdapter("")
	release, err := adapter.StartChildProcess(cmd)
	if err != nil {
		_ = lock.Close()
		removeDirWithRetry(dir)
		_ = windows.CloseHandle(owner)
		return nil, false, err
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()

	candidate := &activeRelay{lock: lock, owner: owner, dir: dir, release: release, done: done}
	deadline := time.NewTimer(handshakeTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	discoveryAttempts := 0

	for {
		select {
		case <-sessionCtx.Done():
			candidate.stop(context.Background(), relayReady)
			return nil, true, nil
		case <-deadline.C:
			candidate.stop(sessionCtx, relayReady)
			return nil, false, context.DeadlineExceeded
		case <-done:
			candidate.cleanupResources()
			return nil, false, errNotReady
		case next, ok := <-cmds:
			candidate.stop(sessionCtx, relayReady)
			if !ok {
				return nil, true, nil
			}
			if next.op == opStop {
				if err := sendResponse(sessionCtx, pipe, respOK); err != nil {
					return nil, true, err
				}
				return nil, false, nil
			}
			return nil, true, errPeer
		case <-tick.C:
			if !alive(parent) {
				candidate.stop(context.Background(), relayReady)
				return nil, true, errPeer
			}
			if !alive(owner) {
				candidate.stop(sessionCtx, relayReady)
				return nil, false, errPeer
			}
			if relayReady() {
				// On-link routes can appear just after the first interface address.
				if err := preferPhysicalDiscovery(); err != nil {
					discoveryAttempts++
					if discoveryAttempts < 4 && errors.Is(err, errNotReady) {
						continue
					}
					candidate.discoveryWarning = true
				}
				return candidate, false, nil
			}
		}
	}
}
