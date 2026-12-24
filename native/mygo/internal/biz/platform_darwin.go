//go:build darwin

package biz

import (
	"bufio"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"
)

type darwinPlatformAdapter struct {
	helperPath          string
	proxyMu             sync.Mutex
	proxy               *proxySession
	restoredFingerprint string
}

// NewDefaultPlatformAdapter creates the macOS platform adapter backed by
// Contents/Resources/youyu-platform.
func NewDefaultPlatformAdapter(resourcesDir string) PlatformAdapter {
	helper := ""
	if resourcesDir != "" {
		helper = filepath.Join(resourcesDir, "youyu-platform")
	}
	return &darwinPlatformAdapter{helperPath: helper}
}

func (p *darwinPlatformAdapter) PlatformName() string { return "darwin" }

func (p *darwinPlatformAdapter) OSRelease() string {
	out, err := exec.Command("/usr/bin/uname", "-r").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func (p *darwinPlatformAdapter) ReadSecretKey(storageDir string, create bool) ([]byte, error) {
	if p.helperPath == "" {
		return nil, errors.New("登录钥匙串不可用")
	}
	storageDir = strings.TrimSpace(storageDir)
	cache := ""
	if storageDir != "" {
		// Ad-hoc updates can change the helper's code requirement and make an
		// otherwise unchanged keychain item ask again. Keep a user-only cache after
		// the first successful unwrap so a normal restart never opens that prompt.
		cache = filepath.Join(storageDir, "device-key.bin")
		if key, err := regularFile(cache, 64); err == nil && len(key) == 32 {
			return key, nil
		}
	}
	op := "read-key"
	if create {
		op = "key"
	}
	out, err := exec.Command(p.helperPath, op).Output()
	if err != nil || len(out) != 32 {
		return nil, errors.New("登录钥匙串密钥无效")
	}
	if cache != "" {
		if err := writeFileAtomic(cache, out); err != nil {
			return nil, errors.New("无法保存设备密钥")
		}
	}
	return out, nil
}

func (p *darwinPlatformAdapter) SystemProxyURL(ctx context.Context) (string, error) {
	if p.helperPath == "" {
		return "", errors.New("系统代理读取不可用")
	}
	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(c, p.helperPath, "proxy-url").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func (p *darwinPlatformAdapter) ResolvePhysicalUplink(ctx context.Context) (string, error) {
	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(c, p.helperPath, "uplink").Output()
	if err != nil {
		return "", errors.New("请先连接可用的物理网络并断开其他系统隧道")
	}
	return ValidatePhysicalInterface(string(out))
}

type proxySession struct {
	cmd     *exec.Cmd
	journal string
	in      io.WriteCloser
	out     *bufio.Scanner
}

func (p *darwinPlatformAdapter) closeProxySession() {
	p.proxyMu.Lock()
	defer p.proxyMu.Unlock()
	p.endProxy()
}

func (p *darwinPlatformAdapter) endProxy() {
	if s := p.proxy; s != nil {
		_ = s.in.Close()
		_ = s.cmd.Wait()
		p.proxy = nil
	}
}

// Serialize one request and its reply, including cancellation. Never replay
// an interrupted write: the journal may already require restoration.
func (p *darwinPlatformAdapter) runAction(ctx context.Context, op, recordPath string, port int) error {
	p.proxyMu.Lock()
	defer p.proxyMu.Unlock()
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := c.Err(); err != nil {
		return err
	}
	command := op
	if op != "restore" {
		command = fmt.Sprintf("%s %d", op, port)
		if expected, _ := ctx.Value(proxyFingerprintKey{}).(string); op == "resume" && expected != "" {
			if !validProxyFingerprint(expected) {
				return errors.New("系统代理恢复记录异常")
			}
			command += " " + expected
		}
	}
	if p.proxy != nil && p.proxy.journal != recordPath {
		p.endProxy()
	}
	if p.proxy == nil {
		if p.helperPath == "" {
			return errors.New("代理辅助程序不可用")
		}
		cmd := exec.Command(p.helperPath, "proxy-session", recordPath)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		in, err := cmd.StdinPipe()
		if err != nil {
			return err
		}
		out, err := cmd.StdoutPipe()
		if err != nil {
			in.Close()
			return err
		}
		if err = cmd.Start(); err != nil {
			in.Close()
			out.Close()
			return err
		}
		p.proxy = &proxySession{cmd, recordPath, in, bufio.NewScanner(out)}
	}
	s := p.proxy
	killSession := func() { _ = syscall.Kill(-s.cmd.Process.Pid, syscall.SIGKILL) }
	done := make(chan struct{})
	stop := context.AfterFunc(c, func() { killSession(); close(done) })
	_, err := fmt.Fprintln(s.in, command)
	read := err == nil && s.out.Scan()
	if !stop() {
		<-done
		p.endProxy()
		return c.Err()
	}
	if read {
		line := s.out.Text()
		if op == "restore" && strings.HasPrefix(line, "ok ") {
			p.restoredFingerprint = strings.TrimPrefix(line, "ok ")
			return nil
		}
		if line == "ok" {
			if op != "verify" {
				p.restoredFingerprint = ""
			}
			return nil
		}
		if detail, ok := strings.CutPrefix(line, "error "); ok && detail != "" {
			return errors.New(detail)
		}
	}
	killSession()
	p.endProxy()
	return errors.New("系统代理会话已中断，请重试")
}

func validProxyFingerprint(value string) bool {
	_, err := hex.DecodeString(value)
	return len(value) == 64 && err == nil
}

func (p *darwinPlatformAdapter) proxyFingerprint(ctx context.Context) (string, error) {
	p.proxyMu.Lock()
	defer p.proxyMu.Unlock()
	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(c, p.helperPath, "proxy-fingerprint").Output()
	value := strings.TrimSpace(string(out))
	if err != nil || !validProxyFingerprint(value) || p.restoredFingerprint != "" && p.restoredFingerprint != value {
		return "", errors.New("无法核对系统代理设置")
	}
	return value, nil
}

func (p *darwinPlatformAdapter) verifyOwnedProxy(ctx context.Context, recordPath string, mixedPort int) error {
	return p.runAction(ctx, "verify", recordPath, mixedPort)
}

func (p *darwinPlatformAdapter) resumeSystemProxy(ctx context.Context, recordPath string, mixedPort int) error {
	return p.runAction(ctx, "resume", recordPath, mixedPort)
}

func (p *darwinPlatformAdapter) EnableSystemProxy(ctx context.Context, recordPath string, mixedPort int) error {
	return p.runAction(ctx, "enable", recordPath, mixedPort)
}

// Network services on macOS have separate proxy preferences. Carry ownership
// across a service change without releasing the listener or prompting again.
func (p *darwinPlatformAdapter) RebindSystemProxy(ctx context.Context, recordPath string, mixedPort int) error {
	return p.runAction(ctx, "rebind", recordPath, mixedPort)
}

func (p *darwinPlatformAdapter) RestoreSystemProxy(ctx context.Context, recordPath string) error {
	if _, err := os.Lstat(recordPath); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return p.runAction(ctx, "restore", recordPath, 0)
}

func (p *darwinPlatformAdapter) WatchNetwork(ctx context.Context, emit func(string)) error {
	args := []string{"watch"}
	p.proxyMu.Lock()
	if p.proxy != nil {
		args = append(args, p.proxy.journal)
	}
	p.proxyMu.Unlock()
	cmd := exec.CommandContext(ctx, p.helperPath, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		emit(strings.TrimSpace(sc.Text()))
	}
	if sc.Err() != nil {
		_ = cmd.Process.Kill()
	}
	return errors.Join(sc.Err(), cmd.Wait())
}

func (p *darwinPlatformAdapter) MihomoEnv() []string {
	env := []string{
		"PATH=/usr/bin:/bin:/usr/sbin:/sbin",
		"GOMEMLIMIT=48MiB",
		"GOGC=50",
	}
	for _, k := range []string{"HOME", "TMPDIR", "TZ"} {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}

func (p *darwinPlatformAdapter) StartChildProcess(cmd *exec.Cmd) (func(), error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if !slices.Contains(cmd.Env, "YOUYU_MANAGED_STDIN=1") {
		return func() {}, cmd.Start()
	}
	// The child inherits only the read end as fd 3. Keep the writer until
	// Wait completes. An abrupt desktop exit also closes it in the kernel.
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	cmd.ExtraFiles = []*os.File{reader}
	if err = cmd.Start(); err != nil {
		writer.Close()
		return nil, err
	}
	return func() { _ = writer.Close() }, nil
}

func (p *darwinPlatformAdapter) TerminateChildProcess(cmd *exec.Cmd, done <-chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
}
