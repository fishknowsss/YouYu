package main

/*
#cgo LDFLAGS: -framework AppKit
#include <stdlib.h>
void *YYUsageIcon(const char *name, int *length);
*/
import "C"
import "unsafe"

func platformUsageIcon(name string) []byte {
	text := C.CString(name)
	defer C.free(unsafe.Pointer(text))
	var n C.int
	ptr := C.YYUsageIcon(text, &n)
	if ptr == nil {
		return nil
	}
	defer C.free(ptr)
	return C.GoBytes(ptr, n)
}
