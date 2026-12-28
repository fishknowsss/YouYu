package install

import (
	"errors"
	"time"

	"golang.org/x/sys/windows"
)

func lock(string) (func(), error) {
	// Let a short background pass yield to a foreground installer.
	deadline := time.Now().Add(750 * time.Millisecond)
	for {
		release, err := tryLock()
		if err == nil || time.Now().After(deadline) {
			return release, err
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func tryLock() (func(), error) {
	name, _ := windows.UTF16PtrFromString(`Local\YouYu.Desktop.Setup.v2`)
	h, err := windows.CreateMutex(nil, false, name)
	if err != nil {
		if h != 0 {
			_ = windows.CloseHandle(h)
		}
		return nil, errors.New("安装程序正在运行")
	}
	return func() { _ = windows.CloseHandle(h) }, nil
}
