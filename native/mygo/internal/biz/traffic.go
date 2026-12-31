package biz

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

var beijingZone = time.FixedZone("Asia/Shanghai", 8*3600)

const (
	isoMillisLayout            = "2006-01-02T15:04:05.000Z"
	trafficFlushInterval       = time.Minute
	trafficImmediateFlushBytes = 10 << 20
)

func formatISOMillis(t time.Time) string {
	return t.UTC().Format(isoMillisLayout)
}

func BeijingDateKey(t time.Time) string {
	return t.In(beijingZone).Format("2006-01-02")
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

type trafficDay struct {
	Upload   int64 `json:"upload"`
	Download int64 `json:"download"`
}

type trafficNodeUsage struct {
	Upload     int64  `json:"upload"`
	Download   int64  `json:"download"`
	DurationMs int64  `json:"durationMs"`
	LastUsedAt string `json:"lastUsedAt,omitempty"`
}

// Legacy cloud fields remain decodable for read-only v1 traffic.json validation
// and strict rejection when verifying local-usage.json integrity.
type legacyTrafficIdentity struct {
	UserID             string `json:"userId"`
	DeviceID           string `json:"deviceId"`
	Name               string `json:"name"`
	DeviceName         string `json:"deviceName,omitempty"`
	RegisteredAt       string `json:"registeredAt"`
	LastReportedAt     string `json:"lastReportedAt,omitempty"`
	VerificationStatus string `json:"verificationStatus,omitempty"`
}

type pendingTrafficReport struct {
	ID               string `json:"id"`
	Upload           int64  `json:"upload"`
	Download         int64  `json:"download"`
	ReportedAt       string `json:"reportedAt"`
	LocalDate        string `json:"localDate,omitempty"`
	LocalDayUpload   *int64 `json:"localDayUpload,omitempty"`
	LocalDayDownload *int64 `json:"localDayDownload,omitempty"`
}

type storedPendingRegistration struct {
	Name                string `json:"name"`
	EncryptedPassphrase string `json:"encryptedPassphrase,omitempty"`
}

type trafficFile struct {
	Subscriptions            map[string]*trafficFile     `json:"subscriptions,omitempty"`
	Version                  int                         `json:"version"`
	SampleID                 string                      `json:"sampleId,omitempty"`
	MergedSampleID           string                      `json:"mergedSampleId,omitempty"`
	DeviceSeed               string                      `json:"deviceSeed,omitempty"`
	ProtectedDevice          []byte                      `json:"protectedDevice,omitempty"`
	Identity                 *legacyTrafficIdentity      `json:"identity,omitempty"`
	PendingRegistration      *storedPendingRegistration  `json:"pendingRegistration,omitempty"`
	TotalUpload              int64                       `json:"totalUpload"`
	TotalDownload            int64                       `json:"totalDownload"`
	ServerTotalUpload        *int64                      `json:"serverTotalUpload,omitempty"`
	ServerTotalDownload      *int64                      `json:"serverTotalDownload,omitempty"`
	ServerTodayUpload        *int64                      `json:"serverTodayUpload,omitempty"`
	ServerTodayDownload      *int64                      `json:"serverTodayDownload,omitempty"`
	ServerTodayDate          string                      `json:"serverTodayDate,omitempty"`
	ServerTodayLocalUpload   *int64                      `json:"serverTodayLocalUpload,omitempty"`
	ServerTodayLocalDownload *int64                      `json:"serverTodayLocalDownload,omitempty"`
	ServerUserID             string                      `json:"serverUserId,omitempty"`
	ServerDeviceID           string                      `json:"serverDeviceId,omitempty"`
	ServerSyncedAt           string                      `json:"serverSyncedAt,omitempty"`
	PendingUpload            int64                       `json:"pendingUpload"`
	PendingDownload          int64                       `json:"pendingDownload"`
	LegacyBatch              json.RawMessage             `json:"legacyBatch,omitempty"`
	PendingReport            *pendingTrafficReport       `json:"pendingReport,omitempty"`
	AppliedJournalIDs        []string                    `json:"appliedJournalIds"`
	Daily                    map[string]trafficDay       `json:"daily"`
	NodeUsage                map[string]trafficNodeUsage `json:"nodeUsage"`
	ranks                    *usageRanks                 // in memory, built only when the main window asks
	LastUpdatedAt            string                      `json:"lastUpdatedAt,omitempty"`
	LastReportedAt           string                      `json:"lastReportedAt,omitempty"`
	ReportStatus             string                      `json:"reportStatus,omitempty"`
	ReportError              string                      `json:"reportError,omitempty"`
}

type TrafficStore struct {
	localOnly       bool
	localRestored   bool
	firstCheckpoint bool
	mu              sync.Mutex
	filePath        string
	cached          *trafficFile
	dirty           bool
	flushFailed     bool
	lastCheckpoint  time.Time
	sample          *journalEntry
	mergeRequired   bool
}

func normalizeLedger(f *trafficFile) *trafficFile {
	if f.Daily == nil {
		f.Daily = map[string]trafficDay{}
	}
	if f.NodeUsage == nil {
		f.NodeUsage = map[string]trafficNodeUsage{}
	}
	if f.AppliedJournalIDs == nil {
		f.AppliedJournalIDs = []string{}
	}
	if f.Version != 4 {
		f.Version = 4
	}
	if f.ReportStatus == "" {
		f.ReportStatus = "idle"
	}
	return f
}

func (s *TrafficStore) writeLocked(f *trafficFile) error {
	// A new base never refers to a delta that has already been applied.
	// Small histories use checkpoints without a separate delta.
	previous, merged := f.SampleID, f.MergedSampleID
	if s.sample != nil {
		f.MergedSampleID = s.sample.ID
	}
	f.SampleID = ""
	if len(f.NodeUsage) >= 32 || len(f.Daily) >= 96 {
		f.SampleID = newUUID()
	}
	var committed bool
	var err error
	if s.localOnly {
		committed, err = writeLocalCheckpoint(s.filePath, f)
		if err == nil && s.firstCheckpoint {
			err = s.markLocalUse()
			s.firstCheckpoint = err != nil
		}
	} else {
		err = writeJSONAtomic(s.filePath, f)
		committed = err == nil
	}
	if !committed {
		f.SampleID, f.MergedSampleID = previous, merged
		if f == s.cached {
			s.dirty = true
		}
		return err
	}
	if err != nil {
		// The primary has advanced. Keep its consumed ID and the prior delta
		// intact until we can retry the mirror with all in-memory totals.
		s.cached = f
		s.sample = nil
		s.dirty, s.mergeRequired = true, true
		return err
	}
	if s.sample != nil || (s.localOnly && s.mergeRequired && f.MergedSampleID != "") {
		// An interruption here is harmless. The new base records the consumed ID.
		_ = os.Remove(s.samplePath())
		s.sample = nil
	}
	s.mergeRequired = false
	s.cached = f
	s.dirty = false
	return nil
}

func (s *TrafficStore) Flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dirty || s.cached == nil {
		return nil
	}
	if err := s.writeLocked(s.cached); err != nil {
		s.flushFailed = true
		return err
	}
	s.flushFailed = false
	s.lastCheckpoint = time.Time{}
	return nil
}

func (s *TrafficStore) AddTraffic(uploadDelta, downloadDelta int64, nodeName string, durationMs int64, now time.Time) error {
	return s.addSubscriptionTraffic("", uploadDelta, downloadDelta, nodeName, durationMs, now)
}

func (s *TrafficStore) addSubscriptionTraffic(id string, uploadDelta, downloadDelta int64, nodeName string, durationMs int64, now time.Time) error {
	if uploadDelta < 0 {
		uploadDelta = 0
	}
	if downloadDelta < 0 {
		downloadDelta = 0
	}
	if durationMs < 0 {
		durationMs = 0
	}
	if uploadDelta == 0 && downloadDelta == 0 && (nodeName == "" || durationMs == 0) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.cached
	applyUsageSample(f, id, uploadDelta, downloadDelta, nodeName, durationMs, now)
	if f.SampleID != "" && !s.mergeRequired {
		s.accumulateSample(id, uploadDelta, downloadDelta, nodeName, durationMs, now)
	}
	// Coalesce routine 10s samples to 60s disk checkpoints; flush immediately
	// when a single sample exceeds 10 MiB, a node/day merge is required, or on
	// explicit Flush (node/mode switch, sleep, stop, exit).
	s.dirty = true
	deltaBytes := uploadDelta + downloadDelta
	if !s.flushFailed && !s.mergeRequired && deltaBytes <= trafficImmediateFlushBytes {
		if s.lastCheckpoint.IsZero() {
			s.lastCheckpoint = now
			return nil
		}
		if elapsed := now.Sub(s.lastCheckpoint); elapsed >= 0 && elapsed < trafficFlushInterval {
			return nil
		}
	}
	var err error
	if s.sample != nil && !s.mergeRequired {
		err = writeJSONAtomic(s.samplePath(), s.sample)
	} else {
		err = s.writeLocked(f)
	}
	if err != nil {
		s.flushFailed = true
		return err
	}
	s.flushFailed = false
	s.lastCheckpoint = now
	return nil
}

func applyUsageSample(f *trafficFile, id string, up, down int64, node string, duration int64, at time.Time) {
	applyTraffic(f, up, down, node, duration, at)
	if id == "" {
		return
	}
	if f.Subscriptions == nil {
		f.Subscriptions = make(map[string]*trafficFile)
	}
	if f.Subscriptions[id] == nil {
		f.Subscriptions[id] = normalizeLedger(&trafficFile{})
	}
	applyTraffic(f.Subscriptions[id], up, down, node, duration, at)
}

func (s *TrafficStore) retainSubscriptions(profiles []SubscriptionProfile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.cached.Subscriptions) == 0 {
		return nil
	}
	keep := make(map[string]bool, len(profiles))
	for _, p := range profiles {
		keep[p.ID] = true
	}
	changed := false
	for id := range s.cached.Subscriptions {
		if !keep[id] {
			delete(s.cached.Subscriptions, id)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	s.dirty, s.mergeRequired = true, true
	return s.writeLocked(s.cached)
}

func applyTraffic(f *trafficFile, uploadDelta, downloadDelta int64, nodeName string, durationMs int64, now time.Time) {
	f.TotalUpload += uploadDelta
	f.TotalDownload += downloadDelta
	dayKey := BeijingDateKey(now)
	day := f.Daily[dayKey]
	day.Upload += uploadDelta
	day.Download += downloadDelta
	f.Daily[dayKey] = day
	pruneDaily(f.Daily, 400)
	f.LastUpdatedAt = now.UTC().Format(time.RFC3339Nano)
	if nodeName != "" {
		nu := f.NodeUsage[nodeName]
		nu.Upload += uploadDelta
		nu.Download += downloadDelta
		nu.DurationMs += durationMs
		nu.LastUsedAt = f.LastUpdatedAt
		f.NodeUsage[nodeName] = nu
		if f.ranks != nil {
			f.rankNode(nodeName, nu)
		}
	}
}

func pruneDaily(daily map[string]trafficDay, maxEntries int) {
	if len(daily) <= maxEntries {
		return
	}
	keys := make([]string, 0, len(daily))
	for k := range daily {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys[:len(keys)-maxEntries] {
		delete(daily, k)
	}
}

func (s *TrafficStore) Snapshot(now time.Time) PersistentTrafficStats {
	return s.snapshot(now, true)
}

func (s *TrafficStore) snapshot(now time.Time, includeNodes bool) PersistentTrafficStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cached.summary(now, includeNodes)
}

func (s *TrafficStore) profileSnapshot(now time.Time, id string) (PersistentTrafficStats, *PersistentTrafficStats) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var scoped *PersistentTrafficStats
	if id != "" {
		scoped = &PersistentTrafficStats{}
		if usage := s.cached.Subscriptions[id]; usage != nil {
			*scoped = usage.summary(now, true)
		}
	}
	return s.cached.summary(now, true), scoped
}

// Count completed calendar days, including idle days after the first record.
func (f *trafficFile) recentAverage(now time.Time) (days int, upload, download int64) {
	if len(f.Daily) == 0 {
		return
	}
	now = now.In(beijingZone)
	var key string
	for i := 1; i <= 7; i++ {
		key = BeijingDateKey(now.AddDate(0, 0, -i))
		if day, ok := f.Daily[key]; ok {
			days = i
			upload += day.Upload
			download += day.Download
		}
	}
	if days < 7 {
		for date := range f.Daily {
			if date < key {
				days = 7
				break
			}
		}
	}
	if days != 0 {
		upload /= int64(days)
		download /= int64(days)
	}
	return
}

func (s *TrafficStore) history(now time.Time, id string) TrafficHistory {
	result := TrafficHistory{Today: BeijingDateKey(now), SubscriptionID: id, Days: []DailyTraffic{}}
	s.mu.Lock()
	f := s.cached
	if id != "" {
		f = f.Subscriptions[id]
	}
	if f != nil {
		result.Days = make([]DailyTraffic, 0, len(f.Daily))
		for date, d := range f.Daily {
			if date <= result.Today {
				result.Days = append(result.Days, DailyTraffic{Date: date, Upload: d.Upload, Download: d.Download})
			}
		}
	}
	s.mu.Unlock()
	sort.Slice(result.Days, func(i, j int) bool { return result.Days[i].Date > result.Days[j].Date })
	return result
}

func (f *trafficFile) summary(now time.Time, includeNodes bool) PersistentTrafficStats {
	todayKey := BeijingDateKey(now)
	today := f.Daily[todayKey]
	stats := PersistentTrafficStats{
		TotalUpload:   f.TotalUpload,
		TotalDownload: f.TotalDownload,
		TodayUpload:   today.Upload,
		TodayDownload: today.Download,
		LastUpdatedAt: f.LastUpdatedAt,
	}
	if includeNodes {
		stats.NodeUsage = f.summarizeNodeUsage()
		stats.AverageDays, stats.AverageUpload, stats.AverageDownload = f.recentAverage(now)
	}
	return stats
}

type usageRanks struct{ most, longest string }

func (f *trafficFile) rankNode(name string, usage trafficNodeUsage) {
	if name == "" || name == "DIRECT" || usage.Upload == 0 && usage.Download == 0 && usage.DurationMs == 0 {
		return
	}
	wins := func(current string, durationFirst bool) bool {
		if name == current || current == "" {
			return true
		}
		other := f.NodeUsage[current]
		if durationFirst && usage.DurationMs != other.DurationMs {
			return usage.DurationMs > other.DurationMs
		}
		a, b := uint64(usage.Upload)+uint64(usage.Download), uint64(other.Upload)+uint64(other.Download)
		if a != b {
			return a > b
		}
		if usage.DurationMs != other.DurationMs {
			return usage.DurationMs > other.DurationMs
		}
		if usage.LastUsedAt != other.LastUsedAt {
			at, _ := time.Parse(time.RFC3339Nano, usage.LastUsedAt)
			prev, _ := time.Parse(time.RFC3339Nano, other.LastUsedAt)
			if !at.Equal(prev) {
				return at.After(prev)
			}
		}
		return strings.Compare(name, current) < 0
	}
	if wins(f.ranks.most, false) {
		f.ranks.most = name
	}
	if wins(f.ranks.longest, true) {
		f.ranks.longest = name
	}
}

func (f *trafficFile) summarizeNodeUsage() TrafficNodeUsageStats {
	if f.ranks == nil {
		f.ranks = &usageRanks{}
		for name, usage := range f.NodeUsage {
			f.rankNode(name, usage)
		}
	}
	summary := func(name string) *TrafficNodeUsageSummary {
		if name == "" {
			return nil
		}
		u := f.NodeUsage[name]
		return &TrafficNodeUsageSummary{Name: name, Upload: u.Upload, Download: u.Download, DurationMs: u.DurationMs, LastUsedAt: u.LastUsedAt}
	}
	return TrafficNodeUsageStats{MostUsed: summary(f.ranks.most), LongestUsed: summary(f.ranks.longest)}
}
