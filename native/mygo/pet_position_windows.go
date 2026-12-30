package main

import (
	"strings"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

var enumPetDevices = desktopUser32.NewProc("EnumDisplayDevicesW")

func displayDeviceID(display mygo.Display) string {
	name, err := windows.UTF16PtrFromString(display.Label)
	if err != nil || display.Label == "" {
		return ""
	}
	var device struct {
		size        uint32
		name        [32]uint16
		description [128]uint16
		flags       uint32
		id, key     [128]uint16
	}
	// EDD_GET_DEVICE_INTERFACE_NAME asks for the monitor, not the adapter's DISPLAY number.
	for i := uintptr(0); ; i++ {
		device.size = uint32(unsafe.Sizeof(device))
		if ok, _, _ := enumPetDevices.Call(uintptr(unsafe.Pointer(name)), i, uintptr(unsafe.Pointer(&device)), 1); ok == 0 {
			return ""
		}
		if device.flags&1 != 0 && device.id[0] != 0 {
			return strings.ToLower(windows.UTF16ToString(device.id[:]))
		}
	}
}
