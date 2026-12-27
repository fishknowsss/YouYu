//go:build windows

package install

import (
	"errors"
	"os"
	"time"

	"golang.org/x/sys/windows"
)

// Retry transient sharing/access denials caused by Defender, Explorer, or winding-down WebView2 processes.
func renamePath(oldPath, newPath string) error {
	return retryRename(func() error { return os.Rename(oldPath, newPath) })
}

// A rollback must never replace a new installation or an unrelated file.
func moveUninstallPath(from, to string) error {
	source, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	target, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return retryRename(func() error { return windows.MoveFile(source, target) })
}

func retryRename(move func() error) error {
	deadline := time.Now().Add(8 * time.Second)
	delay := 80 * time.Millisecond
	for {
		err := move()
		if err == nil {
			return nil
		}
		if !isTransientLock(err) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(delay)
		if delay < 250*time.Millisecond {
			delay += 40 * time.Millisecond
		}
	}
}

func removeAllWithRetry(path string) error {
	deadline := time.Now().Add(8 * time.Second)
	delay := 80 * time.Millisecond
	for {
		err := os.RemoveAll(path)
		if err == nil || errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if (!isTransientLock(err) && !errors.Is(err, windows.ERROR_DIR_NOT_EMPTY)) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(delay)
		if delay < 250*time.Millisecond {
			delay += 40 * time.Millisecond
		}
	}
}

func removeFileWithRetry(path string) error {
	deadline := time.Now().Add(4 * time.Second)
	delay := 80 * time.Millisecond
	for {
		err := os.Remove(path)
		if err == nil || errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if !isTransientLock(err) || time.Now().After(deadline) {
			return err
		}
		time.Sleep(delay)
		if delay < 250*time.Millisecond {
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
