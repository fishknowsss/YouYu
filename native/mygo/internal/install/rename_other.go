//go:build !windows

package install

import (
	"errors"
	"os"
	"path/filepath"
)

func samePath(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	fa, ea := os.Stat(a)
	fb, eb := os.Stat(b)
	return ea == nil && eb == nil && os.SameFile(fa, fb)
}

func renamePath(oldPath, newPath string) error {
	return os.Rename(oldPath, newPath)
}

func removeFileWithRetry(path string) error {
	return os.Remove(path)
}

func removeAllWithRetry(path string) error {
	return os.RemoveAll(path)
}

func describeDirLockError(_ string, fallback string) error {
	return errors.New(fallback)
}
