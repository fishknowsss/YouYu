package main

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
)

func instanceIdentifier() string { return "studio.youyu.proxy" }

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
