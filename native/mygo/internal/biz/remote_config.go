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
	"reflect"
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
	Ready                bool
	CanEditManagedConfig bool
	Config               *RemoteControlConfig
}

type RemoteConfigClient struct {
	transport  *http.Transport
	mu         sync.Mutex
	filePath   string
	endpoint   string
	appVersion string
	store      *TrafficStore
	loaded     bool
	cached     *remoteConfigCache
	updates    uint64 // mutations are serialized by Service.opMu
}

func NewRemoteConfigClient(baseDir, endpoint, appVersion string, store *TrafficStore, transport *http.Transport) *RemoteConfigClient {
	return &RemoteConfigClient{
		transport:  transport,
		filePath:   filepath.Join(baseDir, remoteConfigFileName),
		endpoint:   strings.TrimRight(strings.TrimSpace(endpoint), "/"),
		appVersion: appVersion,
		store:      store,
	}
}

func (c *RemoteConfigClient) currentIdentity() *remoteConfigIdentity {
	// Checking account ownership must not aggregate all per-node statistics.
	c.store.mu.Lock()
	defer c.store.mu.Unlock()
	id := c.store.cached.Identity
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
	cache.Notice = normalizeUserNotice(cache.Notice)
	c.cached = &cache
	return c.cached
}

func (c *RemoteConfigClient) ActiveSnapshot() ActiveRemoteConfigSnapshot {
	view, _ := c.forIdentity(c.currentIdentity())
	return view
}

// Replies always use the identity returned by the same ledger read. Cache
// entries are immutable once committed and cannot cross user boundaries.
func (c *RemoteConfigClient) forIdentity(id *remoteConfigIdentity) (ActiveRemoteConfigSnapshot, *remoteConfigCache) {
	if id == nil {
		return ActiveRemoteConfigSnapshot{}, nil
	}
	c.mu.Lock()
	cache := c.readCachedLocked()
	c.mu.Unlock()
	if cache == nil || cache.Identity != *id {
		return ActiveRemoteConfigSnapshot{Binding: id.UserID + ":" + id.DeviceID}, nil
	}
	return cache.snapshot(), cache
}

func (r *remoteConfigCache) snapshot() ActiveRemoteConfigSnapshot {
	snap := ActiveRemoteConfigSnapshot{Binding: r.Identity.UserID + ":" + r.Identity.DeviceID, Ready: true, CanEditManagedConfig: r.Config.CanEditManagedConfig}
	if r.Config.Enabled {
		cfg := r.Config
		snap.Config = &cfg
	}
	return snap
}

func (c *RemoteConfigClient) ActiveNotice(now time.Time) *UserNotice {
	_, cache := c.forIdentity(c.currentIdentity())
	return cache.notice(now)
}
func (cache *remoteConfigCache) notice(now time.Time) *UserNotice {
	if cache == nil {
		return nil
	}
	n := cache.Notice
	if n == nil {
		return nil
	}
	exp, err := time.Parse(time.RFC3339Nano, n.ExpiresAt)
	if err != nil || !exp.After(now) {
		return nil
	}
	return n
}

func (c *RemoteConfigClient) Sync(ctx context.Context, proxyURL string) (*remoteConfigCache, error) {
	id := c.currentIdentity()
	if id == nil {
		return nil, nil
	}
	data, err := c.fetchConfig(ctx, proxyURL, *id, c.store.GetDeviceSeed())
	if err != nil {
		return nil, err
	}
	return c.parseResponse(data, *id)
}

// Fetch only. Applying profile names, notices or routes requires the service
// operation lock and the same session that authorized this request.
func (c *RemoteConfigClient) fetchConfig(ctx context.Context, proxyURL string, id remoteConfigIdentity, seed string) ([]byte, error) {
	if c.endpoint == "" {
		return nil, errors.New("云服务地址不可用")
	}
	if seed == "" {
		return nil, errors.New("remote config device secret missing")
	}
	u, err := url.Parse(c.endpoint + "/api/config")
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("userId", id.UserID)
	q.Set("deviceId", id.DeviceID)
	q.Set("appVersion", c.appVersion)
	u.RawQuery = q.Encode()

	headers := CreateDeviceAuthHeaders(http.MethodGet, u.String(), "", seed, "", time.Now())
	status, data, err := requestJSONWithFallback(ctx, c.transport, http.MethodGet, u.String(), "", headers, proxyURL, 1<<20)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("remote config failed: %d", status)
	}
	return data, nil
}

func (c *RemoteConfigClient) UpdateUserConfig(ctx context.Context, subURL *string, ruleProfile *string, proxyURL string) (*remoteConfigCache, error) {
	id := c.currentIdentity()
	if id == nil {
		return nil, errors.New("remote config identity missing")
	}
	snap := c.ActiveSnapshot()
	if !snap.Ready {
		return nil, errors.New("remote config sync required")
	}
	if !snap.CanEditManagedConfig {
		return nil, errors.New("managed config editing forbidden")
	}
	if c.endpoint == "" {
		return nil, errors.New("remote config endpoint not configured")
	}
	seed := c.store.GetDeviceSeed()
	if seed == "" {
		return nil, errors.New("remote config device secret missing")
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

	status, data, err := requestJSONWithFallback(ctx, c.transport, http.MethodPost, urlStr, string(rawBody), headers, proxyURL, 1<<20)
	if err != nil {
		return nil, err
	}
	if status == 400 && strings.Contains(strings.ToLower(string(data)), "requestid") {
		delete(bodyMap, "requestId")
		rawBody, _ = json.Marshal(bodyMap)
		headers = CreateDeviceAuthHeaders(http.MethodPost, urlStr, string(rawBody), seed, "", time.Now())
		headers["content-type"] = "application/json"
		status, data, err = requestJSONWithFallback(ctx, c.transport, http.MethodPost, urlStr, string(rawBody), headers, proxyURL, 1<<20)
		if err != nil {
			return nil, err
		}
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("remote config update failed: %d", status)
	}
	return c.parseResponse(data, *id)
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
	status, _, err := requestJSONWithFallback(ctx, c.transport, http.MethodPost, urlStr, string(rawBody), headers, proxyURL, 1<<20)
	if err != nil {
		return false, err
	}
	if status < 200 || status >= 300 {
		return false, fmt.Errorf("user notice acknowledgement failed: %d", status)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if cur := c.readCachedLocked(); cur != nil && cur.Identity == *id && cur.Notice != nil && cur.Notice.Revision == revision {
		next := *cur
		next.Notice = nil
		if err := writeJSONAtomic(c.filePath, &next); err != nil {
			return false, errors.New("无法保存通知状态")
		}
		c.cached = &next
		c.updates++
	}
	return true, nil
}

func (c *RemoteConfigClient) parseResponse(raw []byte, id remoteConfigIdentity) (*remoteConfigCache, error) {
	var envelope struct {
		Config  *RemoteControlConfig `json:"config"`
		Notice  *UserNotice          `json:"notice"`
		Profile *struct {
			UserID string `json:"userId"`
			Name   string `json:"name"`
		} `json:"profile"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, errors.New("remote config response invalid")
	}
	var nextCfg RemoteControlConfig
	if envelope.Config != nil {
		nextCfg = *envelope.Config
	} else if err := json.Unmarshal(raw, &nextCfg); err != nil {
		return nil, errors.New("remote config response invalid")
	}
	if nextCfg.Version < 1 {
		return nil, errors.New("云端配置格式无效")
	}
	if err := validateSubscription(&nextCfg.SubscriptionURL); err != nil {
		return nil, err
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
		if c.store.SyncProfileName(id.UserID, id.DeviceID, envelope.Profile.Name) {
			c.updates++
		}
	}
	return &remoteConfigCache{SchemaVersion: 1, Identity: id, Config: nextCfg, Notice: normalizeUserNotice(envelope.Notice)}, nil
}

// The service holds opMu. Publish the cache only after a changed routing
// configuration has also been accepted by the running core.
func (c *RemoteConfigClient) commit(next *remoteConfigCache) error {
	id := c.currentIdentity()
	if id == nil || next.Identity != *id {
		return errors.New("云服务身份已变更")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if reflect.DeepEqual(c.readCachedLocked(), next) {
		return nil
	}
	if err := writeJSONAtomic(c.filePath, next); err != nil {
		return errors.New("无法保存云端配置")
	}
	c.cached = next
	c.updates++
	c.loaded = true
	return nil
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
