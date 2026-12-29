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

	mixedLoop, closeLoop := bindTestPortPair(t, net.IPv4(127, 0, 0, 1), dnsPort)
	defer closeLoop()
	if !OwnsTunnelTarget(TunnelTarget{ProcessID: pid, MixedPort: mixedLoop, DNSPort: dnsPort}) {
		t.Fatal("OwnsTunnelTarget rejected loopback mixed + loopback dns")
	}

	mixedAny4, closeAny4 := bindTestPortPair(t, net.IPv4zero, dnsPort, mixedLoop)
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
	noFallback := func() bool {
		t.Fatal("IPv4 already decided ownership")
		return false
	}
	if mixedPortOwnershipDecision(false, true, false, true, noFallback) {
		t.Fatal("otherWildcard4 must reject ownWildcard4 when ownLoopback is absent")
	}
	if mixedPortOwnershipDecision(false, false, false, true, noFallback) {
		t.Fatal("otherWildcard4 must reject ownWildcard6")
	}
	if !mixedPortOwnershipDecision(true, false, false, true, noFallback) {
		t.Fatal("explicit ownLoopback without otherLoopback should be accepted")
	}
	if mixedPortOwnershipDecision(true, true, true, false, noFallback) {
		t.Fatal("otherLoopback must always reject")
	}
	for _, owner := range []bool{true, false} {
		if mixedPortOwnershipDecision(false, false, false, false, func() bool { return owner }) != owner {
			t.Fatal("missing IPv4 listener must check IPv6 wildcard ownership")
		}
	}
}
