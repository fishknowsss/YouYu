package biz

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const backupHeader = "YouYu-Backup\x01"
const backupLimit = 128 << 20

// Explicit allowlist: the controller, proxy owner, installation, file paths,
// login item, test credentials and live network state belong to this device.
type portableSettings struct {
	Created                     time.Time
	Features                    FeatureSettings
	Mode, RuleProfile, ActiveID string
	Selected                    SubscriptionPreference
	Others                      map[string]SubscriptionPreference
	Profiles                    []SubscriptionProfile
	Sources                     map[string][]byte
	Rules                       []UserRule
}

func backupCipher(password string, salt []byte) (cipher.AEAD, error) {
	if utf8.RuneCountInString(password) < 10 || utf8.RuneCountInString(password) > 256 {
		return nil, errors.New("密码需为 10 到 256 个字符")
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, 600000, 32)
	if err != nil {
		return nil, err
	}
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

func encryptBackup(data portableSettings, password string) ([]byte, error) {
	raw, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	defer clear(raw)
	salt := make([]byte, 16)
	rand.Read(salt)
	aead, err := backupCipher(password, salt)
	if err != nil {
		return nil, err
	}
	head := append([]byte(backupHeader), salt...)
	if len(head)+len(raw)+aead.Overhead() > backupLimit {
		return nil, errors.New("配置超过备份容量")
	}
	return append(head, aead.Seal(nil, nil, raw, head)...), nil
}

func decryptBackup(file []byte, password string) (portableSettings, error) {
	var data portableSettings
	n := len(backupHeader) + 16
	if len(file) <= n || len(file) > backupLimit || !bytes.HasPrefix(file, []byte(backupHeader)) {
		return data, errors.New("不支持的备份格式或版本")
	}
	aead, err := backupCipher(password, file[len(backupHeader):n])
	if err != nil {
		return data, err
	}
	raw, err := aead.Open(nil, nil, file[n:], file[:n])
	if err != nil {
		return data, errors.New("密码错误或备份已损坏")
	}
	defer clear(raw)
	if json.Unmarshal(raw, &data) != nil || data.Created.IsZero() {
		return portableSettings{}, errors.New("备份内容无效")
	}
	return data, nil
}

func makePortable(dir string, st AppSettings) (portableSettings, error) {
	out := portableSettings{Created: time.Now().UTC(), Features: st.FeatureSettings, Mode: st.Mode, RuleProfile: st.RuleProfile, ActiveID: st.ActiveSubscriptionID, Profiles: st.Subscriptions, Rules: st.UserRules, Others: st.SubscriptionPreferences, Sources: map[string][]byte{},
		Selected: SubscriptionPreference{Strategy: st.Strategy, SelectedNode: st.SelectedNode, FavoriteNodes: st.FavoriteNodes}}
	size := 0
	for i, p := range out.Profiles {
		out.Profiles[i].Userinfo = nil
		if p.Kind != "yaml" && p.ContentHash == "" {
			continue
		}
		raw, err := readSubscriptionYAML(dir, p)
		if err != nil {
			return portableSettings{}, err
		}
		size += len(raw)
		if size > 3*backupLimit/4 {
			return portableSettings{}, errors.New("本地订阅超过备份容量")
		}
		out.Sources[p.ID] = raw
	}
	return out, nil
}

func (b portableSettings) settings() (AppSettings, error) {
	bad := errors.New("备份中有无效的订阅或设置")
	// The creation limit does not invalidate a legacy list. Every entry and
	// the entire encrypted document are still validated before admission.
	ids := map[string]bool{}
	for _, p := range b.Profiles {
		if !profileIDPattern.MatchString(p.ID) || ids[p.ID] || p.Name == "" {
			return AppSettings{}, bad
		}
		ids[p.ID] = true
		if p.Kind == "yaml" || p.ContentHash != "" {
			raw := b.Sources[p.ID]
			if len(raw) == 0 || len(raw) > maxSubscriptionBody || subscriptionDigest(raw) != p.ContentHash || (parseSubscription(raw) == nil && !(p.Kind == "url" && isProviderList(raw))) {
				return AppSettings{}, bad
			}
		}
		switch p.Kind {
		case "url":
			if p.URL == "" || (p.AllowLocal && validateLocalSubscriptionAddress(p.URL) != nil) || (!p.AllowLocal && validateSubscription(&p.URL) != nil) {
				return AppSettings{}, bad
			}
		case "manual":
			if _, _, err := NormalizeNodeLinks(p.NodeLinks); err != nil {
				return AppSettings{}, bad
			}
		case "yaml":
		default:
			return AppSettings{}, bad
		}
	}
	for id := range b.Sources {
		if !ids[id] {
			return AppSettings{}, bad
		}
	}
	for id := range b.Others {
		if !ids[id] || id == b.ActiveID {
			return AppSettings{}, bad
		}
	}
	if b.ActiveID != "" && !ids[b.ActiveID] {
		return AppSettings{}, bad
	}
	st := normalizeSettings(AppSettings{FeatureSettings: b.Features, Mode: b.Mode, Strategy: b.Selected.Strategy, RuleProfile: b.RuleProfile, SelectedNode: b.Selected.SelectedNode, FavoriteNodes: b.Selected.FavoriteNodes, Subscriptions: b.Profiles, ActiveSubscriptionID: b.ActiveID, SubscriptionPreferences: b.Others, UserRules: b.Rules}, currentSettingsVersion)
	if len(st.Subscriptions) != len(b.Profiles) || len(st.UserRules) != len(b.Rules) || st.ActiveSubscriptionID != b.ActiveID {
		return AppSettings{}, bad
	}
	return st, nil
}

// Different installations both use "default" for the first URL. Never
// attach a foreign source to this device's traffic, probes or local versions.
func isolateImportedProfiles(previous AppSettings, next *AppSettings, sources map[string][]byte) {
	type source struct {
		kind, url, links, hash string
		local                  bool
	}
	key := func(p SubscriptionProfile) source {
		return source{p.Kind, p.URL, p.NodeLinks, p.ContentHash, p.AllowLocal}
	}
	saved := make(map[string]SubscriptionProfile, len(previous.Subscriptions))
	for _, p := range previous.Subscriptions {
		saved[p.ID] = p
	}
	// Match exact IDs first. Only pair remaining sources one to one.
	reserved := make(map[string]bool, len(next.Subscriptions))
	needed := make(map[source]int)
	for _, p := range next.Subscriptions {
		reserved[p.ID] = true
		if key(saved[p.ID]) != key(p) {
			needed[key(p)]++
		}
	}
	available := make(map[source][]string)
	for _, p := range previous.Subscriptions {
		if !reserved[p.ID] {
			available[key(p)] = append(available[key(p)], p.ID)
		}
	}
	for i, p := range next.Subscriptions {
		k, id := key(p), p.ID
		if ids := available[k]; key(saved[id]) != k && needed[k] == 1 && len(ids) == 1 {
			id = ids[0]
		}
		if old, exists := saved[id]; exists {
			if key(old) == k {
				next.Subscriptions[i].Userinfo = old.Userinfo
				next.Subscriptions[i].NodeCount = old.NodeCount
				next.Subscriptions[i].UpdatedAt = old.UpdatedAt
			} else {
				for reserved[id] || saved[id].ID != "" {
					id = "sub-" + randomHex(6)
				}
				reserved[id] = true
			}
		}
		if id == p.ID {
			continue
		}
		next.Subscriptions[i].ID = id
		if next.ActiveSubscriptionID == p.ID {
			next.ActiveSubscriptionID = id
		}
		if pref, ok := next.SubscriptionPreferences[p.ID]; ok {
			next.SubscriptionPreferences[id] = pref
			delete(next.SubscriptionPreferences, p.ID)
		}
		if raw, ok := sources[p.ID]; ok {
			sources[id] = raw
			delete(sources, p.ID)
		}
	}
}

type backupPlan struct {
	token          string
	previous, next AppSettings
	rollback       []byte
	sources        map[string][]byte
	deadline       time.Time
}

type backupSession struct {
	mu    sync.Mutex
	plan  *backupPlan
	timer *time.Timer
}

func (b *backupSession) forget() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.timer != nil {
		b.timer.Stop()
	}
	b.plan = nil
}

func (s *Service) backupPath() string { return filepath.Join(s.opts.DataDir, "restore-point.youyu") }

// settings.json is the commit point. An interrupted restore leaves the
// previous encrypted point untouched until its replacement can be promoted.
func (s *Service) stagedBackupPoint(st AppSettings) string {
	data, _ := json.Marshal(struct {
		Settings    AppSettings
		Preferences map[string]SubscriptionPreference `json:",omitempty"`
	}{st, st.SubscriptionPreferences})
	return s.backupPath() + "." + subscriptionDigest(data) + ".pending"
}

func (s *Service) recoverBackupPoint(st AppSettings) string {
	target := s.backupPath()
	entries, err := os.ReadDir(s.opts.DataDir)
	if err != nil {
		return target
	}
	prefix := filepath.Base(target) + "."
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !strings.HasPrefix(entry.Name(), prefix) || !strings.HasSuffix(entry.Name(), ".pending") {
			continue
		}
		pending := s.stagedBackupPoint(st)
		if pending != filepath.Join(s.opts.DataDir, entry.Name()) {
			continue
		}
		if renameFileAtomic(pending, target, isRetryableRenameError) != nil {
			s.logs.Append("回退点已暂存，将在下次启动时重试")
			return pending
		}
		break
	}
	return target
}

func (s *Service) currentBackup(password string) (AppSettings, []byte, error) {
	s.lifecycleMu.Lock()
	st, err := s.settings.Read()
	if err != nil {
		s.lifecycleMu.Unlock()
		return st, nil, err
	}
	data, err := makePortable(s.opts.DataDir, cloneSettings(st))
	s.lifecycleMu.Unlock()
	if err != nil {
		return st, nil, err
	}
	encrypted, err := encryptBackup(data, password)
	return st, encrypted, err
}

func (s *Service) ExportBackup(ctx context.Context, password, path string) error {
	_, file, err := s.currentBackup(password)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if writeFileAtomic(path, file) != nil {
		return errors.New("无法保存备份文件")
	}
	return nil
}

func (s *Service) PreviewBackup(ctx context.Context, password, path string) (BackupPreview, error) {
	var preview BackupPreview
	s.backup.forget()
	if path == "" {
		s.lifecycleMu.Lock()
		st, err := s.settings.Read()
		if err == nil {
			path = s.recoverBackupPoint(st)
		}
		s.lifecycleMu.Unlock()
		if err != nil {
			return preview, err
		}
	}
	file, err := regularFile(path, backupLimit)
	if err != nil {
		return preview, errors.New("找不到可用的备份文件")
	}
	data, err := decryptBackup(file, password)
	if err != nil {
		return preview, err
	}
	next, err := data.settings()
	if err != nil {
		return preview, err
	}
	before, rollback, err := s.currentBackup(password)
	if err != nil {
		return preview, err
	}
	if ctx.Err() != nil {
		return preview, ctx.Err()
	}
	isolateImportedProfiles(before, &next, data.Sources)
	next.ControllerSecret, next.PetWindow = before.ControllerSecret, before.PetWindow
	if settingsEqual(before, next) {
		return BackupPreview{Unchanged: true}, nil
	}
	count := len(next.FavoriteNodes)
	for _, p := range next.SubscriptionPreferences {
		count += len(p.FavoriteNodes)
	}
	preview = BackupPreview{Token: randomHex(16), CreatedAt: data.Created.Format(time.RFC3339), Profiles: len(next.Subscriptions), Rules: len(next.UserRules), Favorites: count}
	s.backup.mu.Lock()
	defer s.backup.mu.Unlock()
	plan := &backupPlan{preview.Token, before, next, rollback, data.Sources, time.Now().Add(3 * time.Minute)}
	s.backup.plan = plan
	s.backup.timer = time.AfterFunc(3*time.Minute, func() {
		s.backup.mu.Lock()
		defer s.backup.mu.Unlock()
		if s.backup.plan == plan {
			s.backup.plan = nil
		}
	})
	return preview, nil
}

func (s *Service) restoreBackup(ctx context.Context, token string) (AppSnapshot, error) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if err := s.checkMutation(); err != nil {
		return AppSnapshot{}, err
	}
	if s.isRunning() || s.mihomo.IsRunning() {
		return AppSnapshot{}, errors.New("请先断开连接再恢复")
	}
	s.backup.mu.Lock()
	plan := s.backup.plan
	if plan == nil || plan.token != token || time.Now().After(plan.deadline) {
		s.backup.mu.Unlock()
		return AppSnapshot{}, errors.New("预览已失效，请重新选择备份")
	}
	s.backup.plan = nil
	s.backup.timer.Stop()
	s.backup.mu.Unlock()
	var pending string
	var stagedSources []string
	before, after, err := s.commitLocalSettings(func(current AppSettings) (AppSettings, error) {
		if !settingsEqual(current, plan.previous) {
			return current, errors.New("配置已变化，请重新预览")
		}
		if err := ctx.Err(); err != nil {
			return current, err
		}
		for _, p := range plan.next.Subscriptions {
			if p.ContentHash != "" {
				source := subscriptionSourcePath(s.opts.DataDir, p)
				if _, e := os.Lstat(source); errors.Is(e, os.ErrNotExist) {
					stagedSources = append(stagedSources, source)
				}
				if err := saveSubscriptionYAML(s.opts.DataDir, p, plan.sources[p.ID]); err != nil {
					return current, err
				}
			}
		}
		next := plan.next
		info, e := os.Lstat(s.backupPath())
		if e != nil && !errors.Is(e, os.ErrNotExist) || e == nil && !info.Mode().IsRegular() {
			return current, errors.New("无法保存恢复前的配置")
		}
		staged := s.stagedBackupPoint(next)
		if writeFileAtomic(staged, plan.rollback) != nil {
			return current, errors.New("无法保存恢复前的配置")
		}
		pending = staged
		return next, ctx.Err()
	}, func(_, next AppSettings) {
		s.recoverBackupPoint(next)
	})
	if err != nil {
		if pending != "" {
			_ = os.Remove(pending)
		}
		for _, source := range stagedSources {
			_ = os.Remove(source)
		}
		return AppSnapshot{}, err
	}
	// A stopped controller may still remember a different accepted revision
	// from the same URL. The imported digest must be verified independently.
	s.mihomo.mu.Lock()
	s.mihomo.acceptedConfig, s.mihomo.lastAcceptedMeta = nil, nil
	s.mihomo.lastFetchPath, s.mihomo.lastFetchedAt = "", time.Time{}
	s.mihomo.mu.Unlock()
	s.applyDelayTestConfigIfChanged(before, after)
	s.bumpSubscriptionRevision()
	s.reconcileSubscriptionFiles(before, after)
	s.reconcileUserinfoCacheLocked(after)
	s.notifySettingsChanged(after)
	s.notifyDesktop()
	return s.ReadSnapshot(ctx)
}
