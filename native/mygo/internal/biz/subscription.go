package biz

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type subscriptionSource uint8

const (
	startupSubscription subscriptionSource = iota
	refreshSubscription
	currentSubscription
	preferSavedSubscription
)

// Never pass an unvalidated response to a running core, or use a stale copy
// to acknowledge a user-requested refresh. Rebinding uses local data only.
type configurationCandidate struct {
	config            []byte
	subscription      []byte
	cachePath         string
	physicalInterface string
	hasProviders      bool
	cached            bool
}

func subscriptionRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 {
		return errors.New("订阅重定向过多")
	}
	raw := req.URL.String()
	if err := validateSubscription(&raw); err != nil {
		return err
	}
	if len(via) > 0 && via[0].URL.Scheme == "https" && (req.URL.Scheme != "https" || isLoopbackURL(raw) && !isLoopbackURL(via[0].URL.String())) {
		return errors.New("订阅重定向无效")
	}
	req.Header.Del("Referer")
	return nil
}

func downloadSubscription(ctx context.Context, address string) ([]byte, error) {
	client := newDirectHTTPClient(15 * time.Second)
	client.CheckRedirect = subscriptionRedirect
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("订阅地址无效")
	}
	req.Header.Set("User-Agent", mihomoUserAgent)
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("无法连接订阅服务")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("获取订阅失败（HTTP %d）", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSubscriptionBody+1))
	if err != nil {
		return nil, errors.New("读取订阅失败")
	}
	if len(body) > maxSubscriptionBody {
		return nil, errors.New("订阅内容过大")
	}
	return body, nil
}

// Mihomo also accepts native URL lists, optionally wrapped in base64. Retain
// that format without treating arbitrary HTML or diagnostics as providers.
func isProviderList(data []byte) bool {
	raw := strings.TrimSpace(string(data))
	if !strings.Contains(raw, "://") {
		raw = strings.TrimRight(raw, "=")
		decoded, err := base64.RawStdEncoding.DecodeString(raw)
		if err != nil {
			decoded, err = base64.RawURLEncoding.DecodeString(raw)
		}
		if err != nil {
			return false
		}
		raw = string(decoded)
	}
	found := false
	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		scheme, body, ok := strings.Cut(line, "://")
		if !ok || body == "" {
			return false
		}
		switch strings.ToLower(scheme) {
		case "ss", "ssr", "vmess", "vless", "trojan", "hysteria", "hysteria2", "hy2", "tuic", "socks", "socks5", "wireguard", "anytls":
			found = true
		default:
			return false
		}
	}
	return found
}

func (m *MihomoProcess) prepareConfiguration(ctx context.Context, st AppSettings, remote *RemoteControlConfig, ports RuntimePorts, source subscriptionSource, previous []byte) (*configurationCandidate, error) {
	address := strings.TrimSpace(st.SubscriptionURL)
	if address == "" {
		return nil, errors.New("请先配置订阅地址")
	}
	if err := validateSubscription(&address); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if previous == nil {
		if err := m.verifyBinary(); err != nil {
			return nil, err
		}
	}
	work := m.workDir()
	if err := os.MkdirAll(work, 0700); err != nil {
		return nil, err
	}
	iface := ""
	var err error
	if st.TUNEnabled {
		iface, err = m.readPhysicalUplink(ctx)
		if err != nil {
			return nil, err
		}
	}
	cache := filepath.Join(work, subscriptionCacheName(address))
	build := func(data []byte, cached bool) (*configurationCandidate, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		input := MihomoConfigInput{
			SubscriptionURL: address, Secret: st.ControllerSecret, Mode: st.Mode, Strategy: st.Strategy, RuleProfile: st.RuleProfile,
			DNSEnhanced: st.DNSEnhanced, SnifferEnabled: st.SnifferEnabled, TUNEnabled: st.TUNEnabled, AllowLan: st.AllowLan,
			RemoteConfig: remote, Ports: ports, PhysicalInterface: iface,
		}
		parsed := parseSubscription(data)
		if parsed == nil {
			if !isProviderList(data) {
				return nil, errors.New("订阅内容无效")
			}
			input.ProviderFile = providerFile(data)
		}
		config, err := renderConfig(input, parsed)
		if err != nil {
			return nil, err
		}
		providers, _ := parsed["proxy-providers"].(map[string]any)
		candidate := &configurationCandidate{config: config, subscription: data, cachePath: cache, cached: cached, physicalInterface: iface, hasProviders: input.ProviderFile != "" || len(providers) > 0}
		// No process launch on a no-op refresh. A previously accepted
		// subscription can be started directly: proxy ownership is acquired
		// only after the real core has accepted this configuration.
		unchanged := bytes.Equal(previous, config)
		if !cached && (unchanged || source == startupSubscription) {
			if saved, e := regularFile(cache, maxSubscriptionBody); e == nil && bytes.Equal(saved, data) {
				candidate.cached = true
			}
		}
		if unchanged || (previous == nil && candidate.cached && (source == startupSubscription || source == currentSubscription)) {
			if input.ProviderFile != "" {
				if err := writeFileAtomic(filepath.Join(work, input.ProviderFile), data); err != nil {
					return nil, err
				}
			}
			return candidate, nil
		}
		if previous != nil {
			if err := m.verifyBinary(); err != nil {
				return nil, err
			}
		}
		if err = m.validateConfiguration(ctx, candidate, input.ProviderFile); err != nil {
			return nil, err
		}
		return candidate, nil
	}
	if source == currentSubscription || source == preferSavedSubscription {
		saved, readErr := regularFile(cache, maxSubscriptionBody)
		if readErr == nil {
			return build(saved, true)
		}
		if source == currentSubscription {
			return nil, errors.New("无法读取当前订阅，请先刷新")
		}
	}
	data, err := downloadSubscription(ctx, address)
	if err == nil {
		var candidate *configurationCandidate
		candidate, err = build(data, false)
		if err == nil {
			return candidate, nil
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if source != startupSubscription {
		return nil, err
	}
	if saved, readErr := regularFile(cache, maxSubscriptionBody); readErr == nil && !bytes.Equal(saved, data) {
		if prev, validationErr := build(saved, true); validationErr == nil {
			if m.logLine != nil {
				m.logLine("当前订阅不可用，已加载上次验证通过的订阅")
			}
			return prev, nil
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return nil, err
}

func subscriptionCacheName(address string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(address)))
	return "subscription-cache-" + hex.EncodeToString(sum[:]) + ".yaml"
}

func providerFile(data []byte) string {
	sum := sha256.Sum256(data)
	return "provider-" + hex.EncodeToString(sum[:]) + ".txt"
}

func (m *MihomoProcess) validateConfiguration(ctx context.Context, c *configurationCandidate, provider string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(m.workDir(), ".validation-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "config.yaml")
	if err = os.WriteFile(file, c.config, 0600); err != nil {
		return err
	}
	if provider != "" {
		if err = os.WriteFile(filepath.Join(dir, provider), c.subscription, 0600); err != nil {
			return err
		}
	}
	timeout, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(timeout, m.binaryPath, "-t", "-d", dir, "-f", file)
	cmd.Env = m.mihomoEnv()
	// Validation output may contain raw credentials. Never expose it to logs.
	cleanup, err := m.platform.StartChildProcess(cmd)
	if err == nil {
		err = cmd.Wait()
		cleanup()
	}
	if timeout.Err() != nil {
		return timeout.Err()
	}
	if err != nil {
		return errors.New("订阅配置校验失败")
	}
	if provider != "" {
		if err = writeFileAtomic(filepath.Join(m.workDir(), provider), c.subscription); err != nil {
			return err
		}
	}
	return nil
}

func (c *configurationCandidate) commitCache() error {
	if c.cached {
		return nil
	}
	return writeFileAtomic(c.cachePath, c.subscription)
}

// Reconfiguring while stopped validates and stages the exact bytes without acquiring
// the system proxy. A running core consumes a validated payload in place so
// the mixed port and OS proxy ownership survive an update.
func (m *MihomoProcess) reload(ctx context.Context, st AppSettings, remote *RemoteControlConfig, source subscriptionSource, commit func() error) error {
	ports := m.Ports()
	live := ports.ControllerPort != 0
	if !live {
		var err error
		ports, err = AllocateDistinctRuntimePorts()
		if err != nil {
			return err
		}
	}
	file := filepath.Join(m.workDir(), "config.yaml")
	var previous []byte
	var err error
	if live {
		previous, err = os.ReadFile(file)
		if err != nil || len(previous) == 0 {
			return errors.New("无法保留当前配置")
		}
	}
	candidate, err := m.prepareConfiguration(ctx, st, remote, ports, source, previous)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if !live {
		if commit != nil {
			return errors.New("代理内核已退出")
		}
		return candidate.commitCache()
	}
	if bytes.Equal(previous, candidate.config) {
		// Refresh external provider lists even if the outer YAML is unchanged.
		if source == refreshSubscription && candidate.hasProviders {
			m.resetNodes()
			if err = m.UpdateProviders(ctx); err != nil {
				return err
			}
		}
		if err = candidate.commitCache(); err != nil {
			return err
		}
		if commit != nil {
			if err = commit(); err != nil {
				return err
			}
		}
		m.mu.Lock()
		m.loadedSubURL = st.SubscriptionURL
		m.mu.Unlock()
		return nil
	}
	reload := func(ctx context.Context, data []byte) error {
		return m.ctrlRequest(ctx, http.MethodPut, "/configs?force=true", map[string]string{"payload": string(data)}, nil)
	}
	if err = reload(ctx, candidate.config); err == nil {
		err = writeFileAtomic(file, candidate.config)
		if err == nil {
			err = candidate.commitCache()
		}
		if err == nil && commit != nil {
			err = commit()
		}
	}
	if err != nil {
		// The controller might already have applied the payload when the
		// transport was canceled. Restore the former runtime and file.
		revert, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		return errors.Join(err, reload(revert, previous), writeFileAtomic(file, previous))
	}
	m.mu.Lock()
	m.loadedSubURL = st.SubscriptionURL
	m.loadedInterface = candidate.physicalInterface
	m.hasProviders = candidate.hasProviders
	m.mu.Unlock()
	m.resetNodes()
	m.restoreSelection(ctx, st)
	return nil
}
