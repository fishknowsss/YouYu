//go:build darwin && cgo

package biz

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"
)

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
