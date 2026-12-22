//go:build darwin && cgo

package biz

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"
)

func TestDarwinOwnsTunnelTarget(t *testing.T) {
	pid := uint32(os.Getpid())

	// DNS strictly locked to 127.0.0.1 UDP.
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

	// 1. Loopback mixed + loopback DNS -> allowed.
	mixedLoop, closeLoop := bindPair(net.IPv4(127, 0, 0, 1), "tcp4", "udp4")
	defer closeLoop()
	if !OwnsTunnelTarget(TunnelTarget{ProcessID: pid, MixedPort: mixedLoop, DNSPort: dnsPort}) {
		t.Fatal("OwnsTunnelTarget rejected loopback mixed + loopback dns")
	}

	// 2. Wildcard 0.0.0.0 mixed + loopback DNS -> allowed.
	mixedAny4, closeAny4 := bindPair(net.IPv4zero, "tcp4", "udp4")
	defer closeAny4()
	if !OwnsTunnelTarget(TunnelTarget{ProcessID: pid, MixedPort: mixedAny4, DNSPort: dnsPort}) {
		t.Fatal("OwnsTunnelTarget rejected 0.0.0.0 mixed + loopback dns")
	}

	// 3. Wildcard [::] mixed + loopback DNS -> allowed.
	mixedAny6, closeAny6 := bindPair(net.IPv6unspecified, "tcp6", "udp6")
	defer closeAny6()
	if !OwnsTunnelTarget(TunnelTarget{ProcessID: pid, MixedPort: mixedAny6, DNSPort: dnsPort}) {
		t.Fatal("OwnsTunnelTarget rejected [::] mixed + loopback dns")
	}

	// 4. Wildcard DNS must be rejected (DNS strictly locked to 127.0.0.1).
	dnsAny, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer dnsAny.Close()
	if OwnsTunnelTarget(TunnelTarget{ProcessID: pid, MixedPort: mixedLoop, DNSPort: dnsAny.LocalAddr().(*net.UDPAddr).Port}) {
		t.Fatal("OwnsTunnelTarget accepted wildcard DNS listener")
	}

	// 5. Invalid targets rejected.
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

// Force a collision after allocation. An unrelated listener must not receive
// even the initial version probe, whether or not it would accept the request.
func TestLiveMacPortCollision(t *testing.T) {
	s, f := localDelivery(t)
	st, err := s.settings.Read()
	if err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	occupied := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer occupied.Close()
	ports, err := AllocateDistinctRuntimePorts()
	if err != nil {
		t.Fatal(err)
	}
	ports.ControllerPort = occupied.Listener.Addr().(*net.TCPAddr).Port
	m := s.mihomo
	candidate, err := m.prepareConfiguration(t.Context(), st, nil, ports, startupSubscription, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	_, err = m.launch(ctx, st, ports, candidate)
	m.mu.Lock()
	child := m.cmd != nil
	m.mu.Unlock()
	if err == nil || requests.Load() != 0 || child || m.Ports() != (RuntimePorts{}) {
		t.Fatalf("controller conflict: error=%v, unrelated requests=%d, child=%t", err, requests.Load(), child)
	}
	callSnapshot(t, s, "start", "[]")
	f.forward(t, s)
	pid, active := m.tunnelTarget().ProcessID, m.Ports()
	if !ownsRuntimePorts(pid, active) {
		t.Fatal("missing live listeners")
	}
	for _, field := range []*int{&active.MixedPort, &active.DNSPort, &active.ControllerPort} {
		before := *field
		*field = ports.ControllerPort
		if ownsRuntimePorts(pid, active) {
			t.Fatal("accepted a port held by the fixture instead of the core")
		}
		*field = before
	}
}

type macCoreLease struct {
	PlatformAdapter
	release func()
}

func (p *macCoreLease) StartChildProcess(cmd *exec.Cmd) (func(), error) {
	release, err := p.PlatformAdapter.StartChildProcess(cmd)
	p.release = release
	return release, err
}

func TestLiveMacOwnerExit(t *testing.T) {
	s, f := localDelivery(t)
	m := s.mihomo
	owner := &macCoreLease{PlatformAdapter: m.platform}
	m.platform = owner
	callSnapshot(t, s, "start", "[]")
	f.forward(t, s)
	m.mu.Lock()
	done := m.done
	m.mu.Unlock()
	// The OS closes this writer even on an uncatchable desktop exit.
	owner.release()
	select {
	case <-done:
		if m.IsRunning() || m.Ports() != (RuntimePorts{}) {
			t.Fatal("orphan listener published after owner exit")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("orphaned core did not exit")
	}
}
