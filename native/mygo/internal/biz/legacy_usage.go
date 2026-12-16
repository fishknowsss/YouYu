package biz

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var errLegacyBusy = errors.New("旧版数据正被占用，请退出旧版后重试")
var errLegacyChanged = errors.New("旧版账本已变化，请先在旧版同步用量并退出")
var errLegacyReserve = errors.New("无法保存旧版回退账本，待报用量已保留")

func isLegacyUsageError(err error) bool {
	return errors.Is(err, errLegacyBusy) || errors.Is(err, errLegacyChanged) || errors.Is(err, errLegacyReserve)
}

// An existing v1 report already carries the server's idempotency key. Only
// bytes not covered by that report need a shared ID on first opt-in.
type legacyUsageBatch struct {
	TotalUpload   int64  `json:"totalUpload"`
	TotalDownload int64  `json:"totalDownload"`
	Upload        int64  `json:"upload"`
	Download      int64  `json:"download"`
	EarlierID     string `json:"earlierId,omitempty"`
}

func legacyRemainder(f *trafficFile) *legacyUsageBatch {
	if f.Identity == nil {
		return nil
	}
	batch := legacyUsageBatch{TotalUpload: f.TotalUpload, TotalDownload: f.TotalDownload, Upload: f.PendingUpload, Download: f.PendingDownload}
	if old := f.PendingReport; old != nil {
		batch.Upload -= old.Upload
		batch.Download -= old.Download
		batch.EarlierID = old.ID
	}
	if batch.Upload == 0 && batch.Download == 0 {
		return nil
	}
	return &batch
}

func newPendingReport(f *trafficFile, now time.Time) *pendingTrafficReport {
	dayKey := BeijingDateKey(now)
	day := f.Daily[dayKey]
	return &pendingTrafficReport{ID: newUUID(), Upload: f.PendingUpload, Download: f.PendingDownload,
		ReportedAt: formatISOMillis(now), LocalDate: dayKey, LocalDayUpload: &day.Upload, LocalDayDownload: &day.Download}
}

// Called only by the enabled account, after its earlier report is acknowledged.
// Lock in v1 first. An interruption before v2 commits simply adopts the stored
// v1 ID on retry. Never fold any traffic first measured in v2 into that ID.
func (s *TrafficStore) shareLegacyBatch(f *trafficFile, now time.Time) (*pendingTrafficReport, error) {
	batch := f.LegacyBatch
	dir := filepath.Dir(s.filePath)
	if filepath.Base(dir) != "cloud" || filepath.Base(filepath.Dir(dir)) != "v2" || batch.Upload < 0 || batch.Download < 0 ||
		f.PendingUpload < batch.Upload || f.PendingDownload < batch.Download || batch.Upload == 0 && batch.Download == 0 {
		return nil, errLegacyChanged
	}
	base := filepath.Dir(filepath.Dir(dir))
	unlock, err := lockLegacyProfile(base)
	if err != nil {
		return nil, err
	}
	defer unlock()
	path := filepath.Join(base, "traffic.json")
	before, err := os.Lstat(path)
	if err != nil || !before.Mode().IsRegular() {
		return nil, errLegacyChanged
	}
	var source migrationRecord
	current, raw, err := source.readLegacyUsage(base)
	if err != nil || len(source.Recovered) > 0 || current == nil || current.Identity == nil || current.DeviceSeed != s.seed {
		return nil, errLegacyChanged
	}
	old := current.Identity
	if old.VerificationStatus == "pending" {
		name := old.Name
		if current.PendingRegistration != nil {
			name = current.PendingRegistration.Name
		}
		if name == "" || !strings.EqualFold(strings.TrimSpace(name), f.Identity.Name) {
			return nil, errLegacyChanged
		}
	} else if old.UserID != f.Identity.UserID || old.DeviceID != f.Identity.DeviceID {
		return nil, errLegacyChanged
	}
	// The user may have gone back to v1 since the import. An empty queue with
	// monotone counters on the very same device no longer needs replay.
	if current.TotalUpload >= batch.TotalUpload && current.TotalDownload >= batch.TotalDownload &&
		current.PendingUpload == 0 && current.PendingDownload == 0 && current.PendingReport == nil {
		f.PendingUpload -= batch.Upload
		f.PendingDownload -= batch.Download
		if f.PendingUpload == 0 && f.PendingDownload == 0 {
			f.ReportStatus = "synced"
			f.ReportError = ""
		}
		return nil, nil
	}
	if current.TotalUpload != batch.TotalUpload || current.TotalDownload != batch.TotalDownload {
		return nil, errLegacyChanged
	}
	if prior := current.PendingReport; prior != nil {
		if prior.ID != batch.EarlierID {
			if prior.Upload == batch.Upload && prior.Download == batch.Download && current.PendingUpload == batch.Upload && current.PendingDownload == batch.Download {
				return prior, nil
			}
			return nil, errLegacyChanged
		}
		// v2 received the acknowledgement for this older, already-numbered batch.
		current.PendingUpload -= prior.Upload
		current.PendingDownload -= prior.Download
	}
	if current.PendingUpload != batch.Upload || current.PendingDownload != batch.Download {
		return nil, errLegacyChanged
	}
	current.PendingReport = newPendingReport(current, now)
	if err := reserveLegacyReport(path, before, raw, current, source.JournalEntries > 0); err != nil {
		return nil, err
	}
	return current.PendingReport, nil
}

// Preserve unknown v1 fields and the original inode with its permissions.
// Applied journal IDs keep v1 from replaying an interrupted checkpoint twice.
func reserveLegacyReport(path string, before os.FileInfo, raw []byte, current *trafficFile, replayed bool) error {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return errLegacyChanged
	}
	changes := map[string]any{"pendingUpload": current.PendingUpload, "pendingDownload": current.PendingDownload,
		"pendingReport": current.PendingReport, "reportStatus": "pending"}
	if replayed {
		changes["totalUpload"] = current.TotalUpload
		changes["totalDownload"] = current.TotalDownload
		changes["daily"] = current.Daily
		changes["nodeUsage"] = current.NodeUsage
		changes["lastUpdatedAt"] = current.LastUpdatedAt
		changes["appliedJournalIds"] = current.AppliedJournalIDs
	}
	for name, value := range changes {
		data, err := json.Marshal(value)
		if err != nil {
			return errLegacyReserve
		}
		fields[name] = data
	}
	backup := filepath.Join(filepath.Dir(path), "traffic.before-youyu2.json")
	if err := os.Link(path, backup); err != nil && !errors.Is(err, os.ErrExist) {
		return errLegacyReserve
	}
	archived, err := os.Lstat(backup)
	if err != nil || !os.SameFile(before, archived) {
		return errLegacyReserve
	}
	actual, err := os.Lstat(path)
	if err != nil || !os.SameFile(before, actual) || actual.Size() != before.Size() || !actual.ModTime().Equal(before.ModTime()) {
		return errLegacyChanged
	}
	if err := writeJSONAtomic(path, fields); err != nil {
		return errLegacyReserve
	}
	return nil
}
