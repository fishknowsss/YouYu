//go:build !darwin

package biz

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"time"
)

type genericPlatformAdapter struct {
	resourcesDir string
}

// NewDefaultPlatformAdapter provides the cross-platform skeleton for non-macOS
// targets (e.g., future Windows MyGo integration backed by DPAPI/WinINET/Job Objects).
func NewDefaultPlatformAdapter(resourcesDir string) PlatformAdapter {
	return &genericPlatformAdapter{resourcesDir: resourcesDir}
}

func (p *genericPlatformAdapter) PlatformName() string {
	if runtime.GOOS == "windows" {
		return "win32"
	}
	return runtime.GOOS
}

func (p *genericPlatformAdapter) OSRelease() string { return runtime.GOOS + "/" + runtime.GOARCH }

func (p *genericPlatformAdapter) ReadSecretKey() ([]byte, error) {
	return nil, errors.New("当前平台凭据存储尚未接入")
}

func (p *genericPlatformAdapter) ResolvePhysicalUplink(context.Context) (string, error) {
	return "", errors.New("当前平台物理网卡探测尚未接入")
}

func (p *genericPlatformAdapter) EnableSystemProxy(context.Context, string, int) error {
	return errors.New("当前平台系统代理适配尚未接入")
}

func (p *genericPlatformAdapter) RestoreSystemProxy(context.Context, string) error {
	return nil
}

func (p *genericPlatformAdapter) StartNetworkWatch() (*exec.Cmd, io.ReadCloser, error) {
	return nil, nil, errors.New("当前平台网络监听尚未接入")
}

func (p *genericPlatformAdapter) MihomoEnv() []string {
	env := []string{
		"GOMEMLIMIT=48MiB",
		"GOGC=50",
	}
	for _, k := range []string{"PATH", "SystemRoot", "TEMP", "TMP", "HOME", "USERPROFILE", "TZ"} {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}

func (p *genericPlatformAdapter) PrepareChildProcess(*exec.Cmd) {}

func (p *genericPlatformAdapter) TerminateChildProcess(cmd *exec.Cmd, done <-chan struct{}) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = cmd.Process.Kill()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}
