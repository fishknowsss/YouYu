//go:build darwin

package main

/*
#cgo CFLAGS: -mmacosx-version-min=14 -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework Security -framework ServiceManagement
#include <stdlib.h>
int YYTunnelRegistration(void);
const char *YYTunnelCall(const char *operation, int port);
*/
import "C"
import (
	"errors"
	"sync"
	"unsafe"
)

var tunnelMu sync.Mutex

func tunnelCall(op string, port int) error {
	tunnelMu.Lock()
	defer tunnelMu.Unlock()
	method := C.CString(op)
	defer C.free(unsafe.Pointer(method))
	msg := C.YYTunnelCall(method, C.int(port))
	if msg == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(msg))
	return errors.New(C.GoString(msg))
}

func tunnelRegistration() int { return int(C.YYTunnelRegistration()) }
