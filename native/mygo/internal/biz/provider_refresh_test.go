package biz

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// Keep the outer YAML identical. Only the external lists change. All
// controller and provider requests go through the packaged, offline core.
func TestLiveRefreshExternalLists(t *testing.T) {
	t.Parallel()
	const sources = 7
	const entries = sources + 1
	var refresh atomic.Bool
	var active, peak, pulls atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/probe" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.URL.Path == "/sub" {
			fmt.Fprintln(w, "proxy-providers:")
			var names []string
			for i := range sources {
				names = append(names, fmt.Sprintf("线路%d", i))
				fmt.Fprintf(w, "  线路%d: {type: http, url: 'http://%s/p%d'}\n", i, r.Host, i)
			}
			fmt.Fprintf(w, "proxy-groups:\n  - {name: 节点选择, type: select, use: [%s]}\nrules: [\"MATCH,节点选择\"]\n", strings.Join(names, ", "))
			return
		}
		phase := "原"
		if refresh.Load() {
			pulls.Add(1)
			n := active.Add(1)
			defer active.Add(-1)
			for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
			}
			time.Sleep(50 * time.Millisecond)
			phase = "新"
		}
		fmt.Fprintf(w, "proxies:\n  - {name: '%s%s', type: direct}\n", phase, strings.TrimPrefix(r.URL.Path, "/"))
		if r.URL.Path == "/p0" || r.URL.Path == "/p1" {
			fmt.Fprintln(w, "  - {name: 共享, type: direct}")
		}
	}))
	t.Cleanup(endpoint.Close)
	s, _ := realCore(t, endpoint.URL)
	m := s.mihomo
	meter := &responseMeter{RoundTripper: m.httpClient.Transport}
	calls := &probeCount{RoundTripper: meter, paths: &sync.Map{}}
	m.httpClient.Transport = calls
	m.customDelayTargets = []string{endpoint.URL + "/probe"}
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = endpoint.URL+"/sub", "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	snap := callSnapshot(t, s, "start", "[]")
	for deadline := time.Now().Add(2 * time.Second); len(snap.Nodes) != entries; {
		if time.Now().After(deadline) {
			t.Fatalf("loaded %d sources", len(snap.Nodes))
		}
		time.Sleep(15 * time.Millisecond)
		snap = callSnapshot(t, s, "getSnapshot", "[]")
	}
	refresh.Store(true)
	begin := time.Now()
	snap = callSnapshot(t, s, "updateSubscription", "[]")
	t.Logf("updated %d independent lists, peak %d, elapsed %s", pulls.Load(), peak.Load(), time.Since(begin))
	if len(snap.Nodes) != entries || pulls.Load() != sources || active.Load() != 0 {
		t.Fatal("incomplete refresh", snap.Nodes)
	}
	for _, n := range snap.Nodes {
		if n.Name != "共享" && !strings.HasPrefix(n.Name, "新p") {
			t.Fatalf("stale entry: %s", n.Name)
		}
	}
	// Simulate a provider auto-update: change one source inside the core,
	// with no outer refresh or generation change initiated by the app.
	meter.bytes.Store(0)
	if nodes, err := m.ListNodes(t.Context()); err != nil || len(nodes) != entries {
		t.Fatal("unavailable provider list", err)
	}
	compact := meter.bytes.Swap(0)
	if ms, err := m.TestNodeDelay(t.Context(), "共享", 0); err != nil || ms == nil {
		t.Fatal("duplicate provider node", err)
	}
	if _, ok := calls.paths.Load("/providers/proxies/线路0/共享/healthcheck"); !ok || calls.calls.Load() != 1 {
		t.Fatal("unstable duplicate resolution", calls.calls.Load())
	}
	meter.bytes.Store(0)
	refresh.Store(false)
	if err := m.ctrlRequest(t.Context(), http.MethodPut, "/providers/proxies/"+url.PathEscape("线路3"), nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := m.TestNodeDelay(t.Context(), "共享", 0); !errors.Is(err, context.Canceled) {
		t.Fatal("stale probe accepted", err)
	}
	meter.bytes.Store(0)
	nodes, err := m.ListNodes(t.Context())
	if err != nil || len(nodes) != entries {
		t.Fatal(err, len(nodes))
	}
	seen := map[string]bool{}
	for _, n := range nodes {
		seen[n.Name] = true
		if n.Name == "共享" && (n.TestState != "" || n.Delay != 0) {
			t.Fatal("stale provider measurement", n)
		}
	}
	if !seen["原p3"] || seen["新p3"] || !seen["新p2"] {
		t.Fatal("stale provider", nodes)
	}
	if full := meter.bytes.Load(); full <= compact {
		t.Fatalf("unchanged list unnecessarily included full membership: %d vs %d bytes", compact, full)
	}
	// Reload with a local policy change, then reject the settings commit.
	// The old URL survives, but the controller has fresh provider counters.
	st.SubscriptionURL = st.LocalSubscriptionURL
	st.SnifferEnabled = !st.SnifferEnabled
	refused := errors.New("settings not writable")
	if err = m.reload(t.Context(), st, nil, currentSubscription, func() error { return refused }); !errors.Is(err, refused) {
		t.Fatal(err)
	}
	for until := time.Now().Add(2 * time.Second); ; {
		nodes, err = m.ListNodes(t.Context())
		if err == nil && len(nodes) == entries {
			break
		}
		if time.Now().After(until) {
			t.Fatalf("after rollback: %v, %d nodes", err, len(nodes))
		}
		time.Sleep(15 * time.Millisecond)
	}
	meter.bytes.Store(0)
	if nodes, err = m.ListNodes(t.Context()); err != nil || len(nodes) != entries || meter.bytes.Load() >= 2*compact {
		t.Fatal("stale catalog after provider counters reset", err, len(nodes), meter.bytes.Load())
	}
	if peak.Load() < 2 || peak.Load() > 3 {
		t.Fatalf("expected bounded concurrent I/O, peak %d", peak.Load())
	}
}
