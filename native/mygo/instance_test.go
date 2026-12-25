package main

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func instanceFixture(t *testing.T) (string, string) {
	t.Helper()
	root, err := os.MkdirTemp("", "yy-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	return root, filepath.Join(root, "i.sock")
}

func TestInstanceDelivery(t *testing.T) {
	dir, socket := instanceFixture(t)
	var calls atomic.Int32
	s, err := openInstance(dir, socket, []string{}, func(args []string) bool { calls.Add(1); return true })
	if err != nil || s == nil {
		t.Fatal("cannot start isolated instance", err)
	}
	defer s.close()
	result := make(chan error, 1)
	go func() {
		next, e := openInstance(dir, socket, []string{}, nil)
		if next != nil {
			next.close()
			t.Error("second owner")
		}
		result <- e
	}()
	select {
	case <-result:
		t.Fatal("acknowledged before desktop was ready")
	case <-time.After(50 * time.Millisecond):
	}
	close(s.ready)
	if err = <-result; err != nil || calls.Load() != 1 {
		t.Fatal("cold handoff", err, calls.Load())
	}
	// Reuse the ID when the client missed a reply.
	r := instanceRequest{"repeat", []string{"--hidden"}}
	for range 2 {
		if err = deliverToInstance(socket, r, time.Second); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 2 {
		t.Fatal("duplicate delivered", calls.Load())
	}
}

func TestInstanceReplyRequired(t *testing.T) {
	_, socket := instanceFixture(t)
	ln, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	requests := make(chan string, 3)
	go func() {
		for i := range 3 {
			c, e := ln.Accept()
			if e != nil {
				return
			}
			var r instanceRequest
			_ = c.SetDeadline(time.Now().Add(time.Second))
			_ = json.NewDecoder(c).Decode(&r)
			requests <- r.ID
			if i == 1 {
				_ = json.NewEncoder(c).Encode("unrelated")
			}
			if i == 2 {
				_ = json.NewEncoder(c).Encode(r.ID)
			}
			c.Close()
		}
	}()
	r := instanceRequest{"retry", []string{}}
	if err = deliverToInstance(socket, r, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	if len(requests) != 3 {
		t.Fatal("accepted a missing or unrelated reply")
	}
	for range 3 {
		if <-requests != r.ID {
			t.Fatal("retry changed id")
		}
	}
	if err = deliverToInstance(socket, r, 400*time.Millisecond); err == nil {
		t.Fatal("unread message reported delivered")
	}
}

func TestInstanceLostReceiptAndShutdown(t *testing.T) {
	var calls int
	s := instanceServer{done: make(chan struct{}), accepted: make(map[string]time.Time), handle: func([]string) bool { calls++; return calls > 1 }}
	r := instanceRequest{"id", []string{"--quit-for-setup"}}
	if s.deliver(r) || !s.deliver(r) || !s.deliver(r) || calls != 2 {
		t.Fatal("retry did not stop at acceptance")
	}
	close(s.done)
	if s.deliver(instanceRequest{ID: "new"}) {
		t.Fatal("accepted launch after shutdown")
	}
}

func TestInstanceDoesNotReplaceUnrelatedFile(t *testing.T) {
	dir, socket := instanceFixture(t)
	if err := os.WriteFile(socket, []byte("untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := openInstance(dir, socket, []string{}, nil)
	if s != nil {
		s.close()
	}
	if err == nil {
		t.Fatal("replaced non-socket")
	}
	if b, err := os.ReadFile(socket); err != nil || string(b) != "untouched" {
		t.Fatal("changed existing file", err)
	}
}

func TestInstallationCannotActivateExistingInstance(t *testing.T) {
	dir, socket := instanceFixture(t)
	var calls atomic.Int32
	s, err := openInstance(dir, socket, []string{}, func([]string) bool { calls.Add(1); return true })
	if err != nil || s == nil {
		t.Fatal("cannot start isolated instance", err)
	}
	defer s.close()
	close(s.ready)
	previous := acceptingInstallation
	defer func() { acceptingInstallation = previous }()
	acceptingInstallation = true
	next, err := openInstance(dir, socket, []string{}, nil)
	if next != nil {
		next.close()
	}
	if next != nil || err == nil || calls.Load() != 0 {
		t.Fatal("installer requires its own ready handshake", err, calls.Load())
	}
}
