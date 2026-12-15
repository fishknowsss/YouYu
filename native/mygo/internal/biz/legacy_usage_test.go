package biz

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func legacyFixture(t *testing.T, ledger trafficFile) (string, *TrafficStore) {
	t.Helper()
	base := t.TempDir()
	saveFixture(t, base, "traffic.json", ledger)
	return base, migrateFixture(t, base)
}

func migrateFixture(t *testing.T, base string) *TrafficStore {
	t.Helper()
	path, err := PrepareProfile(t.Context(), base)
	if err != nil {
		t.Fatal(err)
	}
	store, err := openTrafficAccount(filepath.Join(path, "cloud"), testPlatform())
	if err != nil {
		t.Fatal(err)
	}
	return store
}

func TestShareLegacyReportAcrossRollbackAndInterruptedSave(t *testing.T) {
	base := t.TempDir()
	now := time.Now()
	firstID := newUUID()
	seed := newUUID()
	ledger := map[string]any{
		"version": 4, "deviceSeed": seed, "identity": TrafficIdentity{UserID: "user", DeviceID: "device", VerificationStatus: "verified"},
		"totalUpload": 85, "totalDownload": 56, "pendingUpload": 44, "pendingDownload": 18,
		"pendingReport": pendingTrafficReport{ID: firstID, Upload: 14, Download: 6, ReportedAt: formatISOMillis(now)},
		"v1Only":        map[string]bool{"survives": true},
	}
	saveFixture(t, base, "traffic.json", ledger)
	saveFixture(t, base, "traffic-journal.json", trafficJournal{Version: 1, Entries: []journalEntry{{ID: newUUID(), Upload: 2, Download: 4, RecordedAt: now}}})
	original := readFixture(t, base, "traffic.json")
	store := migrateFixture(t, base)
	if err := store.AddTraffic(8, 7, "new", 500, now); err != nil {
		t.Fatal(err)
	}
	first, _, _, err := store.GetOrCreatePendingReport(now)
	if err != nil || first == nil || first.ID != firstID || !bytes.Equal(original, readFixture(t, base, "traffic.json")) {
		t.Fatal("existing report or legacy file changed", err)
	}
	if err := store.MarkReported(first.ID, 14, 6, nil, now); err != nil {
		t.Fatal(err)
	}
	// V1 commits its new ID, but v2 cannot replace a directory with a file.
	store.filePath = filepath.Join(filepath.Dir(store.filePath), "blocked")
	if err := os.Mkdir(store.filePath, 0700); err != nil {
		t.Fatal(err)
	}
	if report, _, _, err := store.GetOrCreatePendingReport(now); err == nil || report != nil {
		t.Fatal("non-durable report returned")
	}
	if !bytes.Equal(readFixture(t, base, "traffic.before-youyu2.json"), original) {
		t.Fatal("original ledger not retained")
	}
	saved := readFixture(t, base, "traffic.json")
	var v1 map[string]json.RawMessage
	if err = json.Unmarshal(saved, &v1); err != nil || string(v1["v1Only"]) != `{"survives":true}` {
		t.Fatal("v1 metadata dropped")
	}
	// Simulate v1 startup replaying its still-present journal.
	var m migrationRecord
	old, _, err := m.readLegacyUsage(base)
	if err != nil || m.JournalEntries != 0 || old.TotalUpload != 87 || old.TotalDownload != 60 || old.PendingUpload != 32 || old.PendingDownload != 16 || old.PendingReport == nil || old.PendingReport.ID == firstID {
		t.Fatal("v1 checkpoint", err)
	}
	reopened := migrateFixture(t, base)
	second, _, _, err := reopened.GetOrCreatePendingReport(now.Add(time.Minute))
	if err != nil || second == nil || second.ID != old.PendingReport.ID || second.ReportedAt != old.PendingReport.ReportedAt || second.Upload != 32 || second.Download != 16 {
		t.Fatal("v2 did not resume the same report", err)
	}
	if err = reopened.MarkReported(second.ID, 32, 16, nil, now); err != nil {
		t.Fatal(err)
	}
	third, _, _, err := reopened.GetOrCreatePendingReport(now)
	if err != nil || third == nil || third.ID == second.ID || third.Upload != 8 || third.Download != 7 || !bytes.Equal(saved, readFixture(t, base, "traffic.json")) {
		t.Fatal("v2-only bytes mixed with the prior version", err)
	}
}

func TestLegacyChangedBeforeConsent(t *testing.T) {
	for _, test := range []string{"extra usage", "other user", "already reported", "backup conflict"} {
		t.Run(test, func(t *testing.T) {
			ledger := trafficFile{Version: 4, DeviceSeed: newUUID(), Identity: &TrafficIdentity{UserID: "account", DeviceID: "device"}, TotalUpload: 20, TotalDownload: 10, PendingUpload: 7, PendingDownload: 3}
			base, store := legacyFixture(t, ledger)
			switch test {
			case "extra usage":
				ledger.TotalUpload++
				ledger.PendingUpload++
			case "other user":
				ledger.Identity.UserID = "someone-else"
			case "already reported":
				ledger.PendingUpload = 0
				ledger.PendingDownload = 0
			case "backup conflict":
				saveFixture(t, base, "traffic.before-youyu2.json", map[string]string{"old": "unrelated"})
			}
			saveFixture(t, base, "traffic.json", ledger)
			saved := readFixture(t, base, "traffic.json")
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("unsafe report"); w.WriteHeader(409) }))
			defer srv.Close()
			reporter := TrafficReporter{transport: testCloudTransport(t), store: store, endpoint: srv.URL}
			err := reporter.ReportPending(context.Background())
			if test == "already reported" {
				if err != nil || store.hasPendingUsage() {
					t.Fatal("legacy bytes replayed", err)
				}
			} else if (!errors.Is(err, errLegacyChanged) && !errors.Is(err, errLegacyReserve)) || !store.hasPendingUsage() {
				t.Fatal("ambiguous replay", err)
			}
			if !bytes.Equal(saved, readFixture(t, base, "traffic.json")) {
				t.Fatal("v1 data overwritten")
			}
		})
	}
}

func TestDrainMigratedReportsPreservesIDs(t *testing.T) {
	now := time.Now()
	firstID := newUUID()
	original := trafficFile{Version: 4, DeviceSeed: newUUID(), Identity: &TrafficIdentity{UserID: "account", DeviceID: "device"},
		TotalUpload: 120, TotalDownload: 220, PendingUpload: 90, PendingDownload: 120,
		PendingReport: &pendingTrafficReport{ID: firstID, Upload: 60, Download: 80, ReportedAt: formatISOMillis(now)}}
	_, store := legacyFixture(t, original)
	if err := store.AddTraffic(12, 15, "new", 100, now); err != nil {
		t.Fatal(err)
	}
	type upload struct {
		ReportID, ReportedAt       string
		UploadDelta, DownloadDelta int64
	}
	attempts := make(chan upload, 5)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var u upload
		if json.NewDecoder(r.Body).Decode(&u) != nil || u.ReportID == "" || u.ReportedAt == "" {
			t.Error("invalid report")
		}
		attempts <- u
		if len(attempts) == 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(`{"ok":true,"traffic":{"date":"2026-12-16"}}`))
	}))
	defer srv.Close()
	reporter := TrafficReporter{transport: testCloudTransport(t), store: store, endpoint: srv.URL}
	if err := reporter.ReportPending(t.Context()); err == nil || len(attempts) != 2 || !store.hasPendingUsage() {
		t.Fatal("sync did not stop on first error", err)
	}
	if err := reporter.ReportPending(t.Context()); err != nil || len(attempts) != 4 || store.hasPendingUsage() {
		t.Fatal("sync did not finish the pre-existing queue", err)
	}
	first, legacy, retry, newer := <-attempts, <-attempts, <-attempts, <-attempts
	if first.ReportID != firstID || first.UploadDelta != 60 || first.DownloadDelta != 80 ||
		legacy.ReportID == firstID || legacy.UploadDelta != 30 || legacy.DownloadDelta != 40 || retry != legacy ||
		newer.ReportID == legacy.ReportID || newer.ReportID == firstID || newer.UploadDelta != 12 || newer.DownloadDelta != 15 {
		t.Fatal("migrated report overlap")
	}
}
