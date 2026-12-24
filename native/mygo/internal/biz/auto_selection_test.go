package biz

import (
	"context"
	"errors"
	"net/http"
	"strings"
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
	result := callSnapshot(t, s, "selectBestAutoNode", "[]")
	stored, err := s.settings.Read()
	if err != nil || stored.Strategy != "auto" || stored.SelectedNode != "" || result.Strategy != "auto" || result.NodeSelectionNotice == nil || result.CurrentNode == nodes[23].Name {
		t.Fatal("automatic action pinned manual choice or failed to mention regional fallback", stored.Strategy, result.CurrentNode, result.Strategy, err)
	}
	first := calls.calls.Load()
	again := callSnapshot(t, s, "selectBestAutoNode", "[]")
	if first != int64(delayTestConcurrency) || requests.Load() != first*2 || calls.calls.Load() != first || again.CurrentNode != result.CurrentNode {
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
