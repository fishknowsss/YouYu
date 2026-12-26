//go:build darwin

package main

/*
#cgo LDFLAGS: -framework CoreText
#include <stdlib.h>
void *YYSpeedIcon(const void *icon, int length, const char *down, const char *up, int *size);
*/
import "C"
import "unsafe"

func menuBarSpeedIcon(down, up string) []byte {
	download, upload := C.CString(down), C.CString(up)
	defer C.free(unsafe.Pointer(download))
	defer C.free(unsafe.Pointer(upload))
	var size C.int
	png := C.YYSpeedIcon(unsafe.Pointer(&menuBarIcon[0]), C.int(len(menuBarIcon)), download, upload, &size)
	if png == nil {
		return nil
	}
	defer C.free(png)
	return C.GoBytes(png, size)
}
