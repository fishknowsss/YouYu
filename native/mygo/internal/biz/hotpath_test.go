package biz

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func BenchmarkLocalSnapshot(b *testing.B) {
	svc, err := NewService(Options{DataDir: b.TempDir(), Platform: &privateNetwork{PlatformAdapter: NewDefaultPlatformAdapter("")}})
	if err != nil {
		b.Fatal(err)
	}
	defer svc.Close()
	ctx := b.Context()
	if _, err = svc.ReadSnapshot(ctx); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err = svc.ReadSnapshot(ctx); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkUsageSummary(b *testing.B) {
	at := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	store := &TrafficStore{localOnly: true, cached: normalizeLedger(&trafficFile{})}
	for i := range 4096 {
		applyTraffic(store.cached, int64(i+1), 0, fmt.Sprintf("local-%d", i), int64(4096-i), at)
	}
	stats := store.Snapshot(at)
	if stats.NodeUsage.MostUsed.Name != "local-4095" || stats.NodeUsage.LongestUsed.Name != "local-0" {
		b.Fatal("wrong ranking")
	}
	b.ReportAllocs()
	for b.Loop() {
		store.Snapshot(at)
	}
}

func TestUsageRankings(t *testing.T) {
	at := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	store := &TrafficStore{localOnly: true, cached: normalizeLedger(&trafficFile{}), filePath: filepath.Join(t.TempDir(), "usage.json")}
	nodes := store.cached.NodeUsage
	nodes["A"] = trafficNodeUsage{Upload: 100, DurationMs: 400}
	nodes["B"] = trafficNodeUsage{Download: 100, DurationMs: 500, LastUsedAt: "2026-12-16T00:00:00+08:00"}
	nodes["C"] = trafficNodeUsage{Upload: 50, Download: 50, DurationMs: 500, LastUsedAt: "2026-12-15T21:00:00Z"}
	nodes["D"] = trafficNodeUsage{Download: 90, DurationMs: 500}
	check := func(most, longest string) {
		t.Helper()
		stats := store.Snapshot(at)
		a, b := stats.NodeUsage.MostUsed, stats.NodeUsage.LongestUsed
		if a == nil || b == nil || a.Name != most || b.Name != longest {
			t.Fatalf("wrong leaders %v %v, want %s %s", a, b, most, longest)
		}
		a.Name = "not shared"
	}
	check("C", "C")
	if err := store.AddTraffic(1, 0, "A", 0, at); err != nil {
		t.Fatal(err)
	}
	check("A", "C")
	if err := store.AddTraffic(0, 0, "D", 200, at); err != nil {
		t.Fatal(err)
	}
	check("A", "D")
	if err := store.AddTraffic(5, 10, "D", 0, at); err != nil {
		t.Fatal(err)
	}
	check("D", "D")
	check("D", "D")
}

func BenchmarkIdleLedger(b *testing.B) {
	store := &TrafficStore{localOnly: true, filePath: filepath.Join(b.TempDir(), "local-usage.json")}
	if err := store.loadLocal(); err != nil {
		b.Fatal(err)
	}
	now := time.Now()
	if err := store.AddTraffic(1, 0, "test", 10000, now); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		now = now.Add(10 * time.Second)
		if err := store.AddTraffic(0, 0, "test", 10000, now); err != nil {
			b.Fatal(err)
		}
	}
}

func TestTrafficCoalescesSmallSamplesTo60sAndFlushesOnLargeOrExplicitFlush(t *testing.T) {
	dir := t.TempDir()
	store := &TrafficStore{localOnly: true, filePath: filepath.Join(dir, "local-usage.json")}
	if err := store.loadLocal(); err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	add := func(bytes int64) {
		at = at.Add(10 * time.Second)
		if err := store.AddTraffic(bytes, 0, "node", 10000, at); err != nil {
			t.Fatal(err)
		}
	}
	disk := func(up, ms int64) os.FileInfo {
		t.Helper()
		s := &TrafficStore{localOnly: true, filePath: store.filePath}
		if err := s.loadLocal(); err != nil {
			t.Fatal(err)
		}
		if f := s.cached; f.TotalUpload != up || f.NodeUsage["node"].DurationMs != ms {
			t.Fatal("disk ledger", f.TotalUpload, f.NodeUsage)
		}
		info, err := os.Stat(store.filePath)
		if err != nil {
			t.Fatal(err)
		}
		return info
	}
	// First sample establishes the 60s window; 5 more small samples stay coalesced.
	add(5)
	if _, err := os.Stat(store.filePath); !os.IsNotExist(err) {
		t.Fatal("small first sample flushed immediately")
	}
	for range 5 {
		add(0)
	}
	if _, err := os.Stat(store.filePath); !os.IsNotExist(err) {
		t.Fatal("samples under 60s flushed prematurely")
	}
	// +60s triggers coalesced checkpoint.
	add(0)
	first := disk(5, 70000)
	// Next small byte delta stays coalesced within the new 60s window.
	add(2)
	if !os.SameFile(first, disk(5, 70000)) {
		t.Fatal("small delta under 60s rewrote disk checkpoint")
	}
	// >10 MiB single delta flushes immediately.
	const big = (10 << 20) + 1
	add(big)
	afterBig := disk(7+big, 90000)
	if os.SameFile(first, afterBig) {
		t.Fatal(">10MiB delta did not flush immediately")
	}
	add(0)
	if err := store.Flush(); err != nil {
		t.Fatal(err)
	}
	last := disk(7+big, 100000)
	if err := store.Flush(); err != nil || !os.SameFile(last, disk(7+big, 100000)) {
		t.Fatal("clean checkpoint rewritten")
	}
}

func TestSettingsCacheDetachedAndCommitOnly(t *testing.T) {
	dir := t.TempDir()
	store := NewSettingsStore(dir)
	st, err := store.Read()
	if err != nil {
		t.Fatal(err)
	}
	st.PetWindow = &PetWindowPosition{X: 20, Y: 31}
	st.FavoriteNodes = []string{"JP-01"}
	if err = store.save(st); err != nil {
		t.Fatal(err)
	}
	st, err = store.Read()
	if err != nil {
		t.Fatal(err)
	}
	st.PetWindow.X = 0
	st.FavoriteNodes[0] = "MUTATED"
	st, err = store.Read()
	if err != nil || st.PetWindow.X != 20 || st.FavoriteNodes[0] != "JP-01" {
		t.Fatal("shared settings pointer or slice")
	}
	original := store.filePath
	store.filePath = dir
	if err = store.save(st); err != nil {
		t.Fatal("unchanged settings tried to write")
	}
	st.PetWindow.X = 15
	if err = store.save(st); err == nil {
		t.Fatal("ignored a new pet position")
	}
	st.Mode = "global"
	if err = store.save(st); err == nil {
		t.Fatal("expected write failure")
	}
	store.filePath = original
	st, err = store.Read()
	if err != nil || st.Mode != "rule" || st.PetWindow.X != 20 || st.FavoriteNodes[0] != "JP-01" {
		t.Fatal("lost committed preferences")
	}
}

func historicalTraffic(t testing.TB, s *TrafficStore, now time.Time) {
	t.Helper()
	for i := range 400 {
		applyTraffic(s.cached, 512, 4096, fmt.Sprintf("节点 %03d", i%256), 10000, now.AddDate(0, 0, -i))
	}
	if err := s.writeLocked(s.cached); err != nil {
		t.Fatal(err)
	}
}

func BenchmarkActiveLedger(b *testing.B) {
	s := &TrafficStore{localOnly: true, filePath: filepath.Join(b.TempDir(), "local-usage.json")}
	if err := s.loadLocal(); err != nil {
		b.Fatal(err)
	}
	at := time.Date(2026, 12, 15, 1, 0, 0, 0, beijingZone)
	historicalTraffic(b, s, at)
	b.ReportAllocs()
	for b.Loop() {
		at = at.Add(10 * time.Second)
		if err := s.AddTraffic(512, 8192, "节点 011", 10000, at); err != nil {
			b.Fatal(err)
		}
	}
	path := s.filePath
	if s.sample != nil {
		path = s.samplePath()
	}
	info, err := os.Stat(path)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportMetric(float64(info.Size()), "sample-B")
}
