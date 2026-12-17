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
	settingsFileName                = "settings.json"
	currentSettingsVersion          = 6
	remoteRuleOwnershipMigrationVer = 6
	defaultSubscriptionRefreshHours = 12
)

func jsonUnmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }

func writeJSONAtomic(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return writeFileAtomic(path, append(data, '\n'))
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
	if err := os.Rename(tmpName, path); err != nil {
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
	mu       sync.Mutex
	filePath string
	current  *AppSettings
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

func applySettings(cur AppSettings, in AppSettingsInput) (AppSettings, error) {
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
	if in.SubscriptionURL != nil {
		cur.LocalSubscriptionURL = strings.TrimSpace(*in.SubscriptionURL)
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
	return normalizeSettings(cur, currentSettingsVersion), nil
}

// One desktop instance owns a profile. Reads return a detached value and
// a failed write never replaces the last committed settings.
func cloneSettings(v AppSettings) AppSettings {
	if v.PetWindow != nil {
		pet := *v.PetWindow
		v.PetWindow = &pet
	}
	return v
}
func (s *SettingsStore) readLocked() (AppSettings, error) {
	if s.current != nil {
		return cloneSettings(*s.current), nil
	}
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
	p, origVer, err := decodeSettings(data)
	if err != nil {
		return AppSettings{}, err
	}
	normalized := fromPersisted(p, origVer)
	if origVer != normalized.SettingsVersion ||
		strings.TrimSpace(p.SubscriptionURL) != normalized.LocalSubscriptionURL ||
		strings.TrimSpace(p.RemoteSubscriptionURL) != normalized.RemoteSubscriptionURL ||
		p.ControllerSecret != normalized.ControllerSecret ||
		p.Strategy != normalized.Strategy ||
		p.RuleProfile != normalized.RuleProfile ||
		!p.SystemProxyEnabled || !p.DNSEnhanced || !p.SnifferEnabled || !p.StrictRouteEnabled {
		if err := s.writeLocked(normalized); err != nil {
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
	_, hasVer := raw["settingsVersion"].(float64)
	_, hasSub := raw["subscriptionUrl"].(string)
	_, hasSecret := raw["controllerSecret"].(string)
	if !hasVer && !hasSub && !hasSecret {
		return p, 0, bad
	}
	if p.SettingsVersion > currentSettingsVersion || p.SettingsVersion < 0 {
		return p, 0, errNewerProfile
	}
	if !hasVer {
		return p, -1, nil
	}
	return p, p.SettingsVersion, nil
}

func fromPersisted(p persistedSettings, origVer int) AppSettings {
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
	return normalizeSettings(loaded, origVer)
}

func (s *SettingsStore) writeLocked(v AppSettings) error {
	v.SubscriptionURL = v.LocalSubscriptionURL
	if s.current != nil {
		old := *s.current
		// Reads detach the legacy position. Equal coordinates can have
		// different pointers and still describe an unchanged preference.
		if old.PetWindow != nil && v.PetWindow != nil && *old.PetWindow == *v.PetWindow {
			old.PetWindow = v.PetWindow
		}
		if old == v {
			return nil
		}
	}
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
	if err := writeJSONAtomic(s.filePath, p); err != nil {
		return err
	}
	stored := cloneSettings(v)
	s.current = &stored
	return nil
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
		SubscriptionURL:       localSub,
		LocalSubscriptionURL:  localSub,
		RemoteSubscriptionURL: "",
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
