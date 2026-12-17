package biz

import (
	"errors"
	"io"
	"net"
	"testing"
)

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
