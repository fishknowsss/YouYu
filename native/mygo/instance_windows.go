package main

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"golang.org/x/sys/windows"
)

func instanceIdentifier() string { return "studio.youyu.proxy" }

// Explorer and a terminal can inherit different TEMP values. Keep MyGo's
// usual profile endpoint, then use the same directory as the instance lock.
func instanceSocketPath(cache, file string) (string, error) {
	if filepath.IsAbs(cache) {
		local := filepath.Join(cache, "YouYu", file)
		// The profile Temp directory may appear after a background launch.
		if info, err := os.Lstat(local); err == nil && info.Mode()&os.ModeSocket != 0 && len(local) < syscall.UNIX_PATH_MAX {
			return local, nil
		}
		standard := filepath.Join(cache, "Temp", file)
		if info, err := os.Stat(filepath.Dir(standard)); err == nil && info.IsDir() && len(standard) < syscall.UNIX_PATH_MAX {
			return standard, nil
		}
		if len(local) < syscall.UNIX_PATH_MAX {
			return local, nil
		}
		if src, err := windows.UTF16PtrFromString(cache); err == nil {
			var buf [syscall.UNIX_PATH_MAX]uint16
			if n, err := windows.GetShortPathName(src, &buf[0], uint32(len(buf))); err == nil && n > 0 && n < uint32(len(buf)) {
				if path := filepath.Join(windows.UTF16ToString(buf[:n]), "YouYu", file); len(path) < syscall.UNIX_PATH_MAX {
					return path, nil
				}
			}
		}
	}
	// A long profile may lack an 8.3 alias but have a short redirected TEMP.
	if dir := os.TempDir(); filepath.IsAbs(dir) && len(filepath.Join(dir, file)) < syscall.UNIX_PATH_MAX {
		return filepath.Join(dir, file), nil
	}
	return "", errors.New("启动通信路径过长，请缩短 Windows 临时目录路径后重试")
}

var allowInstanceForeground = windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow")

func instanceForeground() { allowInstanceForeground.Call(^uintptr(0)) }

func lockInstance(f *os.File) (bool, error) {
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
	if errors.Is(err, windows.ERROR_LOCK_VIOLATION) {
		return false, nil
	}
	return err == nil, err
}

func staleInstanceSocket(err error) bool {
	return errors.Is(err, windows.WSAECONNREFUSED) || errors.Is(err, os.ErrNotExist)
}
