package biz

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"time"
)

// A large ledger has one atomic, cumulative delta for its current day
// and node. Its UUID belongs to the exact base that was saved, including
// that account's server totals and pending report. Never scan the directory
// or replay a sample onto another base after a crash or a rollback.
func (s *TrafficStore) samplePath() string { return s.filePath + ".delta" }

func (f *trafficFile) validSampleIDs() bool {
	return (f.SampleID == "" || journalIDPattern.MatchString(f.SampleID)) &&
		(f.MergedSampleID == "" || f.MergedSampleID != f.SampleID && journalIDPattern.MatchString(f.MergedSampleID))
}

func (s *TrafficStore) loadSample() error {
	f := s.cached
	bad := errors.New("流量增量异常，已保留原件")
	data, err := regularFile(s.samplePath(), 16<<10)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var delta journalEntry
	if err != nil || json.Unmarshal(data, &delta) != nil || delta.ID == "" {
		return bad
	}
	if delta.ID == f.MergedSampleID {
		return nil
	}
	if delta.ID != f.SampleID || delta.RecordedAt.IsZero() || len(delta.SubscriptionID) > 1024 ||
		delta.Upload < 0 || delta.Download < 0 || delta.Duration < 0 || len(delta.NodeName) > 1024 ||
		delta.Upload > math.MaxInt64-f.TotalUpload || delta.Download > math.MaxInt64-f.TotalDownload {
		return bad
	}
	for _, base := range []*trafficFile{f, f.Subscriptions[delta.SubscriptionID]} {
		if base == nil {
			continue
		}
		day := base.Daily[BeijingDateKey(delta.RecordedAt)]
		nu := base.NodeUsage[delta.NodeName]
		if delta.Upload > math.MaxInt64-day.Upload || delta.Download > math.MaxInt64-day.Download ||
			(delta.NodeName != "" && (delta.Duration > math.MaxInt64-nu.DurationMs || delta.Upload > math.MaxInt64-nu.Upload || delta.Download > math.MaxInt64-nu.Download)) {
			return bad
		}
	}
	applyUsageSample(f, delta.SubscriptionID, delta.Upload, delta.Download, delta.NodeName, delta.Duration, delta.RecordedAt)
	s.sample = &delta
	s.lastCheckpoint = delta.RecordedAt
	s.dirty = true
	return nil
}

func (s *TrafficStore) accumulateSample(id string, up, down int64, node string, duration int64, now time.Time) {
	if len(node) > 1024 || len(id) > 1024 {
		s.mergeRequired = true
		return
	}
	if s.sample == nil {
		s.sample = &journalEntry{ID: s.cached.SampleID, NodeName: node, SubscriptionID: id}
	} else if s.sample.SubscriptionID != id || s.sample.NodeName != node || BeijingDateKey(s.sample.RecordedAt) != BeijingDateKey(now) {
		// From here through the next successful checkpoint the in-memory
		// totals include more than one bucket. Keep the prior delta on disk
		// if that checkpoint fails, and retry with the full totals.
		s.mergeRequired = true
		return
	}
	s.sample.Upload += up
	s.sample.Download += down
	s.sample.Duration += duration
	s.sample.RecordedAt = now.UTC()
}
