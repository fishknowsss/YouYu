package install

import (
	"errors"
	"golang.org/x/sys/windows"
)

func lock(string) (func(), error) {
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
