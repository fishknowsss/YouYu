//go:build !windows

package install

import "os"

func isReparsePoint(_ string, info os.FileInfo) bool {
	return info.Mode()&os.ModeSymlink != 0
}

func sweepRetiredHelper(_, _ string) {}
