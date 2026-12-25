//go:build darwin && cgo

package biz

/*
#include <arpa/inet.h>
#include <libproc.h>
#include <netinet/in.h>
#include <stdlib.h>
#include <sys/socket.h>

// Query only the child we launched, once at admission. Never inspect another
// process's arguments or parse localized output from a system utility.
static int yyOwnsRuntimePorts(int pid, int controller, int mixed, int dns, int allowLan) {
    int size = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, NULL, 0);
    if (size <= 0 || size > 1024 * 1024) return 0;
    size += 16 * sizeof(struct proc_fdinfo);
    struct proc_fdinfo *fds = malloc(size);
    if (!fds) return 0;
    int n = proc_pidinfo(pid, PROC_PIDLISTFDS, 0, fds, size);
    int want = controller > 0 ? 15 : 14;
    int mask = 0;
    for (int i = 0; i < n / (int)sizeof(*fds) && mask != want; ++i) {
        if (fds[i].proc_fdtype != PROX_FDTYPE_SOCKET) continue;
        struct socket_fdinfo info;
        if (proc_pidfdinfo(pid, fds[i].proc_fd, PROC_PIDFDSOCKETINFO, &info, sizeof(info)) != sizeof(info)) continue;
        struct socket_info *s = &info.psi;
        if (s->soi_family != AF_INET && !(allowLan && s->soi_family == AF_INET6)) continue;
        const struct in_sockinfo *in;
        if (s->soi_kind == SOCKINFO_TCP && s->soi_proto.pri_tcp.tcpsi_state == TSI_S_LISTEN) {
            in = &s->soi_proto.pri_tcp.tcpsi_ini;
        } else if (s->soi_kind == SOCKINFO_IN && s->soi_protocol == IPPROTO_UDP) {
            in = &s->soi_proto.pri_in;
        } else {
            continue;
        }
        int isLoopback4 = (s->soi_family == AF_INET && ntohl(in->insi_laddr.ina_46.i46a_addr4.s_addr) == INADDR_LOOPBACK);
        int isWildcard = (s->soi_family == AF_INET && ntohl(in->insi_laddr.ina_46.i46a_addr4.s_addr) == INADDR_ANY) ||
                         (s->soi_family == AF_INET6 && IN6_IS_ADDR_UNSPECIFIED(&in->insi_laddr.ina_6));
        int port = ntohs((uint16_t)in->insi_lport);
        if (s->soi_kind == SOCKINFO_TCP) {
            if (controller > 0 && isLoopback4 && port == controller) mask |= 1;
            if ((isLoopback4 || (allowLan && isWildcard)) && port == mixed) mask |= 2;
        } else {
            if ((isLoopback4 || (allowLan && isWildcard)) && port == mixed) mask |= 4;
            if (isLoopback4 && port == dns) mask |= 8;
        }
    }
    free(fds);
    return mask == want;
}
*/
import "C"

import (
	"errors"
	"syscall"
)

func OwnsTunnelTarget(target TunnelTarget) bool {
	if target.ProcessID == 0 || target.ProcessID > 1<<31-1 || target.MixedPort == target.DNSPort ||
		target.MixedPort < 1024 || target.MixedPort > 65535 ||
		target.DNSPort < 1024 || target.DNSPort > 65535 {
		return false
	}
	return C.yyOwnsRuntimePorts(C.int(target.ProcessID), 0, C.int(target.MixedPort), C.int(target.DNSPort), 1) != 0
}

func hasLoopbackShadowListener(int) bool { return false }

func isAddrFamilyUnsupported(err error) bool {
	return errors.Is(err, syscall.EAFNOSUPPORT) || errors.Is(err, syscall.EPROTONOSUPPORT)
}

func isPortRetryableError(err error) bool {
	return errors.Is(err, syscall.EADDRINUSE) || errors.Is(err, syscall.EACCES)
}

func ownsRuntimePorts(pid uint32, p RuntimePorts) bool {
	return ownsRuntimePortsWithLAN(pid, p, false)
}

func ownsRuntimePortsWithLAN(pid uint32, p RuntimePorts, allowLan bool) bool {
	if pid == 0 || pid > 1<<31-1 || p.ControllerPort == p.MixedPort || p.MixedPort == p.DNSPort || p.ControllerPort == p.DNSPort {
		return false
	}
	for _, port := range [...]int{p.ControllerPort, p.MixedPort, p.DNSPort} {
		if port < 1024 || port > 65535 {
			return false
		}
	}
	lanFlag := C.int(0)
	if allowLan {
		lanFlag = 1
	}
	return C.yyOwnsRuntimePorts(C.int(pid), C.int(p.ControllerPort), C.int(p.MixedPort), C.int(p.DNSPort), lanFlag) != 0
}
