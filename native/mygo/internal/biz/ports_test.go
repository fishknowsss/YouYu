package biz

import (
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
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
		port := 49152 + rand.IntN(16384)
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

// Model two disjoint, busy stretches of OS-assigned numbers on Windows.
// Keep the sockets real and confirm every reservation is released.
func TestRuntimePortsBothSequencesBlocked(t *testing.T) {
	var held []io.Closer
	var automatic, scattered int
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
			automatic++
		} else {
			scattered++
			if hint < 49152 || hint > 65535 {
				t.Fatalf("non-dynamic port %d", hint)
			}
		}
		return bind(network, hint)
	}
	match := func(network string, port int) (io.Closer, int, error) {
		if fromOS {
			// Occupy the other transport at every OS-selected number.
			if blocker, _, err := listenRuntimePort(network, port); err == nil {
				defer blocker.Close()
			}
		}
		return bind(network, port)
	}
	p, err := allocateRuntimePorts(true, choose, match)
	if err != nil || automatic < 3 || scattered < 2 || automatic+scattered > 32 {
		t.Fatalf("automatic=%d scattered=%d ports=%v err=%v", automatic, scattered, p, err)
	}
	if p.MixedPort == p.DNSPort || p.MixedPort == p.ControllerPort || p.ControllerPort == p.DNSPort {
		t.Fatalf("ports overlapped: %v", p)
	}
	for _, l := range held {
		if err := l.Close(); !errors.Is(err, net.ErrClosed) {
			t.Fatal("reservation survived handoff", err)
		}
	}
}

func TestLiveProxyLaunchAndRestart(t *testing.T) {
	t.Parallel()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "proxies: [{name: Local, type: direct}]\nproxy-groups: [{name: 节点选择, type: select, proxies: [Local]}]\nrules: [\"MATCH,节点选择\"]\n")
	}))
	t.Cleanup(server.Close)
	s, _ := realCore(t, server.URL)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = server.URL+"/sub", "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	var launches int
	info := func(endpoint string) error {
		launches++
		if endpoint != s.proxyURL() || !strings.HasPrefix(endpoint, "http://127.0.0.1:") {
			t.Fatal("wrong proxy", endpoint)
		}
		return nil
	}
	blocked := func() {
		t.Helper()
		before := launches
		if err := s.LaunchWithProxy(info); err == nil || launches != before {
			t.Fatal("unsafe launch")
		}
	}
	blocked()
	callSnapshot(t, s, "start", "[]")
	if err := s.LaunchWithProxy(info); err != nil || launches != 1 {
		t.Fatal(err)
	}
	s.stopRequested.Store(true)
	blocked()
	s.stopRequested.Store(false)
	first := s.MixedPort()
	callSnapshot(t, s, "stop", "[]")
	blocked()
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
	callSnapshot(t, s, "start", "[]")
	if s.MixedPort() == busy || s.mihomo.lastAutoPort() != s.MixedPort() {
		t.Fatal("occupied port not replaced")
	}
	callSnapshot(t, s, "setMode", `["direct"]`)
	blocked()
	callSnapshot(t, s, "stop", "[]")
	st.CustomMixedPort = busy
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Dispatch(t.Context(), "start", nil); err == nil || s.MixedPort() != 0 {
		t.Fatal("ignored explicit conflict", err)
	}
}
