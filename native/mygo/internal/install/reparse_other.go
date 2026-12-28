//go:build !windows

package install

import (
	"context"
	"os"
)

func isReparsePoint(_ string, info os.FileInfo) bool {
	return info.Mode()&os.ModeSymlink != 0
}

func sweepRetiredHelper(_, _ string) {}

func openStageRoot(dir string) (*os.File, error) { return os.Open(dir) }
func sweepKnownStage(dir string, _ func(string, *os.File) bool) {
	if info, err := os.Lstat(dir); err == nil && info.IsDir() {
		_ = os.Remove(dir)
	}
}

func SweepAfterLaunch(context.Context) {}
