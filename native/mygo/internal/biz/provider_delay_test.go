package biz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type probeCount struct {
	http.RoundTripper
	calls, catalogs atomic.Int64
	paths           *sync.Map
}

func (p *probeCount) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasSuffix(r.URL.Path, "/delay") || strings.HasSuffix(r.URL.Path, "/healthcheck") {
		p.calls.Add(1)
		if p.paths != nil {
			p.paths.Store(r.URL.Path, true)
		}
	} else if r.URL.Path == "/proxies" {
		p.catalogs.Add(1)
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
	s, _ := realCore(t, endpoint.URL)
	s.mihomo.customDelayTargets = []string{endpoint.URL + "/one", endpoint.URL + "/two"}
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

func TestLiveManualDelayRequestScope(t *testing.T) {
	t.Parallel()
	var one, two atomic.Int64
	s, nodes, calls, _ := liveProvider(t, 8, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodHead {
			t.Errorf("unexpected probe %s", r.Method)
		}
		switch r.URL.Path {
		case "/one":
			one.Add(1)
		case "/two":
			two.Add(1)
		default:
			t.Errorf("unexpected target %s", r.URL.Path)
		}
		time.Sleep(2 * time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	})
	calls.paths = &sync.Map{}
	check := func(eligible []ProxyNode, targets int64) {
		t.Helper()
		n, a, b := calls.calls.Swap(0), one.Swap(0), two.Swap(0)
		t.Logf("%d nodes × %d targets: %d controller probes, loopback HEAD %d + %d", len(eligible), targets, n, a, b)
		if n != int64(len(eligible))*targets || a != int64(len(eligible))*2 || b != (targets-1)*a {
			t.Fatal("wrong request count")
		}
		for _, node := range eligible {
			path := "/providers/proxies/本地/" + node.Name + "/healthcheck"
			if _, ok := calls.paths.LoadAndDelete(path); !ok {
				t.Fatal("missing probe", path)
			}
		}
		calls.paths.Range(func(k, v any) bool { t.Error("unexpected probe", k); return true })
	}
	single := func(targets int64) {
		t.Helper()
		before := calls.catalogs.Load()
		raw, err := s.Dispatch(t.Context(), "testNode", []byte(`["香港 003",{"requestId":"one"}]`))
		var result NodeDelayResult
		if err != nil || json.Unmarshal(raw, &result) != nil || result.Name != nodes[3].Name || result.TestState != "tested" || result.Delay <= 0 || calls.catalogs.Load() != before {
			t.Fatal("single test failed or read the full catalog", string(raw), err)
		}
		check(nodes[3:4], targets)
	}
	single(2)
	snap := callSnapshot(t, s, "saveSettings", `[{"delayTestTarget":"gstatic"},"advanced-save"]`)
	if snap.Nodes[3].Delay != 0 || snap.Nodes[3].TestState != "" {
		t.Fatal("manual history persisted in live group after target change", snap.Nodes[3])
	}
	single(1)
	for _, arguments := range []string{`[null,[]]`, `[null,["香港 002","香港 002"]]`, `[null,[""]]`} {
		if _, err := ParseWindowRequest("testAllNodes", []byte(arguments)); err == nil {
			t.Fatal("accepted invalid subset", arguments)
		}
	}
	if _, err := s.Dispatch(t.Context(), "testAllNodes", []byte(`[null,["香港 002","旧节点"]]`)); !errors.Is(err, errCatalogChanged) {
		t.Fatal("partial stale set accepted", err)
	}
	check(nil, 1)
	subset := `[{"requestId":"batch-subset"},["香港 004","香港 002"]]`
	if _, err := ParseWindowRequest("testAllNodes", []byte(subset)); err != nil {
		t.Fatal(err)
	}
	snap = callSnapshot(t, s, "testAllNodes", subset)
	check([]ProxyNode{nodes[2], nodes[4]}, 1)
	if snap.Nodes[1].TestState != "" || snap.Nodes[2].TestState != "tested" || snap.Nodes[3].TestState != "tested" || snap.Nodes[4].TestState != "tested" {
		t.Fatal("subset lost old readings or measured unrelated rows", snap.Nodes)
	}
	snap = callSnapshot(t, s, "testAllNodes", `[{"requestId":"batch"}]`)
	check(nodes, 1)
	for _, n := range snap.Nodes {
		if n.TestState != "tested" || n.Delay <= 0 {
			t.Fatal("missing final measurement", n)
		}
	}
}

func TestLiveSingleDelayDoesNotBlockOtherActions(t *testing.T) {
	t.Parallel()
	var hold atomic.Bool
	hold.Store(true)
	entered, closed := make(chan struct{}, 8), make(chan struct{}, 8)
	s, _, calls, _ := liveProvider(t, 4, func(w http.ResponseWriter, r *http.Request) {
		if hold.Load() {
			entered <- struct{}{}
			<-r.Context().Done()
			closed <- struct{}{}
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	done := make(chan error, 1)
	go func() {
		_, err := s.Dispatch(t.Context(), "testNode", []byte(`["香港 001",{"requestId":"first"}]`))
		done <- err
	}()
	wait := func(ch <-chan struct{}) {
		t.Helper()
		for range 2 {
			select {
			case <-ch:
			case <-time.After(time.Second):
				t.Fatal("timed out waiting for active probe")
			}
		}
	}
	wait(entered)
	hold.Store(false)
	if _, err := s.Dispatch(t.Context(), "testNode", []byte(`["香港 001"]`)); !errors.Is(err, errDelayBusy) {
		t.Fatal("accepted duplicate", err)
	}
	if _, err := s.Dispatch(t.Context(), "testAllNodes", []byte("[]")); !errors.Is(err, errDelayBusy) {
		t.Fatal("accepted batch", err)
	}
	favorites := callSnapshot(t, s, "toggleFavoriteNode", `["香港 003"]`)
	if len(favorites.FavoriteNodes) != 1 || favorites.FavoriteNodes[0] != "香港 003" || favorites.Nodes[1].TestState != "testing" {
		t.Fatal("favorite blocked during delay test", favorites.FavoriteNodes, favorites.Nodes)
	}
	if second, err := s.testNode(t.Context(), "香港 002", &OperationRequest{RequestID: "second"}); err != nil || second.TestState != "tested" {
		t.Fatal("distinct probe blocked", second, err)
	}
	if !s.CancelOperation("first") || !errors.Is(<-done, context.Canceled) {
		t.Fatal("active single not canceled")
	}
	wait(closed)
	got := callSnapshot(t, s, "getSnapshot", "[]")
	if calls.calls.Load() != 4 || got.Nodes[1].TestState != "" || got.Nodes[1].Delay != 0 || got.Nodes[2].TestState != "tested" {
		t.Fatal("late completion polluted results", got.Nodes, calls.calls.Load())
	}
}

func TestCancelQueuedDelayBeforeServiceUnlocks(t *testing.T) {
	s := &Service{activeOps: make(map[string]*context.CancelFunc)}
	s.lifecycleMu.Lock()
	result := make(chan error, 1)
	go func() {
		_, _, err := s.beginNodeTest(t.Context(), "JP", &OperationRequest{RequestID: "queued"})
		result <- err
	}()
	deadline := time.Now().Add(time.Second)
	for {
		s.opsMu.Lock()
		ready := s.activeOps["queued"] != nil
		s.opsMu.Unlock()
		if ready {
			break
		}
		if time.Now().After(deadline) {
			s.lifecycleMu.Unlock()
			<-result
			t.Fatal("queued request was not cancellable")
		}
		time.Sleep(time.Millisecond)
	}
	canceled := s.CancelOperation("queued")
	s.lifecycleMu.Unlock()
	if err := <-result; !canceled || !errors.Is(err, context.Canceled) || len(s.nodeTests) != 0 {
		t.Fatal("queued probe started after cancellation", err)
	}
}

func TestCanceledBatchDiscardsPartialProgress(t *testing.T) {
	ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/proxies/JP-01/delay":
			fmt.Fprint(w, `{"delay":12}`)
		case "/proxies/HK-01/delay":
			<-r.Context().Done()
		default:
			return false
		}
		return true
	})
	s := cloudTestService(t, t.TempDir(), "")
	attachMockRunningCore(t, s, ctrl, "https://sub.example/test")
	progress := make(chan NodeTestProgress, 4)
	s.opts.OnNodeTests = func(_ context.Context, p NodeTestProgress) { progress <- p }
	done := make(chan error, 1)
	go func() { done <- s.runNodeTests(t.Context(), &OperationRequest{RequestID: "partial"}) }()
	pending := map[string]NodeTestChange{}
	timeout := time.After(2 * time.Second)
	for pending["JP-01"].Delay != 12 || pending["HK-01"].TestState != "testing" {
		select {
		case p := <-progress:
			if p.RequestID != "partial" {
				t.Fatal("wrong progress", p)
			}
			for _, n := range p.Changes {
				pending[n.Name] = n
			}
		case <-timeout:
			t.Fatal("missing progress", pending)
		}
	}
	during := callSnapshot(t, s, "toggleFavoriteNode", `["JP-01"]`)
	if len(during.FavoriteNodes) != 1 || during.Nodes[0].Delay != 40 || during.Nodes[1].Delay != 50 || during.Nodes[1].TestState != "" {
		t.Fatal("in-flight measurements leaked into a streamed snapshot", during.Nodes)
	}
	if _, err := s.testNode(t.Context(), "JP-01", nil); !errors.Is(err, errDelayBusy) {
		t.Fatal("single test joined batch", err)
	}
	if err := s.runNodeTests(t.Context(), nil); !errors.Is(err, errDelayBusy) {
		t.Fatal("duplicate batch accepted", err)
	}
	canceled := callSnapshot(t, s, "cancelNodeTests", "[]")
	if err := <-done; !errors.Is(err, context.Canceled) || canceled.Nodes[0].Delay != 40 || canceled.Nodes[1].Delay != 50 || canceled.Nodes[0].TestState != "" || canceled.Nodes[1].TestState != "" {
		t.Fatal("partial batch escaped", err, canceled.Nodes)
	}
}

func TestLiveProviderDelay(t *testing.T) {
	t.Parallel()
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
	done := make(chan error, 1)
	go func() { done <- s.runNodeTests(t.Context(), &OperationRequest{RequestID: "batch"}) }()
	deadline := time.After(2 * time.Second)
	for range delayTestConcurrency * len(delayTargets) {
		select {
		case <-started:
		case <-deadline:
			t.Fatal("no local probe")
		}
	}
	pending := callSnapshot(t, s, "getSnapshot", "[]")
	if pending.NodesRevision != 0 || pending.Nodes[0].Delay != 0 || pending.Nodes[0].TestState != "testing" {
		t.Fatal("pending batch inherited previous measurements", pending.Nodes[0])
	}
	if !s.CancelOperation("batch") {
		t.Fatal("missing batch operation")
	}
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

func TestTrayBatchCanBeRestoredAndCanceledByID(t *testing.T) {
	started := make(chan struct{}, 4)
	ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/delay") {
			return false
		}
		started <- struct{}{}
		<-r.Context().Done()
		return true
	})
	s := cloudTestService(t, t.TempDir(), "")
	attachMockRunningCore(t, s, ctrl, "https://example.invalid/sub")
	done := make(chan error, 1)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	go func() { _, err := s.Dispatch(ctx, "testAllNodes", []byte("[]")); done <- err }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	session := s.testSession("delays")
	snap := callSnapshot(t, s, "getSnapshot", "[]")
	if len(session.Running) != 1 || !operationID.MatchString(snap.DelayBatchID) || session.Running[0].RequestID != snap.DelayBatchID || !s.CancelOperation(snap.DelayBatchID) {
		t.Fatal(snap.DelayBatchID, session)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if len(s.testSession("delays").Running) != 0 || callSnapshot(t, s, "getSnapshot", "[]").DelayBatchID != "" {
		t.Fatal("stale menu ID after cancellation")
	}
}
