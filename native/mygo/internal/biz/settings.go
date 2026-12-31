package biz

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	settingsFileName                = "settings.json"
	currentSettingsVersion          = 7
	remoteRuleOwnershipMigrationVer = 6
	defaultSubscriptionRefreshHours = 12
	defaultDelayTestTarget          = "auto"
	defaultDelayTestTimeoutMs       = 2000
	defaultSubscriptionProfileID    = "default"
	defaultSubscriptionProfileName  = "默认订阅"
	maxSubscriptionProfiles         = 50
	maxFavoriteNodes                = 500
)

func jsonUnmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }

func writeJSONAtomic(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, append(data, '\n'))
}

var (
	atomicRenameFn     = os.Rename
	atomicRenameDelays = []time.Duration{
		15 * time.Millisecond,
		30 * time.Millisecond,
		60 * time.Millisecond,
		120 * time.Millisecond,
	}
	atomicSleepFn = time.Sleep
)

func renameFileAtomic(tmpName, path string, retryable func(error) bool) error {
	err := atomicRenameFn(tmpName, path)
	if err == nil || retryable == nil || !retryable(err) {
		return err
	}
	if info, statErr := os.Lstat(path); statErr == nil && info.IsDir() {
		return err
	}
	for _, delay := range atomicRenameDelays {
		atomicSleepFn(delay)
		err = atomicRenameFn(tmpName, path)
		if err == nil || !retryable(err) {
			return err
		}
	}
	return err
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".youyu-*.tmp")
	if errors.Is(err, os.ErrNotExist) {
		if err = os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		tmp, err = os.CreateTemp(dir, ".youyu-*.tmp")
	}
	if err != nil {
		return err
	}
	// CreateTemp already uses 0600. Remove only on failure, not after rename.
	tmpName := tmp.Name()
	defer func() {
		if tmpName != "" {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := renameFileAtomic(tmpName, path, isRetryableRenameError); err != nil {
		return err
	}
	tmpName = ""
	return nil
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

type SettingsStore struct {
	mu                 sync.Mutex
	filePath           string
	current            *AppSettings
	deferUpgrade       bool
	pendingSave        bool
	legacyRemoteSubURL string
	mirrorNeeded       bool
	mirrorUnchecked    bool
}

func (s *SettingsStore) usageOwner() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil {
		return ""
	}
	return s.current.ActiveSubscriptionID
}

func (s *SettingsStore) ruleFeatures() (FeatureSettings, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil || s.current.RuleProfile != "ruleset" {
		return FeatureSettings{}, false
	}
	return s.current.FeatureSettings, true
}

func (s *SettingsStore) favoriteDrift(node string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.current
	return st != nil && st.automaticFavorites() && st.Mode != "direct" && !slices.Contains(st.FavoriteNodes, node)
}

func (s *SettingsStore) legacyRemoteURL() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.legacyRemoteSubURL
}

func validateSubscription(raw *string) error {
	if raw == nil || strings.TrimSpace(*raw) == "" {
		return nil
	}
	return validateExternalURL(*raw)
}

func NewSettingsStore(baseDir string) *SettingsStore {
	return &SettingsStore{filePath: filepath.Join(baseDir, settingsFileName)}
}

// SetDeferUpgrade prevents Read from writing an upgraded settingsVersion back
// to disk until ConfirmUpgrade is called after the replacement build confirms
// startup, preserving rollback compatibility with older versions.
func (s *SettingsStore) SetDeferUpgrade(deferUpgrade bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deferUpgrade = deferUpgrade
}

// ConfirmUpgrade flushes any deferred settings schema upgrade to disk once an
// installation has been acknowledged.
func (s *SettingsStore) ConfirmUpgrade() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deferUpgrade = false
	if !s.pendingSave {
		return nil
	}
	if s.current == nil {
		s.pendingSave = false
		return nil
	}
	return s.writeLocked(*s.current)
}

type persistedSettings struct {
	SubscriptionPreferences          map[string]SubscriptionPreference `json:"subscriptionPreferences,omitempty"`
	AINode                           string                            `json:"aiNode,omitempty"`
	AIExit                           string                            `json:"aiExit,omitempty"`
	AutoFailover                     *bool                             `json:"autoFailover,omitempty"`
	AutoFavoritesOnly                bool                              `json:"autoFavoritesOnly,omitempty"`
	AutoRegion                       string                            `json:"autoRegion,omitempty"`
	SettingsVersion                  int                               `json:"settingsVersion"`
	SubscriptionURL                  string                            `json:"subscriptionUrl"`
	RemoteSubscriptionURL            string                            `json:"remoteSubscriptionUrl,omitempty"`
	Subscriptions                    []SubscriptionProfile             `json:"subscriptions,omitempty"`
	ActiveSubscriptionID             string                            `json:"activeSubscriptionId,omitempty"`
	FavoriteNodes                    []string                          `json:"favoriteNodes,omitempty"`
	UserRules                        []UserRule                        `json:"userRules,omitempty"`
	ControllerSecret                 string                            `json:"controllerSecret"`
	Mode                             string                            `json:"mode"`
	Strategy                         string                            `json:"strategy"`
	RuleProfile                      string                            `json:"ruleProfile"`
	SelectedNode                     string                            `json:"selectedNode"`
	PetWindow                        *PetWindowPosition                `json:"petWindow,omitempty"`
	SystemProxyEnabled               *bool                             `json:"systemProxyEnabled,omitempty"`
	AdBlockEnabled                   *bool                             `json:"adBlockEnabled,omitempty"`
	DNSEnhanced                      *bool                             `json:"dnsEnhanced,omitempty"`
	DNSSystemFallback                bool                              `json:"dnsSystemFallback,omitempty"`
	SnifferEnabled                   *bool                             `json:"snifferEnabled,omitempty"`
	IPv6Enabled                      bool                              `json:"ipv6Enabled,omitempty"`
	TUNEnabled                       bool                              `json:"tunEnabled"`
	StrictRouteEnabled               bool                              `json:"strictRouteEnabled"`
	AllowLan                         bool                              `json:"allowLan"`
	CustomMixedPort                  int                               `json:"customMixedPort,omitempty"`
	CloseConnectionsOnNodeSwitch     *bool                             `json:"closeConnectionsOnNodeSwitch,omitempty"`
	UpdateProxyOnly                  bool                              `json:"updateProxyOnly,omitempty"`
	AutoConnectOnLaunch              bool                              `json:"autoConnectOnLaunch,omitempty"`
	DesktopPetEnabled                *bool                             `json:"desktopPetEnabled,omitempty"`
	CloseBehavior                    string                            `json:"closeBehavior,omitempty"`
	MenuBarDisplay                   string                            `json:"menuBarDisplay,omitempty"`
	ThemePreference                  string                            `json:"themePreference,omitempty"`
	SubscriptionRefreshIntervalHours int                               `json:"subscriptionRefreshIntervalHours"`
	DelayTestTarget                  string                            `json:"delayTestTarget,omitempty"`
	DelayTestTimeoutMs               int                               `json:"delayTestTimeoutMs,omitempty"`
}

func (s *SettingsStore) Read() (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readLocked()
}

func (s *SettingsStore) Update(in AppSettingsInput) (AppSettings, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, err := s.readLocked()
	if err != nil {
		return AppSettings{}, err
	}
	next, err := applySettings(cur, in)
	if err != nil {
		return AppSettings{}, err
	}
	return next, s.writeLocked(next)
}

func (s *SettingsStore) save(st AppSettings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeLocked(st)
}

func validCustomPort(port int) bool {
	return port == 0 || (port >= 1024 && port <= 65535)
}

func validDelayTestTarget(target string) bool {
	return target == "auto" || target == "gstatic" || target == "cloudflare"
}

func validDelayTestTimeoutMs(timeoutMs int) bool {
	switch timeoutMs {
	case 1500, 2000, 3000, 5000:
		return true
	default:
		return false
	}
}

func applySettings(cur AppSettings, in AppSettingsInput) (AppSettings, error) {
	cur = cloneSettings(cur)
	if in.Mode != nil && *in.Mode != "rule" && *in.Mode != "global" && *in.Mode != "direct" {
		return AppSettings{}, errors.New("代理模式无效")
	}
	if in.Strategy != nil && *in.Strategy != "manual" && StrategyTargets[*in.Strategy] == "" {
		return AppSettings{}, errors.New("节点策略无效")
	}
	if in.RuleProfile != nil && *in.RuleProfile != "ruleset" && *in.RuleProfile != "subscription" {
		return AppSettings{}, errors.New("规则来源无效")
	}
	if err := validateSubscription(in.SubscriptionURL); err != nil {
		return AppSettings{}, err
	}
	if in.SubscriptionRefreshIntervalHours != nil {
		switch *in.SubscriptionRefreshIntervalHours {
		case 0, 6, 12, 24:
		default:
			return AppSettings{}, errors.New("刷新间隔无效")
		}
	}
	if in.CustomMixedPort != nil && !validCustomPort(*in.CustomMixedPort) {
		return AppSettings{}, errors.New("自定义端口须为 0（自动）或 1024-65535")
	}
	if in.CloseBehavior != nil && *in.CloseBehavior != "tray" && *in.CloseBehavior != "quit" {
		return AppSettings{}, errors.New("关闭窗口行为无效")
	}
	if in.MenuBarDisplay != nil && *in.MenuBarDisplay != "icon" && *in.MenuBarDisplay != "speed" && *in.MenuBarDisplay != "region" {
		return AppSettings{}, errors.New("菜单栏显示模式无效")
	}
	if in.ThemePreference != nil && *in.ThemePreference != "system" && *in.ThemePreference != "light" && *in.ThemePreference != "dark" {
		return AppSettings{}, errors.New("主题设置无效")
	}
	if in.DelayTestTarget != nil && !validDelayTestTarget(*in.DelayTestTarget) {
		return AppSettings{}, errors.New("测速目标无效")
	}
	if in.DelayTestTimeoutMs != nil && !validDelayTestTimeoutMs(*in.DelayTestTimeoutMs) {
		return AppSettings{}, errors.New("测速超时无效")
	}

	if in.SubscriptionURL != nil {
		before := cur
		if err := applySubscriptionURL(&cur, strings.TrimSpace(*in.SubscriptionURL)); err != nil {
			return AppSettings{}, err
		}
		switchSubscriptionPreferences(before, &cur)
	}
	if in.Mode != nil {
		cur.Mode = *in.Mode
	}
	if in.Strategy != nil {
		cur.Strategy = *in.Strategy
	}
	if in.RuleProfile != nil {
		cur.RuleProfile = *in.RuleProfile
	}
	if in.SelectedNode.Set {
		if in.SelectedNode.Valid {
			cur.SelectedNode = nodeIdentity(in.SelectedNode.Value)
		} else {
			cur.SelectedNode = ""
		}
	}
	if in.SystemProxyEnabled != nil {
		cur.SystemProxyEnabled = *in.SystemProxyEnabled
	}
	if in.AdBlockEnabled != nil {
		cur.AdBlockEnabled = *in.AdBlockEnabled
	}
	if in.DNSEnhanced != nil {
		cur.DNSEnhanced = *in.DNSEnhanced
	}
	if in.DNSSystemFallback != nil {
		cur.DNSSystemFallback = *in.DNSSystemFallback
	}
	if in.SnifferEnabled != nil {
		cur.SnifferEnabled = *in.SnifferEnabled
	}
	if in.IPv6Enabled != nil {
		cur.IPv6Enabled = *in.IPv6Enabled
	}
	if in.TUNEnabled != nil {
		cur.TUNEnabled = *in.TUNEnabled
	}
	if in.AllowLan != nil {
		cur.AllowLan = *in.AllowLan
	}
	if in.CustomMixedPort != nil {
		cur.CustomMixedPort = *in.CustomMixedPort
	}
	if in.AutoRegion != nil {
		cur.AutoRegion = *in.AutoRegion
	}
	if in.AutoFavoritesOnly != nil {
		cur.AutoFavoritesOnly = *in.AutoFavoritesOnly
	}
	if in.AutoFailover != nil {
		cur.AutoFailover = *in.AutoFailover
	}
	if in.AIExit != nil {
		cur.AIExit = *in.AIExit
	}
	if in.AINode != nil {
		cur.AINode = *in.AINode
	}
	if in.CloseConnectionsOnNodeSwitch != nil {
		cur.CloseConnectionsOnNodeSwitch = *in.CloseConnectionsOnNodeSwitch
	}
	if in.UpdateProxyOnly != nil {
		cur.UpdateProxyOnly = *in.UpdateProxyOnly
	}
	if in.AutoConnectOnLaunch != nil {
		cur.AutoConnectOnLaunch = *in.AutoConnectOnLaunch
	}
	if in.DesktopPetEnabled != nil {
		cur.DesktopPetEnabled = *in.DesktopPetEnabled
	}
	if in.CloseBehavior != nil {
		cur.CloseBehavior = *in.CloseBehavior
	}
	if in.MenuBarDisplay != nil {
		cur.MenuBarDisplay = *in.MenuBarDisplay
	}
	if in.ThemePreference != nil {
		cur.ThemePreference = *in.ThemePreference
	}
	if in.SubscriptionRefreshIntervalHours != nil {
		cur.SubscriptionRefreshIntervalHours = *in.SubscriptionRefreshIntervalHours
	}
	if in.DelayTestTarget != nil {
		cur.DelayTestTarget = *in.DelayTestTarget
	}
	if in.DelayTestTimeoutMs != nil {
		cur.DelayTestTimeoutMs = *in.DelayTestTimeoutMs
	}
	return normalizeSettings(cur, currentSettingsVersion), nil
}

func (p *SubscriptionProfile) replaceURL(address string) {
	if p.URL != address {
		p.URL, p.Userinfo, p.NodeCount, p.UpdatedAt, p.ContentHash = address, nil, 0, "", ""
	}
}

func applySubscriptionURL(cur *AppSettings, newURL string) error {
	cur.LocalSubscriptionURL = newURL
	if newURL == "" {
		if cur.ActiveSubscriptionID != "" {
			for i, p := range cur.Subscriptions {
				if p.ID == cur.ActiveSubscriptionID && p.Kind == "url" {
					if p.ID == defaultSubscriptionProfileID {
						cur.Subscriptions = append(cur.Subscriptions[:i], cur.Subscriptions[i+1:]...)
					}
					break
				}
			}
		}
		cur.ActiveSubscriptionID = ""
		return nil
	}
	for i := range cur.Subscriptions {
		if cur.Subscriptions[i].ID == cur.ActiveSubscriptionID && cur.Subscriptions[i].Kind == "url" {
			cur.Subscriptions[i].replaceURL(newURL)
			return nil
		}
	}
	for i := range cur.Subscriptions {
		if cur.Subscriptions[i].Kind == "url" && cur.Subscriptions[i].URL == newURL {
			cur.ActiveSubscriptionID = cur.Subscriptions[i].ID
			return nil
		}
	}
	if len(cur.Subscriptions) >= maxSubscriptionProfiles {
		return errors.New("订阅数量已达上限")
	}
	id := defaultSubscriptionProfileID
	for _, p := range cur.Subscriptions {
		if p.ID == id {
			id = "sub-" + randomHex(6)
			break
		}
	}
	cur.Subscriptions = append(cur.Subscriptions, SubscriptionProfile{
		ID:   id,
		Name: defaultSubscriptionProfileName,
		Kind: "url",
		URL:  newURL,
	})
	cur.ActiveSubscriptionID = id
	return nil
}

// One desktop instance owns a profile. Reads return a detached value and
// a failed write never replaces the last committed settings.
func cloneSettings(v AppSettings) AppSettings {
	if v.PetWindow != nil {
		pet := *v.PetWindow
		v.PetWindow = &pet
	}
	v.Subscriptions = cloneSubscriptionProfiles(v.Subscriptions)
	v.SubscriptionPreferences = cloneSubscriptionPreferences(v.SubscriptionPreferences)
	if len(v.FavoriteNodes) == 0 {
		v.FavoriteNodes = []string{}
	} else {
		v.FavoriteNodes = slices.Clone(v.FavoriteNodes)
	}
	v.UserRules = cloneUserRules(v.UserRules)
	return v
}

func userinfoEqual(a, b *SubscriptionUserinfo) bool {
	if a == nil || b == nil {
		return a == b
	}
	ptrEq := func(x, y *int64) bool {
		if x == nil || y == nil {
			return x == y
		}
		return *x == *y
	}
	return ptrEq(a.Upload, b.Upload) && ptrEq(a.Download, b.Download) && ptrEq(a.Total, b.Total) && ptrEq(a.Expire, b.Expire)
}

func profilesEqual(a, b []SubscriptionProfile) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Name != b[i].Name || a[i].Kind != b[i].Kind ||
			a[i].URL != b[i].URL || a[i].AllowLocal != b[i].AllowLocal ||
			a[i].NodeLinks != b[i].NodeLinks || a[i].ContentHash != b[i].ContentHash ||
			a[i].UpdatedAt != b[i].UpdatedAt || a[i].NodeCount != b[i].NodeCount ||
			!userinfoEqual(a[i].Userinfo, b[i].Userinfo) {
			return false
		}
	}
	return true
}

func settingsEqual(a, b AppSettings) bool {
	if a.FeatureSettings != b.FeatureSettings ||
		a.SettingsVersion != b.SettingsVersion ||
		a.SubscriptionURL != b.SubscriptionURL ||
		a.LocalSubscriptionURL != b.LocalSubscriptionURL ||
		a.ActiveSubscriptionID != b.ActiveSubscriptionID ||
		a.ControllerSecret != b.ControllerSecret ||
		a.Mode != b.Mode ||
		a.Strategy != b.Strategy ||
		a.RuleProfile != b.RuleProfile ||
		a.SelectedNode != b.SelectedNode {
		return false
	}
	if (a.PetWindow == nil) != (b.PetWindow == nil) {
		return false
	}
	if a.PetWindow != nil && *a.PetWindow != *b.PetWindow {
		return false
	}
	return slices.Equal(a.FavoriteNodes, b.FavoriteNodes) &&
		profilesEqual(a.Subscriptions, b.Subscriptions) &&
		equalSubscriptionPreferences(a.SubscriptionPreferences, b.SubscriptionPreferences) &&
		userRulesEqual(a.UserRules, b.UserRules)
}

func legacyPetHidden(dir string) bool {
	var pet PetSettings
	prefs, err := pet.Load(dir)
	return err == nil && prefs != nil && prefs.Hidden
}

func (s *SettingsStore) storeUpgrade(st AppSettings, retireRemote bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !retireRemote {
		return s.storeUpgradeLocked(st)
	}
	old, pending := s.legacyRemoteSubURL, s.pendingSave
	s.legacyRemoteSubURL, s.pendingSave = "", true
	if err := s.storeUpgradeLocked(st); err != nil {
		s.legacyRemoteSubURL, s.pendingSave = old, pending
		return err
	}
	return nil
}

func (s *SettingsStore) storeUpgradeLocked(st AppSettings) error {
	if !s.deferUpgrade {
		return s.writeLocked(st)
	}
	stored := cloneSettings(st)
	s.current = &stored
	s.pendingSave = true
	return nil
}

func (s *SettingsStore) readLocked() (AppSettings, error) {
	if s.current != nil {
		return cloneSettings(*s.current), nil
	}
	p, origVer, recovered, err := s.readRecoverable()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if err := preserveUnclaimedSubscriptions(filepath.Dir(s.filePath)); err != nil {
				return AppSettings{}, err
			}
			def := defaultSettings()
			if legacyPetHidden(filepath.Dir(s.filePath)) {
				def.DesktopPetEnabled = false
			}
			if err := s.storeUpgradeLocked(def); err != nil {
				return AppSettings{}, err
			}
			return def, nil
		}
		return AppSettings{}, err
	}
	missingPetEnabled := p.DesktopPetEnabled == nil
	if missingPetEnabled && legacyPetHidden(filepath.Dir(s.filePath)) {
		disabled := false
		p.DesktopPetEnabled = &disabled
	}
	if legacyRemote := strings.TrimSpace(p.RemoteSubscriptionURL); legacyRemote != "" && validateExternalURL(legacyRemote) == nil {
		s.legacyRemoteSubURL = legacyRemote
	}
	normalized := fromPersisted(p, origVer)
	needsSave := recovered || s.mirrorNeeded || origVer != normalized.SettingsVersion ||
		strings.TrimSpace(p.SubscriptionURL) != normalized.LocalSubscriptionURL ||
		strings.TrimSpace(p.RemoteSubscriptionURL) != "" ||
		p.ControllerSecret != normalized.ControllerSecret ||
		p.Strategy != normalized.Strategy ||
		p.RuleProfile != normalized.RuleProfile ||
		p.CloseConnectionsOnNodeSwitch == nil ||
		missingPetEnabled ||
		p.CloseBehavior != normalized.CloseBehavior ||
		p.MenuBarDisplay != normalized.MenuBarDisplay ||
		p.ThemePreference != normalized.ThemePreference ||
		p.DelayTestTarget != normalized.DelayTestTarget ||
		p.DelayTestTimeoutMs != normalized.DelayTestTimeoutMs ||
		p.ActiveSubscriptionID != normalized.ActiveSubscriptionID || !profilesEqual(p.Subscriptions, normalized.Subscriptions) ||
		p.SystemProxyEnabled == nil || p.AdBlockEnabled == nil || p.DNSEnhanced == nil || p.SnifferEnabled == nil || !p.StrictRouteEnabled
	if needsSave {
		if err := s.storeUpgradeLocked(normalized); err != nil {
			return AppSettings{}, err
		}
	} else {
		stored := cloneSettings(normalized)
		s.current = &stored
	}
	return normalized, nil
}

func decodeSettings(data []byte) (persistedSettings, int, error) {
	var p persistedSettings
	var raw map[string]any
	bad := errors.New("设置文件异常，已保留原件")
	if json.Unmarshal(data, &p) != nil || json.Unmarshal(data, &raw) != nil || raw == nil {
		return p, 0, bad
	}
	if p.SettingsVersion > currentSettingsVersion || p.SettingsVersion < 0 {
		return p, 0, errNewerProfile
	}
	if v, ok := raw["updateProxyOnly"]; ok && v == nil {
		return p, 0, bad
	}
	_, hasVer := raw["settingsVersion"].(float64)
	_, hasSub := raw["subscriptionUrl"].(string)
	_, hasSecret := raw["controllerSecret"].(string)
	_, hasSubs := raw["subscriptions"].([]any)
	if _, present := raw["subscriptions"]; present {
		if !hasSubs && raw["subscriptions"] != nil {
			return p, 0, bad
		}
		seen := make(map[string]bool)
		for _, profile := range p.Subscriptions {
			id := strings.TrimSpace(profile.ID)
			if id == "" || seen[id] || !(profile.Kind == "url" && strings.TrimSpace(profile.URL) != "" || profile.Kind == "manual" && strings.TrimSpace(profile.NodeLinks) != "" || profile.Kind == "yaml" && strings.TrimSpace(profile.ContentHash) != "") {
				return p, 0, bad
			}
			seen[id] = true
		}
	}
	if !hasVer && !hasSub && !hasSecret && !hasSubs {
		return p, 0, bad
	}
	if !hasVer {
		return p, -1, nil
	}
	return p, p.SettingsVersion, nil
}

func fromPersisted(p persistedSettings, origVer int) AppSettings {
	systemProxyEnabled := true
	if p.SystemProxyEnabled != nil {
		systemProxyEnabled = *p.SystemProxyEnabled
	}
	adBlockEnabled := true
	if p.AdBlockEnabled != nil {
		adBlockEnabled = *p.AdBlockEnabled
	}
	dnsEnhanced := true
	if p.DNSEnhanced != nil {
		dnsEnhanced = *p.DNSEnhanced
	}
	snifferEnabled := true
	if p.SnifferEnabled != nil {
		snifferEnabled = *p.SnifferEnabled
	}
	closeOnSwitch := true
	if p.CloseConnectionsOnNodeSwitch != nil {
		closeOnSwitch = *p.CloseConnectionsOnNodeSwitch
	}
	desktopPetEnabled := true
	if p.DesktopPetEnabled != nil {
		desktopPetEnabled = *p.DesktopPetEnabled
	}
	loaded := AppSettings{
		SettingsVersion:         p.SettingsVersion,
		SubscriptionURL:         p.SubscriptionURL,
		LocalSubscriptionURL:    strings.TrimSpace(p.SubscriptionURL),
		Subscriptions:           p.Subscriptions,
		SubscriptionPreferences: p.SubscriptionPreferences,
		ActiveSubscriptionID:    strings.TrimSpace(p.ActiveSubscriptionID),
		FavoriteNodes:           p.FavoriteNodes,
		UserRules:               normalizeUserRules(p.UserRules),
		ControllerSecret:        p.ControllerSecret,
		Mode:                    p.Mode,
		Strategy:                p.Strategy,
		RuleProfile:             p.RuleProfile,
		SelectedNode:            nodeIdentity(p.SelectedNode),
		PetWindow:               p.PetWindow,
		FeatureSettings: FeatureSettings{
			SystemProxyEnabled:               systemProxyEnabled,
			AdBlockEnabled:                   adBlockEnabled,
			DNSEnhanced:                      dnsEnhanced,
			DNSSystemFallback:                p.DNSSystemFallback,
			SnifferEnabled:                   snifferEnabled,
			IPv6Enabled:                      p.IPv6Enabled,
			TUNEnabled:                       p.TUNEnabled,
			StrictRouteEnabled:               p.StrictRouteEnabled,
			AllowLan:                         p.AllowLan,
			CustomMixedPort:                  p.CustomMixedPort,
			AutoRegion:                       p.AutoRegion,
			AutoFavoritesOnly:                p.AutoFavoritesOnly,
			AutoFailover:                     p.AutoFailover == nil || *p.AutoFailover,
			AIExit:                           p.AIExit,
			AINode:                           p.AINode,
			CloseConnectionsOnNodeSwitch:     closeOnSwitch,
			UpdateProxyOnly:                  p.UpdateProxyOnly,
			AutoConnectOnLaunch:              p.AutoConnectOnLaunch,
			DesktopPetEnabled:                desktopPetEnabled,
			CloseBehavior:                    p.CloseBehavior,
			MenuBarDisplay:                   p.MenuBarDisplay,
			ThemePreference:                  p.ThemePreference,
			SubscriptionRefreshIntervalHours: p.SubscriptionRefreshIntervalHours,
			DelayTestTarget:                  p.DelayTestTarget,
			DelayTestTimeoutMs:               p.DelayTestTimeoutMs,
		},
	}
	return normalizeSettings(loaded, origVer)
}

func (s *SettingsStore) writeLocked(v AppSettings) error {
	v = cloneSettings(v)
	v.LocalSubscriptionURL = strings.TrimSpace(v.LocalSubscriptionURL)
	// Keep single-URL test writes synchronized with profile list without forcing feature flags.
	if v.LocalSubscriptionURL != "" {
		if len(v.Subscriptions) == 0 {
			v.Subscriptions = []SubscriptionProfile{{
				ID:   defaultSubscriptionProfileID,
				Name: defaultSubscriptionProfileName,
				Kind: "url",
				URL:  v.LocalSubscriptionURL,
			}}
			v.ActiveSubscriptionID = defaultSubscriptionProfileID
		} else {
			matched := false
			for i := range v.Subscriptions {
				if v.Subscriptions[i].ID == v.ActiveSubscriptionID && v.Subscriptions[i].Kind == "url" {
					v.Subscriptions[i].replaceURL(v.LocalSubscriptionURL)
					matched = true
					break
				}
			}
			if !matched && v.ActiveSubscriptionID == "" {
				if err := applySubscriptionURL(&v, v.LocalSubscriptionURL); err != nil {
					return err
				}
			}
		}
	}
	v.SubscriptionURL = v.LocalSubscriptionURL
	if s.current != nil && !s.pendingSave && !s.mirrorNeeded && settingsEqual(*s.current, v) {
		return nil
	}
	if s.mirrorUnchecked {
		mirror, err := readRecoveryFile(s.filePath+".recovery", maxSettingsSize)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if _, _, err = decodeSettings(mirror); errors.Is(err, errNewerProfile) {
			return err
		}
		s.mirrorUnchecked = false
	}
	systemProxyEnabled := v.SystemProxyEnabled
	adBlockEnabled := v.AdBlockEnabled
	dnsEnhanced := v.DNSEnhanced
	snifferEnabled := v.SnifferEnabled
	closeOnSwitch := v.CloseConnectionsOnNodeSwitch
	desktopPetEnabled := v.DesktopPetEnabled
	p := persistedSettings{
		SettingsVersion:                  v.SettingsVersion,
		RemoteSubscriptionURL:            s.legacyRemoteSubURL,
		SubscriptionURL:                  v.LocalSubscriptionURL,
		Subscriptions:                    v.Subscriptions,
		SubscriptionPreferences:          v.SubscriptionPreferences,
		ActiveSubscriptionID:             v.ActiveSubscriptionID,
		FavoriteNodes:                    v.FavoriteNodes,
		UserRules:                        v.UserRules,
		ControllerSecret:                 v.ControllerSecret,
		Mode:                             v.Mode,
		Strategy:                         v.Strategy,
		RuleProfile:                      v.RuleProfile,
		SelectedNode:                     v.SelectedNode,
		PetWindow:                        v.PetWindow,
		SystemProxyEnabled:               &systemProxyEnabled,
		AdBlockEnabled:                   &adBlockEnabled,
		DNSEnhanced:                      &dnsEnhanced,
		DNSSystemFallback:                v.DNSSystemFallback,
		SnifferEnabled:                   &snifferEnabled,
		IPv6Enabled:                      v.IPv6Enabled,
		TUNEnabled:                       v.TUNEnabled,
		StrictRouteEnabled:               v.StrictRouteEnabled,
		AllowLan:                         v.AllowLan,
		CustomMixedPort:                  v.CustomMixedPort,
		AutoRegion:                       v.AutoRegion,
		AutoFavoritesOnly:                v.AutoFavoritesOnly,
		AutoFailover:                     &v.AutoFailover,
		AIExit:                           v.AIExit,
		AINode:                           v.AINode,
		CloseConnectionsOnNodeSwitch:     &closeOnSwitch,
		UpdateProxyOnly:                  v.UpdateProxyOnly,
		AutoConnectOnLaunch:              v.AutoConnectOnLaunch,
		DesktopPetEnabled:                &desktopPetEnabled,
		CloseBehavior:                    v.CloseBehavior,
		MenuBarDisplay:                   v.MenuBarDisplay,
		ThemePreference:                  v.ThemePreference,
		SubscriptionRefreshIntervalHours: v.SubscriptionRefreshIntervalHours,
		DelayTestTarget:                  v.DelayTestTarget,
		DelayTestTimeoutMs:               v.DelayTestTimeoutMs,
	}
	data, err := json.Marshal(p)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if len(data) > maxSettingsSize {
		return errors.New("设置文件过大，原设置已保留")
	}
	if err = writeFileAtomic(s.filePath, data); err != nil {
		return err
	}
	s.mirrorNeeded = copyCommitted(s.filePath, s.filePath+".recovery", data) != nil
	stored := cloneSettings(v)
	s.current = &stored
	s.pendingSave = false
	return nil
}

func defaultFeatureSettings() FeatureSettings {
	return FeatureSettings{
		SystemProxyEnabled:               true,
		AdBlockEnabled:                   true,
		DNSEnhanced:                      true,
		DNSSystemFallback:                false,
		SnifferEnabled:                   true,
		IPv6Enabled:                      false,
		TUNEnabled:                       false,
		StrictRouteEnabled:               true,
		AllowLan:                         false,
		CustomMixedPort:                  0,
		CloseConnectionsOnNodeSwitch:     false,
		AutoFailover:                     true,
		AIExit:                           "auto",
		UpdateProxyOnly:                  false,
		AutoConnectOnLaunch:              false,
		DesktopPetEnabled:                true,
		CloseBehavior:                    "tray",
		MenuBarDisplay:                   "icon",
		ThemePreference:                  "system",
		SubscriptionRefreshIntervalHours: defaultSubscriptionRefreshHours,
		DelayTestTarget:                  defaultDelayTestTarget,
		DelayTestTimeoutMs:               defaultDelayTestTimeoutMs,
	}
}

func defaultSettings() AppSettings {
	return normalizeSettings(AppSettings{
		SettingsVersion: currentSettingsVersion,
		Mode:            "rule",
		Strategy:        "auto",
		RuleProfile:     "ruleset",
		FeatureSettings: defaultFeatureSettings(),
		UserRules:       []UserRule{},
	}, currentSettingsVersion)
}

func resetPreferenceInput() AppSettingsInput {
	def := defaultFeatureSettings()
	mode := "rule"
	ruleProfile := "ruleset"
	return AppSettingsInput{
		Mode:                             &mode,
		RuleProfile:                      &ruleProfile,
		SystemProxyEnabled:               &def.SystemProxyEnabled,
		AdBlockEnabled:                   &def.AdBlockEnabled,
		DNSEnhanced:                      &def.DNSEnhanced,
		DNSSystemFallback:                &def.DNSSystemFallback,
		SnifferEnabled:                   &def.SnifferEnabled,
		IPv6Enabled:                      &def.IPv6Enabled,
		TUNEnabled:                       &def.TUNEnabled,
		AllowLan:                         &def.AllowLan,
		CustomMixedPort:                  &def.CustomMixedPort,
		AutoRegion:                       &def.AutoRegion,
		AutoFavoritesOnly:                &def.AutoFavoritesOnly,
		AutoFailover:                     &def.AutoFailover,
		CloseConnectionsOnNodeSwitch:     &def.CloseConnectionsOnNodeSwitch,
		UpdateProxyOnly:                  &def.UpdateProxyOnly,
		AutoConnectOnLaunch:              &def.AutoConnectOnLaunch,
		DesktopPetEnabled:                &def.DesktopPetEnabled,
		CloseBehavior:                    &def.CloseBehavior,
		MenuBarDisplay:                   &def.MenuBarDisplay,
		ThemePreference:                  &def.ThemePreference,
		SubscriptionRefreshIntervalHours: &def.SubscriptionRefreshIntervalHours,
		DelayTestTarget:                  &def.DelayTestTarget,
		DelayTestTimeoutMs:               &def.DelayTestTimeoutMs,
	}
}

// The kernel resolves exact YAML names, including surrounding whitespace.
func nodeIdentity(name string) string {
	if strings.TrimSpace(name) == "" {
		return ""
	}
	return name
}

func normalizeFavoriteNodes(items []string) []string {
	if len(items) == 0 {
		return []string{}
	}
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, raw := range items {
		name := nodeIdentity(raw)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
		if len(out) >= maxFavoriteNodes {
			break
		}
	}
	return out
}

func normalizeSubscriptionProfiles(in []SubscriptionProfile, localSub, activeID string) ([]SubscriptionProfile, string, string) {
	seen := make(map[string]bool, len(in))
	subs := make([]SubscriptionProfile, 0, len(in))
	for _, raw := range in {
		id := strings.TrimSpace(raw.ID)
		if id == "" || seen[id] {
			continue
		}
		kind := strings.TrimSpace(raw.Kind)
		name := strings.TrimSpace(raw.Name)
		if name == "" {
			if id == defaultSubscriptionProfileID {
				name = defaultSubscriptionProfileName
			} else {
				name = "未命名订阅"
			}
		}
		switch kind {
		case "url":
			u := strings.TrimSpace(raw.URL)
			if u == "" {
				continue
			}
			seen[id] = true
			subs = append(subs, SubscriptionProfile{
				ID:          id,
				Name:        name,
				Kind:        "url",
				URL:         u,
				AllowLocal:  raw.AllowLocal,
				ContentHash: raw.ContentHash,
				Userinfo:    cloneUserinfo(raw.Userinfo),
				UpdatedAt:   strings.TrimSpace(raw.UpdatedAt),
				NodeCount:   max(0, raw.NodeCount),
			})
		case "manual":
			links := strings.TrimSpace(raw.NodeLinks)
			if links == "" {
				continue
			}
			seen[id] = true
			subs = append(subs, SubscriptionProfile{
				ID:        id,
				Name:      name,
				Kind:      "manual",
				NodeLinks: links,
				UpdatedAt: strings.TrimSpace(raw.UpdatedAt),
				NodeCount: max(0, raw.NodeCount),
			})
		case "yaml":
			hash := strings.TrimSpace(raw.ContentHash)
			if hash == "" {
				continue
			}
			seen[id] = true
			subs = append(subs, SubscriptionProfile{
				ID:          id,
				Name:        name,
				Kind:        "yaml",
				ContentHash: hash,
				UpdatedAt:   strings.TrimSpace(raw.UpdatedAt),
				NodeCount:   max(0, raw.NodeCount),
			})
		}
	}

	if len(subs) == 0 && localSub != "" {
		subs = append(subs, SubscriptionProfile{
			ID:   defaultSubscriptionProfileID,
			Name: defaultSubscriptionProfileName,
			Kind: "url",
			URL:  localSub,
		})
		return subs, defaultSubscriptionProfileID, localSub
	}

	activeIdx := -1
	if activeID != "" {
		for i := range subs {
			if subs[i].ID == activeID {
				activeIdx = i
				break
			}
		}
	}
	if activeIdx >= 0 {
		switch subs[activeIdx].Kind {
		case "url":
			if localSub != "" {
				subs[activeIdx].replaceURL(localSub)
			}
			return subs, subs[activeIdx].ID, subs[activeIdx].URL
		case "manual", "yaml":
			return subs, subs[activeIdx].ID, ""
		}
	}
	if localSub != "" {
		for i := range subs {
			if subs[i].Kind == "url" && subs[i].URL == localSub {
				return subs, subs[i].ID, localSub
			}
		}
		id := defaultSubscriptionProfileID
		if seen[id] {
			id = "sub-" + randomHex(6)
		}
		subs = append(subs, SubscriptionProfile{
			ID:   id,
			Name: defaultSubscriptionProfileName,
			Kind: "url",
			URL:  localSub,
		})
		return subs, id, localSub
	}
	return subs, "", ""
}

func normalizeSettings(v AppSettings, origVersion int) AppSettings {
	localSub := strings.TrimSpace(v.LocalSubscriptionURL)
	secret := v.ControllerSecret
	if len(secret) < 16 {
		secret = randomHex(16)
	}
	mode := v.Mode
	if mode != "rule" && mode != "global" && mode != "direct" {
		mode = "rule"
	}
	strategy := v.Strategy
	if strategy != "manual" && strategy != "auto" && strategy != "fallback" && strategy != "load-balance" && strategy != "direct" {
		strategy = "auto"
	}
	ruleProfile := v.RuleProfile
	if origVersion < 0 && ruleProfile == "smart" {
		ruleProfile = "subscription"
	} else if ruleProfile != "ruleset" && ruleProfile != "subscription" {
		ruleProfile = "ruleset"
	}
	refresh := v.SubscriptionRefreshIntervalHours
	if refresh != 0 && refresh != 6 && refresh != 12 && refresh != 24 {
		refresh = defaultSubscriptionRefreshHours
	}
	customPort := v.CustomMixedPort
	if !validCustomPort(customPort) {
		customPort = 0
	}
	closeBehavior := v.CloseBehavior
	if closeBehavior != "tray" && closeBehavior != "quit" {
		closeBehavior = "tray"
	}
	menuBarDisplay := v.MenuBarDisplay
	if menuBarDisplay != "icon" && menuBarDisplay != "speed" && menuBarDisplay != "region" {
		menuBarDisplay = "icon"
	}
	themePref := v.ThemePreference
	if themePref != "system" && themePref != "light" && themePref != "dark" {
		themePref = "system"
	}
	if !oneOf(v.AIExit, "follow", "fixed") || v.AIExit == "fixed" && strings.TrimSpace(v.AINode) == "" {
		v.AIExit = "auto"
	}
	if v.AIExit != "fixed" {
		v.AINode = ""
	}
	if !validAutoRegion(v.AutoRegion) {
		v.AutoRegion = ""
	}
	delayTarget := v.DelayTestTarget
	if !validDelayTestTarget(delayTarget) {
		delayTarget = defaultDelayTestTarget
	}
	delayTimeout := v.DelayTestTimeoutMs
	if !validDelayTestTimeoutMs(delayTimeout) {
		delayTimeout = defaultDelayTestTimeoutMs
	}
	subs, activeID, syncedURL := normalizeSubscriptionProfiles(v.Subscriptions, localSub, strings.TrimSpace(v.ActiveSubscriptionID))
	return AppSettings{
		SettingsVersion:         currentSettingsVersion,
		SubscriptionURL:         syncedURL,
		LocalSubscriptionURL:    syncedURL,
		Subscriptions:           subs,
		SubscriptionPreferences: v.SubscriptionPreferences,
		ActiveSubscriptionID:    activeID,
		FavoriteNodes:           normalizeFavoriteNodes(v.FavoriteNodes),
		UserRules:               v.UserRules,
		ControllerSecret:        secret,
		Mode:                    mode,
		Strategy:                strategy,
		RuleProfile:             ruleProfile,
		SelectedNode:            nodeIdentity(v.SelectedNode),
		PetWindow:               v.PetWindow,
		FeatureSettings: FeatureSettings{
			SystemProxyEnabled:               v.SystemProxyEnabled,
			AdBlockEnabled:                   v.AdBlockEnabled,
			DNSEnhanced:                      v.DNSEnhanced,
			DNSSystemFallback:                v.DNSSystemFallback,
			SnifferEnabled:                   v.SnifferEnabled,
			IPv6Enabled:                      v.IPv6Enabled,
			TUNEnabled:                       v.TUNEnabled,
			StrictRouteEnabled:               true,
			AllowLan:                         v.AllowLan,
			CustomMixedPort:                  customPort,
			AutoRegion:                       v.AutoRegion,
			AutoFavoritesOnly:                v.AutoFavoritesOnly,
			AutoFailover:                     v.AutoFailover,
			AIExit:                           v.AIExit,
			AINode:                           v.AINode,
			CloseConnectionsOnNodeSwitch:     v.CloseConnectionsOnNodeSwitch,
			UpdateProxyOnly:                  v.UpdateProxyOnly,
			AutoConnectOnLaunch:              v.AutoConnectOnLaunch,
			DesktopPetEnabled:                v.DesktopPetEnabled,
			CloseBehavior:                    closeBehavior,
			MenuBarDisplay:                   menuBarDisplay,
			ThemePreference:                  themePref,
			SubscriptionRefreshIntervalHours: refresh,
			DelayTestTarget:                  delayTarget,
			DelayTestTimeoutMs:               delayTimeout,
		},
	}
}
