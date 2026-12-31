package biz

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLiveAutomaticChoice(t *testing.T) {
	t.Parallel()
	var hold, slowSecond atomic.Bool
	var requests atomic.Int64
	entered := make(chan struct{}, delayTestConcurrency*2)
	s, nodes, calls, _ := liveProvider(t, 24, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if hold.Load() || (slowSecond.Load() && r.URL.Path == "/two") {
			select {
			case entered <- struct{}{}:
			default:
			}
			<-r.Context().Done()
			return
		}
		time.Sleep(2 * time.Millisecond)
		w.WriteHeader(204)
	})
	m := s.mihomo
	if name, _, err := m.chooseAutomatic(t.Context(), NodeSelectionPolicy{PreferredRegion: "jp", RegionFallback: "strict"}, nil); err == nil || name != "" || !strings.Contains(err.Error(), "日本") || calls.calls.Load() != 0 {
		t.Fatal("strict selection silently used another region", name, err)
	}
	callSnapshot(t, s, "selectNode", `["香港 023"]`)
	callSnapshot(t, s, "saveSettings", `[{"autoRegion":"jp"}]`)
	result := callSnapshot(t, s, "selectBestAutoNode", "[]")
	stored, err := s.settings.Read()
	if err != nil || stored.Strategy != "auto" || stored.SelectedNode != "" || result.Strategy != "auto" || result.NodeSelectionNotice == nil || result.CurrentNode == nodes[23].Name {
		t.Fatal("automatic action pinned manual choice or failed to mention regional fallback", stored.Strategy, result.CurrentNode, result.Strategy, err)
	}
	first := calls.calls.Load()
	again := callSnapshot(t, s, "selectBestAutoNode", "[]")
	if first < int64(delayTestConcurrency) || first > int64(delayTestConcurrency+autoBatchConfirmLimit) || requests.Load() != first*2 || calls.calls.Load() != first || again.CurrentNode != result.CurrentNode {
		t.Fatal("auto reprobed healthy nodes or changed the selection", first, calls.calls.Load(), again.CurrentNode)
	}
	// A misleading name cannot override a strict exit requirement.
	m.cacheMu.Lock()
	clear(m.delayCache)
	now := time.Now().UnixNano()
	m.delayCache[nodes[0].Name] = nodeDelay{region: "JP", ms: 1, successes: 2, checkedAt: now}
	m.delayCache[nodes[1].Name] = nodeDelay{region: "HK", ms: 3, successes: 2, checkedAt: now}
	m.cacheMu.Unlock()
	name, _, err := m.chooseAutomatic(t.Context(), NodeSelectionPolicy{PreferredRegion: "hk", RegionFallback: "strict"}, nil)
	if err != nil || name != nodes[1].Name || calls.calls.Load() != first {
		t.Fatal(name, err)
	}
	m.resetNodes()
	slowSecond.Store(true)
	started := time.Now()
	fast := callSnapshot(t, s, "selectBestAutoNode", "[]")
	if fast.CurrentNode == "" || time.Since(started) >= time.Second {
		t.Fatal("automatic choice waited for stuck nodes")
	}
	slowSecond.Store(false)
	for len(entered) > 0 {
		<-entered
	}
	m.resetNodes()
	hold.Store(true)
	done := make(chan error, 1)
	go func() { _, err := s.Dispatch(t.Context(), "selectBestAutoNode", []byte("[]")); done <- err }()
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("no active probe")
	}
	manual := callSnapshot(t, s, "selectNode", `["香港 023"]`)
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) || manual.CurrentNode != nodes[23].Name || manual.Strategy != "manual" {
			t.Fatal("late automatic operation overrode manual route", err, manual.CurrentNode, manual.Strategy)
		}
	case <-time.After(time.Second):
		t.Fatal("manual selection held up by probe")
	}
}

func TestLiveAutomaticChoiceAcrossRuleEdit(t *testing.T) {
	t.Parallel()
	s, nodes, calls, _ := liveProvider(t, 2, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) })
	best := nodes[1].Name
	m := s.mihomo
	m.cacheMu.Lock()
	m.delayCache[best] = nodeDelay{ms: 8, successes: 2, targets: 2, checkedAt: time.Now().UnixNano()}
	m.cacheMu.Unlock()
	chosen := callSnapshot(t, s, "selectBestAutoNode", "[]")
	edited := callSnapshot(t, s, "addUserRule", `[{"type":"DOMAIN","value":"example.com","action":"DIRECT"}]`)
	stored, err := s.settings.Read()
	if err != nil || chosen.CurrentNode != best || edited.CurrentNode != best || edited.Strategy != "auto" ||
		stored.SelectedNode != "" || stored.Strategy != "auto" || calls.calls.Load() != 0 {
		t.Fatal("rule edit lost, persisted or reprobed the automatic choice", chosen.CurrentNode, edited.CurrentNode, stored.SelectedNode, calls.calls.Load(), err)
	}
}

func TestAutoBatchRejectsFlakyAndExposesUnstable(t *testing.T) {
	t.Parallel()
	// Flaky node passes target /a quickly (5ms) but fails /b; Stable node passes both (25ms).
	ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasSuffix(r.URL.Path, "/delay") {
			return false
		}
		target := r.URL.Query().Get("url")
		switch {
		case strings.Contains(r.URL.Path, "Flaky"):
			if strings.HasSuffix(target, "/a") {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"delay":5}`))
			} else {
				w.WriteHeader(http.StatusGatewayTimeout)
			}
			return true
		case strings.Contains(r.URL.Path, "Stable"):
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"delay":25}`))
			return true
		}
		return false
	})
	m := &MihomoProcess{
		httpClient:         ctrl.Client(),
		delayCache:         map[string]nodeDelay{},
		providerCache:      map[string]string{},
		pendingDelays:      map[string]context.Context{},
		customDelayTargets: []string{"http://probe.invalid/a", "http://probe.invalid/b"},
	}
	m.ConfigureDelayTest("auto", 1500)
	m.ports = RuntimePorts{ControllerPort: ctrl.Listener.Addr().(*net.TCPAddr).Port}
	m.catalog = &nodeCatalog{
		rows: []ProxyNode{{Name: "Flaky"}, {Name: "Stable"}},
	}

	// Dual-source manual test on Flaky retains its delay and marks Unstable=true.
	ms, unstable, err := m.TestNodeDelayDetail(t.Context(), "Flaky", 1500)
	if err != nil || ms == nil || *ms != 5 || !unstable {
		t.Fatalf("expected 1/2 delay probe to expose unstable=true: ms=%v unstable=%v err=%v", ms, unstable, err)
	}
	rows := m.catalogRows(m.catalog, 1, "Flaky")
	if !rows[0].Unstable || rows[0].Delay != 5 || rows[0].TestState != "tested" {
		t.Fatalf("catalogRows did not preserve unstable state: %+v", rows[0])
	}
	health := NewNodeHealthStore(t.TempDir()).Snapshot("https://sub.invalid", "Flaky", true, rows)
	if health.DelayStatus != "measured" || health.Delay != 5 || !health.DelayUnstable {
		t.Fatalf("CurrentNodeHealth did not reflect DelayUnstable: %+v", health)
	}

	// Reset cache and run chooseFrom: lightweight confirmation must reject Flaky and select Stable.
	clear(m.delayCache)
	chosen, err := m.chooseFrom(t.Context(), []ProxyNode{{Name: "Flaky"}, {Name: "Stable"}}, NodeSelectionPolicy{})
	if err != nil || chosen != "Stable" {
		t.Fatalf("autoBatch failed to reject flaky node: chosen=%q err=%v cache=%+v", chosen, err, m.delayCache)
	}
}

func TestAutoBatchObsoleteConfirmations(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		status int
		want   string
	}{
		{"changed", http.StatusConflict, ""},
		{"removed", http.StatusNotFound, ""},
		{"busy", http.StatusTooManyRequests, ""},
		{"controller-error", http.StatusInternalServerError, ""},
		{"empty-response", http.StatusOK, ""},
		{"target-unavailable", http.StatusServiceUnavailable, "First"},
		{"target-down", http.StatusGatewayTimeout, "First"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
				switch {
				case strings.Contains(r.URL.Path, "/Busy/"):
					w.WriteHeader(http.StatusConflict)
				case strings.HasSuffix(r.URL.Query().Get("url"), "/b"):
					w.WriteHeader(tc.status)
				case strings.Contains(r.URL.Path, "/First/"):
					_, _ = w.Write([]byte(`{"delay":10}`))
				default:
					_, _ = w.Write([]byte(`{"delay":25}`))
				}
				return true
			})
			nodes := []ProxyNode{{Name: "First"}, {Name: "Busy"}, {Name: "Other"}}
			m := &MihomoProcess{
				httpClient:         ctrl.Client(),
				delayCache:         map[string]nodeDelay{},
				pendingDelays:      map[string]context.Context{},
				customDelayTargets: []string{"http://probe.invalid/a", "http://probe.invalid/b"},
				ports:              RuntimePorts{ControllerPort: ctrl.Listener.Addr().(*net.TCPAddr).Port},
				catalog:            &nodeCatalog{rows: nodes},
			}
			m.ConfigureDelayTest("auto", 1500)
			m.delayCache["Busy"] = nodeDelay{ms: 1, successes: 2, targets: 2, checkedAt: time.Now().UnixNano()}
			got, err := m.chooseFrom(t.Context(), nodes, NodeSelectionPolicy{passive: true})
			if err != nil || got != tc.want {
				t.Fatalf("chose %q, want %q, err=%v", got, tc.want, err)
			}
		})
	}
}

func BenchmarkLiveAuto(b *testing.B) {
	var hits atomic.Int64
	s, _, calls, _ := liveProvider(b, 128, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		time.Sleep(2 * time.Millisecond)
		w.WriteHeader(204)
	})
	for _, name := range []string{"new", "reuse"} {
		b.Run(name, func(b *testing.B) {
			calls.calls.Store(0)
			hits.Store(0)
			b.ReportAllocs()
			for b.Loop() {
				if name == "new" {
					s.mihomo.cacheMu.Lock()
					clear(s.mihomo.delayCache)
					s.mihomo.cacheMu.Unlock()
				}
				if _, err := s.Dispatch(b.Context(), "selectBestAutoNode", []byte("[]")); err != nil {
					b.Fatal(err)
				}
			}
			b.ReportMetric(float64(calls.calls.Load())/float64(b.N), "controller/op")
			b.ReportMetric(float64(hits.Load())/float64(b.N), "requests/op")
		})
	}
}

func TestStrictRegionSelectionSkipsFailingCandidate(t *testing.T) {
	var regionCalls []string
	var mu sync.Mutex
	ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/proxies":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Groups": map[string]any{
					SelectorName: map[string]any{"type": "Selector", "now": "JP-Bad", "all": []string{"JP-Bad", "JP-Good"}},
				},
				"Delays": map[string]int{"JP-Bad": 20, "JP-Good": 35},
			})
			return true
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/region"):
			node := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/proxies/"), "/region")
			mu.Lock()
			regionCalls = append(regionCalls, node)
			mu.Unlock()
			if node == "JP-Bad" {
				w.WriteHeader(http.StatusBadGateway)
				return true
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"Region": "JP"})
			return true
		}
		return false
	})

	svc := isolatedService(t, t.TempDir())
	attachMockRunningCore(t, svc, ctrl, "https://sub.example.com")
	now := time.Now().UnixNano()
	svc.mihomo.cacheMu.Lock()
	svc.mihomo.delayCache["JP-Bad"] = nodeDelay{ms: 20, successes: 2, checkedAt: now}
	svc.mihomo.delayCache["JP-Good"] = nodeDelay{ms: 35, successes: 2, checkedAt: now}
	svc.mihomo.cacheMu.Unlock()

	chosen, notice, err := svc.mihomo.chooseAutomatic(context.Background(), NodeSelectionPolicy{PreferredRegion: "jp", RegionFallback: "strict"}, nil)
	if err != nil || chosen != "JP-Good" || notice != "" {
		t.Fatalf("strict mode failed to skip failing /region node: chosen=%q notice=%q err=%v calls=%v", chosen, notice, err, regionCalls)
	}
	if !slices.Equal(regionCalls, []string{"JP-Bad", "JP-Good"}) {
		t.Fatalf("unexpected /region probe order: %v", regionCalls)
	}
}
