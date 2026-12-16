package biz

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Keep the outer YAML identical. Only the external lists change. All
// controller and provider requests go through the packaged, offline core.
func TestLiveRefreshExternalLists(t *testing.T) {
	const sources = 7
	var refresh atomic.Bool
	var active, peak, pulls atomic.Int32
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	}))
	t.Cleanup(endpoint.Close)
	s, _ := realCore(t, endpoint.URL)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = endpoint.URL+"/sub", "subscription"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	snap := callSnapshot(t, s, "start", "[]")
	for deadline := time.Now().Add(2 * time.Second); len(snap.Nodes) != sources; {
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
	if len(snap.Nodes) != sources || pulls.Load() != sources || active.Load() != 0 {
		t.Fatal("incomplete refresh", snap.Nodes)
	}
	for _, n := range snap.Nodes {
		if !strings.HasPrefix(n.Name, "新p") {
			t.Fatalf("stale entry: %s", n.Name)
		}
	}
	if peak.Load() < 2 || peak.Load() > 3 {
		t.Fatalf("expected bounded concurrent I/O, peak %d", peak.Load())
	}
}
