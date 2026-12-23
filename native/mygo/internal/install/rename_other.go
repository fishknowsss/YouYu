//go:build !windows

package install

import (
	"errors"
	"os"
)

func renamePath(oldPath, newPath string) error {
	return os.Rename(oldPath, newPath)
}

func removeAllWithRetry(path string) error {
	return os.RemoveAll(path)
}

func describeDirLockError(_ string, fallback string) error {
	return errors.New(fallback)
}
