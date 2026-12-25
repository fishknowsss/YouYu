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
