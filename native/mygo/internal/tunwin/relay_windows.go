package tunwin

import (
	"context"
	"crypto/rand"
	"encoding/binary"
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
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if err != nil {
		return "", err
	}
	sa := windows.SecurityAttributes{SecurityDescriptor: sd}
	sa.Length = uint32(unsafe.Sizeof(sa))
	var random [16]byte
	if _, err = rand.Read(random[:]); err != nil {
		return "", err
	}
	dir := filepath.Join(root, "Temp", "YouYu-"+hex.EncodeToString(random[:]))
	ptr, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return "", err
	}
	if err = windows.CreateDirectory(ptr, &sa); err != nil {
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
	ctx, cancel := context.WithTimeout(context.Background(), handshakeTimeout)
	defer cancel()
	var frame [12]byte
	if pipeIO(ctx, pipe, receive, frame[:]) != nil {
		return errPeer
	}
	target := biz.TunnelTarget{
		ProcessID: binary.LittleEndian.Uint32(frame[:]),
		MixedPort: int(binary.LittleEndian.Uint32(frame[4:])),
		DNSPort:   int(binary.LittleEndian.Uint32(frame[8:])),
	}
	config, err := relayConfig(target)
	if err != nil {
		return err
	}
	binaryPath := filepath.Join(filepath.Dir(exe), "resources", "mihomo.exe")
	lock, err := lockVerifiedCore(binaryPath, digest)
	if err != nil {
		return err
	}
	defer lock.Close()
	owner, err := verifyTarget(parentID, target, binaryPath)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(owner)
	if !alive(parent) || ctx.Err() != nil {
		return errPeer
	}
	return runRelay(ctx, pipe, parent, owner, binaryPath, config)
}

func runRelay(ctx context.Context, pipe, parent, owner windows.Handle, binaryPath, config string) error {
	if relayReady() {
		return errors.New("TUN 设备已被占用")
	}
	dir, err := privateWorkDir()
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	root, err := windows.GetWindowsDirectory()
	if err != nil {
		return err
	}
	// Stop promptly when either the parent closes its handle or the proxy
	// exits. The relay's job also terminates it if the helper itself exits.
	life, stop := context.WithCancel(context.Background())
	disconnected := make(chan struct{})
	go func() {
		var unexpected [1]byte
		_ = pipeIO(life, pipe, receive, unexpected[:])
		close(disconnected)
	}()
	defer func() { stop(); <-disconnected }()
	cmd := exec.Command(binaryPath, "-d", dir, "-f", "-")
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(config)
	cmd.Env = []string{"GOMEMLIMIT=32MiB", "GOGC=50", "SystemRoot=" + root, "WINDIR=" + root, "TEMP=" + dir, "TMP=" + dir, "USERPROFILE=" + dir, "LOCALAPPDATA=" + dir}
	adapter := biz.NewDefaultPlatformAdapter("")
	release, err := adapter.StartChildProcess(cmd)
	if err != nil {
		return err
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	defer func() { release(); <-done }()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
			return errNotReady
		case <-disconnected:
			return nil
		case <-tick.C:
			if !alive(parent) || !alive(owner) {
				return errPeer
			}
			if !relayReady() {
				continue
			}
			if err := pipeIO(ctx, pipe, send, []byte{1}); err != nil {
				return err
			}
			tick.Reset(2 * time.Second)
			for {
				select {
				case <-disconnected:
					return nil
				case <-done:
					return errNotReady
				case <-tick.C:
					if !alive(parent) || !alive(owner) || !relayReady() {
						return errNotReady
					}
				}
			}
		}
	}
}
