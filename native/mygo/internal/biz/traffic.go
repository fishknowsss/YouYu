package biz

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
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

// CreateDeviceAuthHeaders mirrors src/main/deviceAuth.ts byte-for-byte.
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
	DeviceSeed               string                      `json:"deviceSeed"`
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
	PendingReport            *pendingTrafficReport       `json:"pendingReport,omitempty"`
	AppliedJournalIDs        []string                    `json:"appliedJournalIds"`
	Daily                    map[string]trafficDay       `json:"daily"`
	NodeUsage                map[string]trafficNodeUsage `json:"nodeUsage"`
	LastUpdatedAt            string                      `json:"lastUpdatedAt,omitempty"`
	LastReportedAt           string                      `json:"lastReportedAt,omitempty"`
	ReportStatus             string                      `json:"reportStatus,omitempty"`
	ReportError              string                      `json:"reportError,omitempty"`
}

type TrafficStore struct {
	localOnly bool
	mu        sync.Mutex
	filePath  string
	platform  PlatformAdapter
	cached    *trafficFile
	encKey    []byte
}

func NewTrafficStore(baseDir string, platform PlatformAdapter) *TrafficStore {
	if platform == nil {
		platform = NewDefaultPlatformAdapter("")
	}
	return &TrafficStore{
		filePath: filepath.Join(baseDir, "traffic.json"),
		platform: platform,
	}
}

func (s *TrafficStore) ensureKeyLocked() ([]byte, error) {
	if len(s.encKey) == 32 {
		return s.encKey, nil
	}
	if s.platform == nil {
		return nil, errors.New("登录钥匙串不可用")
	}
	out, err := s.platform.ReadSecretKey(filepath.Dir(s.filePath))
	if err != nil || len(out) != 32 {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("登录钥匙串密钥无效")
	}
	s.encKey = out
	return s.encKey, nil
}

func (s *TrafficStore) encryptPassphraseLocked(plain string) (string, error) {
	key, err := s.ensureKeyLocked()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	iv := make([]byte, 12)
	_, _ = rand.Read(iv)
	// Match Node createCipheriv('aes-256-gcm') layout: iv(12) + authTag(16) + ciphertext
	sealed := gcm.Seal(nil, iv, []byte(plain), nil)
	tagStart := len(sealed) - gcm.Overhead()
	body := sealed[:tagStart]
	tag := sealed[tagStart:]
	combined := make([]byte, 0, 12+len(tag)+len(body))
	combined = append(combined, iv...)
	combined = append(combined, tag...)
	combined = append(combined, body...)
	return base64.StdEncoding.EncodeToString(combined), nil
}

func (s *TrafficStore) loadLocal() error {
	data, err := regularFile(s.filePath, 32<<20)
	if errors.Is(err, os.ErrNotExist) {
		s.cached = normalizeLedger(&trafficFile{})
		return nil
	}
	var f trafficFile
	if err != nil || json.Unmarshal(data, &f) != nil || f.Version != 4 || validateLedger(&f) != nil ||
		f.DeviceSeed != "" || f.Identity != nil || f.PendingReport != nil || f.PendingRegistration != nil || f.PendingUpload != 0 || f.PendingDownload != 0 {
		return errors.New("本机流量文件异常，已保留原件")
	}
	s.cached = normalizeLedger(&f)
	return nil
}

func (s *TrafficStore) loadAccount() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := regularFile(s.filePath, 32<<20)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return errors.New("无法读取云服务数据")
	}
	if err == nil {
		var stored trafficFile
		if json.Unmarshal(data, &stored) != nil || stored.Version != 4 || validateLedger(&stored) != nil || strings.TrimSpace(stored.DeviceSeed) == "" {
			return errors.New("云服务数据异常，已保留原文件")
		}
		s.cached = normalizeLedger(&stored)
		return nil
	}
	return s.writeLocked(normalizeLedger(&trafficFile{DeviceSeed: newUUID()}))
}

func (s *TrafficStore) readLocked() *trafficFile {
	if s.cached != nil {
		return s.cached
	}
	var f trafficFile
	if data, err := os.ReadFile(s.filePath); err == nil && json.Unmarshal(data, &f) == nil && f.Version == 4 {
		s.cached = normalizeLedger(&f)
	} else {
		if !s.localOnly {
			f = trafficFile{DeviceSeed: newUUID()}
		} else {
			f = trafficFile{}
		}
		s.cached = normalizeLedger(&f)
	}
	return s.cached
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
	if err := writeJSONAtomic(s.filePath, f); err != nil {
		return err
	}
	s.cached = f
	return nil
}

func (s *TrafficStore) Flush() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cached == nil {
		return nil
	}
	return writeJSONAtomic(s.filePath, s.cached)
}

func (s *TrafficStore) GetDeviceSeed() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.readLocked()
	return f.DeviceSeed
}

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
	f := s.readLocked()
	if !s.localOnly && (f.Identity == nil || f.Identity.VerificationStatus == "pending") {
		return nil
	}
	applyTraffic(f, !s.localOnly, uploadDelta, downloadDelta, nodeName, durationMs, now)
	// Keep an unflushed sample in memory so a failed checkpoint can be retried.
	return s.writeLocked(f)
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
	if nodeName != "" {
		nu := f.NodeUsage[nodeName]
		nu.Upload += uploadDelta
		nu.Download += downloadDelta
		nu.DurationMs += durationMs
		nu.LastUsedAt = now.UTC().Format(time.RFC3339Nano)
		f.NodeUsage[nodeName] = nu
	}
	f.LastUpdatedAt = now.UTC().Format(time.RFC3339Nano)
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
	f := *s.readLocked()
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
		dayKey := BeijingDateKey(now)
		day := f.Daily[dayKey]
		lu, ld := day.Upload, day.Download
		f.PendingReport = &pendingTrafficReport{
			ID:               newUUID(),
			Upload:           f.PendingUpload,
			Download:         f.PendingDownload,
			ReportedAt:       formatISOMillis(now),
			LocalDate:        dayKey,
			LocalDayUpload:   &lu,
			LocalDayDownload: &ld,
		}
		if err := s.writeLocked(f); err != nil {
			return nil, nil, "", err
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
	return &repCopy, &idCopy, f.DeviceSeed, nil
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
			if baseDate == totals.Date && baseLU != nil && baseLD != nil {
				lu, ld := *baseLU, *baseLD
				f.ServerTodayLocalUpload = &lu
				f.ServerTodayLocalDownload = &ld
			} else {
				day := f.Daily[totals.Date]
				lu, ld := day.Upload, day.Download
				f.ServerTodayLocalUpload = &lu
				f.ServerTodayLocalDownload = &ld
			}
		}
	}
	return s.writeLocked(f)
}

func (s *TrafficStore) MarkReportFailed(reportID, msg string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.readLocked()
	if f.PendingReport != nil && f.PendingReport.ID == reportID {
		f.ReportStatus = "failed"
		f.ReportError = RedactDiagnosticText(msg)
		_ = s.writeLocked(f)
	}
}

func (s *TrafficStore) Snapshot(now time.Time) (*TrafficIdentity, PersistentTrafficStats) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.readLocked()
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
		idCopy = &cp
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
		NodeUsage:       summarizeNodeUsage(f.NodeUsage),
		LastUpdatedAt:   f.LastUpdatedAt,
		LastReportedAt:  f.LastReportedAt,
		ReportStatus:    f.ReportStatus,
		ReportError:     f.ReportError,
	}
}

func summarizeNodeUsage(m map[string]trafficNodeUsage) TrafficNodeUsageStats {
	var most, longest *TrafficNodeUsageSummary
	for name, u := range m {
		item := TrafficNodeUsageSummary{
			Name: name, Upload: u.Upload, Download: u.Download, DurationMs: u.DurationMs, LastUsedAt: u.LastUsedAt,
		}
		if most == nil || (item.Upload+item.Download) > (most.Upload+most.Download) {
			cp := item
			most = &cp
		}
		if longest == nil || item.DurationMs > longest.DurationMs {
			cp := item
			longest = &cp
		}
	}
	return TrafficNodeUsageStats{MostUsed: most, LongestUsed: longest}
}

func isTransientConnectionReset(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "eof") ||
		strings.Contains(lower, "connection reset") ||
		strings.Contains(lower, "broken pipe")
}

func formatBackgroundNetworkError(task string, err error) string {
	if err == nil {
		return ""
	}
	lower := strings.ToLower(err.Error())
	switch {
	case strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline exceeded"):
		return task + "超时（网络波动，将在下次自动重试）"
	case isTransientConnectionReset(err):
		return task + "连接中断（网络波动，将在下次自动重试）"
	case strings.Contains(lower, "no such host") || strings.Contains(lower, "dns"):
		return task + "域名解析失败（将在网络恢复后重试）"
	default:
		return task + "：" + RedactDiagnosticText(err.Error())
	}
}

// requestWithFallback tries direct HTTPS first (with one clean retry on transient EOF/reset),
// falling back to YouYu's local proxy when running or the host environment proxy when stopped.
func requestJSONWithFallback(ctx context.Context, method, rawURL string, bodyText string, headers map[string]string, proxyURL string, maxBytes int64) (int, []byte, error) {
	doOnce := func(client *http.Client) (int, []byte, error) {
		client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		var r io.Reader
		if bodyText != "" {
			r = strings.NewReader(bodyText)
		}
		req, err := http.NewRequestWithContext(ctx, method, rawURL, r)
		if err != nil {
			return 0, nil, err
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
		if err != nil {
			return resp.StatusCode, nil, err
		}
		if int64(len(data)) > maxBytes {
			return resp.StatusCode, nil, errors.New("response body too large")
		}
		return resp.StatusCode, data, nil
	}

	status, data, err := doOnce(newDirectHTTPClient(15 * time.Second))
	if err != nil && isTransientConnectionReset(err) && ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-time.After(250 * time.Millisecond):
			status, data, err = doOnce(newDirectHTTPClient(15 * time.Second))
		}
	}
	if err == nil && status < 500 {
		return status, data, nil
	}
	if ctx.Err() != nil || isLoopbackURL(rawURL) {
		return status, data, err
	}
	if proxyURL != "" {
		if pClient, pErr := newProxiedHTTPClient(proxyURL, 15*time.Second); pErr == nil {
			pStatus, pData, pDoErr := doOnce(pClient)
			if pDoErr == nil {
				return pStatus, pData, nil
			}
		}
	} else if hasEnvProxy() {
		eStatus, eData, eErr := doOnce(newSystemEnvHTTPClient(15 * time.Second))
		if eErr == nil && eStatus < 500 {
			return eStatus, eData, nil
		}
	}
	return status, data, err
}

type TrafficReporter struct {
	store                *TrafficStore
	endpoint, appVersion string
	getProxyURL          func() string
	deviceKey            func() string
}

func (r *TrafficReporter) Register(ctx context.Context, in TrafficRegistrationInput) (*TrafficIdentity, error) {
	if r.endpoint == "" {
		return nil, errors.New("traffic endpoint not configured")
	}
	name := strings.TrimSpace(in.Name)
	pass := strings.TrimSpace(in.Passphrase)
	if name == "" {
		return nil, errors.New("请填写姓名")
	}
	if pass == "" {
		return nil, errors.New("请填写登记口令")
	}
	seed := r.store.GetDeviceSeed()
	host := strings.TrimSpace(in.DeviceName)
	if len([]rune(host)) > 120 || strings.ContainsAny(host, "\r\n\x00") {
		return nil, errors.New("设备名称无效")
	}
	if host == "" {
		host, _ = os.Hostname()
	}
	platformName := "darwin"
	if r.store != nil && r.store.platform != nil {
		platformName = r.store.platform.PlatformName()
	}
	activation := map[string]any{
		"name":       name,
		"passphrase": pass,
		"deviceSeed": seed,
		"deviceName": host,
		"appVersion": r.appVersion,
		"platform":   platformName,
	}
	if r.deviceKey != nil {
		if key := r.deviceKey(); journalIDPattern.MatchString(key) {
			activation["deviceKey"] = strings.ToLower(key)
		}
	}
	payload, _ := json.Marshal(activation)
	status, data, err := requestJSONWithFallback(ctx, http.MethodPost, r.endpoint+"/api/activate", string(payload),
		map[string]string{"content-type": "application/json"}, r.proxyURL(), 1<<20)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		var errBody struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &errBody)
		return nil, fmt.Errorf("traffic activation failed: %d %s", status, errBody.Error)
	}
	var resp struct {
		UserID   string            `json:"userId"`
		DeviceID string            `json:"deviceId"`
		Name     string            `json:"name"`
		Traffic  *ActivationTotals `json:"traffic"`
	}
	if err := json.Unmarshal(data, &resp); err != nil || resp.UserID == "" || resp.DeviceID == "" || resp.Traffic == nil || resp.Traffic.Date == "" {
		return nil, errors.New("traffic activation response invalid")
	}
	if resp.Name == "" {
		resp.Name = name
	}
	return r.store.ActivateIdentity(TrafficIdentity{
		UserID:     resp.UserID,
		DeviceID:   resp.DeviceID,
		Name:       resp.Name,
		DeviceName: host,
	}, *resp.Traffic, time.Now())
}

func (r *TrafficReporter) ReportPending(ctx context.Context) error {
	if r.endpoint == "" {
		return nil
	}
	rep, id, seed, err := r.store.GetOrCreatePendingReport(time.Now())
	if err != nil {
		return errors.New("无法保存待报批次，未上报流量")
	}
	if rep == nil || id == nil || seed == "" {
		return nil
	}
	bodyBytes, _ := json.Marshal(map[string]any{
		"reportId":      rep.ID,
		"userId":        id.UserID,
		"deviceId":      id.DeviceID,
		"uploadDelta":   rep.Upload,
		"downloadDelta": rep.Download,
		"appVersion":    r.appVersion,
		"reportedAt":    rep.ReportedAt,
	})
	urlStr := r.endpoint + "/api/traffic/report"
	headers := CreateDeviceAuthHeaders(http.MethodPost, urlStr, string(bodyBytes), seed, "", time.Now())
	headers["content-type"] = "application/json"

	status, data, err := requestJSONWithFallback(ctx, http.MethodPost, urlStr, string(bodyBytes), headers, r.proxyURL(), 1<<20)
	if err != nil {
		r.store.MarkReportFailed(rep.ID, err.Error())
		return err
	}
	if status < 200 || status >= 300 {
		var errBody struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &errBody)
		msg := fmt.Sprintf("traffic report failed: %d %s", status, errBody.Error)
		r.store.MarkReportFailed(rep.ID, msg)
		return errors.New(msg)
	}
	var resp struct {
		OK      bool              `json:"ok"`
		Traffic *ActivationTotals `json:"traffic"`
	}
	if err := json.Unmarshal(data, &resp); err != nil || !resp.OK || resp.Traffic == nil {
		r.store.MarkReportFailed(rep.ID, "traffic report response invalid")
		return errors.New("traffic report response invalid")
	}
	return r.store.MarkReported(rep.ID, rep.Upload, rep.Download, resp.Traffic, time.Now())
}

func (r *TrafficReporter) proxyURL() string {
	if r.getProxyURL == nil {
		return ""
	}
	return r.getProxyURL()
}

// TrafficTracker samples Mihomo traffic deltas and recovers stalled Codex connections.
type TrafficTracker struct {
	mu           sync.Mutex
	flushMu      sync.Mutex
	record       func(int64, int64, string, int64, time.Time)
	mihomo       *MihomoProcess
	onLog        func(string)
	stopCh       chan struct{}
	lastUpload   int64
	lastDownload int64
	lastSampleAt time.Time
	codexTracked map[string]struct {
		startedAt time.Time
		samples   int
	}
	lastCodexRecov time.Time
}

func NewTrafficTracker(record func(int64, int64, string, int64, time.Time), mihomo *MihomoProcess, onLog func(string)) *TrafficTracker {
	return &TrafficTracker{
		record: record,
		mihomo: mihomo,
		onLog:  onLog,
		codexTracked: map[string]struct {
			startedAt time.Time
			samples   int
		}{},
	}
}

func (t *TrafficTracker) Start() {
	t.mu.Lock()
	if t.stopCh != nil {
		t.mu.Unlock()
		return
	}
	stopCh := make(chan struct{})
	t.stopCh = stopCh
	t.lastUpload, t.lastDownload = 0, 0
	t.lastSampleAt = time.Now()
	t.mu.Unlock()
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				_ = t.Flush(context.Background())
			}
		}
	}()
}

func (t *TrafficTracker) Stop() {
	t.flushMu.Lock()
	defer t.flushMu.Unlock()
	t.mu.Lock()
	if t.stopCh != nil {
		close(t.stopCh)
		t.stopCh = nil
	}
	t.lastUpload, t.lastDownload = 0, 0
	t.lastSampleAt = time.Time{}
	t.codexTracked = map[string]struct {
		startedAt time.Time
		samples   int
	}{}
	t.mu.Unlock()
}

func (t *TrafficTracker) Flush(ctx context.Context) error {
	t.flushMu.Lock()
	defer t.flushMu.Unlock()
	t.mu.Lock()
	active := t.stopCh != nil
	t.mu.Unlock()
	if !active {
		return nil
	}
	if !t.mihomo.IsRunning() {
		return nil
	}
	stats, err := t.mihomo.GetRuntimeStats(ctx, true)
	if err != nil {
		return err
	}
	node, _ := t.mihomo.GetCurrentNode(ctx)
	now := time.Now()
	t.mu.Lock()
	var upDelta, downDelta, durMs int64
	if !t.lastSampleAt.IsZero() {
		if stats.UploadTotal >= t.lastUpload {
			upDelta = stats.UploadTotal - t.lastUpload
		} else {
			upDelta = stats.UploadTotal
		}
		if stats.DownloadTotal >= t.lastDownload {
			downDelta = stats.DownloadTotal - t.lastDownload
		} else {
			downDelta = stats.DownloadTotal
		}
		durMs = now.Sub(t.lastSampleAt).Milliseconds()
	}
	t.lastUpload = stats.UploadTotal
	t.lastDownload = stats.DownloadTotal
	t.lastSampleAt = now
	t.mu.Unlock()

	if upDelta > 0 || downDelta > 0 || (node != "" && durMs > 0) {
		t.record(upDelta, downDelta, node, durMs, now)
	}
	t.observeCodexConnections(ctx, stats.Connections, now)
	return nil
}

func (t *TrafficTracker) observeCodexConnections(ctx context.Context, conns []RuntimeConnectionStats, now time.Time) {
	t.mu.Lock()
	live := map[string]bool{}
	var stalledID string
	for _, c := range conns {
		if c.ID == "" || c.Metadata == nil {
			continue
		}
		live[c.ID] = true
		proc := strings.ToLower(filepath.Base(strings.TrimSpace(c.Metadata.Process)))
		host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(c.Metadata.Host), "."))
		isOpenAI := false
		for _, d := range codexDNSDomains {
			if host == d || strings.HasSuffix(host, "."+d) {
				isOpenAI = true
				break
			}
		}
		if proc != "codex" || !strings.EqualFold(c.Metadata.Network, "tcp") || !isOpenAI || c.Download != 0 || c.Upload > 8*1024 {
			delete(t.codexTracked, c.ID)
			continue
		}
		entry, ok := t.codexTracked[c.ID]
		if !ok {
			started := now
			if parsed, err := time.Parse(time.RFC3339Nano, c.Start); err == nil && !parsed.After(now) {
				started = parsed
			}
			entry.startedAt = started
		}
		entry.samples++
		t.codexTracked[c.ID] = entry
		if stalledID == "" && entry.samples >= 2 && now.Sub(entry.startedAt) >= 8*time.Second && now.Sub(t.lastCodexRecov) >= 30*time.Second {
			stalledID = c.ID
		}
	}
	for id := range t.codexTracked {
		if !live[id] {
			delete(t.codexTracked, id)
		}
	}
	if stalledID != "" {
		t.lastCodexRecov = now
		delete(t.codexTracked, stalledID)
	}
	t.mu.Unlock()

	if stalledID != "" {
		if err := t.mihomo.CloseConnection(ctx, stalledID); err == nil {
			_ = t.mihomo.FlushDNSCache(ctx)
			if t.onLog != nil {
				t.onLog("已恢复无响应的 Codex 连接")
			}
		}
	}
}

// Keep bytes package imported if needed in future.
var _ = bytes.NewReader
