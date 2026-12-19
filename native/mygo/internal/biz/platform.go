package biz

import (
	"context"
	"os/exec"
)

// PlatformAdapter isolates OS-specific system proxy, credential storage,
// physical uplink discovery, network watcher, and child process-group
// management so internal/biz compiles cleanly across darwin and windows.
type PlatformAdapter interface {
	PlatformName() string
	OSRelease() string
	ReadSecretKey(storageDir string, create bool) ([]byte, error)
	ResolvePhysicalUplink(ctx context.Context) (string, error)
	EnableSystemProxy(ctx context.Context, recordPath string, mixedPort int) error
	RestoreSystemProxy(ctx context.Context, recordPath string) error
	WatchNetwork(ctx context.Context, emit func(string)) error
	MihomoEnv() []string
	StartChildProcess(cmd *exec.Cmd) (release func(), err error)
	TerminateChildProcess(cmd *exec.Cmd, done <-chan struct{})
}

// systemProxyReader is optional because only the desktop platforms expose a
// user-level proxy preference. It is used while bootstrapping a subscription
// before YouYu owns the system proxy.
type systemProxyReader interface {
	SystemProxyURL(context.Context) (string, error)
}
