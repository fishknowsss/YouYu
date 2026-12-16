//go:build darwin

package biz

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"
)

type darwinPlatformAdapter struct {
	helperPath string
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

func (p *darwinPlatformAdapter) ReadSecretKey(_ string, create bool) ([]byte, error) {
	if p.helperPath == "" {
		return nil, errors.New("登录钥匙串不可用")
	}
	op := "read-key"
	if create {
		op = "key"
	}
	out, err := exec.Command(p.helperPath, op).Output()
	if err != nil || len(out) != 32 {
		return nil, errors.New("登录钥匙串密钥无效")
	}
	return out, nil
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

func (p *darwinPlatformAdapter) runAction(ctx context.Context, args ...string) error {
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(c, p.helperPath, args...).CombinedOutput()
	if err != nil {
		detail := strings.TrimSpace(string(out))
		if detail != "" {
			return errors.New(detail)
		}
		return errors.New("无法更新 macOS 网络设置")
	}
	return nil
}

func (p *darwinPlatformAdapter) EnableSystemProxy(ctx context.Context, recordPath string, mixedPort int) error {
	return p.runAction(ctx, "enable", recordPath, fmt.Sprintf("%d", mixedPort))
}

// Network services on macOS have separate proxy preferences. Carry ownership
// across a service change without releasing the listener or prompting again.
func (p *darwinPlatformAdapter) RebindSystemProxy(ctx context.Context, recordPath string, mixedPort int) error {
	return p.runAction(ctx, "rebind", recordPath, fmt.Sprint(mixedPort))
}

func (p *darwinPlatformAdapter) RestoreSystemProxy(ctx context.Context, recordPath string) error {
	if _, err := os.Lstat(recordPath); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return p.runAction(ctx, "restore", recordPath)
}

func (p *darwinPlatformAdapter) WatchNetwork(ctx context.Context, emit func(string)) error {
	cmd := exec.CommandContext(ctx, p.helperPath, "watch")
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
