package biz

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	legacyCloudPrefFile      = "cloud.json"
	legacyRemoteConfigFile   = "remote-config.json"
	cloudMigratedMarkerFile  = "cloud-subscription-migrated.json"
	migratedCloudProfileID   = "cloud-migrated"
	migratedCloudProfileName = "原云端订阅"
)

type legacyCloudPreference struct {
	Version int  `json:"version"`
	Enabled bool `json:"enabled"`
}

type legacyRemoteConfigCache struct {
	SchemaVersion int                 `json:"schemaVersion"`
	Config        RemoteControlConfig `json:"config"`
}

type cloudMigrationMarker struct {
	Version    int    `json:"version"`
	MigratedAt string `json:"migratedAt"`
	Copied     bool   `json:"copied"`
}

func readLegacyCloudState(dataDir string) (cloudActive bool, cloudURL string, cloudRuleProfile string, foundAny bool) {
	if data, err := regularFile(filepath.Join(dataDir, legacyCloudPrefFile), 64<<10); err == nil {
		foundAny = true
		var pref legacyCloudPreference
		if json.Unmarshal(data, &pref) == nil && pref.Version == 1 {
			cloudActive = pref.Enabled
		}
	}
	if data, err := regularFile(filepath.Join(dataDir, "cloud", legacyRemoteConfigFile), 1<<20); err == nil {
		foundAny = true
		var cache legacyRemoteConfigCache
		if json.Unmarshal(data, &cache) == nil && cache.SchemaVersion == 1 {
			if cache.Config.Enabled {
				if u := strings.TrimSpace(cache.Config.SubscriptionURL); u != "" && validateExternalURL(u) == nil {
					cloudURL = u
				}
				if cache.Config.RuleProfile == "ruleset" || cache.Config.RuleProfile == "subscription" {
					cloudRuleProfile = cache.Config.RuleProfile
				}
			}
		}
	}
	return cloudActive, cloudURL, cloudRuleProfile, foundAny
}

func readLegacyV1RemoteConfig(baseDir string) (cloudURL string, cloudRuleProfile string) {
	data, err := regularFile(filepath.Join(baseDir, legacyRemoteConfigFile), 1<<20)
	if err != nil {
		return "", ""
	}
	var cache legacyRemoteConfigCache
	if json.Unmarshal(data, &cache) != nil || cache.SchemaVersion != 1 || !cache.Config.Enabled {
		return "", ""
	}
	if u := strings.TrimSpace(cache.Config.SubscriptionURL); u != "" && validateExternalURL(u) == nil {
		cloudURL = u
	}
	if cache.Config.RuleProfile == "ruleset" || cache.Config.RuleProfile == "subscription" {
		cloudRuleProfile = cache.Config.RuleProfile
	}
	return cloudURL, cloudRuleProfile
}

// copyCloudSubscriptionToLocal rescues a previously cloud-managed subscription
// URL as an ordinary local SubscriptionProfile so upgrading users never lose
// connectivity after the cloud backend is retired.
func copyCloudSubscriptionToLocal(st AppSettings, cloudURL, cloudRuleProfile string, activate bool, cachedInfo *SubscriptionUserinfo) (AppSettings, bool) {
	cloudURL = strings.TrimSpace(cloudURL)
	if cloudURL == "" || validateExternalURL(cloudURL) != nil {
		return st, false
	}
	next := cloneSettings(st)
	shouldActivate := activate || !next.HasActiveSource()

	matchedID := ""
	for i := range next.Subscriptions {
		if next.Subscriptions[i].Kind == "url" && next.Subscriptions[i].URL == cloudURL {
			matchedID = next.Subscriptions[i].ID
			if next.Subscriptions[i].Userinfo == nil && cachedInfo != nil {
				next.Subscriptions[i].Userinfo = cloneUserinfo(cachedInfo)
			}
			break
		}
	}
	if matchedID == "" {
		if len(next.Subscriptions) >= maxSubscriptionProfiles {
			return st, false
		}
		id := migratedCloudProfileID
		for _, p := range next.Subscriptions {
			if p.ID == id {
				id = "sub-" + randomHex(6)
				break
			}
		}
		next.Subscriptions = append(next.Subscriptions, SubscriptionProfile{
			ID:       id,
			Name:     migratedCloudProfileName,
			Kind:     "url",
			URL:      cloudURL,
			Userinfo: cloneUserinfo(cachedInfo),
		})
		matchedID = id
	}
	if shouldActivate {
		next.ActiveSubscriptionID = matchedID
		next.LocalSubscriptionURL = cloudURL
		if activate && (cloudRuleProfile == "ruleset" || cloudRuleProfile == "subscription") {
			next.RuleProfile = cloudRuleProfile
		}
	}
	switchSubscriptionPreferences(st, &next)
	next = normalizeSettings(next, currentSettingsVersion)
	return next, !settingsEqual(st, next)
}

func (s *Service) hasCloudMigrationMarker() bool {
	_, err := os.Lstat(filepath.Join(s.opts.DataDir, cloudMigratedMarkerFile))
	return err == nil
}

func (s *Service) writeCloudMigrationMarker(copied bool) {
	marker := cloudMigrationMarker{
		Version:    1,
		MigratedAt: formatISOMillis(time.Now()),
		Copied:     copied,
	}
	if err := writeJSONAtomic(filepath.Join(s.opts.DataDir, cloudMigratedMarkerFile), marker); err != nil {
		s.logs.Append("云订阅迁移标记暂未保存")
	}
}

// migrateLegacyCloudSubscription implements Strategy B: read-only inspection of
// legacy cloud state (cloud.json, cloud/remote-config.json, and legacy
// settings.json remoteSubscriptionUrl) without touching traffic.json or making
// any network request.
func (s *Service) migrateLegacyCloudSubscription(st AppSettings) (AppSettings, bool) {
	if s.hasCloudMigrationMarker() {
		return st, false
	}
	cloudActive, cloudURL, cloudRuleProfile, foundCloudFiles := readLegacyCloudState(s.opts.DataDir)
	legacySettingsRemote := s.settings.legacyRemoteURL()
	if legacySettingsRemote != "" && validateExternalURL(legacySettingsRemote) != nil {
		legacySettingsRemote = ""
	}
	if !foundCloudFiles && legacySettingsRemote == "" {
		return st, false
	}

	candidateURL := ""
	activate := false
	ruleProfile := ""
	if cloudActive && cloudURL != "" {
		candidateURL = cloudURL
		activate = true
		ruleProfile = cloudRuleProfile
	} else if legacySettingsRemote != "" {
		candidateURL = legacySettingsRemote
		activate = !st.HasActiveSource()
	} else if cloudURL != "" && !st.HasActiveSource() {
		candidateURL = cloudURL
		activate = true
	}

	copied := false
	next := st
	if candidateURL != "" {
		var changed bool
		next, changed = copyCloudSubscriptionToLocal(st, candidateURL, ruleProfile, activate, s.userinfoCache.Get(candidateURL))
		if !changed && !slices.ContainsFunc(st.Subscriptions, func(p SubscriptionProfile) bool { return p.Kind == "url" && p.URL == candidateURL }) {
			s.logs.Append("订阅已满，保留原云端订阅，下次启动重试")
			return st, false
		}
		if changed || legacySettingsRemote != "" {
			copied = changed
			s.settings.mu.Lock()
			s.settings.legacyRemoteSubURL = ""
			s.settings.pendingSave = true
			err := s.settings.storeUpgradeLocked(next)
			if err != nil {
				s.settings.legacyRemoteSubURL = legacySettingsRemote
			}
			s.settings.mu.Unlock()
			if err != nil {
				s.logs.Append("原云端订阅暂未保存，将在下次启动重试")
				return st, false
			}
			s.logs.Append("已将原云端订阅保存为本机订阅")
		}
	}

	if s.opts.DeferSettingsUpgrade {
		s.pendingCloudMarker = true
		s.pendingCloudCopied = copied
	} else {
		s.writeCloudMigrationMarker(copied)
	}
	return next, copied
}

func isTransientConnectionReset(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, os.ErrClosed) {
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
