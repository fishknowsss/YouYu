package biz

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	settingsFileName                 = "settings.json"
	currentSettingsVersion           = 6
	remoteRuleOwnershipMigrationVer  = 6
	defaultSubscriptionRefreshHours  = 12
)

func jsonUnmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }

func writeJSONAtomic(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".youyu-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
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
	return os.Rename(tmpName, path)
}

func randomHex(nBytes int) string {
	b := make([]byte, nBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

type SettingsStore struct {
	mu       sync.Mutex
	filePath string
}

func NewSettingsStore(baseDir string) *SettingsStore {
	return &SettingsStore{filePath: filepath.Join(baseDir, settingsFileName)}
}

type persistedSettings struct {
	SettingsVersion                  int                `json:"settingsVersion"`
	SubscriptionURL                  string             `json:"subscriptionUrl"`
	RemoteSubscriptionURL            string             `json:"remoteSubscriptionUrl,omitempty"`
	ControllerSecret                 string             `json:"controllerSecret"`
	Mode                             string             `json:"mode"`
	Strategy                         string             `json:"strategy"`
	RuleProfile                      string             `json:"ruleProfile"`
	SelectedNode                     string             `json:"selectedNode"`
	PetWindow                        *PetWindowPosition `json:"petWindow,omitempty"`
	SystemProxyEnabled               bool               `json:"systemProxyEnabled"`
	DNSEnhanced                      bool               `json:"dnsEnhanced"`
	SnifferEnabled                   bool               `json:"snifferEnabled"`
	TUNEnabled                       bool               `json:"tunEnabled"`
	StrictRouteEnabled               bool               `json:"strictRouteEnabled"`
	AllowLan                         bool               `json:"allowLan"`
	SubscriptionRefreshIntervalHours int                `json:"subscriptionRefreshIntervalHours"`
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
	if in.SubscriptionURL != nil {
		cur.LocalSubscriptionURL = strings.TrimSpace(*in.SubscriptionURL)
	}
	if in.RemoteSubscriptionURL.Set {
		if in.RemoteSubscriptionURL.Valid {
			cur.RemoteSubscriptionURL = strings.TrimSpace(in.RemoteSubscriptionURL.Value)
		} else {
			cur.RemoteSubscriptionURL = ""
		}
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
			cur.SelectedNode = strings.TrimSpace(in.SelectedNode.Value)
		} else {
			cur.SelectedNode = ""
		}
	}
	if in.TUNEnabled != nil {
		cur.TUNEnabled = *in.TUNEnabled
	}
	if in.SubscriptionRefreshIntervalHours != nil {
		cur.SubscriptionRefreshIntervalHours = *in.SubscriptionRefreshIntervalHours
	}
	if in.HasPetWindow {
		cur.PetWindow = in.PetWindow
	}
	normalized := normalizeSettings(cur, currentSettingsVersion)
	if err := s.writeLocked(normalized); err != nil {
		return AppSettings{}, err
	}
	return normalized, nil
}

func (s *SettingsStore) readLocked() (AppSettings, error) {
	data, err := os.ReadFile(s.filePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			def := defaultSettings()
			if wErr := s.writeLocked(def); wErr != nil {
				return AppSettings{}, wErr
			}
			return def, nil
		}
		return AppSettings{}, err
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil || raw == nil {
		def := defaultSettings()
		_ = s.writeLocked(def)
		return def, nil
	}
	_, hasVer := raw["settingsVersion"].(float64)
	_, hasSub := raw["subscriptionUrl"].(string)
	_, hasSec := raw["controllerSecret"].(string)
	if !hasVer && !hasSub && !hasSec {
		def := defaultSettings()
		_ = s.writeLocked(def)
		return def, nil
	}
	var p persistedSettings
	if err := json.Unmarshal(data, &p); err != nil {
		def := defaultSettings()
		_ = s.writeLocked(def)
		return def, nil
	}
	loaded := AppSettings{
		SettingsVersion:       p.SettingsVersion,
		SubscriptionURL:       p.SubscriptionURL,
		LocalSubscriptionURL:  strings.TrimSpace(p.SubscriptionURL),
		RemoteSubscriptionURL: strings.TrimSpace(p.RemoteSubscriptionURL),
		ControllerSecret:      p.ControllerSecret,
		Mode:                  p.Mode,
		Strategy:              p.Strategy,
		RuleProfile:           p.RuleProfile,
		SelectedNode:          strings.TrimSpace(p.SelectedNode),
		PetWindow:             p.PetWindow,
		FeatureSettings: FeatureSettings{
			SystemProxyEnabled:               p.SystemProxyEnabled,
			DNSEnhanced:                      p.DNSEnhanced,
			SnifferEnabled:                   p.SnifferEnabled,
			TUNEnabled:                       p.TUNEnabled,
			StrictRouteEnabled:               p.StrictRouteEnabled,
			AllowLan:                         p.AllowLan,
			SubscriptionRefreshIntervalHours: p.SubscriptionRefreshIntervalHours,
		},
	}
	origVer := p.SettingsVersion
	if !hasVer {
		origVer = -1
	}
	normalized := normalizeSettings(loaded, origVer)
	if origVer != normalized.SettingsVersion ||
		strings.TrimSpace(p.SubscriptionURL) != normalized.LocalSubscriptionURL ||
		strings.TrimSpace(p.RemoteSubscriptionURL) != normalized.RemoteSubscriptionURL ||
		p.ControllerSecret != normalized.ControllerSecret ||
		p.Strategy != normalized.Strategy ||
		p.RuleProfile != normalized.RuleProfile ||
		!p.SystemProxyEnabled || !p.DNSEnhanced || !p.SnifferEnabled || !p.StrictRouteEnabled {
		_ = s.writeLocked(normalized)
	}
	return normalized, nil
}

func (s *SettingsStore) writeLocked(v AppSettings) error {
	p := persistedSettings{
		SettingsVersion:                  v.SettingsVersion,
		SubscriptionURL:                  v.LocalSubscriptionURL,
		RemoteSubscriptionURL:            v.RemoteSubscriptionURL,
		ControllerSecret:                 v.ControllerSecret,
		Mode:                             v.Mode,
		Strategy:                         v.Strategy,
		RuleProfile:                      v.RuleProfile,
		SelectedNode:                     v.SelectedNode,
		PetWindow:                        v.PetWindow,
		SystemProxyEnabled:               v.SystemProxyEnabled,
		DNSEnhanced:                      v.DNSEnhanced,
		SnifferEnabled:                   v.SnifferEnabled,
		TUNEnabled:                       v.TUNEnabled,
		StrictRouteEnabled:               v.StrictRouteEnabled,
		AllowLan:                         v.AllowLan,
		SubscriptionRefreshIntervalHours: v.SubscriptionRefreshIntervalHours,
	}
	return writeJSONAtomic(s.filePath, p)
}

func defaultSettings() AppSettings {
	return normalizeSettings(AppSettings{
		SettingsVersion: currentSettingsVersion,
		Mode:            "rule",
		Strategy:        "auto",
		RuleProfile:     "ruleset",
		FeatureSettings: FeatureSettings{
			SystemProxyEnabled:               true,
			DNSEnhanced:                      true,
			SnifferEnabled:                   true,
			TUNEnabled:                       false,
			StrictRouteEnabled:               true,
			AllowLan:                         false,
			SubscriptionRefreshIntervalHours: defaultSubscriptionRefreshHours,
		},
	}, currentSettingsVersion)
}

func normalizeSettings(v AppSettings, origVersion int) AppSettings {
	localSub := strings.TrimSpace(v.LocalSubscriptionURL)
	remoteSub := strings.TrimSpace(v.RemoteSubscriptionURL)
	effectiveSub := remoteSub
	if effectiveSub == "" {
		effectiveSub = localSub
	}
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
	if remoteSub != "" && origVersion >= 0 && origVersion < remoteRuleOwnershipMigrationVer {
		ruleProfile = "ruleset"
	} else if origVersion < 0 && ruleProfile == "smart" {
		ruleProfile = "subscription"
	} else if ruleProfile != "ruleset" && ruleProfile != "subscription" {
		ruleProfile = "ruleset"
	}
	refresh := v.SubscriptionRefreshIntervalHours
	if refresh != 0 && refresh != 6 && refresh != 12 && refresh != 24 {
		refresh = defaultSubscriptionRefreshHours
	}
	return AppSettings{
		SettingsVersion:       currentSettingsVersion,
		SubscriptionURL:       effectiveSub,
		LocalSubscriptionURL:  localSub,
		RemoteSubscriptionURL: remoteSub,
		ControllerSecret:      secret,
		Mode:                  mode,
		Strategy:              strategy,
		RuleProfile:           ruleProfile,
		SelectedNode:          strings.TrimSpace(v.SelectedNode),
		PetWindow:             v.PetWindow,
		FeatureSettings: FeatureSettings{
			SystemProxyEnabled:               true,
			DNSEnhanced:                      true,
			SnifferEnabled:                   true,
			TUNEnabled:                       v.TUNEnabled,
			StrictRouteEnabled:               true,
			AllowLan:                         false,
			SubscriptionRefreshIntervalHours: refresh,
		},
	}
}
