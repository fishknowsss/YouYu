package biz

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var ipHelper = windows.NewLazySystemDLL("iphlpapi.dll")
var tcpTable = ipHelper.NewProc("GetExtendedTcpTable")
var udpTable = ipHelper.NewProc("GetExtendedUdpTable")

// MIB_TCPROW_OWNER_PID and MIB_UDPROW_OWNER_PID. Both ports are stored in
// network byte order. Only loopback listeners owned by this core qualify.
func OwnsLoopbackListeners(pid uint32, udp bool, ports ...int) bool {
	return ownsIPv4Listeners(pid, udp, false, ports...)
}

func OwnsTunnelTarget(target TunnelTarget) bool {
	if target.ProcessID == 0 || target.MixedPort == target.DNSPort ||
		target.MixedPort < 1024 || target.MixedPort > 65535 ||
		target.DNSPort < 1024 || target.DNSPort > 65535 {
		return false
	}
	return OwnsLoopbackListeners(target.ProcessID, true, target.DNSPort) &&
		ownsMixedPortListener(target.ProcessID, false, target.MixedPort) &&
		ownsMixedPortListener(target.ProcessID, true, target.MixedPort)
}

func readIPv4OwnerTable(udp bool) ([]uint32, int, int, bool) {
	proc, class := tcpTable, uintptr(3) // TCP_TABLE_OWNER_PID_LISTENER
	width, offset := 6, 1
	if udp {
		proc, class = udpTable, 1
		width, offset = 3, 0
	}
	size := uint32(4096)
	for size >= 4 && size < 16<<20 {
		buf := make([]uint32, (size+3)/4)
		result, _, _ := proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, windows.AF_INET, class, 0)
		if result == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) && int(size) > len(buf)*4 {
			continue
		}
		if result != 0 || int(buf[0]) > (len(buf)-1)/width {
			return nil, 0, 0, false
		}
		return buf, width, offset, true
	}
	return nil, 0, 0, false
}

func ownsIPv4Listeners(pid uint32, udp, allowAny bool, ports ...int) bool {
	if pid == 0 || len(ports) == 0 {
		return false
	}
	for _, port := range ports {
		if port < 1024 || port > 65535 {
			return false
		}
	}
	buf, width, offset, ok := readIPv4OwnerTable(udp)
	if !ok {
		return false
	}
	count := int(buf[0])
	for _, port := range ports {
		found := false
		for i := 0; i < count; i++ {
			row := buf[1+i*width : 1+(i+1)*width]
			raw := row[offset+1]
			if int(raw&255)<<8|int((raw>>8)&255) != port {
				continue
			}
			addr := row[offset]
			rowPID := row[width-1]
			if addr == 0x0100007f && rowPID != pid {
				return false
			}
			if rowPID == pid && (addr == 0x0100007f || (allowAny && addr == 0)) {
				found = true
			}
		}
		if !found {
			return false
		}
	}
	return true
}

func ownsMixedPortListener(pid uint32, udp bool, port int) bool {
	if pid == 0 || port < 1024 || port > 65535 {
		return false
	}
	buf, width, offset, ok := readIPv4OwnerTable(udp)
	if !ok {
		return false
	}
	var ownLoopback, ownWildcard4, otherLoopback, otherWildcard4 bool
	count := int(buf[0])
	for i := 0; i < count; i++ {
		row := buf[1+i*width : 1+(i+1)*width]
		raw := row[offset+1]
		if int(raw&255)<<8|int((raw>>8)&255) != port {
			continue
		}
		addr := row[offset]
		rowPID := row[width-1]
		switch addr {
		case 0x0100007f:
			if rowPID == pid {
				ownLoopback = true
			} else {
				otherLoopback = true
			}
		case 0:
			if rowPID == pid {
				ownWildcard4 = true
			} else {
				otherWildcard4 = true
			}
		}
	}
	if otherLoopback {
		return false
	}
	if ownLoopback {
		return true
	}
	if otherWildcard4 {
		return false
	}
	if ownWildcard4 {
		return true
	}
	return ownsIPv6WildcardListener(pid, udp, port)
}

func mixedPortOwnershipDecision(ownLoopback, ownWildcard4, otherLoopback, otherWildcard4, ownWildcard6 bool) bool {
	if otherLoopback {
		return false
	}
	if ownLoopback {
		return true
	}
	if otherWildcard4 {
		return false
	}
	if ownWildcard4 {
		return true
	}
	return ownWildcard6
}

func hasLoopbackShadowListener(port int) bool {
	if port < 1024 || port > 65535 {
		return false
	}
	for _, udp := range [...]bool{false, true} {
		buf, width, offset, ok := readIPv4OwnerTable(udp)
		if !ok {
			continue
		}
		count := int(buf[0])
		for i := 0; i < count; i++ {
			row := buf[1+i*width : 1+(i+1)*width]
			if row[offset] != 0x0100007f {
				continue
			}
			raw := row[offset+1]
			if int(raw&255)<<8|int((raw>>8)&255) == port {
				return true
			}
		}
	}
	return false
}

func isAddrFamilyUnsupported(err error) bool {
	return errors.Is(err, windows.WSAEAFNOSUPPORT) || errors.Is(err, windows.WSAEPROTONOSUPPORT)
}

func isPortRetryableError(err error) bool {
	return errors.Is(err, windows.WSAEADDRINUSE) || errors.Is(err, windows.WSAEACCES)
}

// MIB_TCP6ROW_OWNER_PID (14 uint32s) and MIB_UDP6ROW_OWNER_PID (7 uint32s).
func ownsIPv6WildcardListener(pid uint32, udp bool, port int) bool {
	if pid == 0 || port < 1024 || port > 65535 {
		return false
	}
	proc, class := tcpTable, uintptr(3)
	width := 14
	if udp {
		proc, class = udpTable, 1
		width = 7
	}
	size := uint32(4096)
	for size >= 4 && size < 16<<20 {
		buf := make([]uint32, (size+3)/4)
		result, _, _ := proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, windows.AF_INET6, class, 0)
		if result == uintptr(windows.ERROR_INSUFFICIENT_BUFFER) && int(size) > len(buf)*4 {
			continue
		}
		if result != 0 || int(buf[0]) > (len(buf)-1)/width {
			return false
		}
		for i := 0; i < int(buf[0]); i++ {
			row := buf[1+i*width : 1+(i+1)*width]
			if row[width-1] != pid || (row[0]|row[1]|row[2]|row[3]) != 0 {
				continue
			}
			raw := row[5]
			if int(raw&255)<<8|int((raw>>8)&255) == port {
				return true
			}
		}
		return false
	}
	return false
}

func ownsRuntimePorts(pid uint32, ports RuntimePorts) bool {
	return ownsRuntimePortsWithLAN(pid, ports, false)
}

func ownsRuntimePortsWithLAN(pid uint32, ports RuntimePorts, allowLan bool) bool {
	if pid == 0 || ports.ControllerPort == ports.MixedPort || ports.MixedPort == ports.DNSPort || ports.ControllerPort == ports.DNSPort {
		return false
	}
	if !allowLan {
		return OwnsLoopbackListeners(pid, false, ports.ControllerPort, ports.MixedPort) &&
			OwnsLoopbackListeners(pid, true, ports.MixedPort, ports.DNSPort)
	}
	return OwnsLoopbackListeners(pid, false, ports.ControllerPort) &&
		OwnsLoopbackListeners(pid, true, ports.DNSPort) &&
		ownsMixedPortListener(pid, false, ports.MixedPort) &&
		ownsMixedPortListener(pid, true, ports.MixedPort)
}
