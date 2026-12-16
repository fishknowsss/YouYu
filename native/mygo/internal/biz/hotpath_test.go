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

func TestIdleLedgerCoalescesOnlyDuration(t *testing.T) {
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
	add(5)
	first := disk(5, 10000)
	for range 5 {
		add(0)
	}
	if !os.SameFile(first, disk(5, 10000)) {
		t.Fatal("idle ledger was rewritten")
	}
	add(0)
	disk(5, 70000)
	add(0)
	add(2)
	disk(7, 90000)
	add(0)
	if err := store.Flush(); err != nil {
		t.Fatal(err)
	}
	last := disk(7, 100000)
	if err := store.Flush(); err != nil || !os.SameFile(last, disk(7, 100000)) {
		t.Fatal("clean checkpoint rewritten")
	}
}

func TestSettingsCacheDetachedAndCommitOnly(t *testing.T) {
	dir := t.TempDir()
	store := NewSettingsStore(dir)
	position := &PetWindowPosition{X: 20, Y: 31}
	st, err := store.Update(AppSettingsInput{PetWindow: position, HasPetWindow: true})
	if err != nil {
		t.Fatal(err)
	}
	st.PetWindow.X = 0
	st, err = store.Read()
	if err != nil || st.PetWindow.X != 20 {
		t.Fatal("shared settings pointer")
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
	if err != nil || st.Mode != "rule" || st.PetWindow.X != 20 {
		t.Fatal("lost committed preferences")
	}
}

func historicalTraffic(t testing.TB, s *TrafficStore, now time.Time) {
	t.Helper()
	for i := range 400 {
		applyTraffic(s.cached, !s.localOnly, 512, 4096, fmt.Sprintf("节点 %03d", i%256), 10000, now.AddDate(0, 0, -i))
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
