package biz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	remoteConfigFileName = "remote-config.json"
	maxUserNoticeRunes   = 500
)

type remoteConfigIdentity struct {
	UserID   string `json:"userId"`
	DeviceID string `json:"deviceId"`
}

type remoteConfigCache struct {
	SchemaVersion int                  `json:"schemaVersion"`
	Identity      remoteConfigIdentity `json:"identity"`
	Config        RemoteControlConfig  `json:"config"`
	Notice        *UserNotice          `json:"notice,omitempty"`
}

type ActiveRemoteConfigSnapshot struct {
	Binding              string
	Revision             string
	Ready                bool
	CanEditManagedConfig bool
	Config               *RemoteControlConfig
}

type RemoteConfigClient struct {
	mu         sync.Mutex
	filePath   string
	endpoint   string
	appVersion string
	store      *TrafficStore
	loaded     bool
	cached     *remoteConfigCache
}

func NewRemoteConfigClient(baseDir, endpoint, appVersion string, store *TrafficStore) *RemoteConfigClient {
	return &RemoteConfigClient{
		filePath:   filepath.Join(baseDir, remoteConfigFileName),
		endpoint:   strings.TrimRight(strings.TrimSpace(endpoint), "/"),
		appVersion: appVersion,
		store:      store,
	}
}

func (c *RemoteConfigClient) currentIdentity() *remoteConfigIdentity {
	id, _ := c.store.Snapshot(time.Now())
	if id == nil || id.VerificationStatus == "pending" {
		return nil
	}
	return &remoteConfigIdentity{UserID: id.UserID, DeviceID: id.DeviceID}
}

func (c *RemoteConfigClient) readCachedLocked() *remoteConfigCache {
	if c.loaded {
		return c.cached
	}
	c.loaded = true
	data, err := os.ReadFile(c.filePath)
	if err != nil {
		return nil
	}
	var cache remoteConfigCache
	if err := json.Unmarshal(data, &cache); err != nil || cache.SchemaVersion != 1 || cache.Identity.UserID == "" {
		return nil
	}
	c.cached = &cache
	return c.cached
}

func (c *RemoteConfigClient) ActiveSnapshot() ActiveRemoteConfigSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := c.currentIdentity()
	cache := c.readCachedLocked()
	if id == nil {
		return ActiveRemoteConfigSnapshot{}
	}
	binding := id.UserID + ":" + id.DeviceID
	if cache == nil || cache.Identity != *id {
		return ActiveRemoteConfigSnapshot{Binding: binding, Revision: "null"}
	}
	cfg := cache.Config
	raw, _ := json.Marshal(cfg)
	var activeCfg *RemoteControlConfig
	if cfg.Enabled {
		cp := cfg
		activeCfg = &cp
	}
	return ActiveRemoteConfigSnapshot{
		Binding:              binding,
		Revision:             string(raw),
		Ready:                true,
		CanEditManagedConfig: cfg.CanEditManagedConfig,
		Config:               activeCfg,
	}
}

func (c *RemoteConfigClient) ActiveNotice(now time.Time) *UserNotice {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := c.currentIdentity()
	cache := c.readCachedLocked()
	if id == nil || cache == nil || cache.Identity != *id || cache.Notice == nil {
		return nil
	}
	n := normalizeUserNotice(cache.Notice)
	if n == nil {
		return nil
	}
	exp, err := time.Parse(time.RFC3339Nano, n.ExpiresAt)
	if err != nil || !exp.After(now) {
		return nil
	}
	return n
}

func (c *RemoteConfigClient) Sync(ctx context.Context, proxyURL string) (changed bool, cfg *RemoteControlConfig, err error) {
	id := c.currentIdentity()
	if id == nil {
		return false, nil, nil
	}
	if c.endpoint == "" {
		snap := c.ActiveSnapshot()
		return false, snap.Config, nil
	}
	seed := c.store.GetDeviceSeed()
	if seed == "" {
		return false, nil, errors.New("remote config device secret missing")
	}
	u, err := url.Parse(c.endpoint + "/api/config")
	if err != nil {
		return false, nil, err
	}
	q := u.Query()
	q.Set("userId", id.UserID)
	q.Set("deviceId", id.DeviceID)
	q.Set("appVersion", c.appVersion)
	u.RawQuery = q.Encode()

	headers := CreateDeviceAuthHeaders(http.MethodGet, u.String(), "", seed, "", time.Now())
	status, data, err := requestJSONWithFallback(ctx, http.MethodGet, u.String(), "", headers, proxyURL, 1<<20)
	if err != nil {
		return false, nil, err
	}
	if status < 200 || status >= 300 {
		return false, nil, fmt.Errorf("remote config failed: %d", status)
	}
	return c.commitResponse(data, *id)
}

func (c *RemoteConfigClient) UpdateUserConfig(ctx context.Context, subURL *string, ruleProfile *string, proxyURL string) (bool, *RemoteControlConfig, error) {
	id := c.currentIdentity()
	if id == nil {
		return false, nil, errors.New("remote config identity missing")
	}
	snap := c.ActiveSnapshot()
	if !snap.Ready {
		return false, nil, errors.New("remote config sync required")
	}
	if !snap.CanEditManagedConfig {
		return false, nil, errors.New("managed config editing forbidden")
	}
	if c.endpoint == "" {
		return false, nil, errors.New("remote config endpoint not configured")
	}
	seed := c.store.GetDeviceSeed()
	if seed == "" {
		return false, nil, errors.New("remote config device secret missing")
	}

	reqID := newUUID()
	bodyMap := map[string]any{
		"userId":    id.UserID,
		"deviceId":  id.DeviceID,
		"requestId": reqID,
	}
	if subURL != nil {
		trimmed := strings.TrimSpace(*subURL)
		if trimmed == "" {
			bodyMap["subscriptionUrl"] = nil
		} else {
			bodyMap["subscriptionUrl"] = trimmed
		}
	}
	if ruleProfile != nil {
		bodyMap["ruleProfile"] = *ruleProfile
	}
	rawBody, _ := json.Marshal(bodyMap)
	urlStr := c.endpoint + "/api/config"
	headers := CreateDeviceAuthHeaders(http.MethodPost, urlStr, string(rawBody), seed, reqID, time.Now())
	headers["content-type"] = "application/json"

	status, data, err := requestJSONWithFallback(ctx, http.MethodPost, urlStr, string(rawBody), headers, proxyURL, 1<<20)
	if err != nil {
		return false, nil, err
	}
	if status == 400 && strings.Contains(strings.ToLower(string(data)), "requestid") {
		delete(bodyMap, "requestId")
		rawBody, _ = json.Marshal(bodyMap)
		headers = CreateDeviceAuthHeaders(http.MethodPost, urlStr, string(rawBody), seed, "", time.Now())
		headers["content-type"] = "application/json"
		status, data, err = requestJSONWithFallback(ctx, http.MethodPost, urlStr, string(rawBody), headers, proxyURL, 1<<20)
		if err != nil {
			return false, nil, err
		}
	}
	if status < 200 || status >= 300 {
		return false, nil, fmt.Errorf("remote config update failed: %d", status)
	}
	return c.commitResponse(data, *id)
}

func (c *RemoteConfigClient) AcknowledgeNotice(ctx context.Context, revision int64, proxyURL string) (bool, error) {
	if revision <= 0 {
		return false, errors.New("invalid user notice revision")
	}
	id := c.currentIdentity()
	notice := c.ActiveNotice(time.Now())
	if id == nil || notice == nil || notice.Revision != revision {
		return false, nil
	}
	if c.endpoint == "" {
		return false, errors.New("remote config endpoint not configured")
	}
	seed := c.store.GetDeviceSeed()
	if seed == "" {
		return false, errors.New("remote config device secret missing")
	}
	rawBody, _ := json.Marshal(map[string]any{
		"userId":   id.UserID,
		"deviceId": id.DeviceID,
		"revision": revision,
	})
	urlStr := c.endpoint + "/api/notices/acknowledge"
	headers := CreateDeviceAuthHeaders(http.MethodPost, urlStr, string(rawBody), seed, "", time.Now())
	headers["content-type"] = "application/json"
	status, _, err := requestJSONWithFallback(ctx, http.MethodPost, urlStr, string(rawBody), headers, proxyURL, 1<<20)
	if err != nil {
		return false, err
	}
	if status < 200 || status >= 300 {
		return false, fmt.Errorf("user notice acknowledgement failed: %d", status)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if cur := c.readCachedLocked(); cur != nil && cur.Identity == *id && cur.Notice != nil && cur.Notice.Revision == revision {
		cur.Notice = nil
		_ = writeJSONAtomic(c.filePath, cur)
	}
	return true, nil
}

func (c *RemoteConfigClient) commitResponse(raw []byte, id remoteConfigIdentity) (bool, *RemoteControlConfig, error) {
	var envelope struct {
		Config  *RemoteControlConfig `json:"config"`
		Notice  *UserNotice          `json:"notice"`
		Profile *struct {
			UserID string `json:"userId"`
			Name   string `json:"name"`
		} `json:"profile"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return false, nil, errors.New("remote config response invalid")
	}
	var nextCfg RemoteControlConfig
	if envelope.Config != nil {
		nextCfg = *envelope.Config
	} else if err := json.Unmarshal(raw, &nextCfg); err != nil {
		return false, nil, errors.New("remote config response invalid")
	}
	if nextCfg.Version < 1 {
		return false, nil, errors.New("云端配置格式无效")
	}
	if err := validateSubscription(&nextCfg.SubscriptionURL); err != nil {
		return false, nil, err
	}
	if nextCfg.DirectRules == nil {
		nextCfg.DirectRules = []string{}
	}
	if nextCfg.ProxyRules == nil {
		nextCfg.ProxyRules = []string{}
	}
	if nextCfg.RuleProfile == "smart" || nextCfg.RuleProfile == "global" {
		nextCfg.RuleProfile = "ruleset"
	}
	if envelope.Profile != nil && envelope.Profile.UserID == id.UserID {
		c.store.SyncProfileName(id.UserID, id.DeviceID, envelope.Profile.Name)
	}
	notice := normalizeUserNotice(envelope.Notice)

	c.mu.Lock()
	defer c.mu.Unlock()
	prev := c.readCachedLocked()
	var prevJSON []byte
	if prev != nil && prev.Identity == id {
		prevJSON, _ = json.Marshal(prev.Config)
	}
	nextJSON, _ := json.Marshal(nextCfg)
	changed := string(prevJSON) != string(nextJSON)

	cache := &remoteConfigCache{
		SchemaVersion: 1,
		Identity:      id,
		Config:        nextCfg,
		Notice:        notice,
	}
	if err := writeJSONAtomic(c.filePath, cache); err != nil {
		return false, nil, err
	}
	c.cached = cache
	c.loaded = true
	if !nextCfg.Enabled {
		return changed, nil, nil
	}
	cp := nextCfg
	return changed, &cp, nil
}

// Strict plain-text notice validation: max 500 runes, info/warning tone only,
// zero control characters, valid RFC3339 expiry.
func normalizeUserNotice(in *UserNotice) *UserNotice {
	if in == nil || in.Revision <= 0 {
		return nil
	}
	msg := strings.TrimSpace(in.Message)
	if msg == "" || len([]rune(msg)) > maxUserNoticeRunes {
		return nil
	}
	for _, r := range msg {
		if r < 0x20 || r == 0x7f {
			return nil
		}
	}
	if in.Tone != "info" && in.Tone != "warning" {
		return nil
	}
	if _, err := time.Parse(time.RFC3339Nano, in.ExpiresAt); err != nil {
		return nil
	}
	cp := *in
	cp.Message = msg
	return &cp
}
