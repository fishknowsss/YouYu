package biz

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var ipHelper = windows.NewLazySystemDLL("iphlpapi.dll")
var tcpTable = ipHelper.NewProc("GetExtendedTcpTable")
var udpTable = ipHelper.NewProc("GetExtendedUdpTable")

// MIB_TCPROW_OWNER_PID and MIB_UDPROW_OWNER_PID. Both ports are stored in
// network byte order. Only loopback listeners owned by this core qualify.
func OwnsLoopbackListeners(pid uint32, udp bool, ports ...int) bool {
	if pid == 0 || len(ports) == 0 {
		return false
	}
	for _, port := range ports {
		if port < 1024 || port > 65535 {
			return false
		}
	}
	proc, class := tcpTable, uintptr(3) // TCP_TABLE_OWNER_PID_LISTENER
	width, offset := 6, 1
	if udp {
		proc, class = udpTable, 1
		width, offset = 3, 0
	}
	// Most desktops fit in a single call. Let Windows request a larger
	// buffer only when needed, once per protocol instead of per port.
	size := uint32(4096)
	for size >= 4 && size < 16<<20 {
		buf := make([]uint32, (size+3)/4)
		result, _, _ := proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, windows.AF_INET, class, 0)
		if result == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) && int(size) > len(buf)*4 {
			continue
		}
		if result != 0 || int(buf[0]) > (len(buf)-1)/width {
			return false
		}
		for _, port := range ports {
			found := false
			for i := 0; i < int(buf[0]); i++ {
				row := buf[1+i*width : 1+(i+1)*width]
				if row[width-1] != pid || row[offset] != 0x0100007f {
					continue
				}
				raw := row[offset+1]
				if int(raw&255)<<8|int((raw>>8)&255) == port {
					found = true
					break
				}
			}
			if !found {
				return false
			}
		}
		return true
	}
	return false
}

func (*windowsPlatformAdapter) ownsPorts(pid uint32, ports RuntimePorts) bool {
	return OwnsLoopbackListeners(pid, false, ports.ControllerPort, ports.MixedPort) &&
		OwnsLoopbackListeners(pid, true, ports.MixedPort, ports.DNSPort)
}
