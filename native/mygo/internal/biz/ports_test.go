package biz

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

func bindTestPortPair(t *testing.T, ip net.IP, exclude ...int) (int, func()) {
	t.Helper()
	tcpNet, udpNet := "tcp4", "udp4"
	if ip.To4() == nil {
		tcpNet, udpNet = "tcp6", "udp6"
	}
	// Windows can assign a whole run of TCP numbers that are busy on UDP.
	// Spread candidates across the dynamic range, keeping both sockets open.
	var lastErr error
	for range 16 {
		port := randomPreferredPort(exclude)
		if slices.Contains(exclude, port) {
			continue
		}
		tcp, err := net.ListenTCP(tcpNet, &net.TCPAddr{IP: ip, Port: port})
		if err != nil {
			lastErr = err
			continue
		}
		udp, err := net.ListenUDP(udpNet, &net.UDPAddr{IP: ip, Port: port})
		if err != nil {
			_ = tcp.Close()
			lastErr = err
			continue
		}
		return port, func() { _ = tcp.Close(); _ = udp.Close() }
	}
	t.Fatalf("no free TCP and UDP pair on %s: %v", ip, lastErr)
	return 0, nil
}

func TestPortPairFixtureReservesBothProtocols(t *testing.T) {
	ip := net.IPv4(127, 0, 0, 1)
	port, release := bindTestPortPair(t, ip)
	defer release()
	if l, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: ip, Port: port}); err == nil {
		l.Close()
		t.Fatal("fixture left TCP free")
	}
	if l, err := net.ListenUDP("udp4", &net.UDPAddr{IP: ip, Port: port}); err == nil {
		l.Close()
		t.Fatal("fixture left UDP free")
	}
}

// Verify preferred 10240-32000 range selection, avoidance of mainstream ports,
// OS fallback after sustained conflicts, and complete socket release.
func TestRuntimePortsBothSequencesBlocked(t *testing.T) {
	var held []io.Closer
	var preferred, osFallback int
	var fromOS bool
	bind := func(network string, port int) (io.Closer, int, error) {
		l, n, err := listenRuntimePort(network, port)
		if err == nil {
			held = append(held, l)
		}
		return l, n, err
	}
	choose := func(network string, hint int) (io.Closer, int, error) {
		fromOS = hint == 0
		if fromOS {
			osFallback++
		} else {
			preferred++
			if !isPreferredAutoPort(hint) {
				t.Fatalf("unexpected auto port outside preferred 10240-32000 range: %d", hint)
			}
		}
		return bind(network, hint)
	}
	match := func(network string, port int) (io.Closer, int, error) {
		if !fromOS && preferred <= 8 {
			// Force preferred-range conflicts until OS fallback kicks in.
			if blocker, _, err := listenRuntimePort(network, port); err == nil {
				defer blocker.Close()
			}
		}
		return bind(network, port)
	}
	p, err := allocateRuntimePorts(true, choose, match)
	if err != nil || preferred < 8 || osFallback < 1 || preferred+osFallback > 32 {
		t.Fatalf("preferred=%d osFallback=%d ports=%v err=%v", preferred, osFallback, p, err)
	}
	if p.MixedPort == p.DNSPort || p.MixedPort == p.ControllerPort || p.ControllerPort == p.DNSPort {
		t.Fatalf("ports overlapped: %v", p)
	}
	for _, l := range held {
		if err := l.Close(); !errors.Is(err, net.ErrClosed) {
			t.Fatal("reservation survived handoff", err)
		}
	}

	// Normal clean allocation stays strictly inside 10240-32000.
	clean, err := AllocateDistinctRuntimePorts()
	if err != nil {
		t.Fatal(err)
	}
	for _, port := range []int{clean.MixedPort, clean.ControllerPort, clean.DNSPort} {
		if !isPreferredAutoPort(port) {
			t.Fatalf("clean auto allocation chose port outside 10240-32000: %d (%+v)", port, clean)
		}
	}
}

func TestAutomaticPortHistory(t *testing.T) {
	m := NewMihomoProcess("", t.TempDir(), nil, nil, nil)
	if err := os.MkdirAll(m.workDir(), 0700); err != nil {
		t.Fatal(err)
	}
	if m.firstAutoPort != 7890 || m.lastAutoPort() != 0 {
		t.Fatal("unexpected first launch preference")
	}
	for _, port := range []int{7890, 21404, 49155, 65535, 11434} {
		m.rememberAutoPort(port)
		if m.lastAutoPort() != port {
			t.Fatal("lost previous automatic port", port)
		}
	}
	for _, bad := range []string{"65536", "80", "-1", "123456", "abc"} {
		if err := os.WriteFile(filepath.Join(m.workDir(), "auto-port"), []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if m.lastAutoPort() != 0 {
			t.Fatal("accepted invalid port", bad)
		}
	}
	saved := allocateRuntimePortsFn
	defer func() { allocateRuntimePortsFn = saved }()
	failure := errors.New("no controller available")
	allocateRuntimePortsFn = func(custom int, lan bool, used ...int) (RuntimePorts, error) {
		if custom != 7890 {
			t.Fatal("unexpected fallback for controller error")
		}
		return RuntimePorts{}, failure
	}
	var lease startPortLease
	defer lease.release()
	if _, err := lease.automatic(7890, false); !errors.Is(err, failure) {
		t.Fatal(err)
	}
}

func TestLiveProxyPortReuseAndConflict(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "proxies: [{name: Local, type: direct}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [Local]}]\nrules: [\"MATCH,节点选择\"]\n")
	}))
	t.Cleanup(server.Close)
	s, _ := realCore(t)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = server.URL+"/sub", "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	if snap := callSnapshot(t, s, "start", "[]"); snap.Network.PortChange != nil {
		t.Fatal("spurious port change")
	}
	first := s.MixedPort()
	callSnapshot(t, s, "stop", "[]")
	callSnapshot(t, s, "start", "[]")
	if first != s.MixedPort() || s.mihomo.lastAutoPort() != first {
		t.Fatal("lost cached client proxy", first, s.MixedPort())
	}
	callSnapshot(t, s, "stop", "[]")
	// An occupied hint is disposable. A user-selected port is never silently replaced.
	busy, release := bindTestPortPair(t, net.IPv4(127, 0, 0, 1), first)
	defer release()
	if err := os.WriteFile(filepath.Join(s.mihomo.workDir(), "auto-port"), []byte(strconv.Itoa(busy)), 0600); err != nil {
		t.Fatal(err)
	}
	changed := callSnapshot(t, s, "start", "[]")
	if change := changed.Network.PortChange; change == nil || change.Previous != busy || change.ID <= 0 {
		t.Fatal("missing conflict notice", change)
	}
	if changed.Network.MixedPort != s.MixedPort() || s.MixedPort() == busy || s.mihomo.lastAutoPort() != s.MixedPort() {
		t.Fatal("occupied port not replaced")
	}
	fixed := callSnapshot(t, s, "saveSettings", fmt.Sprintf(`[{"customMixedPort":%d},"advanced-save"]`, s.MixedPort()))
	if fixed.Network.PortChange != nil || fixed.Features.CustomMixedPort != s.MixedPort() {
		t.Fatal("stale conflict or pin failed")
	}
	callSnapshot(t, s, "stop", "[]")
	st.CustomMixedPort = busy
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Dispatch(t.Context(), "start", nil); err == nil || s.MixedPort() != 0 {
		t.Fatal("ignored explicit conflict", err)
	}
}

func TestOverlappingLaunchesReserveAllListenersUntilAdmission(t *testing.T) {
	var first, second startPortLease
	defer first.release()
	defer second.release()
	ports, err := first.allocate(0, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, port := range first {
		if _, err := AllocateRuntimePorts(port, false); err == nil {
			t.Fatalf("repair could probe pending port %d", port)
		}
		if _, err := second.allocate(port, false); err == nil {
			t.Fatalf("launch could probe pending port %d", port)
		}
	}
	if _, err := second.allocate(0, false); err != nil {
		t.Fatal(err)
	}
	for _, port := range second {
		if slices.Contains(first[:], port) {
			t.Fatal("startup overlap", port)
		}
	}
	first.release()
	again, err := second.allocate(ports.DNSPort, false)
	if err != nil || again.MixedPort != ports.DNSPort {
		t.Fatal("abandoned port not released", err)
	}
}

func TestAllowLanCustomPortRejectsLoopbackOccupancy(t *testing.T) {
	tcpBlocker, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer tcpBlocker.Close()
	tcpPort := tcpBlocker.Addr().(*net.TCPAddr).Port
	if err := checkMixedPortAvailable(tcpPort, true); err == nil {
		t.Fatalf("AllowLan port check missed occupied 127.0.0.1 TCP port %d", tcpPort)
	}

	udpBlocker, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 0})
	if err != nil {
		t.Fatal(err)
	}
	defer udpBlocker.Close()
	udpPort := udpBlocker.LocalAddr().(*net.UDPAddr).Port
	if err := checkMixedPortAvailable(udpPort, true); err == nil {
		t.Fatalf("AllowLan port check missed occupied 127.0.0.1 UDP port %d", udpPort)
	}

	if v6Blocker, err := net.ListenTCP("tcp6", &net.TCPAddr{IP: net.IPv6unspecified, Port: 0}); err == nil {
		defer v6Blocker.Close()
		v6Port := v6Blocker.Addr().(*net.TCPAddr).Port
		if err := checkMixedPortAvailable(v6Port, true); err == nil {
			t.Fatalf("AllowLan port check missed occupied [::] TCP port %d", v6Port)
		}
	}
}
