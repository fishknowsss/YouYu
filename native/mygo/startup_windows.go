package main

import "golang.org/x/sys/windows"

func showStartupError(text string) {
	title, _ := windows.UTF16PtrFromString("YouYu")
	message, _ := windows.UTF16PtrFromString(text)
	_, _ = windows.MessageBox(0, message, title, windows.MB_OK|windows.MB_ICONERROR)
}
