package biz

import (
	"context"
	"errors"
	"testing"
	"time"
)

type recoveryPlatform struct {
	*privateNetwork
	events         chan string
	ready, stopped chan struct{}
}

func (p *recoveryPlatform) WatchNetwork(ctx context.Context, _ string, emit func(string)) error {
	defer close(p.stopped)
	close(p.ready)
	for {
		select {
		case <-ctx.Done():
			return nil
		case s := <-p.events:
			emit(s)
		}
	}
}

func TestDirectUpdateNetworkRecovery(t *testing.T) {
	p := &recoveryPlatform{testPlatform(), make(chan string, 5), make(chan struct{}), make(chan struct{})}
	ready := make(chan struct{}, 5)
	s := &Service{platform: p, opts: Options{OnUpdateReady: func() { ready <- struct{}{} }}, status: "stopped"}
	ctx, stop := context.WithTimeout(t.Context(), 2*time.Second)
	defer stop()
	s.WatchUpdateRecovery(true)
	defer s.WatchUpdateRecovery(false)
	select {
	case <-p.ready:
	case <-ctx.Done():
		t.Fatal("no listener")
	}
	s.WatchUpdateRecovery(true)
	for _, event := range []string{"A", "[]", "A", "A", "B"} {
		p.events <- event
	}
	for range 2 {
		select {
		case <-ready:
		case <-ctx.Done():
			t.Fatal("missed restored or changed network")
		}
	}
	s.WatchUpdateRecovery(false)
	select {
	case <-p.stopped:
	case <-ctx.Done():
		t.Fatal("listener leaked")
	}
	if len(ready) != 0 || len(p.events) != 0 || p.claims.Load() != 0 || p.rebound.Load() != 0 {
		t.Fatal("unexpected proxy activity or duplicate signal")
	}
}

func TestUpdateTraceRedactsAndCorrelates(t *testing.T) {
	s := &Service{logs: NewDiagnosticLogBuffer()}
	s.logs.journal = newEventJournal(t.TempDir())
	defer s.logs.journal.close()
	task := s.BeginUpdateCheck("安装前复核")
	task.Step("TLS https://example.test/secret-route?secret=private-value")
	task.Finish(errors.New("token=secret-value dial tcp 1.2.3.4:80"), time.Minute)
	events := s.logs.journal.list()
	if len(events) != 2 || events[0].ID == "" || events[0].ID != events[1].ID || events[1].Outcome != "失败" ||
		containsAny(events[0].Message+events[1].Error, "secret-route", "private-value", "secret-value", "1.2.3.4") {
		t.Fatal(events)
	}
}
