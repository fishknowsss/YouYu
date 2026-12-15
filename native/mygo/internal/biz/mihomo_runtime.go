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
	"sync/atomic"
	"time"
)

const (
	mihomoUserAgent         = "Clash Verge/2.3.2"
	maxSubscriptionBody     = 8 * 1024 * 1024
	delayTestTimeoutMs      = 2000
	delayTestConcurrency    = 6
	bandwidthTestDefaultSec = 4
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
	var listeners []io.Closer
	defer func() {
		for _, l := range listeners {
			_ = l.Close()
		}
	}()
	ports := make([]int, 0, 3)
	for attempts := 0; len(ports) < 3; attempts++ {
		if attempts >= 32 {
			return RuntimePorts{}, errors.New("本地端口被占用")
		}
		l, err := net.Listen("tcp4", "127.0.0.1:0")
		if err != nil {
			return RuntimePorts{}, err
		}
		listeners = append(listeners, l)
		port := l.Addr().(*net.TCPAddr).Port
		if len(ports) != 1 {
			// Mixed and DNS listeners require the same number for TCP and UDP.
			udp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
			if err != nil {
				continue
			}
			listeners = append(listeners, udp)
		}
		ports = append(ports, port)
	}
	return RuntimePorts{MixedPort: ports[0], ControllerPort: ports[1], DNSPort: ports[2]}, nil
}

func buildTLSConfig() *tls.Config {
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	// Let Go use the native trust store unless a private CA was requested.
	if path := strings.TrimSpace(os.Getenv("SSL_CERT_FILE")); path != "" {
		if pem, err := os.ReadFile(path); err == nil {
			roots, err := x509.SystemCertPool()
			if err == nil && roots != nil && roots.AppendCertsFromPEM(pem) {
				config.RootCAs = roots
			}
		}
	}
	return config
}

func newHTTPTransport(proxy func(*http.Request) (*url.URL, error)) *http.Transport {
	return &http.Transport{
		Proxy:             proxy,
		DisableKeepAlives: true,
		TLSClientConfig:   buildTLSConfig(),
		DialContext:       (&net.Dialer{Timeout: 8 * time.Second}).DialContext,
	}
}

func newHTTPClient(timeout time.Duration, proxy func(*http.Request) (*url.URL, error)) *http.Client {
	return &http.Client{Timeout: timeout, Transport: newHTTPTransport(proxy)}
}

func newDirectHTTPClient(timeout time.Duration) *http.Client { return newHTTPClient(timeout, nil) }

func newProxiedHTTPClient(proxyURL string, timeout time.Duration) (*http.Client, error) {
	u, err := url.Parse(proxyURL)
	if err != nil {
		return nil, err
	}
	return newHTTPClient(timeout, http.ProxyURL(u)), nil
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
	lastFetchPath   string
	lastFetchedAt   time.Time
	loadedInterface string
	hasProviders    bool
	httpClient      *http.Client

	cacheMu        sync.Mutex
	generation     uint64
	cancelDownload context.CancelFunc
	catalog        *nodeCatalog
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
			Transport:     &http.Transport{DisableCompression: true, IdleConnTimeout: 30 * time.Second, MaxIdleConns: 4, MaxIdleConnsPerHost: 4},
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
	return m.cmd != nil && m.ports.ControllerPort > 0 && !m.stopping
}

func (m *MihomoProcess) Ports() RuntimePorts {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.ports
}

func (m *MihomoProcess) tunnelTarget() TunnelTarget {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cmd == nil || m.cmd.Process == nil || m.ports.MixedPort == 0 || m.stopping {
		return TunnelTarget{}
	}
	return TunnelTarget{ProcessID: uint32(m.cmd.Process.Pid), MixedPort: m.ports.MixedPort, DNSPort: m.ports.DNSPort}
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

var errRejectedConfig = errors.New("订阅配置校验失败")
var errEarlyExit = errors.New("代理内核启动后提前退出")

func (m *MihomoProcess) start(ctx context.Context, settings AppSettings, remoteCfg *RemoteControlConfig, source subscriptionSource) (RuntimePorts, error) {
	ports, err := AllocateDistinctRuntimePorts()
	if err != nil {
		return RuntimePorts{}, fmt.Errorf("分配本地端口失败: %w", err)
	}
	candidate, err := m.prepareConfiguration(ctx, settings, remoteCfg, ports, source, nil)
	if err != nil {
		return RuntimePorts{}, err
	}
	if err = m.Stop(); err != nil {
		return RuntimePorts{}, err
	}
	result, err := m.launch(ctx, settings, ports, candidate)
	// Only a definite parse refusal is eligible for fallback. Do not retry
	// a cancelled operation, an ownership conflict or a process failure.
	if !errors.Is(err, errRejectedConfig) || source != startupSubscription || candidate.cached || ctx.Err() != nil {
		return result, err
	}
	saved, e := m.prepareConfiguration(ctx, settings, remoteCfg, ports, currentSubscription, nil)
	if e != nil {
		if ctx.Err() != nil {
			return RuntimePorts{}, ctx.Err()
		}
		return RuntimePorts{}, err
	}
	result, err = m.launch(ctx, settings, ports, saved)
	if err == nil && m.logLine != nil {
		m.logLine("订阅配置无效，已加载上次验证通过的订阅")
	}
	return result, err
}

func (m *MihomoProcess) launch(ctx context.Context, settings AppSettings, ports RuntimePorts, candidate *configurationCandidate) (RuntimePorts, error) {
	if err := ctx.Err(); err != nil {
		return RuntimePorts{}, err
	}
	workDir := m.workDir()
	cmd := exec.Command(m.binaryPath, "-d", workDir, "-f", "-")
	cmd.Dir = workDir
	cmd.Env = append(m.mihomoEnv(), "YOUYU_MANAGED_STDIN=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return RuntimePorts{}, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return RuntimePorts{}, err
	}
	input, err := cmd.StdinPipe()
	if err != nil {
		return RuntimePorts{}, err
	}
	release, err := m.platform.StartChildProcess(cmd)
	if err != nil {
		_ = input.Close()
		return RuntimePorts{}, fmt.Errorf("启动代理内核失败: %w", err)
	}
	sent := make(chan error, 1)
	go func() {
		_, err := input.Write(candidate.config)
		sent <- err
		_ = input.Close()
	}()
	ready := make(chan struct{}, 1)
	var accepted atomic.Bool
	done := make(chan struct{})
	m.mu.Lock()
	m.cmd = cmd
	m.done = done
	m.stopping = false
	m.mu.Unlock()

	streamLogs := func(r io.Reader, output bool) {
		if r == nil {
			return
		}
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 8192), 256*1024)
		for sc.Scan() {
			if output && bytes.Equal(sc.Bytes(), []byte("YouYu listeners ready")) {
				if !accepted.Load() {
					select {
					case ready <- struct{}{}:
					default:
					}
				}
				continue
			}
			// Startup diagnostics for a rejected configuration may contain
			// untrusted values. Do not forward them to the UI or log.
			if !accepted.Load() {
				continue
			}
			if line := strings.TrimSpace(sc.Text()); line != "" && m.logLine != nil {
				m.logLine("[mihomo] " + line)
			}
		}
	}
	go streamLogs(stdout, true)
	go streamLogs(stderr, false)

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
		if same {
			m.resetNodes()
		}
		m.httpClient.CloseIdleConnections()
		close(done)
		if same && !expected && accepted.Load() && m.onUnexpectedExit != nil {
			reason := "mihomo exited"
			if waitErr != nil {
				reason = waitErr.Error()
			}
			m.onUnexpectedExit(reason)
		}
	}()

	if err := m.waitForController(ctx, uint32(cmd.Process.Pid), ports, settings.ControllerSecret, done, ready); err != nil {
		if errors.Is(err, errEarlyExit) && cmd.ProcessState.ExitCode() == 78 {
			return RuntimePorts{}, errRejectedConfig
		}
		return RuntimePorts{}, errors.Join(err, m.Stop())
	}
	// Managed startup reads through EOF before emitting the readiness hint.
	// Never accept a truncated but still parseable document.
	if err := <-sent; err != nil {
		return RuntimePorts{}, errors.Join(errors.New("无法完整写入代理配置"), m.Stop())
	}
	m.mu.Lock()
	running := m.cmd == cmd && !m.stopping
	// Other window requests must never learn or use the listener before
	// the ownership and authentication checks above have succeeded.
	if running {
		m.ports = ports
		m.secret = settings.ControllerSecret
		m.loadedSubURL = settings.SubscriptionURL
		m.loadedInterface = candidate.physicalInterface
		m.hasProviders = candidate.hasProviders
	}
	accepted.Store(running)
	m.mu.Unlock()
	if !running {
		return RuntimePorts{}, errEarlyExit
	}

	if err = ctx.Err(); err != nil {
		_ = m.Stop()
		return RuntimePorts{}, err
	}
	// Only admitted configurations become the rollback payload for hot reload.
	if err = writeFileAtomic(filepath.Join(workDir, "config.yaml"), candidate.config); err != nil {
		return RuntimePorts{}, errors.Join(err, m.Stop())
	}
	if err = m.acceptSubscription(candidate, nil); err != nil && m.logLine != nil {
		m.logLine("无法保存已验证的订阅")
	}
	m.restoreSelection(ctx, settings)
	return ports, nil
}

func (m *MihomoProcess) applySelection(ctx context.Context, settings AppSettings) error {
	if settings.Strategy == "manual" {
		if settings.SelectedNode != "" {
			return m.SelectNode(ctx, settings.SelectedNode)
		}
		return nil
	}
	return m.SelectStrategy(ctx, settings.Strategy)
}
func (m *MihomoProcess) restoreSelection(ctx context.Context, settings AppSettings) {
	if err := m.applySelection(ctx, settings); err != nil && ctx.Err() == nil && m.logLine != nil {
		m.logLine("原节点不可用，已使用订阅默认节点")
	}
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
	m.ports = RuntimePorts{}
	m.secret = ""
	m.mu.Unlock()

	m.platform.TerminateChildProcess(cmd, done)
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

func (m *MihomoProcess) waitForController(ctx context.Context, pid uint32, ports RuntimePorts, secret string, done, ready <-chan struct{}) error {
	port := ports.ControllerPort
	owner, canVerify := m.platform.(interface {
		ownsPorts(uint32, RuntimePorts) bool
	})
	deadline := time.Now().Add(15 * time.Second)
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	// Avoid repeated process-wide listener scans during cold startup. This
	// signal is only a hint, never a substitute for ownership and auth.
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-done:
		return errEarlyExit
	case <-ready:
	case <-timer.C:
		return errors.New("代理内核启动超时")
	}
	wait := 10 * time.Millisecond
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
			return errEarlyExit
		default:
		}
		// Never send a controller credential to a port won by another
		// process between allocation and the real bind on Windows.
		if !canVerify || owner.ownsPorts(pid, ports) {
			reqCtx, cancel := context.WithTimeout(ctx, time.Second)
			req, _ := http.NewRequestWithContext(reqCtx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/version", port), nil)
			req.Header.Set("Authorization", "Bearer "+secret)
			resp, err := m.httpClient.Do(req)
			if err == nil {
				_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
				_ = resp.Body.Close()
			}
			cancel()
			if err == nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-done:
			return errEarlyExit
		case <-time.After(wait):
			wait = min(wait*2, 200*time.Millisecond)
		}
	}
	return errors.New("内核启动超时，请检查本地端口是否被占用")
}

func (m *MihomoProcess) ctrlRequest(ctx context.Context, method, path string, body any, out any) error {
	return m.controller(ctx, m.httpClient, method, path, body, out)
}

func (m *MihomoProcess) controller(ctx context.Context, client *http.Client, method, path string, body any, out any) error {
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
	req, err := http.NewRequestWithContext(ctx, method, fmt.Sprintf("http://127.0.0.1:%d%s", port, path), reader)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+secret)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return controllerStatus(resp.StatusCode)
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil
	}
	const limit = 8 << 20
	data := controllerBuffers.Get().(*bytes.Buffer)
	_, err = data.ReadFrom(io.LimitReader(resp.Body, limit+1))
	if err == nil {
		if data.Len() > limit {
			return errors.New("内核响应过大")
		}
		err = json.Unmarshal(data.Bytes(), out)
	}
	if data.Cap() <= 512<<10 {
		data.Reset()
		controllerBuffers.Put(data)
	}
	return err
}

type controllerStatus int

func (s controllerStatus) Error() string { return fmt.Sprintf("mihomo api failed: %d", s) }

var controllerBuffers = sync.Pool{New: func() any { return new(bytes.Buffer) }}

type mihomoProxyItem struct {
	Type    string   `json:"type"`
	Now     string   `json:"now"`
	Fixed   string   `json:"fixed"`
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

// Selection only follows group membership and the active child. The offline
// core's /group API omits the full per-node histories and connection options.
func (m *MihomoProcess) readGroups(ctx context.Context) (map[string]mihomoProxyItem, error) {
	var response struct {
		Proxies []struct {
			Name string
			mihomoProxyItem
		}
	}
	if err := m.ctrlRequest(ctx, http.MethodGet, "/group", nil, &response); err != nil {
		return nil, err
	}
	groups := make(map[string]mihomoProxyItem, len(response.Proxies))
	for _, group := range response.Proxies {
		groups[group.Name] = group.mihomoProxyItem
	}
	return groups, nil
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
	var bestName string
	var bestScore int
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
		if bestName == "" || score > bestScore || score == bestScore && name < bestName {
			bestName, bestScore = name, score
		}
	}
	return bestName, proxies[bestName], bestName != ""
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

func collectSelectableNodes(proxies map[string]mihomoProxyItem, names []string, others ...[]string) []string {
	nodes := make([]string, 0, len(names))
	seen := make(map[string]bool, len(names))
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
	for _, members := range others {
		for _, name := range members {
			visit(name)
		}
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

func strategiesFromProxies(proxies map[string]mihomoProxyItem, sel mihomoProxyItem) []StrategyGroup {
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
	proxies, err := m.readGroups(ctx)
	if err != nil {
		return "", err
	}
	sel, _ := findCurrentSelector(proxies)
	return resolveCurrentNode(proxies, sel), nil
}

// Only the tracker needs the transient list of connections waiting for a
// response. Keep it out of UI snapshots and never fetch the global socket list.
type controllerStats struct {
	RuntimeStats
	Waiting  []RuntimeConnectionStats `json:"waiting"`
	Selected map[string]string        `json:"selected"`
}

func (m *MihomoProcess) readStats(ctx context.Context, sample bool) (controllerStats, error) {
	path := "/connections/summary"
	if sample {
		path += "?sample=1"
	}
	var result controllerStats
	err := m.ctrlRequest(ctx, http.MethodGet, path, nil, &result)
	return result, err
}

func (m *MihomoProcess) sampledNode(ctx context.Context, selected map[string]string) string {
	name := SelectorName
	if _, ok := selected[name]; !ok {
		name = ""
		for _, candidate := range effectiveCurrentGroups {
			if _, ok := selected[candidate]; ok {
				name = candidate
				break
			}
		}
	}
	for depth := 0; name != "" && depth <= len(selected); depth++ {
		next, group := selected[name]
		if !group {
			if name == "DIRECT" || (!builtInProxyNames[name] && !IsBlockedSelectableNodeName(name)) {
				return name
			}
			break
		}
		name = next
	}
	// Load-balanced groups can have an empty Now. Use the normal selector
	// resolver with complete membership when a sample alone is ambiguous.
	current, _ := m.GetCurrentNode(ctx)
	return current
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
	return m.ctrlRequest(ctx, http.MethodPost, "/cache/dns/flush", nil, nil)
}

func (m *MihomoProcess) UpdateProviders(ctx context.Context) error {
	var resp struct {
		Providers map[string]struct{ VehicleType string } `json:"providers"`
	}
	if err := m.ctrlRequest(ctx, http.MethodGet, "/providers/proxies", nil, &resp); err != nil {
		return err
	}
	for name, p := range resp.Providers {
		if name == "default" {
			continue
		}
		vt := p.VehicleType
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
	generation := m.generation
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
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	if m.generation != generation {
		return nil, context.Canceled
	}
	if ctx.Err() != nil {
		delete(m.testStateCache, name)
		return nil, ctx.Err()
	}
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

// The controller dials the requested outbound directly. Never change routing,
// close connections or try to restore a user's selection after a probe.
func (m *MihomoProcess) TestNodeBandwidth(ctx context.Context, name string, seconds int) NodeBandwidthResult {
	result := NodeBandwidthResult{NodeName: name}
	if !m.IsRunning() {
		result.Error = "先启动代理"
		return result
	}
	if seconds < 3 || seconds > 5 {
		seconds = bandwidthTestDefaultSec
	}
	m.cacheMu.Lock()
	if m.cancelDownload != nil {
		m.cacheMu.Unlock()
		result.Error = "已有节点在测速"
		return result
	}
	ctx, cancel := context.WithCancel(ctx)
	m.cancelDownload = cancel
	generation, provider := m.generation, m.providerCache[name]
	m.cacheMu.Unlock()
	defer cancel()

	path := "/proxies/" + url.PathEscape(name)
	if provider != "" {
		path = "/providers/proxies/" + url.PathEscape(provider) + "/" + url.PathEscape(name)
	}
	// The default 5s controller timeout would cut short a full 5s download.
	client := &http.Client{Transport: m.httpClient.Transport, CheckRedirect: m.httpClient.CheckRedirect, Timeout: time.Duration(seconds+1) * time.Second}
	var sample struct{ Bytes, DurationMs int64 }
	err := m.controller(ctx, client, http.MethodPost, fmt.Sprintf("%s/bandwidth?seconds=%d", path, seconds), nil, &sample)
	m.cacheMu.Lock()
	current := generation == m.generation
	if current {
		m.cancelDownload = nil
	}
	m.cacheMu.Unlock()
	switch {
	case !current || ctx.Err() != nil:
		result.Error = "测速已取消"
	case err != nil || sample.Bytes <= 0 || sample.DurationMs <= 0:
		result.Error = "无法测得下载速度"
	default:
		result.Bytes = sample.Bytes
		result.DurationMs = sample.DurationMs
		result.BytesPerSecond = float64(sample.Bytes) * 1000 / float64(sample.DurationMs)
		result.Mbps = math.Round(result.BytesPerSecond*8/10000) / 100
	}
	return result
}
