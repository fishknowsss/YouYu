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
	at := time.Date(2026, 12, 15, 23, 58, 0, 0, beijingZone)
	s := open()
	historicalTraffic(t, s, at)
	initial := s.cached.TotalUpload
	base, _ := os.Stat(path)
	for i := range 5 {
		if err := s.AddTraffic(11, 23, "A", 10000, at.Add(time.Duration(i)*10*time.Second)); err != nil {
			t.Fatal(err)
		}
	}
	after, _ := os.Stat(path)
	if !os.SameFile(base, after) {
		t.Fatal("history rewritten on hot samples")
	}
	s = open()
	if s.cached.TotalUpload != initial+55 || s.cached.NodeUsage["A"].DurationMs != 50000 || s.cached.PendingUpload != 0 {
		t.Fatal("durable local delta was lost or charged to an account")
	}
	old := s.samplePath()
	data, err := os.ReadFile(old)
	if err != nil {
		t.Fatal(err)
	}
	s.filePath = dir
	if err := s.AddTraffic(7, 9, "B", 4000, at.Add(time.Minute)); err == nil {
		t.Fatal("expected merge failure")
	}
	s.filePath = path
	if open().cached.TotalUpload != initial+55 {
		t.Fatal("failed merge damaged committed delta")
	}
	if err := s.AddTraffic(1, 2, "A", 1000, at.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	// Simulate interruption after the checkpoint and before old delta removal.
	if err := os.WriteFile(old, data, 0600); err != nil {
		t.Fatal(err)
	}
	s = open()
	if f := s.cached; f.TotalUpload != initial+63 || f.NodeUsage["A"].DurationMs != 51000 || f.NodeUsage["B"].Upload != 7 || f.Daily["2026-12-16"].Upload != 1 {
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

func TestAccountLedgerReopen(t *testing.T) {
	dir := t.TempDir()
	s := testAccount(t, dir)
	now := time.Now()
	if _, err := s.ActivateIdentity(TrafficIdentity{UserID: "u", DeviceID: "d", Name: "甲"}, ActivationTotals{}, now); err != nil {
		t.Fatal(err)
	}
	historicalTraffic(t, s, now)
	up := s.cached.PendingUpload
	if err := s.AddTraffic(3, 5, "A", 10, now); err != nil {
		t.Fatal(err)
	}
	s = testAccount(t, dir)
	report, _, _, err := s.GetOrCreatePendingReport(now)
	if err != nil || report == nil || report.Upload != up+3 {
		t.Fatal("delta missing from durable report", err)
	}
	if err := s.AddTraffic(7, 11, "A", 10, now); err != nil {
		t.Fatal(err)
	}
	s = testAccount(t, dir)
	if err := s.MarkReported(report.ID, report.Upload, report.Download, nil, now); err != nil {
		t.Fatal(err)
	}
	s = testAccount(t, dir)
	if s.cached.PendingUpload != 7 || s.cached.PendingDownload != 11 || s.cached.PendingReport != nil {
		t.Fatal("acknowledgement double counted or consumed new traffic")
	}
}

func TestTrafficAckAcrossMidnightKeepsConcurrentUsage(t *testing.T) {
	dir := t.TempDir()
	s := testAccount(t, dir)
	before := time.Date(2026, 12, 15, 23, 59, 59, 0, beijingZone)
	after := before.Add(2 * time.Second)
	if _, err := s.ActivateIdentity(TrafficIdentity{UserID: "u", DeviceID: "d"}, ActivationTotals{Date: BeijingDateKey(before)}, before); err != nil {
		t.Fatal(err)
	}
	if err := s.AddTraffic(50, 70, "A", 1000, before); err != nil {
		t.Fatal(err)
	}
	batch, _, _, err := s.GetOrCreatePendingReport(before)
	if err != nil || batch == nil {
		t.Fatal("missing batch", err)
	}
	if err := s.AddTraffic(3, 9, "B", 2000, after); err != nil {
		t.Fatal(err)
	}
	s = testAccount(t, dir)
	retry, _, _, err := s.GetOrCreatePendingReport(after)
	if err != nil || retry == nil || retry.ID != batch.ID || retry.ReportedAt != batch.ReportedAt || retry.Upload != 50 || retry.Download != 70 {
		t.Fatal("usage or idempotency key changed during recovery", err)
	}
	totals := &ActivationTotals{Date: BeijingDateKey(after), TotalUpload: 150, TotalDownload: 170, TodayUpload: 50, TodayDownload: 70}
	if err := s.MarkReported(batch.ID, 50, 70, totals, after); err != nil {
		t.Fatal(err)
	}
	s = testAccount(t, dir)
	if err := s.MarkReported(batch.ID, 50, 70, totals, after); err == nil {
		t.Fatal("acknowledgement consumed twice")
	}
	_, stats := s.Snapshot(after)
	if stats.TodayUpload != 53 || stats.TodayDownload != 79 || stats.TotalUpload != 153 || stats.TotalDownload != 179 || stats.PendingUpload != 3 || stats.PendingDownload != 9 {
		t.Fatal("midnight acknowledgement hid newer traffic", stats)
	}
}

func TestAccountLedgerRejectsUnrelatedDelta(t *testing.T) {
	dir := t.TempDir()
	s := testAccount(t, dir)
	before := readLedgerFile(t, s.filePath)
	if err := writeJSONAtomic(s.samplePath(), journalEntry{ID: newUUID(), RecordedAt: time.Now(), Upload: 12}); err != nil {
		t.Fatal(err)
	}
	delta := readLedgerFile(t, s.samplePath())
	if _, err := openTrafficAccount(dir, testPlatform()); err == nil {
		t.Fatal("ignored unpaired account delta")
	}
	if !bytes.Equal(before, readLedgerFile(t, s.filePath)) || !bytes.Equal(delta, readLedgerFile(t, s.samplePath())) {
		t.Fatal("altered unpaired files")
	}
}
