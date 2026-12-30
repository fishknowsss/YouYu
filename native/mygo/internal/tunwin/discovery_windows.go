package tunwin

import (
	"net"
	"unsafe"

	"golang.org/x/sys/windows"
)

var setForwardEntry = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("SetIpForwardEntry2")

// Windows adds on-link discovery routes independently of auto-route. Never
// change the interface metric itself: it also determines DNS preference.
func preferPhysicalDiscovery() error {
	nic, err := net.InterfaceByName("YouYu")
	if err != nil {
		return err
	}
	row := windows.MibIfRow2{InterfaceIndex: uint32(nic.Index)}
	if err := windows.GetIfEntry2Ex(windows.MibIfEntryNormalWithoutStatistics, &row); err != nil {
		return err
	}
	// sing-tun v0.4.21 generates the Wintun adapter GUID from its device name.
	id, err := windows.GUIDFromString("{a13e5a79-4e6a-e830-ccb6-e6c361d9224d}")
	if err != nil || row.InterfaceGuid != id || row.InterfaceLuid == 0 || windows.UTF16ToString(row.Alias[:]) != "YouYu" {
		return errPeer
	}
	var table *windows.MibIpForwardTable2
	if err := windows.GetIpForwardTable2(windows.AF_UNSPEC, &table); err != nil {
		return err
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	return lowerDiscoveryPriority(table.Rows(), row.InterfaceLuid, func(route *windows.MibIpForwardRow2) error {
		status, _, _ := setForwardEntry.Call(uintptr(unsafe.Pointer(route)))
		if status != 0 {
			return windows.Errno(status)
		}
		return nil
	})
}

func lowerDiscoveryPriority(routes []windows.MibIpForwardRow2, luid uint64, set func(*windows.MibIpForwardRow2) error) error {
	var firstErr error
	var multicast4 bool
	for _, route := range routes {
		if luid == 0 || route.InterfaceLuid != luid || route.Protocol != windows.MIB_IPPROTO_LOCAL {
			continue
		}
		p := route.DestinationPrefix
		switch p.Prefix.Family {
		case windows.AF_INET:
			addr := (*windows.RawSockaddrInet4)(unsafe.Pointer(&p.Prefix)).Addr
			if p.PrefixLength == 4 && addr == [4]byte{224} {
				multicast4 = true
			} else if p.PrefixLength != 32 || addr != [4]byte{255, 255, 255, 255} {
				continue
			}
		case windows.AF_INET6:
			if p.PrefixLength != 8 || (*windows.RawSockaddrInet6)(unsafe.Pointer(&p.Prefix)).Addr != [16]byte{0xff} {
				continue
			}
		default:
			continue
		}
		if route.Metric >= 4096 {
			continue
		}
		route.Metric = 4096
		if err := set(&route); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr == nil && !multicast4 {
		return errNotReady
	}
	return firstErr
}
