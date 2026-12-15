package biz

import (
	"golang.org/x/sys/windows"
	"unsafe"
)

var ipHelper = windows.NewLazySystemDLL("iphlpapi.dll")
var tcpTable = ipHelper.NewProc("GetExtendedTcpTable")
var udpTable = ipHelper.NewProc("GetExtendedUdpTable")

// MIB_TCPROW_OWNER_PID and MIB_UDPROW_OWNER_PID. Both ports are stored in
// network byte order. Only loopback listeners owned by this core qualify.
func OwnsLoopbackListener(pid uint32, port int, udp bool) bool {
	if pid == 0 || port < 1024 || port > 65535 {
		return false
	}
	proc, class := tcpTable, uintptr(3) // TCP_TABLE_OWNER_PID_LISTENER
	width, offset := 6, 1
	if udp {
		proc, class = udpTable, 1
		width, offset = 3, 0
	}
	var size uint32
	result, _, _ := proc.Call(0, uintptr(unsafe.Pointer(&size)), 0, windows.AF_INET, class, 0)
	if result != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
		return false
	}
	for size >= 4 && size < 16<<20 {
		buf := make([]uint32, (size+3)/4)
		result, _, _ = proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, windows.AF_INET, class, 0)
		if result == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) && int(size) > len(buf)*4 {
			continue
		}
		if result != 0 || int(buf[0]) > (len(buf)-1)/width {
			return false
		}
		for i := 0; i < int(buf[0]); i++ {
			row := buf[1+i*width : 1+(i+1)*width]
			raw := row[offset+1]
			value := int(raw&255)<<8 | int((raw>>8)&255)
			if row[width-1] == pid && row[offset] == 0x0100007f && value == port {
				return true
			}
		}
		return false
	}
	return false
}

func (*windowsPlatformAdapter) ownsPorts(pid uint32, ports RuntimePorts) bool {
	return OwnsLoopbackListener(pid, ports.ControllerPort, false) &&
		OwnsLoopbackListener(pid, ports.MixedPort, false) && OwnsLoopbackListener(pid, ports.MixedPort, true) &&
		OwnsLoopbackListener(pid, ports.DNSPort, true)
}
