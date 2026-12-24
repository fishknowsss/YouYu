package biz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var errLegacyProxy = errors.New("请先在旧版中关闭代理并退出，再启动新版")
var errNewerProfile = errors.New("数据来自其他版本，请使用原版本打开")
var journalIDPattern = regexp.MustCompile(`(?i)^[a-f0-9]{8}-[a-f0-9]{4}-[1-8][a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$`)

type migrationRecord struct {
	Version        int      `json:"version"`
	Source         []string `json:"sourceFiles"`
	Recovered      []string `json:"recoveredFromBackup,omitempty"`
	Skipped        []string `json:"skippedFiles,omitempty"`
	JournalEntries int      `json:"journalEntries,omitempty"`
}

type journalEntry struct {
	ID         string    `json:"id"`
	Upload     int64     `json:"upload"`
	Download   int64     `json:"download"`
	RecordedAt time.Time `json:"recordedAt"`
	NodeName   string    `json:"nodeName"`
	Duration   int64     `json:"durationMs"`
}

type trafficJournal struct {
	Version int            `json:"version"`
	Entries []journalEntry `json:"entries"`
}

func regularFile(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("文件类型或大小异常")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return nil, errors.New("文件读取期间发生变化")
	}
	// The bounded file size is already known. Reserve one extra byte so
	// growth during a read cannot turn into a silently truncated import.
	data := make([]byte, info.Size()+1)
	n, err := io.ReadFull(f, data)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	if int64(n) != info.Size() {
		return nil, errors.New("文件读取期间发生变化")
	}
	return data[:n:n], nil
}

// A backup is a recovery source only. Never replace a readable newer schema
// with an older backup, and never repair 1.x files in place.
func (m *migrationRecord) read(base, name string, validate func([]byte) error) (bool, error) {
	found := false
	for _, suffix := range []string{"", ".bak"} {
		data, err := regularFile(filepath.Join(base, name+suffix), 32<<20)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		found = true
		if err != nil {
			return false, fmt.Errorf("无法安全读取旧版 %s，已保留原件", name)
		}
		if err = validate(data); err != nil {
			if errors.Is(err, errNewerProfile) {
				return false, err
			}
			continue
		}
		m.Source = append(m.Source, name+suffix)
		if suffix != "" {
			m.Recovered = append(m.Recovered, name)
		}
		return true, nil
	}
	if found {
		return false, fmt.Errorf("旧版 %s 及备份无法校验，已保留原件", name)
	}
	return false, nil
}

func validateLedger(f *trafficFile) error {
	if f.Version > 4 {
		return errNewerProfile
	}
	bad := errors.New("流量账本异常")
	if f.Version < 1 || f.TotalUpload < 0 || f.TotalDownload < 0 || f.PendingUpload < 0 || f.PendingDownload < 0 {
		return bad
	}
	if f.Identity != nil {
		if (f.DeviceSeed == "" && len(f.ProtectedDevice) == 0) || f.Identity.UserID == "" || f.Identity.DeviceID == "" {
			return bad
		}
		switch f.Identity.VerificationStatus {
		case "", "pending", "verified":
		default:
			return bad
		}
	}
	if p := f.PendingReport; p != nil {
		if p.ID == "" || p.Upload < 0 || p.Download < 0 || p.Upload > f.PendingUpload || p.Download > f.PendingDownload || f.Identity == nil {
			return bad
		}
		if _, err := time.Parse(time.RFC3339Nano, p.ReportedAt); err != nil {
			return bad
		}
	}
	for _, day := range f.Daily {
		if day.Upload < 0 || day.Download < 0 {
			return bad
		}
	}
	for _, node := range f.NodeUsage {
		if node.Upload < 0 || node.Download < 0 || node.DurationMs < 0 {
			return bad
		}
	}
	return nil
}

func (m *migrationRecord) readLegacyUsage(base string) (*trafficFile, []byte, error) {
	var original []byte
	var ledger trafficFile
	found, err := m.read(base, "traffic.json", func(data []byte) error {
		var f trafficFile
		if err := json.Unmarshal(data, &f); err != nil {
			return err
		}
		if len(f.ProtectedDevice) > 0 || f.LegacyBatch != nil || f.SampleID != "" || f.MergedSampleID != "" {
			return errNewerProfile
		}
		if err := validateLedger(&f); err != nil {
			return err
		}
		ledger = f
		original = data
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	var journal trafficJournal
	hasJournal, err := m.read(base, "traffic-journal.json", func(data []byte) error {
		var j trafficJournal
		if err := json.Unmarshal(data, &j); err != nil {
			return err
		}
		if j.Version > 1 {
			return errNewerProfile
		}
		if j.Version != 1 || j.Entries == nil {
			return errors.New("流量日志格式无效")
		}
		seen := map[string]bool{}
		for _, entry := range j.Entries {
			id := strings.ToLower(entry.ID)
			if !journalIDPattern.MatchString(id) || seen[id] || entry.RecordedAt.IsZero() || entry.Upload < 0 || entry.Download < 0 || entry.Duration < 0 || len([]rune(entry.NodeName)) > 256 {
				return errors.New("流量日志记录无效")
			}
			seen[id] = true
		}
		journal = j
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	if !found && !hasJournal {
		return nil, nil, nil
	}
	normalizeLedger(&ledger)
	applied := map[string]bool{}
	for _, id := range ledger.AppliedJournalIDs {
		applied[strings.ToLower(id)] = true
	}
	for _, entry := range journal.Entries {
		if applied[strings.ToLower(entry.ID)] {
			continue
		}
		applyTraffic(&ledger, ledger.Identity != nil, entry.Upload, entry.Download, entry.NodeName, entry.Duration, entry.RecordedAt)
		ledger.AppliedJournalIDs = append(ledger.AppliedJournalIDs, entry.ID)
		m.JournalEntries++
	}
	if err := validateLedger(&ledger); err != nil {
		return nil, nil, err
	}
	return &ledger, original, nil
}

func (m *migrationRecord) importUsage(base, stage string) error {
	ledger, _, err := m.readLegacyUsage(base)
	if err != nil || ledger == nil {
		return err
	}
	ledger.AppliedJournalIDs = []string{}
	ledger.LegacyBatch = legacyRemainder(ledger)
	// Offline statistics retain only measured local usage. Credentials, cloud
	// totals, pending reports and server messages never enter this ledger.
	local := normalizeLedger(&trafficFile{
		TotalUpload: ledger.TotalUpload, TotalDownload: ledger.TotalDownload,
		Daily: ledger.Daily, NodeUsage: ledger.NodeUsage, LastUpdatedAt: ledger.LastUpdatedAt,
	})
	if _, err := writeLocalCheckpoint(filepath.Join(stage, "local-usage.json"), local); err != nil {
		return err
	}
	if ledger.DeviceSeed == "" {
		return nil
	}
	cloudDir := filepath.Join(stage, "cloud")
	if err = writeJSONAtomic(filepath.Join(cloudDir, "traffic.json"), ledger); err != nil {
		return err
	}
	if ledger.Identity == nil {
		return nil
	}
	var cache remoteConfigCache
	ok, err := m.read(base, remoteConfigFileName, func(data []byte) error {
		var c remoteConfigCache
		if err := json.Unmarshal(data, &c); err != nil {
			return err
		}
		if c.SchemaVersion != 1 {
			return errors.New("云端缓存版本无效")
		}
		cache = c
		return nil
	})
	// An untrusted or missing cache can be refetched after explicit opt-in.
	if err == nil && ok && cache.Identity.UserID == ledger.Identity.UserID && cache.Identity.DeviceID == ledger.Identity.DeviceID {
		if err := m.importSubscription(base, stage, cache.Config.SubscriptionURL); err != nil {
			return err
		}
		return writeJSONAtomic(filepath.Join(cloudDir, remoteConfigFileName), cache)
	}
	return nil
}

// Copy only a bounded, recognizable cache for the URL explicitly owned by the
// local settings or the verified account. The new core revalidates it at use.
func (m *migrationRecord) importSubscription(base, stage, address string) error {
	if address == "" || validateSubscription(&address) != nil {
		return nil
	}
	dir := filepath.Join(base, "mihomo")
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil
	}
	name := subscriptionCacheName(address)
	target := filepath.Join(stage, "mihomo", name)
	if _, err := os.Lstat(target); err == nil {
		return nil
	}
	data, err := regularFile(filepath.Join(dir, name), maxSubscriptionBody)
	if err != nil || (!IsUsableSubscriptionYAML(string(data)) && !isProviderList(data)) {
		return nil
	}
	if err = writeFileAtomic(target, data); err != nil {
		return err
	}
	m.Source = append(m.Source, "mihomo/subscription-cache")
	return nil
}

func (m *migrationRecord) importSettings(base, stage string) error {
	var settings AppSettings
	var oldScope string
	var hasExplicitPetEnabled bool
	haveSettings, err := m.read(base, settingsFileName, func(data []byte) error {
		p, v, err := decodeSettings(data)
		if err != nil {
			return err
		}
		hasExplicitPetEnabled = p.DesktopPetEnabled != nil
		settings = fromPersisted(p, v)
		if remote := strings.TrimSpace(p.RemoteSubscriptionURL); remote == "" || remote == settings.LocalSubscriptionURL {
			oldScope = settings.LocalSubscriptionURL
		}
		return nil
	})
	if err != nil {
		return err
	}
	var pet *PetPreferences
	havePosition, err := m.read(base, petFileName, func(data []byte) error {
		var e error
		pet, e = decodePet(data)
		return e
	})
	if err != nil {
		// Optional appearance data cannot block settings and identity migration.
		m.Skipped = append(m.Skipped, petFileName)
		pet = &PetPreferences{Hidden: true}
	} else if !havePosition && settings.PetWindow != nil {
		pet = &PetPreferences{X: settings.PetWindow.X, Y: settings.PetWindow.Y}
	}
	if haveSettings {
		if !hasExplicitPetEnabled && pet != nil && pet.Hidden {
			settings.DesktopPetEnabled = false
		}
		// Each application generation uses its own local controller credentials.
		settings.ControllerSecret = randomHex(24)
		if err := m.importSubscription(base, stage, settings.LocalSubscriptionURL); err != nil {
			return err
		}
		if err := NewSettingsStore(stage).writeLocked(settings); err != nil {
			return err
		}
	}
	if pet != nil {
		if err := writeJSONAtomic(filepath.Join(stage, petFileName), pet); err != nil {
			return err
		}
	}
	var health nodeHealthFile
	haveHealth, err := m.read(base, "node-health.json", func(data []byte) error {
		var h nodeHealthFile
		if err := json.Unmarshal(data, &h); err != nil {
			return err
		}
		if h.Version != 2 || h.AvailabilityByNode == nil {
			return errors.New("节点历史无效")
		}
		health = h
		return nil
	})
	if err != nil {
		m.Skipped = append(m.Skipped, "node-health.json")
	} else if haveHealth {
		// Mac 1.x used names, Windows 1.x scoped keys. Only associate an
		// unscoped result if the original settings identify a single source.
		if oldScope != "" {
			for k, v := range health.AvailabilityByNode {
				if k == "" || k != v.NodeName {
					continue
				}
				key := availabilityKey(oldScope, k)
				if _, exists := health.AvailabilityByNode[key]; !exists {
					health.AvailabilityByNode[key] = v
				}
				delete(health.AvailabilityByNode, k)
			}
		}
		return writeJSONAtomic(filepath.Join(stage, "node-health.json"), health)
	}
	return nil
}

// PrepareProfile commits an allow-listed snapshot with one same-volume rename.
// Once committed, v2 never reimports old data on restart or after a rollback.
func PrepareProfile(ctx context.Context, base string) (string, error) {
	target := filepath.Join(base, "v2")
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if info, err := os.Lstat(target); err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", errors.New("新版数据目录无效")
		}
		return target, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		return "", err
	}
	for _, name := range []string{"system-proxy-ownership.json", "proxy-ownership.plist"} {
		if _, err := os.Lstat(filepath.Join(base, name)); !errors.Is(err, os.ErrNotExist) {
			return "", errLegacyProxy
		}
	}
	unlock, err := lockLegacyProfile(base)
	if err != nil {
		return "", err
	}
	defer unlock()
	stage, err := os.MkdirTemp(base, ".v2-import-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	m := migrationRecord{Version: 1, Source: []string{}}
	if err = m.importSettings(base, stage); err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if err = m.importUsage(base, stage); err != nil {
		return "", err
	}
	if err = writeJSONAtomic(filepath.Join(stage, "migration.json"), m); err != nil {
		return "", err
	}
	if err = ctx.Err(); err != nil {
		return "", err
	}
	if err = os.Rename(stage, target); err != nil {
		return "", err
	}
	return target, nil
}
