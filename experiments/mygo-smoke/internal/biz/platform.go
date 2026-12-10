package biz

import (
	"context"
	"io"
	"os/exec"
)

// PlatformAdapter isolates OS-specific system proxy, credential storage,
// physical uplink discovery, network watcher, and child process-group
// management so internal/biz compiles cleanly across darwin and windows.
type PlatformAdapter interface {
	PlatformName() string
	OSRelease() string
	ReadSecretKey() ([]byte, error)
	ResolvePhysicalUplink(ctx context.Context) (string, error)
	EnableSystemProxy(ctx context.Context, recordPath string, mixedPort int) error
	RestoreSystemProxy(ctx context.Context, recordPath string) error
	StartNetworkWatch() (*exec.Cmd, io.ReadCloser, error)
	MihomoEnv() []string
	PrepareChildProcess(cmd *exec.Cmd)
	TerminateChildProcess(cmd *exec.Cmd, done <-chan struct{})
}
