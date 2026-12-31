// SPDX-License-Identifier: GPL-3.0-only
package statistic

import (
	"encoding/binary"
	"net/netip"
	"os"
	"sync"
	"syscall"
	"time"
	"unsafe"

	C "github.com/metacubex/mihomo/constant"
	"golang.org/x/sys/unix"
)

// Some macOS builds only expose the caller's sockets in pcblist_n. Resolve
// local peers with libproc, on one worker, never on the forwarding goroutine.
// The kernel enforces access to each descriptor. Unresolved peers stay unknown.
type peer struct {
	ip           netip.Addr
	port, remote uint16
	proto        byte
	meter        *desktopMeter
}

var lookups = make(chan peer, 256)
var startOwner sync.Once

func init() {
	resolvePeer = func(md *C.Metadata, m *desktopMeter) {
		if os.Getuid() == 0 {
			resolveSystemPeer(md, m)
			return
		}
		p := peer{ip: md.SrcIP.Unmap(), port: md.SrcPort, remote: md.InPort, proto: syscall.IPPROTO_TCP, meter: m}
		if md.NetWork == C.UDP {
			p.proto = syscall.IPPROTO_UDP
		}
		if md.Type == C.TUN {
			p.remote = md.DstPort
		}
		startOwner.Do(func() { go matchPeers() })
		select {
		case lookups <- p:
		default:
		}
	}
}

func procInfo(op, pid, flavor, arg int, buf []byte) int {
	n, _, e := syscall.Syscall6(syscall.SYS_PROC_INFO, uintptr(op), uintptr(pid), uintptr(flavor), uintptr(arg), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if e != 0 || n > uintptr(len(buf)) {
		return 0
	}
	return int(n)
}

func matchPeers() {
	// Darwin arm64 libproc.h and sys/proc_info.h, proc_fdinfo and socket_fdinfo.
	const fdList = 1
	const socketFD = 2
	const socketInfo = 3
	var pids [16384]byte
	var fds [32768]byte
	var sock [792]byte
	var path [1024]byte
	var nextSweep time.Time
	recent := []int{os.Getppid()}
	for first := range lookups {
		pending := []peer{first}
		for n := len(lookups); n > 0; n-- {
			pending = append(pending, <-lookups)
		}
		visit := func(pid int) bool {
			if pid <= 0 || pid == os.Getpid() {
				return false
			}
			found := false
			count := procInfo(2, pid, fdList, 0, fds[:])
			for i := 0; i+8 <= count && len(pending) > 0; i += 8 {
				if binary.LittleEndian.Uint32(fds[i+4:]) != socketFD {
					continue
				}
				fd := int(binary.LittleEndian.Uint32(fds[i:]))
				if procInfo(3, pid, socketInfo, fd, sock[:]) != len(sock) {
					continue
				}
				port := binary.BigEndian.Uint16(sock[268:])
				for j := len(pending) - 1; j >= 0; j-- {
					p := pending[j]
					if port != p.port || sock[180] != p.proto || p.proto == syscall.IPPROTO_TCP && p.remote != 0 && binary.BigEndian.Uint16(sock[264:]) != p.remote {
						continue
					}
					var addr netip.Addr
					switch sock[184] {
					case syscall.AF_INET:
						addr = netip.AddrFrom4([4]byte(sock[324:328]))
					case syscall.AF_INET6:
						addr = netip.AddrFrom16([16]byte(sock[312:328])).Unmap()
					default:
						continue
					}
					if p.ip != addr {
						continue
					}
					// PROC_PIDPATHINFO fills a NUL-terminated buffer and can return zero on success.
					clear(path[:])
					procInfo(2, pid, 11, 0, path[:])
					if path[0] != 0 {
						name := applicationName("", unix.ByteSliceToString(path[:]))
						if name != "" {
							p.meter.resolved.Store(&name)
							found = true
						}
					}
					pending = append(pending[:j], pending[j+1:]...)
				}
			}
			return found
		}
		for _, pid := range recent {
			if len(pending) == 0 {
				break
			}
			visit(pid)
		}
		if len(pending) == 0 || time.Now().Before(nextSweep) {
			continue
		}
		nextSweep = time.Now().Add(time.Second)
		// PROC_UID_ONLY. Never enumerate other accounts or try to elevate.
		n := procInfo(1, 4, os.Getuid(), 0, pids[:])
		for i := 0; i+4 <= n && len(pending) > 0; i += 4 {
			pid := int(binary.LittleEndian.Uint32(pids[i:]))
			if visit(pid) {
				recent = append([]int{pid}, recent[:min(11, len(recent))]...)
			}
		}
	}
}
