package biz

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLiveLedgerReopen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "local-usage.json")
	open := func() *TrafficStore {
		t.Helper()
		s := &TrafficStore{localOnly: true, filePath: path}
		if err := s.loadLocal(); err != nil {
			t.Fatal(err)
		}
		return s
	}
	at := time.Date(2026, 12, 15, 23, 57, 0, 0, beijingZone)
	s := open()
	historicalTraffic(t, s, at)
	initial := s.cached.TotalUpload
	base, _ := os.Stat(path)
	// First 6 samples within 50s coalesce; 7th sample at +60s writes only the .delta file.
	for i := range 7 {
		if err := s.AddTraffic(11, 23, "A", 10000, at.Add(time.Duration(i)*10*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	after, _ := os.Stat(path)
	if !os.SameFile(base, after) {
		t.Fatal("history rewritten on hot samples")
	}
	s = open()
	if s.cached.TotalUpload != initial+77 || s.cached.NodeUsage["A"].DurationMs != 70000 || s.cached.PendingUpload != 0 {
		t.Fatal("durable local delta was lost or altered")
	}
	old := s.samplePath()
	data, err := os.ReadFile(old)
	if err != nil {
		t.Fatal(err)
	}
	s.filePath = dir
	if err := s.AddTraffic(7, 9, "B", 4000, at.Add(2*time.Minute)); err == nil {
		t.Fatal("expected merge failure")
	}
	s.filePath = path
	if open().cached.TotalUpload != initial+77 {
		t.Fatal("failed merge damaged committed delta")
	}
	if err := s.AddTraffic(1, 2, "A", 1000, at.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	// Simulate interruption after the checkpoint and before old delta removal.
	if err := os.WriteFile(old, data, 0600); err != nil {
		t.Fatal(err)
	}
	s = open()
	if f := s.cached; f.TotalUpload != initial+85 || f.NodeUsage["A"].DurationMs != 71000 || f.NodeUsage["B"].Upload != 7 || f.Daily["2026-12-16"].Upload != 1 {
		t.Fatal("merged wrong day, node or duplicate usage")
	}
	corrupt := s.samplePath()
	data = bytes.Replace(data, []byte(s.cached.MergedSampleID), []byte(newUUID()), 1)
	if err := os.WriteFile(corrupt, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.loadLocal(); err == nil {
		t.Fatal("mismatched ledger accepted")
	}
	if err := os.Rename(path, path+".backup"); err != nil {
		t.Fatal(err)
	}
	if err := s.loadLocal(); err == nil {
		t.Fatal("ledger recreated over orphaned delta")
	}
	if _, err := os.Stat(corrupt); err != nil {
		t.Fatal(err)
	}
}

func TestTrafficHistoryScopesAndCompletedDays(t *testing.T) {
	s := &TrafficStore{filePath: filepath.Join(t.TempDir(), "local-usage.json"), localOnly: true}
	if err := s.loadLocal(); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 31, 16, 1, 0, 0, time.UTC)
	add := func(id string, at time.Time, up, down int64) {
		if err := s.addSubscriptionTraffic(id, up, down, "", 0, at); err != nil {
			t.Fatal(err)
		}
	}
	add("A", now, 900, 1500)
	if s.Snapshot(now).AverageDays != 0 {
		t.Fatal("partial first day counted")
	}
	add("B", now.AddDate(0, 0, -15), 88, 100)
	add("A", now.AddDate(0, 0, -3), 21, 39)
	add("A", now.Add(-2*time.Minute), 21, 45)
	all, sub := s.profileSnapshot(now, "A")
	if all.AverageDays != 7 || all.AverageUpload != 6 || all.AverageDownload != 12 || sub.AverageDays != 3 || sub.AverageUpload != 14 || sub.AverageDownload != 28 {
		t.Fatalf("calendar window or scope mismatch: %+v, %+v", all, sub)
	}
	h := s.history(now, "A")
	if h.Today != "2027-01-01" || len(h.Days) != 3 || h.Days[0].Upload != 900 || h.Days[1].Date != "2026-12-31" || h.Days[2].Download != 39 || len(s.history(now, "").Days) != 4 || len(s.history(now, "unknown").Days) != 0 {
		t.Fatalf("unexpected history %+v", h)
	}
}
