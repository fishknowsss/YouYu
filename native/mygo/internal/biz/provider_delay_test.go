package biz

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type probeCount struct {
	http.RoundTripper
	calls atomic.Int64
}

func (p *probeCount) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasSuffix(r.URL.Path, "/delay") || strings.HasSuffix(r.URL.Path, "/healthcheck") {
		p.calls.Add(1)
	}
	return p.RoundTripper.RoundTrip(r)
}
func (p *probeCount) CloseIdleConnections() { p.RoundTripper.(*responseMeter).CloseIdleConnections() }

func liveProvider(t testing.TB, size int, probe http.HandlerFunc) (*Service, []ProxyNode, *probeCount, *responseMeter) {
	t.Helper()
	var data strings.Builder
	data.WriteString("proxies:\n")
	for i := range size {
		fmt.Fprintf(&data, " - {name: \"香港 %03d\", type: direct}\n", i)
	}
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sub":
			fmt.Fprintf(w, `proxy-providers:
  本地:
    type: http
    url: http://%s/nodes
    path: ./nodes.yaml
proxy-groups:
  - {name: 节点选择, type: select, use: [本地]}
rules: ["MATCH,节点选择"]
`, r.Host)
		case "/nodes":
			fmt.Fprint(w, data.String())
		default:
			probe(w, r)
		}
	}))
	t.Cleanup(endpoint.Close)
	original := delayTargets
	delayTargets = []string{endpoint.URL + "/one", endpoint.URL + "/two"}
	t.Cleanup(func() { delayTargets = original })
	s, _ := realCore(t, endpoint.URL)
	m := s.mihomo
	meter := &responseMeter{RoundTripper: m.httpClient.Transport}
	calls := &probeCount{RoundTripper: meter}
	m.httpClient.Transport = calls
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = endpoint.URL+"/sub", "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Dispatch(t.Context(), "start", []byte("[]")); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(2 * time.Second); ; {
		nodes, err := m.ListNodes(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if len(nodes) == size {
			return s, nodes, calls, meter
		}
		if time.Now().After(deadline) {
			t.Fatalf("got %d of %d provider nodes", len(nodes), size)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestLiveProviderDelay(t *testing.T) {
	var blocked atomic.Bool
	started, closed := make(chan struct{}, 24), make(chan struct{}, 24)
	s, nodes, calls, _ := liveProvider(t, 24, func(w http.ResponseWriter, r *http.Request) {
		if blocked.Load() {
			started <- struct{}{}
			<-r.Context().Done()
			closed <- struct{}{}
			return
		}
		time.Sleep(3 * time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	})
	m := s.mihomo
	before := callSnapshot(t, s, "getSnapshot", "[]")
	delay, err := m.TestNodeDelay(t.Context(), nodes[0].Name, delayTestTimeoutMs)
	if err != nil || delay == nil || *delay <= 0 {
		t.Fatalf("probe failed %v %v", delay, err)
	}
	if n := calls.calls.Load(); n != int64(len(delayTargets)) {
		t.Errorf("one provider probe made %d controller requests", n)
	}
	after := callSnapshot(t, s, "getSnapshot", "[]")
	if before.NodesRevision == 0 || after.NodesRevision == before.NodesRevision {
		t.Fatal("completed measurement did not invalidate visible rows")
	}
	blocked.Store(true)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- m.testAllNodes(ctx, nodes, nil) }()
	deadline := time.After(2 * time.Second)
	for range delayTestConcurrency * len(delayTargets) {
		select {
		case <-started:
		case <-deadline:
			t.Fatal("no local probe")
		}
	}
	if pending := callSnapshot(t, s, "getSnapshot", "[]"); pending.NodesRevision != 0 {
		t.Fatal("pending probes marked as reusable")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("delay test did not stop")
	}
	deadline = time.After(time.Second)
	for range delayTestConcurrency * len(delayTargets) {
		select {
		case <-closed:
		case <-deadline:
			t.Fatal("core kept probing after cancel")
		}
	}
	current, err := m.ListNodes(t.Context())
	if err != nil || len(current) != len(nodes) {
		t.Fatal(err, len(current))
	}
	for _, n := range current {
		if n.TestState == "testing" || n.TestState == "failed" {
			t.Fatal("stale check", n)
		}
	}
	if current[0].TestState != "tested" || current[0].Delay <= 0 || current[0].Delay != *delay {
		t.Fatal("cancel discarded last measured delay")
	}
	// Changing subscriptions also interrupts the queue. No outstanding or
	// future delay request may run in the new subscription's controller.
	go func() { done <- m.testAllNodes(t.Context(), nodes, nil) }()
	deadline = time.After(2 * time.Second)
	for range delayTestConcurrency * len(delayTargets) {
		select {
		case <-started:
		case <-deadline:
			t.Fatal("probe did not restart")
		}
	}
	m.resetNodes()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("reload did not cancel probes")
	}
	if got := calls.calls.Load(); got != int64((1+2*delayTestConcurrency)*len(delayTargets)) {
		t.Fatal("queued probes still ran", got)
	}
	if err := m.UpdateProviders(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkLiveProviderCatalog(b *testing.B) {
	s, nodes, _, meter := liveProvider(b, 1024, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	b.ReportAllocs()
	meter.bytes.Store(0)
	for b.Loop() {
		got, err := s.mihomo.ListNodes(b.Context())
		if err != nil || len(got) != len(nodes) {
			b.Fatal(err, len(got))
		}
	}
	b.ReportMetric(float64(meter.bytes.Load())/float64(b.N), "controllerB/op")
}

func BenchmarkLiveProvider(b *testing.B) {
	s, nodes, calls, meter := liveProvider(b, 128, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2 * time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	})
	b.Run("list", func(b *testing.B) {
		b.ReportAllocs()
		meter.bytes.Store(0)
		for b.Loop() {
			got, err := s.mihomo.ListNodes(b.Context())
			if err != nil || len(got) != len(nodes) {
				b.Fatal(err, len(got))
			}
		}
		b.ReportMetric(float64(meter.bytes.Load())/float64(b.N), "controllerB/op")
	})
	b.Run("probe24", func(b *testing.B) {
		b.ReportAllocs()
		calls.calls.Store(0)
		for b.Loop() {
			if err := s.mihomo.testAllNodes(b.Context(), nodes[:24], nil); err != nil {
				b.Fatal(err)
			}
		}
		b.ReportMetric(float64(calls.calls.Load())/float64(b.N), "calls/op")
	})
}
