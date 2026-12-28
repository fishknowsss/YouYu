package winapi

import (
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A callback can grow the calling goroutine's stack. Win32 keeps the original
// LPARAM for every window, so the pointed-to state must stay at a fixed address.
func EnumWindows[T any](callback uintptr, state *T) error {
	var pin runtime.Pinner
	pin.Pin(state)
	defer pin.Unpin()
	return windows.EnumWindows(callback, unsafe.Pointer(state))
}
