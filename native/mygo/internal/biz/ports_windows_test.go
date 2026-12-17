package biz

import (
	"errors"
	"io"
	"net"
	"testing"

	"golang.org/x/sys/windows"
)

// Reproduce a run of TCP candidates whose UDP numbers are all occupied,
// without depending on the machine's port ranges or changing any settings.
func TestWindowsRuntimePortsBlockedUDP(t *testing.T) {
	var conflicts, udpChoices, tcpChoices int
	ports, err := allocateRuntimePorts(true, func(network string, port int) (io.Closer, int, error) {
		l, n, err := listenRuntimePort(network, port)
		if err != nil {
			return nil, 0, err
		}
		if network == "tcp4" {
			tcpChoices++
		} else {
			udpChoices++
		}
		return l, n, nil
	}, func(network string, port int) (io.Closer, int, error) {
		if network == "udp4" {
			conflicts++
			// If the port was not already busy, reserve it for this bind only.
			if blocker, _, e := listenRuntimePort(network, port); e == nil {
				defer blocker.Close()
			}
		}
		return listenRuntimePort(network, port)
	})
	if err != nil {
		t.Fatalf("%d conflicts, %d UDP choices: %v", conflicts, udpChoices, err)
	}
	if conflicts == 0 || udpChoices < 2 || tcpChoices != conflicts+1 {
		t.Fatalf("expected two UDP pairs and a TCP controller: conflicts=%d udp=%d tcp=%d", conflicts, udpChoices, tcpChoices)
	}
	// Both services need the same number on both transports. The controller
	// needs TCP only. All five sockets must be available at handoff.
	for _, port := range []int{ports.MixedPort, ports.ControllerPort, ports.DNSPort} {
		if port < 1024 || port > 65535 {
			t.Fatalf("bad port %d", port)
		}
		l, _, err := listenRuntimePort("tcp4", port)
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		if port != ports.ControllerPort {
			u, _, err := listenRuntimePort("udp4", port)
			if err != nil {
				t.Fatal(err)
			}
			defer u.Close()
		}
	}
}

func TestWindowsRuntimePortsExhaustion(t *testing.T) {
	var held []io.Closer
	var tcp, udp int
	ports, err := allocateRuntimePorts(true, func(network string, hint int) (io.Closer, int, error) {
		if network == "tcp4" {
			tcp++
		} else {
			udp++
		}
		l, n, err := listenRuntimePort(network, hint)
		if err == nil {
			held = append(held, l)
		}
		return l, n, err
	}, func(string, int) (io.Closer, int, error) {
		return nil, 0, windows.WSAEADDRINUSE
	})
	if err == nil || ports != (RuntimePorts{}) || tcp != 16 || udp != 16 {
		t.Errorf("unexpected budget or partial ports: tcp=%d udp=%d ports=%v err=%v", tcp, udp, ports, err)
	}
	for _, l := range held {
		if err := l.Close(); !errors.Is(err, net.ErrClosed) {
			t.Fatal("candidate was left open", err)
		}
	}
}

func TestWindowsRuntimePortsNoPartialHandoff(t *testing.T) {
	// A failure to obtain a new OS-assigned port is terminal even after
	// one complete pair. All earlier reservations must be released.
	var held []io.Closer
	paired := false
	bind := func(network string, port int) (io.Closer, int, error) {
		l, n, err := listenRuntimePort(network, port)
		if err == nil {
			held = append(held, l)
		}
		return l, n, err
	}
	ports, err := allocateRuntimePorts(true, func(network string, port int) (io.Closer, int, error) {
		if paired {
			if network != "tcp4" || port != 0 {
				t.Fatal("expected a TCP controller")
			}
			return nil, 0, windows.WSAENOBUFS
		}
		return bind(network, port)
	}, func(network string, port int) (io.Closer, int, error) {
		l, n, err := bind(network, port)
		paired = err == nil
		return l, n, err
	})
	if !errors.Is(err, windows.WSAENOBUFS) || ports != (RuntimePorts{}) {
		t.Fatalf("unexpected partial handoff: ports=%v err=%v", ports, err)
	}
	for _, l := range held {
		if err := l.Close(); !errors.Is(err, net.ErrClosed) {
			t.Fatal("reservation survived a failed allocation", err)
		}
	}
}
