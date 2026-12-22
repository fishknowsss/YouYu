//go:build windows

package install

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// Retry transient sharing/access denials caused by Defender or Explorer scanning newly extracted files.
func renamePath(oldPath, newPath string) error {
	deadline := time.Now().Add(3500 * time.Millisecond)
	delay := 80 * time.Millisecond
	for {
		err := os.Rename(oldPath, newPath)
		if err == nil {
			return nil
		}
		if !isTransientLock(err) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(delay)
		if delay < 240*time.Millisecond {
			delay += 40 * time.Millisecond
		}
	}
}

func removeAllWithRetry(path string) error {
	deadline := time.Now().Add(3500 * time.Millisecond)
	delay := 80 * time.Millisecond
	for {
		err := os.RemoveAll(path)
		if err == nil || errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if !isTransientLock(err) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(delay)
		if delay < 240*time.Millisecond {
			delay += 40 * time.Millisecond
		}
	}
}

func isTransientLock(err error) bool {
	return errors.Is(err, os.ErrPermission) ||
		errors.Is(err, windows.ERROR_ACCESS_DENIED) ||
		errors.Is(err, windows.ERROR_SHARING_VIOLATION) ||
		errors.Is(err, windows.ERROR_LOCK_VIOLATION)
}
