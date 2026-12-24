package biz

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var beijingZone = time.FixedZone("Asia/Shanghai", 8*3600)

const isoMillisLayout = "2006-01-02T15:04:05.000Z"

func formatISOMillis(t time.Time) string {
	return t.UTC().Format(isoMillisLayout)
}

func normalizeISOMillis(raw string, fallback time.Time) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, trimmed); err == nil {
			return formatISOMillis(parsed)
		}
		if parsed, err := time.Parse(time.RFC3339, trimmed); err == nil {
			return formatISOMillis(parsed)
		}
	}
	return formatISOMillis(fallback)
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

// CreateDeviceAuthHeaders mirrors signDeviceRequest in cloudflare/youyu-traffic/src/auth.ts byte-for-byte.
func CreateDeviceAuthHeaders(method, rawURL, body, secret, requestID string, now time.Time) map[string]string {
	u, err := url.Parse(rawURL)
	pathAndQuery := rawURL
	if err == nil {
		pathAndQuery = u.EscapedPath()
		if pathAndQuery == "" {
			pathAndQuery = "/"
		}
		if u.RawQuery != "" {
			pathAndQuery += "?" + u.RawQuery
		}
	}
	ts := strconv.FormatInt(now.UnixMilli(), 10)
	parts := []string{strings.ToUpper(method), pathAndQuery, ts}
	if requestID != "" {
		parts = append(parts, requestID)
	}
	bodySum := sha256.Sum256([]byte(body))
	parts = append(parts, hex.EncodeToString(bodySum[:]))
	canonical := strings.Join(parts, "\n")

	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(canonical))
	sig := hex.EncodeToString(mac.Sum(nil))

	h := map[string]string{
		"x-youyu-timestamp": ts,
		"x-youyu-signature": sig,
	}
	if requestID != "" {
		h["x-youyu-request-id"] = requestID
	}
	return h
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
	Version                  int                         `json:"version"`
	SampleID                 string                      `json:"sampleId,omitempty"`
	MergedSampleID           string                      `json:"mergedSampleId,omitempty"`
	DeviceSeed               string                      `json:"deviceSeed,omitempty"` // legacy import only
	ProtectedDevice          []byte                      `json:"protectedDevice,omitempty"`
	Identity                 *TrafficIdentity            `json:"identity,omitempty"`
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
	LegacyBatch              *legacyUsageBatch           `json:"legacyBatch,omitempty"`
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
	platform        PlatformAdapter
	cached          *trafficFile
	dirty           bool
	lastCheckpoint  time.Time
	sample          *journalEntry
	mergeRequired   bool
	seed            string // immutable while the account is open, never serialized
}

// Decrypt only on explicit opt-in or when reopening a previously enabled
// account. Traffic commits reuse the ciphertext. Missing keys on existing
// accounts must never cause a replacement identity to be registered.
func openTrafficAccount(dir string, platform PlatformAdapter) (*TrafficStore, error) {
	s := &TrafficStore{filePath: filepath.Join(dir, "traffic.json"), platform: platform}
	data, err := regularFile(s.filePath, 32<<20)
	var f trafficFile
	switch {
	case errors.Is(err, os.ErrNotExist):
		f.DeviceSeed = newUUID()
	case err != nil:
		return nil, errors.New("无法读取云服务数据")
	case json.Unmarshal(data, &f) != nil || f.Version != 4 || validateLedger(&f) != nil || !f.validSampleIDs() ||
		(strings.TrimSpace(f.DeviceSeed) != "") == (len(f.ProtectedDevice) > 0):
		return nil, errors.New("云服务数据异常，已保留原文件")
	}
	create := len(f.ProtectedDevice) == 0
	if create {
		if _, err := os.Lstat(s.samplePath()); !errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("云服务账本与流量增量不匹配，已保留原件")
		}
	}
	key, err := platform.ReadSecretKey(dir, create)
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, errors.New("设备密钥无效")
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	purpose := []byte("studio.youyu/device-seed/v2")
	if !create {
		plain, e := aead.Open(nil, nil, f.ProtectedDevice, purpose)
		if e != nil || len(plain) == 0 {
			return nil, errors.New("无法解锁设备身份，已保留原文件")
		}
		s.seed = string(plain)
		clear(plain)
		s.cached = normalizeLedger(&f)
		if e := s.loadSample(); e != nil {
			return nil, e
		}
		return s, nil
	}
	s.seed = f.DeviceSeed
	f.ProtectedDevice = aead.Seal(nil, nil, []byte(s.seed), purpose)
	f.DeviceSeed = ""
	if id := f.Identity; id != nil && id.VerificationStatus == "pending" {
		// Windows v1 used the signing secret in its two pending placeholders.
		id.UserID, id.DeviceID = "pending", "pending"
	}
	if err = s.writeLocked(normalizeLedger(&f)); err != nil {
		return nil, errors.New("无法保存设备身份")
	}
	return s, nil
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
	return s.writeLocked(s.cached)
}

func (s *TrafficStore) GetDeviceSeed() string { return s.seed }

func (s *TrafficStore) AddTraffic(uploadDelta, downloadDelta int64, nodeName string, durationMs int64, now time.Time) error {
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
	if !s.localOnly && (f.Identity == nil || f.Identity.VerificationStatus == "pending") {
		return nil
	}
	applyTraffic(f, !s.localOnly, uploadDelta, downloadDelta, nodeName, durationMs, now)
	if f.SampleID != "" && !s.mergeRequired {
		s.accumulateSample(uploadDelta, downloadDelta, nodeName, durationMs, now)
	}
	// Byte counters are durable on every sample. Coalesce idle duration
	// only, and drain it at sleep, stop, account handoff and exit.
	s.dirty = true
	if elapsed := now.Sub(s.lastCheckpoint); uploadDelta == 0 && downloadDelta == 0 && elapsed >= 0 && elapsed < time.Minute {
		return nil
	}
	var err error
	if s.sample != nil && !s.mergeRequired {
		err = writeJSONAtomic(s.samplePath(), s.sample)
	} else {
		err = s.writeLocked(f)
	}
	if err != nil {
		s.lastCheckpoint = time.Time{}
		return err
	}
	s.lastCheckpoint = now
	return nil
}

func applyTraffic(f *trafficFile, pending bool, uploadDelta, downloadDelta int64, nodeName string, durationMs int64, now time.Time) {
	f.TotalUpload += uploadDelta
	f.TotalDownload += downloadDelta
	if pending {
		f.PendingUpload += uploadDelta
		f.PendingDownload += downloadDelta
	}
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
	if f.PendingUpload > 0 || f.PendingDownload > 0 {
		f.ReportStatus = "pending"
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

type ActivationTotals struct {
	TotalUpload   int64  `json:"totalUpload"`
	TotalDownload int64  `json:"totalDownload"`
	TodayUpload   int64  `json:"todayUpload"`
	TodayDownload int64  `json:"todayDownload"`
	Date          string `json:"date"`
}

// Metadata transactions use a detached copy. A failed atomic rename must not
// commit an identity change, report ID or acknowledgement in memory.
func (s *TrafficStore) editMetadataLocked() *trafficFile {
	f := *s.cached
	if f.Identity != nil {
		id := *f.Identity
		f.Identity = &id
	}
	if f.PendingReport != nil {
		report := *f.PendingReport
		f.PendingReport = &report
	}
	return &f
}

func (s *TrafficStore) ActivateIdentity(id TrafficIdentity, totals ActivationTotals, now time.Time) (*TrafficIdentity, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.editMetadataLocked()
	same := f.Identity != nil && f.Identity.UserID == id.UserID && f.Identity.DeviceID == id.DeviceID
	replacing := f.Identity != nil && f.Identity.VerificationStatus != "pending" && !same
	if replacing {
		if f.PendingReport != nil || f.PendingUpload != 0 || f.PendingDownload != 0 {
			return nil, errors.New("请先同步当前用户的用量")
		}
		f.TotalUpload, f.TotalDownload = 0, 0
		f.PendingUpload, f.PendingDownload = 0, 0
		f.Daily = map[string]trafficDay{}
		f.NodeUsage = map[string]trafficNodeUsage{}
		f.ranks = nil
		f.LastUpdatedAt, f.LastReportedAt = "", ""
	}
	host, _ := os.Hostname()
	if id.DeviceName == "" {
		id.DeviceName = host
	}
	if same && f.Identity.RegisteredAt != "" {
		id.RegisteredAt = f.Identity.RegisteredAt
		id.LastReportedAt = f.Identity.LastReportedAt
	} else {
		id.RegisteredAt = now.UTC().Format(time.RFC3339Nano)
	}
	id.VerificationStatus = "verified"
	f.Identity = &id
	f.PendingRegistration = nil
	if !same {
		f.PendingReport = nil
	}
	tu, td := totals.TotalUpload, totals.TotalDownload
	du, dd := totals.TodayUpload, totals.TodayDownload
	var locU, locD int64
	if same {
		day := f.Daily[totals.Date]
		locU, locD = day.Upload, day.Download
	}
	f.ServerTotalUpload = &tu
	f.ServerTotalDownload = &td
	f.ServerTodayUpload = &du
	f.ServerTodayDownload = &dd
	f.ServerTodayDate = totals.Date
	f.ServerTodayLocalUpload = &locU
	f.ServerTodayLocalDownload = &locD
	f.ServerUserID = id.UserID
	f.ServerDeviceID = id.DeviceID
	f.ServerSyncedAt = now.UTC().Format(time.RFC3339Nano)
	if !replacing && (f.PendingUpload > 0 || f.PendingDownload > 0) {
		f.ReportStatus = "pending"
	} else {
		f.ReportStatus = "idle"
	}
	f.ReportError = ""
	if err := s.writeLocked(f); err != nil {
		return nil, err
	}
	cp := id
	return &cp, nil
}

func (s *TrafficStore) SyncProfileName(userID, deviceID, name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 80 {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.editMetadataLocked()
	if f.Identity == nil || f.Identity.VerificationStatus == "pending" ||
		f.Identity.UserID != userID || f.Identity.DeviceID != deviceID || f.Identity.Name == name {
		return false
	}
	f.Identity.Name = name
	return s.writeLocked(f) == nil
}

func (s *TrafficStore) hasPendingUsage() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.cached
	return f.PendingReport != nil || f.PendingUpload > 0 || f.PendingDownload > 0
}

func (s *TrafficStore) GetOrCreatePendingReport(now time.Time) (*pendingTrafficReport, *TrafficIdentity, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.editMetadataLocked()
	if f.Identity == nil || f.Identity.VerificationStatus == "pending" {
		return nil, nil, "", nil
	}
	if f.PendingReport == nil {
		if f.PendingUpload == 0 && f.PendingDownload == 0 {
			return nil, nil, "", nil
		}
		if f.LegacyBatch != nil {
			report, err := s.shareLegacyBatch(f, now)
			if err != nil {
				return nil, nil, "", err
			}
			f.PendingReport = report
			f.LegacyBatch = nil
		}
		if f.PendingReport == nil && (f.PendingUpload > 0 || f.PendingDownload > 0) {
			f.PendingReport = newPendingReport(f, now)
		}
		if err := s.writeLocked(f); err != nil {
			return nil, nil, "", err
		}
		if f.PendingReport == nil {
			return nil, nil, "", nil
		}
	} else {
		normalized := normalizeISOMillis(f.PendingReport.ReportedAt, now)
		if normalized != f.PendingReport.ReportedAt {
			f.PendingReport.ReportedAt = normalized
			if err := s.writeLocked(f); err != nil {
				return nil, nil, "", err
			}
		}
	}
	repCopy := *f.PendingReport
	idCopy := *f.Identity
	return &repCopy, &idCopy, s.seed, nil
}

func (s *TrafficStore) MarkReported(reportID string, upload, download int64, totals *ActivationTotals, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.editMetadataLocked()
	if f.PendingReport == nil || f.PendingReport.ID != reportID || f.PendingReport.Upload != upload || f.PendingReport.Download != download {
		return errors.New("待报批次已变更")
	}
	baseDate := f.PendingReport.LocalDate
	baseLU := f.PendingReport.LocalDayUpload
	baseLD := f.PendingReport.LocalDayDownload

	f.PendingUpload -= upload
	if f.PendingUpload < 0 {
		f.PendingUpload = 0
	}
	f.PendingDownload -= download
	if f.PendingDownload < 0 {
		f.PendingDownload = 0
	}
	f.PendingReport = nil
	ts := formatISOMillis(now)
	f.LastReportedAt = ts
	if f.Identity != nil {
		f.Identity.LastReportedAt = ts
	}
	if f.PendingUpload > 0 || f.PendingDownload > 0 {
		f.ReportStatus = "pending"
	} else {
		f.ReportStatus = "synced"
	}
	f.ReportError = ""
	if totals != nil && f.Identity != nil {
		tu, td := totals.TotalUpload, totals.TotalDownload
		f.ServerTotalUpload = &tu
		f.ServerTotalDownload = &td
		f.ServerUserID = f.Identity.UserID
		f.ServerDeviceID = f.Identity.DeviceID
		f.ServerSyncedAt = ts
		if totals.Date != "" {
			du, dd := totals.TodayUpload, totals.TodayDownload
			f.ServerTodayUpload = &du
			f.ServerTodayDownload = &dd
			f.ServerTodayDate = totals.Date
			day := f.Daily[totals.Date]
			lu, ld := day.Upload, day.Download
			switch {
			case baseDate == totals.Date && baseLU != nil && baseLD != nil:
				lu, ld = *baseLU, *baseLD
			case baseDate != "" && baseDate < totals.Date:
				// The server accepted yesterday's batch after midnight. No bytes
				// sampled today could have been in that frozen batch.
				lu, ld = 0, 0
			}
			f.ServerTodayLocalUpload = &lu
			f.ServerTodayLocalDownload = &ld
		}
	}
	return s.writeLocked(f)
}

func (s *TrafficStore) MarkReportFailed(reportID, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.cached
	if f.PendingReport != nil && f.PendingReport.ID == reportID {
		f.ReportStatus = "failed"
		f.ReportError = RedactDiagnosticText(msg)
		_ = s.writeLocked(f)
	}
}

func (s *TrafficStore) Snapshot(now time.Time) (*TrafficIdentity, PersistentTrafficStats) {
	return s.snapshot(now, true)
}
func (s *TrafficStore) snapshot(now time.Time, includeNodes bool) (*TrafficIdentity, PersistentTrafficStats) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.cached
	todayKey := BeijingDateKey(now)
	today := f.Daily[todayKey]
	hasServerTotals := f.ServerTotalUpload != nil && f.ServerTotalDownload != nil &&
		f.Identity != nil && f.Identity.VerificationStatus != "pending" &&
		f.ServerUserID == f.Identity.UserID && f.ServerDeviceID == f.Identity.DeviceID
	hasServerToday := hasServerTotals && f.ServerTodayUpload != nil && f.ServerTodayDownload != nil &&
		f.ServerTodayLocalUpload != nil && f.ServerTodayLocalDownload != nil &&
		f.ServerTodayDate == todayKey

	totalUp, totalDown := f.TotalUpload, f.TotalDownload
	totalSource := "local"
	var syncedAt string
	if hasServerTotals {
		totalUp = *f.ServerTotalUpload + f.PendingUpload
		totalDown = *f.ServerTotalDownload + f.PendingDownload
		totalSource = "server"
		syncedAt = f.ServerSyncedAt
	}
	todayUp, todayDown := today.Upload, today.Download
	if hasServerToday {
		du := today.Upload - *f.ServerTodayLocalUpload
		if du < 0 {
			du = 0
		}
		dd := today.Download - *f.ServerTodayLocalDownload
		if dd < 0 {
			dd = 0
		}
		todayUp = *f.ServerTodayUpload + du
		todayDown = *f.ServerTodayDownload + dd
	}

	var idCopy *TrafficIdentity
	if f.Identity != nil {
		cp := *f.Identity
		if cp.VerificationStatus == "pending" && cp.Name == "" && f.PendingRegistration != nil {
			cp.Name = f.PendingRegistration.Name
		}
		idCopy = &cp
	}
	var nodes TrafficNodeUsageStats
	if includeNodes {
		nodes = f.summarizeNodeUsage()
	}
	return idCopy, PersistentTrafficStats{
		TotalUpload:     totalUp,
		TotalDownload:   totalDown,
		TodayUpload:     todayUp,
		TodayDownload:   todayDown,
		PendingUpload:   f.PendingUpload,
		PendingDownload: f.PendingDownload,
		TotalSource:     totalSource,
		ServerSyncedAt:  syncedAt,
		NodeUsage:       nodes,
		LastUpdatedAt:   f.LastUpdatedAt,
		LastReportedAt:  f.LastReportedAt,
		ReportStatus:    f.ReportStatus,
		ReportError:     f.ReportError,
	}
}

// Counters advance monotonically for one ledger, so after the first read only
// the newly sampled node can overtake either leader. Never share the mutable
// counters (or the caller's returned summaries) between accounts.
type usageRanks struct{ most, longest string }

func (f *trafficFile) rankNode(name string, usage trafficNodeUsage) {
	if name == "" || name == "DIRECT" || usage.Upload == 0 && usage.Download == 0 && usage.DurationMs == 0 {
		return
	}
	// Windows 1.x ranked ties by the other metric, then by last use.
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
		return name < current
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
