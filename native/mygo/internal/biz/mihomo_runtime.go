package biz

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	mihomoUserAgent         = "Clash Verge/2.3.2"
	maxSubscriptionBody     = 8 * 1024 * 1024
	delayTestTimeoutMs      = 2000
	delayTestConcurrency    = 6
	bandwidthTestDefaultSec = 4
	bandwidthMaxBytes       = 32 * 1024 * 1024
)

var (
	delayTargets = []string{
		"https://www.gstatic.com/generate_204",
		"https://cp.cloudflare.com/generate_204",
	}
	effectiveCurrentGroups = []string{"Final", "GLOBAL", "MESL"}
	strategyTargetSet      = map[string]bool{
		"自动选择": true, "故障转移": true, "负载均衡": true,
		"COMPATIBLE": true, "DIRECT": true, "PASS": true, "REJECT": true, "REJECT-DROP": true,
	}
	regionRegexes = map[string][]*regexp.Regexp{
		"jp": {
			regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:jp|jpn|japan|tokyo|osaka|nagoya|fukuoka)(?:$|[^a-z0-9])`),
			regexp.MustCompile(`日本|东京|東京|大阪|名古屋|福冈|福岡|🇯🇵`),
		},
		"hk": {
			regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:hk|hkg|hong[ -]?kong)(?:$|[^a-z0-9])`),
			regexp.MustCompile(`香港|🇭🇰`),
		},
		"tw": {
			regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:tw|twn|taiwan|taipei|kaohsiung)(?:$|[^a-z0-9])`),
			regexp.MustCompile(`台湾|台灣|台北|高雄|🇹🇼`),
		},
		"sg": {
			regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:sg|sgp|singapore)(?:$|[^a-z0-9])`),
			regexp.MustCompile(`新加坡|狮城|獅城|🇸🇬`),
		},
		"us": {
			regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:us|usa|united[ -]?states|america|los[ -]?angeles|san[ -]?jose|seattle)(?:$|[^a-z0-9])`),
			regexp.MustCompile(`美国|美國|洛杉矶|洛杉磯|圣何塞|聖何塞|西雅图|西雅圖|🇺🇸`),
		},
		"kr": {
			regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:kr|kor|korea|seoul)(?:$|[^a-z0-9])`),
			regexp.MustCompile(`韩国|韓國|首尔|首爾|🇰🇷`),
		},
	}
)

func ResolveNodeSelectionPolicy(cfg *RemoteControlConfig) NodeSelectionPolicy {
	region := "jp"
	fallback := "global"
	if cfg != nil {
		switch cfg.PreferredRegion {
		case "auto", "jp", "hk", "tw", "sg", "us", "kr":
			region = cfg.PreferredRegion
		}
		if cfg.RegionFallback == "strict" || cfg.RegionFallback == "global" {
			fallback = cfg.RegionFallback
		}
	}
	if region == "auto" {
		fallback = "global"
	}
	return NodeSelectionPolicy{PreferredRegion: region, RegionFallback: fallback}
}

func IsNodeInPreferredRegion(name, region string) bool {
	if region == "auto" || region == "" {
		return true
	}
	for _, re := range regionRegexes[region] {
		if re.MatchString(name) {
			return true
		}
	}
	return false
}

func AllocateDistinctRuntimePorts() (RuntimePorts, error) {
	var listeners []net.Listener
	defer func() {
		for _, l := range listeners {
			_ = l.Close()
		}
	}()
	ports := make([]int, 0, 3)
	for i := 0; i < 3; i++ {
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return RuntimePorts{}, err
		}
		listeners = append(listeners, l)
		ports = append(ports, l.Addr().(*net.TCPAddr).Port)
	}
	return RuntimePorts{MixedPort: ports[0], ControllerPort: ports[1], DNSPort: ports[2]}, nil
}

func buildTLSConfig() *tls.Config {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	for _, envName := range []string{"NODE_EXTRA_CA_CERTS", "SSL_CERT_FILE"} {
		if p := strings.TrimSpace(os.Getenv(envName)); p != "" {
			if pemData, err := os.ReadFile(p); err == nil {
				pool.AppendCertsFromPEM(pemData)
			}
		}
	}
	return &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}
}

func newDirectHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:             nil,
			DisableKeepAlives: true,
			TLSClientConfig:   buildTLSConfig(),
			DialContext: (&net.Dialer{
				Timeout:   8 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
		},
	}
}

func hasEnvProxy() bool {
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		if strings.TrimSpace(os.Getenv(k)) != "" {
			return true
		}
	}
	return false
}

func newSystemEnvHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:             http.ProxyFromEnvironment,
			DisableKeepAlives: true,
			TLSClientConfig:   buildTLSConfig(),
			DialContext: (&net.Dialer{
				Timeout:   8 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
		},
	}
}

func newProxiedHTTPClient(proxyURL string, timeout time.Duration) (*http.Client, error) {
	u, err := url.Parse(proxyURL)
	if err != nil {
		return nil, err
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:             http.ProxyURL(u),
			DisableKeepAlives: true,
			TLSClientConfig:   buildTLSConfig(),
			DialContext: (&net.Dialer{
				Timeout:   8 * time.Second,
				KeepAlive: 30 * time.Second,
			}).DialContext,
		},
	}, nil
}

func isLoopbackURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	h := u.Hostname()
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

type MihomoProcess struct {
	mu               sync.Mutex
	binaryPath       string
	expectedHash     string
	userDataDir      string
	platform         PlatformAdapter
	logLine          func(string)
	onUnexpectedExit func(string)

	cmd             *exec.Cmd
	done            chan struct{}
	stopping        bool
	ports           RuntimePorts
	secret          string
	loadedSubURL    string
	loadedInterface string
	httpClient      *http.Client

	cacheMu        sync.Mutex
	delayCache     map[string]int
	probeSuccess   map[string]int
	testStateCache map[string]string
	providerCache  map[string]string
}

func NewMihomoProcess(binaryPath, userDataDir string, platform PlatformAdapter, logLine func(string), onUnexpectedExit func(string)) *MihomoProcess {
	if platform == nil {
		platform = NewDefaultPlatformAdapter("")
	}
	return &MihomoProcess{
		binaryPath:       binaryPath,
		userDataDir:      userDataDir,
		platform:         platform,
		logLine:          logLine,
		onUnexpectedExit: onUnexpectedExit,
		httpClient: &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Timeout:       5 * time.Second,
			Transport:     &http.Transport{Proxy: nil},
		},
		delayCache:     map[string]int{},
		probeSuccess:   map[string]int{},
		testStateCache: map[string]string{},
		providerCache:  map[string]string{},
	}
}

func (m *MihomoProcess) IsRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cmd != nil && !m.stopping
}

func (m *MihomoProcess) Ports() RuntimePorts {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ports
}

func (m *MihomoProcess) LoadedSubscriptionURL() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loadedSubURL
}

func (m *MihomoProcess) LoadedInterface() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.loadedInterface
}

func (m *MihomoProcess) ReadPhysicalUplink(ctx context.Context) (string, error) {
	return m.readPhysicalUplink(ctx)
}

func (m *MihomoProcess) workDir() string {
	return filepath.Join(m.userDataDir, "mihomo")
}

func (m *MihomoProcess) fetchSubscriptionText(ctx context.Context, subURL string) string {
	subURL = strings.TrimSpace(subURL)
	if subURL == "" {
		return ""
	}
	u, err := url.Parse(subURL)
	if err != nil {
		return ""
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && isLoopbackURL(subURL)) {
		return ""
	}
	cacheDir := m.workDir()
	_ = os.MkdirAll(cacheDir, 0700)
	sum := sha256.Sum256([]byte(subURL))
	cachePath := filepath.Join(cacheDir, "subscription-cache-"+hex.EncodeToString(sum[:])+".yaml")

	client := newDirectHTTPClient(15 * time.Second)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, subURL, nil)
	if err == nil {
		req.Header.Set("User-Agent", mihomoUserAgent)
		resp, doErr := client.Do(req)
		if doErr == nil {
			defer resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxSubscriptionBody+1))
				if readErr == nil && len(body) <= maxSubscriptionBody {
					text := string(body)
					if IsUsableSubscriptionYAML(text) {
						_ = os.WriteFile(cachePath, body, 0600)
						return text
					}
				}
			}
		}
	}
	if cached, err := os.ReadFile(cachePath); err == nil {
		text := string(cached)
		if IsUsableSubscriptionYAML(text) {
			return text
		}
	}
	return ""
}

func (m *MihomoProcess) readPhysicalUplink(ctx context.Context) (string, error) {
	return m.platform.ResolvePhysicalUplink(ctx)
}

func (m *MihomoProcess) verifyBinary() error {
	if len(m.expectedHash) != 64 {
		return errors.New("缺少内核校验信息")
	}
	info, err := os.Lstat(m.binaryPath)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("未找到内置代理内核")
	}
	f, err := os.Open(m.binaryPath)
	if err != nil {
		return errors.New("无法读取内置代理内核")
	}
	defer f.Close()
	hash := sha256.New()
	if _, err = io.Copy(hash, f); err != nil || hex.EncodeToString(hash.Sum(nil)) != m.expectedHash {
		return errors.New("内核校验失败，请重新安装")
	}
	return nil
}

func (m *MihomoProcess) Start(ctx context.Context, settings AppSettings, remoteCfg *RemoteControlConfig) (RuntimePorts, error) {
	if strings.TrimSpace(settings.SubscriptionURL) == "" {
		return RuntimePorts{}, errors.New("请先配置订阅地址")
	}
	if err := m.verifyBinary(); err != nil {
		return RuntimePorts{}, err
	}
	ports, err := AllocateDistinctRuntimePorts()
	if err != nil {
		return RuntimePorts{}, fmt.Errorf("分配本地端口失败: %w", err)
	}
	var physIface string
	if settings.TUNEnabled {
		physIface, err = m.readPhysicalUplink(ctx)
		if err != nil {
			return RuntimePorts{}, err
		}
	}
	subText := m.fetchSubscriptionText(ctx, settings.SubscriptionURL)
	ruleProfile := settings.RuleProfile
	if remoteCfg != nil && (remoteCfg.RuleProfile == "ruleset" || remoteCfg.RuleProfile == "subscription") {
		ruleProfile = remoteCfg.RuleProfile
	}
	cfgYAML, err := BuildMihomoConfig(MihomoConfigInput{
		SubscriptionURL:        settings.SubscriptionURL,
		Secret:                 settings.ControllerSecret,
		Mode:                   settings.Mode,
		Strategy:               settings.Strategy,
		RuleProfile:            ruleProfile,
		DNSEnhanced:            settings.DNSEnhanced,
		SnifferEnabled:         settings.SnifferEnabled,
		TUNEnabled:             settings.TUNEnabled,
		AllowLan:               settings.AllowLan,
		SubscriptionConfigText: subText,
		RemoteConfig:           remoteCfg,
		Ports:                  ports,
		PhysicalInterface:      physIface,
	})
	if err != nil {
		return RuntimePorts{}, err
	}

	workDir := m.workDir()
	if err := os.MkdirAll(workDir, 0700); err != nil {
		return RuntimePorts{}, err
	}
	valDir, err := os.MkdirTemp(workDir, ".validation-")
	if err != nil {
		return RuntimePorts{}, err
	}
	defer os.RemoveAll(valDir)
	candidate := filepath.Join(valDir, "config.yaml")
	if err := os.WriteFile(candidate, []byte(cfgYAML), 0600); err != nil {
		return RuntimePorts{}, err
	}
	valCtx, valCancel := context.WithTimeout(ctx, 15*time.Second)
	valCmd := exec.CommandContext(valCtx, m.binaryPath, "-t", "-d", valDir, "-f", candidate)
	valCmd.Env = m.mihomoEnv()
	var valOut bytes.Buffer
	valCmd.Stdout, valCmd.Stderr = &valOut, &valOut
	cleanup, valErr := m.platform.StartChildProcess(valCmd)
	if valErr == nil {
		valErr = valCmd.Wait()
		cleanup()
	}
	valCancel()
	if valErr != nil {
		if m.logLine != nil && valOut.Len() > 0 {
			m.logLine("[mihomo] 配置校验失败: " + strings.TrimSpace(valOut.String()))
		}
		return RuntimePorts{}, errors.New("订阅配置校验失败")
	}

	configPath := filepath.Join(workDir, "config.yaml")
	tmpCfg := filepath.Join(workDir, ".config.tmp.yaml")
	if err := os.WriteFile(tmpCfg, []byte(cfgYAML), 0600); err != nil {
		return RuntimePorts{}, err
	}
	if err := os.Rename(tmpCfg, configPath); err != nil {
		_ = os.Remove(tmpCfg)
		return RuntimePorts{}, err
	}

	if err := m.Stop(); err != nil {
		return RuntimePorts{}, err
	}

	cmd := exec.Command(m.binaryPath, "-d", workDir, "-f", configPath)
	cmd.Dir = workDir
	cmd.Env = m.mihomoEnv()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return RuntimePorts{}, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return RuntimePorts{}, err
	}
	release, err := m.platform.StartChildProcess(cmd)
	if err != nil {
		return RuntimePorts{}, fmt.Errorf("启动代理内核失败: %w", err)
	}
	done := make(chan struct{})
	m.mu.Lock()
	m.cmd = cmd
	m.done = done
	m.stopping = false
	m.ports = ports
	m.secret = settings.ControllerSecret
	m.loadedSubURL = settings.SubscriptionURL
	m.loadedInterface = physIface
	m.mu.Unlock()

	streamLogs := func(r io.Reader) {
		if r == nil {
			return
		}
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 8192), 256*1024)
		for sc.Scan() {
			if line := strings.TrimSpace(sc.Text()); line != "" && m.logLine != nil {
				m.logLine("[mihomo] " + line)
			}
		}
	}
	go streamLogs(stdout)
	go streamLogs(stderr)

	go func() {
		waitErr := cmd.Wait()
		release()
		m.mu.Lock()
		expected := m.stopping
		same := m.cmd == cmd
		if same {
			m.cmd = nil
			m.ports = RuntimePorts{}
			m.secret = ""
			m.loadedInterface = ""
			m.loadedSubURL = ""
		}
		m.mu.Unlock()
		close(done)
		if same && !expected && m.onUnexpectedExit != nil {
			reason := "mihomo exited"
			if waitErr != nil {
				reason = waitErr.Error()
			}
			m.onUnexpectedExit(reason)
		}
	}()

	if err := m.waitForController(ctx, ports.ControllerPort, settings.ControllerSecret, done); err != nil {
		_ = m.Stop()
		return RuntimePorts{}, err
	}

	// Apply saved strategy / selected node best-effort after startup.
	if settings.Strategy == "manual" && settings.SelectedNode != "" {
		_ = m.SelectNode(ctx, settings.SelectedNode)
	} else if settings.Strategy != "" && settings.Strategy != "manual" {
		_ = m.SelectStrategy(ctx, settings.Strategy)
	}
	return ports, nil
}

func (m *MihomoProcess) mihomoEnv() []string {
	return m.platform.MihomoEnv()
}

func (m *MihomoProcess) Stop() error {
	m.mu.Lock()
	cmd := m.cmd
	done := m.done
	if cmd == nil {
		m.mu.Unlock()
		return nil
	}
	m.stopping = true
	m.mu.Unlock()

	m.platform.TerminateChildProcess(cmd, done)
	m.httpClient.CloseIdleConnections()
	select {
	case <-done:
	default:
		return errors.New("代理内核尚未退出，请重试")
	}
	m.mu.Lock()
	if m.cmd == cmd {
		m.cmd = nil
	}
	m.loadedSubURL = ""
	m.loadedInterface = ""
	m.mu.Unlock()
	return nil
}

func (m *MihomoProcess) waitForController(ctx context.Context, port int, secret string, done <-chan struct{}) error {
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
			return errors.New("代理内核启动后提前退出")
		default:
		}
		reqCtx, cancel := context.WithTimeout(ctx, time.Second)
		req, _ := http.NewRequestWithContext(reqCtx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/version", port), nil)
		req.Header.Set("Authorization", "Bearer "+secret)
		resp, err := m.httpClient.Do(req)
		cancel()
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
			return errors.New("代理内核启动后提前退出")
		case <-time.After(150 * time.Millisecond):
		}
	}
	return fmt.Errorf("mihomo controller not ready on 127.0.0.1:%d", port)
}

func (m *MihomoProcess) ctrlRequest(ctx context.Context, method, path string, body any, out any) error {
	m.mu.Lock()
	port, secret := m.ports.ControllerPort, m.secret
	m.mu.Unlock()
	if port <= 0 {
		return errors.New("代理内核未运行")
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	reqCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, method, fmt.Sprintf("http://127.0.0.1:%d%s", port, path), reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := m.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("mihomo api failed: %d", resp.StatusCode)
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8*1024*1024))
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

type mihomoProxyItem struct {
	Type    string   `json:"type"`
	Now     string   `json:"now"`
	All     []string `json:"all"`
	History []struct {
		Delay int `json:"delay"`
	} `json:"history"`
}

func (m *MihomoProcess) readProxies(ctx context.Context) (map[string]mihomoProxyItem, error) {
	var resp struct {
		Proxies map[string]mihomoProxyItem `json:"proxies"`
	}
	if err := m.ctrlRequest(ctx, http.MethodGet, "/proxies", nil, &resp); err != nil {
		return nil, err
	}
	if resp.Proxies == nil {
		resp.Proxies = map[string]mihomoProxyItem{}
	}
	return resp.Proxies, nil
}

type providerNodeEntry struct {
	provider string
	name     string
	item     mihomoProxyItem
}

func (m *MihomoProcess) readProviderNodes(ctx context.Context) []providerNodeEntry {
	var resp struct {
		Providers map[string]struct {
			Proxies []struct {
				Name    string   `json:"name"`
				Type    string   `json:"type"`
				Now     string   `json:"now"`
				All     []string `json:"all"`
				History []struct {
					Delay int `json:"delay"`
				} `json:"history"`
			} `json:"proxies"`
		} `json:"providers"`
	}
	if err := m.ctrlRequest(ctx, http.MethodGet, "/providers/proxies", nil, &resp); err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []providerNodeEntry
	for _, provName := range slices.Sorted(maps.Keys(resp.Providers)) {
		prov := resp.Providers[provName]
		if provName == "default" {
			continue
		}
		for _, p := range prov.Proxies {
			if p.Name == "" || seen[p.Name] || builtInProxyNames[p.Name] || strategyTargetSet[p.Name] || IsBlockedSelectableNodeName(p.Name) {
				continue
			}
			seen[p.Name] = true
			out = append(out, providerNodeEntry{
				provider: provName,
				name:     p.Name,
				item:     mihomoProxyItem{Type: p.Type, Now: p.Now, All: p.All, History: p.History},
			})
		}
	}
	return out
}

func findSelector(proxies map[string]mihomoProxyItem) (string, mihomoProxyItem, bool) {
	if item, ok := proxies[SelectorName]; ok && len(item.All) > 0 {
		return SelectorName, item, true
	}
	type cand struct {
		name  string
		item  mihomoProxyItem
		score int
	}
	var cands []cand
	for name, item := range proxies {
		if len(item.All) == 0 || builtInProxyNames[name] {
			continue
		}
		nodes := collectSelectableNodes(proxies, item.All)
		if len(nodes) == 0 {
			continue
		}
		score := len(nodes)
		lt := strings.ToLower(item.Type)
		if lt == "selector" || lt == "select" {
			score += 10000
		}
		ln := strings.ToLower(name)
		if strings.Contains(name, "节点") || strings.Contains(name, "选择") || strings.Contains(name, "代理") ||
			strings.Contains(ln, "proxy") || strings.Contains(ln, "global") || strings.Contains(ln, "final") || strings.Contains(ln, "select") {
			score += 5000
		}
		if strategyTargetSet[name] {
			score -= 2000
		}
		if lt == "urltest" || lt == "url-test" || lt == "fallback" || lt == "load-balance" || lt == "loadbalance" {
			score -= 2000
		}
		cands = append(cands, cand{name, item, score})
	}
	if len(cands) == 0 {
		return "", mihomoProxyItem{}, false
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].score > cands[j].score })
	return cands[0].name, cands[0].item, true
}

func findCurrentSelector(proxies map[string]mihomoProxyItem) (mihomoProxyItem, bool) {
	if item, ok := proxies[SelectorName]; ok && len(item.All) > 0 {
		return item, true
	}
	for _, n := range effectiveCurrentGroups {
		if item, ok := proxies[n]; ok && len(item.All) > 0 {
			return item, true
		}
	}
	_, item, ok := findSelector(proxies)
	return item, ok
}

func collectSelectableNodes(proxies map[string]mihomoProxyItem, names []string) []string {
	var nodes []string
	seen := map[string]bool{}
	var visit func(string)
	visit = func(name string) {
		if seen[name] || builtInProxyNames[name] {
			return
		}
		seen[name] = true
		if item, ok := proxies[name]; ok && len(item.All) > 0 {
			for _, child := range item.All {
				visit(child)
			}
			return
		}
		if !strategyTargetSet[name] && !IsBlockedSelectableNodeName(name) {
			nodes = append(nodes, name)
		}
	}
	for _, n := range names {
		visit(n)
	}
	return nodes
}

func resolveProxyNode(proxies map[string]mihomoProxyItem, name string, visited map[string]bool) string {
	if name == "DIRECT" {
		return name
	}
	item, ok := proxies[name]
	if !ok || len(item.All) == 0 {
		if builtInProxyNames[name] || IsBlockedSelectableNodeName(name) {
			return ""
		}
		return name
	}
	if visited[name] {
		return ""
	}
	visited[name] = true
	if item.Now != "" && item.Now != name {
		if r := resolveProxyNode(proxies, item.Now, visited); r != "" {
			return r
		}
	}
	if selectable := collectSelectableNodes(proxies, item.All); len(selectable) > 0 {
		return selectable[0]
	}
	return ""
}

func resolveCurrentNode(proxies map[string]mihomoProxyItem, sel mihomoProxyItem) string {
	cur := sel.Now
	if cur == "" {
		cur = StrategyTargets["auto"]
	}
	if r := resolveProxyNode(proxies, cur, map[string]bool{}); r != "" {
		return r
	}
	if selectable := collectSelectableNodes(proxies, sel.All); len(selectable) > 0 {
		return selectable[0]
	}
	return cur
}

func latestDelayFromItem(item mihomoProxyItem) *int {
	for i := len(item.History) - 1; i >= 0; i-- {
		d := item.History[i].Delay
		if d > 0 && d < delayTestTimeoutMs {
			v := d
			return &v
		}
	}
	return nil
}

func (m *MihomoProcess) ListNodes(ctx context.Context) ([]ProxyNode, error) {
	proxies, err := m.readProxies(ctx)
	if err != nil {
		return nil, err
	}
	return m.nodesFromProxies(ctx, proxies), nil
}

func (m *MihomoProcess) nodesFromProxies(ctx context.Context, proxies map[string]mihomoProxyItem) []ProxyNode {
	provNodes := m.readProviderNodes(ctx)
	provMap := map[string]mihomoProxyItem{}
	m.cacheMu.Lock()
	m.providerCache = map[string]string{}
	for _, pn := range provNodes {
		m.providerCache[pn.name] = pn.provider
		provMap[pn.name] = pn.item
	}
	m.cacheMu.Unlock()

	_, sel, _ := findSelector(proxies)
	curSel, _ := findCurrentSelector(proxies)
	currentNode := resolveCurrentNode(proxies, curSel)

	seen := map[string]bool{}
	var names []string
	addName := func(n string) {
		if seen[n] || builtInProxyNames[n] || strategyTargetSet[n] || IsBlockedSelectableNodeName(n) {
			return
		}
		if item, ok := proxies[n]; ok && len(item.All) > 0 {
			return
		}
		seen[n] = true
		names = append(names, n)
	}
	for _, n := range collectSelectableNodes(proxies, sel.All) {
		addName(n)
	}
	for _, key := range slices.Sorted(maps.Keys(proxies)) {
		item := proxies[key]
		if len(item.All) > 0 {
			for _, n := range collectSelectableNodes(proxies, item.All) {
				addName(n)
			}
		}
	}
	for _, pn := range provNodes {
		addName(pn.name)
	}

	out := make([]ProxyNode, 0, len(names))
	m.cacheMu.Lock()
	for _, name := range names {
		var d *int
		if cached, ok := m.delayCache[name]; ok {
			v := cached
			d = &v
		} else if item, ok := proxies[name]; ok {
			d = latestDelayFromItem(item)
		} else if item, ok := provMap[name]; ok {
			d = latestDelayFromItem(item)
		}
		out = append(out, ProxyNode{
			Name:      name,
			Delay:     d,
			Active:    name == currentNode,
			TestState: m.testStateCache[name],
		})
	}
	m.cacheMu.Unlock()
	return out
}

func strategiesFromProxies(proxies map[string]mihomoProxyItem) []StrategyGroup {
	_, sel, _ := findSelector(proxies)
	selected := sel.Now
	if selected == "" {
		selected = StrategyTargets["auto"]
	}
	out := make([]StrategyGroup, 0, len(StrategyOrder))
	for _, key := range StrategyOrder {
		tgt := StrategyTargets[key]
		item := proxies[tgt]
		out = append(out, StrategyGroup{
			Key:    key,
			Label:  StrategyLabels[key],
			Target: tgt,
			Active: selected == tgt,
			Now:    item.Now,
			Delay:  latestDelayFromItem(item),
		})
	}
	return out
}

func DefaultStrategies(active string) []StrategyGroup {
	out := make([]StrategyGroup, 0, len(StrategyOrder))
	for _, key := range StrategyOrder {
		out = append(out, StrategyGroup{
			Key:    key,
			Label:  StrategyLabels[key],
			Target: StrategyTargets[key],
			Active: active == key,
		})
	}
	return out
}

func (m *MihomoProcess) GetCurrentNode(ctx context.Context) (string, error) {
	proxies, err := m.readProxies(ctx)
	if err != nil {
		return "", err
	}
	sel, _ := findCurrentSelector(proxies)
	return resolveCurrentNode(proxies, sel), nil
}

func (m *MihomoProcess) GetRuntimeStats(ctx context.Context, includeConnections bool) (RuntimeStats, error) {
	var resp struct {
		UploadTotal   int64                    `json:"uploadTotal"`
		DownloadTotal int64                    `json:"downloadTotal"`
		Connections   []RuntimeConnectionStats `json:"connections"`
	}
	if err := m.ctrlRequest(ctx, http.MethodGet, "/connections", nil, &resp); err != nil {
		return RuntimeStats{}, err
	}
	stats := RuntimeStats{
		ActiveConnections: len(resp.Connections),
		UploadTotal:       resp.UploadTotal,
		DownloadTotal:     resp.DownloadTotal,
	}
	if includeConnections {
		if resp.Connections == nil {
			stats.Connections = []RuntimeConnectionStats{}
		} else {
			stats.Connections = resp.Connections
		}
	}
	return stats, nil
}

type selectionStep struct {
	group    string
	name     string
	required bool
}

func resolveSelectionStepsForGroup(proxies map[string]mihomoProxyItem, group, target string) []selectionStep {
	top := proxies[group].All
	for _, n := range top {
		if n == target {
			return []selectionStep{{group: group, name: target, required: true}}
		}
	}
	var findPath func(names []string, visited map[string]bool) []string
	findPath = func(names []string, visited map[string]bool) []string {
		for _, n := range names {
			item, ok := proxies[n]
			if !ok || len(item.All) == 0 || builtInProxyNames[n] || visited[n] {
				continue
			}
			for _, child := range item.All {
				if child == target {
					return []string{n}
				}
			}
			visited[n] = true
			if sub := findPath(item.All, visited); sub != nil {
				delete(visited, n)
				return append([]string{n}, sub...)
			}
			delete(visited, n)
		}
		return nil
	}
	path := findPath(top, map[string]bool{group: true})
	if len(path) == 0 {
		return nil
	}
	steps := []selectionStep{{group: path[len(path)-1], name: target, required: true}}
	for i := len(path) - 2; i >= 0; i-- {
		steps = append(steps, selectionStep{group: path[i], name: path[i+1], required: true})
	}
	steps = append(steps, selectionStep{group: group, name: path[0], required: true})
	return steps
}

func (m *MihomoProcess) SelectNode(ctx context.Context, name string) error {
	if IsBlockedSelectableNodeName(name) {
		return errors.New("mihomo node missing")
	}
	proxies, err := m.readProxies(ctx)
	if err != nil {
		return err
	}
	selName, _, ok := findSelector(proxies)
	if !ok {
		return errors.New("mihomo selector missing")
	}
	primary := resolveSelectionStepsForGroup(proxies, selName, name)
	if len(primary) == 0 {
		return errors.New("mihomo node missing")
	}
	stepMap := map[string]selectionStep{}
	var order []string
	for _, s := range primary {
		stepMap[s.group] = s
		order = append(order, s.group)
	}
	for grp, item := range proxies {
		if len(item.All) == 0 || builtInProxyNames[grp] {
			continue
		}
		for _, s := range resolveSelectionStepsForGroup(proxies, grp, name) {
			if existing, exists := stepMap[s.group]; exists && existing.required {
				continue
			}
			req := s.group == SelectorName || s.group == "Final" || s.group == "GLOBAL" || s.group == "MESL"
			s.required = req
			if _, exists := stepMap[s.group]; !exists {
				order = append(order, s.group)
			}
			stepMap[s.group] = s
		}
	}
	for _, grp := range order {
		s := stepMap[grp]
		err := m.ctrlRequest(ctx, http.MethodPut, "/proxies/"+url.PathEscape(s.group), map[string]string{"name": s.name}, nil)
		if err != nil && s.required {
			return err
		}
	}
	deadline := time.Now().Add(6 * time.Second)
	var last string
	for time.Now().Before(deadline) {
		p, err := m.readProxies(ctx)
		if err == nil {
			sel, _ := findCurrentSelector(p)
			last = resolveCurrentNode(p, sel)
			if last == name {
				return nil
			}
		}
		time.Sleep(150 * time.Millisecond)
	}
	return fmt.Errorf("mihomo node selection not applied: expected %s, got %s", name, last)
}

func (m *MihomoProcess) SelectStrategy(ctx context.Context, strategy string) error {
	target, ok := StrategyTargets[strategy]
	if !ok {
		return errors.New("无效的节点策略")
	}
	proxies, err := m.readProxies(ctx)
	if err != nil {
		return err
	}
	selName, _, ok := findSelector(proxies)
	if !ok {
		return errors.New("mihomo selector missing")
	}
	steps := resolveSelectionStepsForGroup(proxies, selName, target)
	if len(steps) == 0 {
		// Subscription might not define named strategy group; direct select best-effort.
		return nil
	}
	for _, s := range steps {
		if err := m.ctrlRequest(ctx, http.MethodPut, "/proxies/"+url.PathEscape(s.group), map[string]string{"name": s.name}, nil); err != nil {
			return err
		}
	}
	return nil
}

func (m *MihomoProcess) SetMode(ctx context.Context, mode string) error {
	if mode != "rule" && mode != "global" && mode != "direct" {
		return errors.New("无效的代理模式")
	}
	return m.ctrlRequest(ctx, http.MethodPatch, "/configs", map[string]string{"mode": mode}, nil)
}

func (m *MihomoProcess) CloseConnection(ctx context.Context, id string) error {
	return m.ctrlRequest(ctx, http.MethodDelete, "/connections/"+url.PathEscape(id), nil, nil)
}

func (m *MihomoProcess) CloseConnections(ctx context.Context) error {
	return m.ctrlRequest(ctx, http.MethodDelete, "/connections", nil, nil)
}

func (m *MihomoProcess) FlushDNSCache(ctx context.Context) error {
	return m.ctrlRequest(ctx, http.MethodPost, "/cache/fakeip/flush", nil, nil)
}

func (m *MihomoProcess) UpdateProviders(ctx context.Context) error {
	var resp struct {
		Providers map[string]map[string]any `json:"providers"`
	}
	if err := m.ctrlRequest(ctx, http.MethodGet, "/providers/proxies", nil, &resp); err != nil {
		return err
	}
	for name, p := range resp.Providers {
		if name == "default" {
			continue
		}
		vt, _ := p["vehicleType"].(string)
		if vt != "" && !strings.EqualFold(vt, "HTTP") {
			continue
		}
		if err := m.ctrlRequest(ctx, http.MethodPut, "/providers/proxies/"+url.PathEscape(name), nil, nil); err != nil {
			return err
		}
	}
	return nil
}

func (m *MihomoProcess) TestNodeDelay(ctx context.Context, name string, timeoutMs int) (*int, error) {
	if timeoutMs <= 0 {
		timeoutMs = delayTestTimeoutMs
	}
	m.cacheMu.Lock()
	m.testStateCache[name] = "testing"
	provider := m.providerCache[name]
	m.cacheMu.Unlock()

	var delays []int
	var wg sync.WaitGroup
	var mu sync.Mutex
	for _, targetURL := range delayTargets {
		wg.Add(1)
		go func(u string) {
			defer wg.Done()
			var res struct {
				Delay int `json:"delay"`
			}
			path := fmt.Sprintf("/proxies/%s/delay?timeout=%d&url=%s", url.PathEscape(name), timeoutMs, url.QueryEscape(u))
			err := m.ctrlRequest(ctx, http.MethodGet, path, nil, &res)
			if (err != nil || res.Delay <= 0 || res.Delay >= timeoutMs) && provider != "" {
				pPath := fmt.Sprintf("/providers/proxies/%s/%s/healthcheck?timeout=%d&url=%s",
					url.PathEscape(provider), url.PathEscape(name), timeoutMs, url.QueryEscape(u))
				err = m.ctrlRequest(ctx, http.MethodGet, pPath, nil, &res)
			}
			if err == nil && res.Delay > 0 && res.Delay < timeoutMs {
				mu.Lock()
				delays = append(delays, res.Delay)
				mu.Unlock()
			}
		}(targetURL)
	}
	wg.Wait()
	if ctx.Err() != nil {
		m.cacheMu.Lock()
		delete(m.testStateCache, name)
		m.cacheMu.Unlock()
		return nil, ctx.Err()
	}

	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	m.probeSuccess[name] = len(delays)
	if len(delays) == 0 {
		delete(m.delayCache, name)
		m.testStateCache[name] = "failed"
		return nil, nil
	}
	sum := 0
	for _, d := range delays {
		sum += d
	}
	avg := int(math.Round(float64(sum) / float64(len(delays))))
	m.delayCache[name] = avg
	m.testStateCache[name] = "tested"
	return &avg, nil
}

func (m *MihomoProcess) TestAllNodes(ctx context.Context, nodes []ProxyNode, onTested func(ProxyNode)) error {
	if len(nodes) == 0 {
		var err error
		nodes, err = m.ListNodes(ctx)
		if err != nil {
			return err
		}
	}
	sem := make(chan struct{}, delayTestConcurrency)
	var wg sync.WaitGroup
	for _, node := range nodes {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(n ProxyNode) {
			defer wg.Done()
			defer func() { <-sem }()
			delay, err := m.TestNodeDelay(ctx, n.Name, delayTestTimeoutMs)
			if err != nil {
				return
			}
			n.Delay = delay
			if delay != nil {
				n.TestState = "tested"
			} else {
				n.TestState = "failed"
			}
			if onTested != nil {
				onTested(n)
			}
		}(node)
	}
	wg.Wait()
	return ctx.Err()
}

func (m *MihomoProcess) SelectBestUsableNode(ctx context.Context, policy NodeSelectionPolicy) (string, error) {
	nodes, err := m.ListNodes(ctx)
	if err != nil {
		return "", err
	}
	var preferred, remaining []ProxyNode
	for _, n := range nodes {
		if IsNodeInPreferredRegion(n.Name, policy.PreferredRegion) {
			preferred = append(preferred, n)
		} else {
			remaining = append(remaining, n)
		}
	}
	if len(preferred) == 0 {
		preferred = nodes
		remaining = nil
	}
	if err := m.TestAllNodes(ctx, preferred, nil); err != nil {
		return "", err
	}
	if best := m.pickBest(preferred); best != "" {
		if err := m.SelectNode(ctx, best); err == nil {
			return best, nil
		}
	}
	if policy.RegionFallback == "global" && len(remaining) > 0 {
		if err := m.TestAllNodes(ctx, remaining, nil); err != nil {
			return "", err
		}
		if best := m.pickBest(remaining); best != "" {
			if err := m.SelectNode(ctx, best); err == nil {
				return best, nil
			}
		}
	}
	return "", errors.New("暂时没有可用节点")
}

func (m *MihomoProcess) pickBest(nodes []ProxyNode) string {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	type ranked struct {
		name    string
		success int
		delay   int
	}
	var list []ranked
	for _, n := range nodes {
		d, ok := m.delayCache[n.Name]
		if !ok || d <= 0 {
			continue
		}
		list = append(list, ranked{name: n.Name, success: m.probeSuccess[n.Name], delay: d})
	}
	if len(list) == 0 {
		return ""
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].success != list[j].success {
			return list[i].success > list[j].success
		}
		return list[i].delay < list[j].delay
	})
	return list[0].name
}

// TestNodeBandwidth runs an opt-in, time-bounded (3-5s) single-thread download
// probe through the active proxy to distinguish genuinely fast nodes from
// low-ping but heavily rate-limited nodes.
func (m *MihomoProcess) TestNodeBandwidth(ctx context.Context, nodeName string, durationSec int) NodeBandwidthResult {
	if durationSec < 3 || durationSec > 5 {
		durationSec = bandwidthTestDefaultSec
	}
	res := NodeBandwidthResult{NodeName: nodeName}
	ports := m.Ports()
	if !m.IsRunning() || ports.MixedPort <= 0 {
		res.Error = "先启动代理"
		return res
	}
	if nodeName != "" {
		prevNode, _ := m.GetCurrentNode(ctx)
		if prevNode != "" && prevNode != nodeName {
			defer func() {
				restoreCtx, restoreCancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer restoreCancel()
				if cur, err := m.GetCurrentNode(restoreCtx); err == nil && cur == nodeName {
					_ = m.SelectNode(restoreCtx, prevNode)
				}
			}()
		}
		if err := m.SelectNode(ctx, nodeName); err != nil {
			res.Error = err.Error()
			return res
		}
	}
	probeCtx, cancel := context.WithTimeout(ctx, time.Duration(durationSec)*time.Second)
	defer cancel()
	client, err := newProxiedHTTPClient(fmt.Sprintf("http://127.0.0.1:%d", ports.MixedPort), time.Duration(durationSec+2)*time.Second)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	req, _ := http.NewRequestWithContext(probeCtx, http.MethodGet, "https://speed.cloudflare.com/__down?bytes=10000000", nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 YouYu Bandwidth Check")
	started := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	defer resp.Body.Close()
	buf := make([]byte, 32*1024)
	var total int64
	for total < bandwidthMaxBytes {
		n, rErr := resp.Body.Read(buf)
		total += int64(n)
		if rErr != nil {
			break
		}
	}
	elapsed := time.Since(started)
	if elapsed < time.Millisecond {
		elapsed = time.Millisecond
	}
	res.Bytes = total
	res.DurationMs = elapsed.Milliseconds()
	res.BytesPerSecond = float64(total) / elapsed.Seconds()
	res.Mbps = math.Round((res.BytesPerSecond*8/1_000_000)*100) / 100
	return res
}
