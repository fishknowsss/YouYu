package biz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestSwitchExcludesIndependentAndUnchangedRoutes(t *testing.T) {
	const oldNode = "direct"
	before := map[string]mihomoProxyItem{
		SelectorName:  {Type: "Selector", All: []string{oldNode, "B"}, Now: oldNode},
		"Independent": {Type: "Selector", All: []string{oldNode, "B"}, Now: oldNode},
		aiGroupName:   {Type: "Selector", All: []string{SelectorName, oldNode}, Now: SelectorName},
	}
	steps, err := nodeSelectionSteps(before, SelectorName, "B")
	if err != nil || len(steps) != 1 || steps[0].group != SelectorName {
		t.Fatal("rewrote independent policy", steps, err)
	}
	change := routeSwitch{before: before, sessions: []switchConnection{
		{"direct", []string{"DIRECT", SelectorName}},
		{"independent", []string{oldNode, "Independent"}},
		{"pinned", []string{oldNode, SelectorName, aiGroupName}},
		{"healthy", []string{"B", SelectorName}},
		{"replaced", []string{oldNode, SelectorName}},
	}}
	if ids := change.affectedIDs(before); len(ids) != 0 {
		t.Fatal("no-op disconnected streams", ids)
	}
	after := map[string]mihomoProxyItem{SelectorName: {Now: "B"}, aiGroupName: {Now: oldNode}}
	if ids := change.affectedIDs(after); !slices.Equal(ids, []string{"replaced"}) {
		t.Fatal("scope escaped", ids)
	}
}

func TestCloseSwitchIDsUsesOnlyOriginalSessions(t *testing.T) {
	ids := []string{"old-a", "old-b"}
	for _, status := range []int{200, 204, 400, 404, 405, 500} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			var mu sync.Mutex
			var calls []string
			ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
				mu.Lock()
				defer mu.Unlock()
				calls = append(calls, r.Method+" "+r.RequestURI)
				if r.URL.Path == "/connections/group" {
					var got []string
					if json.NewDecoder(r.Body).Decode(&got) != nil || !slices.Equal(got, ids) {
						t.Error("wrong switch inventory", got)
					}
					w.WriteHeader(status)
					if status == http.StatusOK {
						fmt.Fprint(w, `{"closed":2}`)
					}
				} else {
					w.WriteHeader(http.StatusNoContent)
				}
				return true
			})
			s := isolatedService(t, t.TempDir())
			attachMockRunningCore(t, s, ctrl, "https://sub.invalid")
			err := s.mihomo.closeSwitchIDs(t.Context(), ids)
			want := []string{"DELETE /connections/group?ids=1"}
			if status == http.StatusInternalServerError {
				if !errors.Is(err, controllerStatus(status)) {
					t.Fatal("lost controller error", err)
				}
			} else if err != nil {
				t.Fatal(err)
			} else if status != http.StatusOK {
				want = append(want, "DELETE /connections/old-a", "DELETE /connections/old-b")
			}
			mu.Lock()
			defer mu.Unlock()
			if !slices.Equal(calls, want) {
				t.Fatal(calls)
			}
		})
	}
}

func TestLiveImmediateSwitchFreezesOldConnections(t *testing.T) {
	t.Parallel()
	wait := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sub" {
			fmt.Fprint(w, `proxies:
  - {name: A, type: direct}
  - {name: B, type: direct}
  - {name: C, type: direct}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [A,B,C]}
rules: ["MATCH,节点选择"]
`)
			return
		}
		fmt.Fprint(w, strings.Repeat("x", 64<<10))
		w.(http.Flusher).Flush()
		select {
		case <-wait:
			fmt.Fprint(w, "done")
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(server.Close)
	defer close(wait)
	s, _ := realCore(t)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile, st.Strategy, st.SelectedNode, st.Mode = server.URL+"/sub", "subscription", "manual", "A", "global"
	st.CloseConnectionsOnNodeSwitch = false
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	var armed atomic.Bool
	var concurrent []*http.Response
	var client *http.Client
	open := func() (*http.Response, error) {
		r, err := client.Get(server.URL + "/stream")
		if err == nil {
			_, err = io.CopyN(io.Discard, r.Body, 64<<10)
		}
		return r, err
	}
	base := s.mihomo.httpClient.Transport
	s.mihomo.httpClient.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		res, err := base.RoundTrip(r)
		if err != nil || r.Method != "PUT" || r.URL.Path != "/proxies/"+SelectorName || !armed.Swap(false) {
			return res, err
		}
		// The selector is already live, but the desktop has not seen the PUT
		// acknowledgement. New streams now use the new route.
		var group sync.WaitGroup
		for i := range concurrent {
			group.Go(func() {
				resp, e := open()
				if e != nil {
					t.Error("concurrent dial", e)
					return
				}
				concurrent[i] = resp
			})
		}
		group.Wait()
		return res, err
	})
	callSnapshot(t, s, "start", "[]")
	u, err := url.Parse(s.proxyURL())
	if err != nil {
		t.Fatal(err)
	}
	client = &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(u), DisableKeepAlives: true}}
	one, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer one.Body.Close()
	callSnapshot(t, s, "selectNode", `["B"]`)
	two, err := open()
	if err != nil {
		t.Fatal(err)
	}
	defer two.Body.Close()
	check := func(node string, want int) {
		t.Helper()
		snap, err := s.mihomo.ReadConnections(t.Context())
		if err != nil || len(snap.Connections) != want {
			t.Fatalf("connections=%+v err=%v", snap.Connections, err)
		}
		if node == "" {
			return
		}
		for _, c := range snap.Connections {
			if len(c.Chains) == 0 || c.Chains[0] != node {
				t.Fatal("unexpected route", c.Chains, node)
			}
		}
	}
	check("", 2)
	callSnapshot(t, s, "saveSettings", `[{"closeConnectionsOnNodeSwitch":true}]`)
	var old = []*http.Response{one, two}
	for _, name := range []string{"C", "A", "B"} {
		concurrent = make([]*http.Response, 4)
		armed.Store(true)
		callSnapshot(t, s, "selectNode", fmt.Sprintf("[%q]", name))
		if armed.Load() {
			t.Fatal("switch was not observed")
		}
		for _, r := range old {
			if r == nil {
				t.Fatal("missing prior stream")
			}
			if _, e := io.ReadAll(r.Body); e == nil || errors.Is(e, context.DeadlineExceeded) {
				t.Fatal("old stream was not interrupted at switch", e)
			}
			r.Body.Close()
		}
		check(name, len(concurrent))
		old = concurrent
	}
	for _, r := range old {
		r.Body.Close()
	}
}

func TestSnapshotRouteChangeRetriesFailedAISync(t *testing.T) {
	s := isolatedService(t, t.TempDir())
	var hk, usingFallback atomic.Bool
	var writes atomic.Int32
	ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
		main, ai := "日本", "节点选择"
		if hk.Load() {
			main = "香港"
		}
		if usingFallback.Load() {
			ai = aiFallbackGroupName
		}
		groups := map[string]mihomoProxyItem{
			SelectorName:        {Type: "Selector", Now: main, All: []string{"日本", "香港"}},
			aiGroupName:         {Type: "Selector", Now: ai, All: []string{SelectorName, aiFallbackGroupName}},
			aiFallbackGroupName: {Type: "URLTest", Now: "日本", All: []string{"日本"}, Hidden: true},
		}
		switch r.URL.Path {
		case "/proxies":
			_ = json.NewEncoder(w).Encode(map[string]any{"groups": groups})
		case "/group":
			type named struct {
				Name string
				mihomoProxyItem
			}
			var rows []named
			for k, item := range groups {
				rows = append(rows, named{k, item})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"proxies": rows})
		case "/proxies/AI":
			if writes.Add(1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return true
			}
			var sel struct{ Name string }
			_ = json.NewDecoder(r.Body).Decode(&sel)
			usingFallback.Store(sel.Name == aiFallbackGroupName)
			w.WriteHeader(http.StatusNoContent)
		default:
			return false
		}
		return true
	})
	attachMockRunningCore(t, s, ctrl, "https://sub.invalid")
	callSnapshot(t, s, "getSnapshot", "[]")
	s.tests.sites = map[string]ConnectivityResult{"old": {Key: "old"}}
	s.lastNetwork.PublicIP = "203.0.113.2"
	hk.Store(true)
	snap := callSnapshot(t, s, "getSnapshot", "[]")
	if snap.CurrentNode != "香港" || snap.Network.PublicIP != "" || len(s.testSession("sites").Sites) != 0 {
		t.Fatal("stale route or tests", snap.CurrentNode, snap.Network)
	}
	wait := func() {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for s.routeSyncing.Load() && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if s.routeSyncing.Load() {
			t.Fatal("stuck AI sync")
		}
	}
	wait()
	if writes.Load() != 1 || usingFallback.Load() {
		t.Fatal("fault not injected", writes.Load())
	}
	stats := controllerStats{Selected: map[string]string{SelectorName: "香港", aiGroupName: SelectorName, aiFallbackGroupName: "日本"}}
	s.publishSample(stats, "香港")
	wait()
	if !usingFallback.Load() || writes.Load() != 2 {
		t.Fatal("unchanged sample did not retry failed AI sync", writes.Load())
	}
	s.lifecycleMu.Lock()
	s.queueServiceRoutes()
	hk.Store(false)
	s.lifecycleMu.Unlock()
	wait()
	if usingFallback.Load() || writes.Load() != 3 {
		t.Fatal("late sync reused a superseded route", writes.Load())
	}
}

func TestSnapshotWaitHasDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &Service{mihomo: &MihomoProcess{switching: make(chan struct{})}}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		stop := time.AfterFunc(2*time.Minute+time.Second, cancel)
		defer stop.Stop()
		if _, err := s.ReadSnapshot(ctx); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal("window read waited for external cancellation", err)
		}
		cancel()
		if _, err := s.ReadSnapshot(ctx); !errors.Is(err, context.Canceled) {
			t.Fatal("caller cancellation ignored", err)
		}
	})
}
