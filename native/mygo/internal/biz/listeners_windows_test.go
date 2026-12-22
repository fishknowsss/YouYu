//go:build windows

package biz

import (
	"net"
	"os"
	"testing"
)

func TestWindowsOwnsTunnelTarget(t *testing.T) {
	pid := uint32(os.Getpid())

	dnsLoop, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer dnsLoop.Close()
	dnsPort := dnsLoop.LocalAddr().(*net.UDPAddr).Port

	bindPair := func(ip net.IP, tcpNet, udpNet string) (int, func()) {
		t.Helper()
		for range 16 {
			tcpL, err := net.ListenTCP(tcpNet, &net.TCPAddr{IP: ip, Port: 0})
			if err != nil {
				t.Fatal(err)
			}
			port := tcpL.Addr().(*net.TCPAddr).Port
			if port == dnsPort {
				_ = tcpL.Close()
				continue
			}
			udpL, err := net.ListenUDP(udpNet, &net.UDPAddr{IP: ip, Port: port})
			if err != nil {
				_ = tcpL.Close()
				continue
			}
			return port, func() { _ = tcpL.Close(); _ = udpL.Close() }
		}
		t.Fatal("failed to bind paired TCP+UDP port")
		return 0, nil
	}

	mixedLoop, closeLoop := bindPair(net.IPv4(127, 0, 0, 1), "tcp4", "udp4")
	defer closeLoop()
	if !OwnsTunnelTarget(TunnelTarget{ProcessID: pid, MixedPort: mixedLoop, DNSPort: dnsPort}) {
		t.Fatal("OwnsTunnelTarget rejected loopback mixed + loopback dns")
	}

	mixedAny4, closeAny4 := bindPair(net.IPv4zero, "tcp4", "udp4")
	defer closeAny4()
	if !OwnsTunnelTarget(TunnelTarget{ProcessID: pid, MixedPort: mixedAny4, DNSPort: dnsPort}) {
		t.Fatal("OwnsTunnelTarget rejected 0.0.0.0 mixed + loopback dns")
	}

	if !hasLoopbackShadowListener(mixedLoop) {
		t.Fatalf("hasLoopbackShadowListener missed active loopback port %d", mixedLoop)
	}

	dnsAny, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer dnsAny.Close()
	if OwnsTunnelTarget(TunnelTarget{ProcessID: pid, MixedPort: mixedLoop, DNSPort: dnsAny.LocalAddr().(*net.UDPAddr).Port}) {
		t.Fatal("OwnsTunnelTarget accepted wildcard DNS listener")
	}

	for _, bad := range []TunnelTarget{
		{ProcessID: 0, MixedPort: mixedLoop, DNSPort: dnsPort},
		{ProcessID: pid, MixedPort: mixedLoop, DNSPort: mixedLoop},
		{ProcessID: pid, MixedPort: 80, DNSPort: dnsPort},
		{ProcessID: pid, MixedPort: mixedLoop, DNSPort: 53},
	} {
		if OwnsTunnelTarget(bad) {
			t.Fatalf("OwnsTunnelTarget accepted invalid target %+v", bad)
		}
	}
}

func TestMixedPortOwnershipDecisionOtherWildcardPriority(t *testing.T) {
	if mixedPortOwnershipDecision(false, true, false, true, false) {
		t.Fatal("otherWildcard4 must reject ownWildcard4 when ownLoopback is absent")
	}
	if mixedPortOwnershipDecision(false, false, false, true, true) {
		t.Fatal("otherWildcard4 must reject ownWildcard6")
	}
	if !mixedPortOwnershipDecision(true, false, false, true, false) {
		t.Fatal("explicit ownLoopback without otherLoopback should be accepted")
	}
	if mixedPortOwnershipDecision(true, true, true, false, false) {
		t.Fatal("otherLoopback must always reject")
	}
}
