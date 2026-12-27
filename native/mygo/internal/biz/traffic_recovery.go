package biz

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

var errLocalRecovery = errors.New("无法安全恢复本机流量，原件已保留。请先备份 v2 目录，再还原同一次备份的本机流量文件和增量。")

// A local backup must never import an account, a report or a newer schema.
// Both totals are required, including explicit zeroes in a fresh checkpoint.
func decodeLocalBase(data []byte) (*trafficFile, error) {
	var wire struct {
		trafficFile
		Upload   *int64 `json:"totalUpload"`
		Download *int64 `json:"totalDownload"`
	}
	if json.Unmarshal(data, &wire) != nil {
		return nil, errLocalRecovery
	}
	f := &wire.trafficFile
	if f.Version > 4 {
		return nil, errNewerProfile
	}
	if f.Version != 4 || wire.Upload == nil || wire.Download == nil {
		return nil, errLocalRecovery
	}
	f.TotalUpload, f.TotalDownload = *wire.Upload, *wire.Download
	if invalidLocalLedger(f) {
		return nil, errLocalRecovery
	}
	for id, ledger := range f.Subscriptions {
		if id == "" || ledger == nil || ledger.Version != 4 || len(ledger.Subscriptions) > 0 || ledger.SampleID != "" || ledger.MergedSampleID != "" || invalidLocalLedger(ledger) || ledger.TotalUpload > f.TotalUpload || ledger.TotalDownload > f.TotalDownload {
			return nil, errLocalRecovery
		}
		normalizeLedger(ledger)
	}
	return normalizeLedger(f), nil
}

func invalidLocalLedger(f *trafficFile) bool {
	return validateLedger(f) != nil || f.DeviceSeed != "" || len(f.ProtectedDevice) != 0 || f.Identity != nil ||
		f.PendingReport != nil || f.PendingRegistration != nil || f.PendingUpload != 0 || f.PendingDownload != 0 || f.LegacyBatch != nil ||
		f.ServerSyncedAt != "" || f.ServerTodayDate != "" || f.LastReportedAt != "" ||
		len(f.AppliedJournalIDs) != 0 ||
		f.ServerUserID != "" || f.ServerDeviceID != "" || f.ServerTotalUpload != nil || f.ServerTotalDownload != nil || f.ServerTodayUpload != nil || f.ServerTodayDownload != nil || f.ServerTodayLocalUpload != nil || f.ServerTodayLocalDownload != nil ||
		!f.validSampleIDs()
}

// Written just once per profile. A lost pair of checkpoints must never be
// confused with an installation that has not yet recorded any usage.
func (s *TrafficStore) markLocalUse() error {
	path := s.filePath + ".initialized"
	info, err := os.Lstat(path)
	if err == nil && info.Mode().IsRegular() {
		return nil
	}
	if !errors.Is(err, os.ErrNotExist) || writeFileAtomic(path, []byte("1\n")) != nil {
		return errLocalRecovery
	}
	return nil
}

func (s *TrafficStore) firstLocalUse() bool {
	if _, err := os.Lstat(s.filePath + ".initialized"); !errors.Is(err, os.ErrNotExist) {
		return false
	}
	if _, err := os.Lstat(s.samplePath()); !errors.Is(err, os.ErrNotExist) {
		return false
	}
	// An imported profile that previously contained usage is not a new profile,
	// even if both local checkpoints have disappeared.
	data, err := regularFile(filepath.Join(filepath.Dir(s.filePath), "migration.json"), 64<<10)
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	var record migrationRecord
	if err != nil || json.Unmarshal(data, &record) != nil || record.Version != 1 {
		return false
	}
	for _, file := range record.Source {
		if file == "traffic.json" || file == "traffic.json.bak" {
			return false
		}
	}
	return record.JournalEntries == 0
}

// The primary and its mirror are independent files. Archive malformed data
// before replacing a directory entry. Never follow links or write through an
// existing inode, even if a legacy copy was hard-linked to the primary.
func replaceLocalBase(path string, data []byte, damaged bool) error {
	if damaged {
		if err := os.Link(path, path+".damaged-"+randomHex(6)); err != nil {
			return errLocalRecovery
		}
	}
	if err := writeFileAtomic(path, data); err != nil {
		return errLocalRecovery
	}
	return nil
}

func (s *TrafficStore) loadLocal() error {
	path, bak := s.filePath, s.filePath+".bak"
	primary, err := regularFile(path, 32<<20)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errLocalRecovery
	}
	backup, err := regularFile(bak, 32<<20)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errLocalRecovery
	}
	if primary == nil && backup == nil {
		if !s.firstLocalUse() {
			return errLocalRecovery
		}
		s.firstCheckpoint = true
		s.cached = normalizeLedger(&trafficFile{})
		return nil
	}
	base, err := decodeLocalBase(primary)
	if errors.Is(err, errNewerProfile) {
		return err
	}
	restore := err != nil
	if restore {
		base, err = decodeLocalBase(backup)
		if err != nil {
			return err
		}
	}

	// Verify the delta against this exact checkpoint before repairing either
	// file. Keep the raw bytes separate: loadSample applies the delta in memory.
	next := TrafficStore{localOnly: true, filePath: path, cached: base}
	if next.loadSample() != nil {
		return errLocalRecovery
	}
	if restore {
		if err = replaceLocalBase(path, backup, primary != nil); err != nil {
			return err
		}
	} else if !bytes.Equal(primary, backup) {
		// Seed an old 2.0 profile or finish an interrupted checkpoint. Never use
		// a stale backup to overwrite a valid primary or a later file format.
		damaged := false
		if backup != nil {
			_, decodeErr := decodeLocalBase(backup)
			if errors.Is(decodeErr, errNewerProfile) {
				return decodeErr
			}
			damaged = decodeErr != nil
		}
		if err = replaceLocalBase(bak, primary, damaged); err != nil {
			return err
		}
	}
	if err = s.markLocalUse(); err != nil {
		return err
	}
	s.firstCheckpoint = false
	s.cached, s.sample, s.dirty, s.lastCheckpoint = next.cached, next.sample, next.dirty, next.lastCheckpoint
	s.mergeRequired = false
	s.localRestored = restore
	return nil
}

// A successful local checkpoint includes a separate, byte-identical base.
// On interruption the primary is authoritative. Keep the old delta until
// both copies contain its consumed ID. No history is copied on delta writes.
func writeLocalCheckpoint(path string, f *trafficFile) (committed bool, err error) {
	data, err := json.Marshal(f)
	if err != nil {
		return false, err
	}
	data = append(data, '\n')
	if err = writeFileAtomic(path, data); err != nil {
		return false, err
	}
	if err = writeFileAtomic(path+".bak", data); err != nil {
		return true, errors.New("无法保存本机流量备份，请检查存储权限")
	}
	return true, nil
}
