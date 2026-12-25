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
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	mihomoUserAgent      = "Clash Verge/2.3.2"
	maxSubscriptionBody  = 8 * 1024 * 1024
	delayTestTimeoutMs   = 2000
	delayTestConcurrency = 6
)

var (
	delayTargets           = []string{secureHealthCheckURL, secureCloudflareHealthCheckURL}
	effectiveCurrentGroups = []string{"Final", "GLOBAL"}
	strategyTargetSet      = map[string]bool{
		"自动节点": true, legacyAutoTarget: true, "故障转移": true, "负载均衡": true,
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

const (
	preferredPortMin = 10240
	preferredPortMax = 32000
)

func isAvoidedAutoPort(port int) bool {
	switch port {
	case 10808, 10809, 10810, 11434, 15672, 20170, 20171, 20172, 27017:
		return true
	default:
		return false
	}
}

func isPreferredAutoPort(port int) bool {
	return port >= preferredPortMin && port <= preferredPortMax && !isAvoidedAutoPort(port)
}

func randomPreferredPort(exclude []int) int {
	span := preferredPortMax - preferredPortMin + 1
	for range 32 {
		p := preferredPortMin + rand.IntN(span)
		if !isAvoidedAutoPort(p) && !slices.Contains(exclude, p) {
			return p
		}
	}
	return preferredPortMin + rand.IntN(span)
}

func AllocateDistinctRuntimePorts() (RuntimePorts, error) {
	return allocateRuntimePorts(runtime.GOOS == "windows", listenRuntimePort, listenRuntimePort)
}

func listenRuntimePortOn(ip net.IP, network string, port int) (io.Closer, int, error) {
	if strings.HasPrefix(network, "udp") {
		conn, err := net.ListenUDP(network, &net.UDPAddr{IP: ip, Port: port})
		if err != nil {
			return nil, 0, err
		}
		return conn, conn.LocalAddr().(*net.UDPAddr).Port, nil
	}
	l, err := net.ListenTCP(network, &net.TCPAddr{IP: ip, Port: port})
	if err != nil {
		return nil, 0, err
	}
	return l, l.Addr().(*net.TCPAddr).Port, nil
}

func listenRuntimePort(network string, port int) (io.Closer, int, error) {
	return listenRuntimePortOn(net.IPv4(127, 0, 0, 1), network, port)
}

func probePortPair(ip net.IP, tcpNet, udpNet string, port int, allowUnsupported bool) error {
	tcpL, _, err := listenRuntimePortOn(ip, tcpNet, port)
	if err != nil {
		if allowUnsupported && isAddrFamilyUnsupported(err) {
			return nil
		}
		return err
	}
	_ = tcpL.Close()
	udpL, _, err := listenRuntimePortOn(ip, udpNet, port)
	if err != nil {
		if allowUnsupported && isAddrFamilyUnsupported(err) {
			return nil
		}
		return err
	}
	_ = udpL.Close()
	return nil
}

func checkMixedPortAvailable(port int, allowLan bool) error {
	if port == 0 {
		return nil
	}
	if !validCustomPort(port) {
		return errors.New("自定义端口须为 0（自动）或 1024-65535")
	}
	occupiedErr := fmt.Errorf("端口 %d 已被占用，请更换其他端口", port)
	if err := probePortPair(net.IPv4(127, 0, 0, 1), "tcp4", "udp4", port, false); err != nil {
		return occupiedErr
	}
	if allowLan {
		if hasLoopbackShadowListener(port) {
			return occupiedErr
		}
		if err := probePortPair(net.IPv4zero, "tcp4", "udp4", port, false); err != nil {
			return occupiedErr
		}
		if err := probePortPair(net.IPv6unspecified, "tcp6", "udp6", port, true); err != nil {
			return occupiedErr
		}
	}
	return nil
}

func AllocateRuntimePorts(customMixedPort int, allowLan bool) (RuntimePorts, error) {
	if customMixedPort == 0 {
		return AllocateDistinctRuntimePorts()
	}
	if err := checkMixedPortAvailable(customMixedPort, allowLan); err != nil {
		return RuntimePorts{}, err
	}
	ip := net.IPv4(127, 0, 0, 1)
	if allowLan {
		ip = net.IPv4zero
	}
	tcpL, _, err := listenRuntimePortOn(ip, "tcp4", customMixedPort)
	if err != nil {
		return RuntimePorts{}, fmt.Errorf("端口 %d 已被占用，请更换其他端口", customMixedPort)
	}
	defer tcpL.Close()
	udpL, _, err := listenRuntimePortOn(ip, "udp4", customMixedPort)
	if err != nil {
		return RuntimePorts{}, fmt.Errorf("端口 %d 已被占用，请更换其他端口", customMixedPort)
	}
	defer udpL.Close()

	// Allocate distinct controller & DNS ports while holding the custom mixed port.
	var listeners []io.Closer
	defer func() {
		for _, l := range listeners {
			_ = l.Close()
		}
	}()
	reserve := func(network string, hint int) (int, error) {
		l, port, err := listenRuntimePort(network, hint)
		if err != nil {
			return 0, err
		}
		if port == customMixedPort {
			_ = l.Close()
			return 0, errors.New("port collides with custom mixed port")
		}
		listeners = append(listeners, l)
		return port, nil
	}
	var ctrlPort, dnsPort int
	used := []int{customMixedPort}
	for attempts := 0; ctrlPort == 0; attempts++ {
		if attempts >= 32 {
			return RuntimePorts{}, errors.New("本地端口被占用")
		}
		hint := randomPreferredPort(used)
		if attempts >= 16 {
			hint = 0
		}
		if p, err := reserve("tcp4", hint); err == nil {
			ctrlPort = p
			used = append(used, p)
		} else if hint == 0 || !isPortRetryableError(err) {
			return RuntimePorts{}, err
		}
	}
	primary, other := "tcp4", "udp4"
	alternate := runtime.GOOS == "windows"
	conflicts := 0
	for attempts := 0; dnsPort == 0; attempts++ {
		if attempts >= 32 {
			return RuntimePorts{}, errors.New("本地端口被占用")
		}
		hint := randomPreferredPort(used)
		if conflicts >= 8 && (!alternate || conflicts%4 < 2) {
			hint = 0
		}
		p, err := reserve(primary, hint)
		if err != nil {
			if hint == 0 || !isPortRetryableError(err) {
				return RuntimePorts{}, err
			}
			conflicts++
			if alternate {
				primary, other = other, primary
			}
			continue
		}
		if _, err = reserve(other, p); err != nil {
			conflicts++
			if alternate {
				primary, other = other, primary
			}
			continue
		}
		dnsPort = p
	}
	return RuntimePorts{MixedPort: customMixedPort, ControllerPort: ctrlPort, DNSPort: dnsPort}, nil
}

type runtimePortBinder func(string, int) (io.Closer, int, error)

func allocateRuntimePorts(alternate bool, choose, match runtimePortBinder) (RuntimePorts, error) {
	var listeners []io.Closer
	defer func() {
		for _, l := range listeners {
			_ = l.Close()
		}
	}()
	reserve := func(bind runtimePortBinder, network string, hint int) (int, error) {
		l, port, err := bind(network, hint)
		if err == nil {
			listeners = append(listeners, l)
		}
		return port, err
	}
	ports := make([]int, 0, 3)
	primary, other := "tcp4", "udp4"
	conflicts := 0
	for attempts := 0; len(ports) < 3; attempts++ {
		if attempts >= 32 {
			return RuntimePorts{}, errors.New("本地端口被占用")
		}
		// Mixed and DNS need the same number on both transports. The
		// controller always needs just TCP, regardless of the last conflict.
		paired := len(ports) != 1
		network := "tcp4"
		if paired {
			network = primary
		}
		// Prefer 10240-32000 to stay clear of OS ephemeral / Hyper-V ranges
		// and mainstream dev/proxy ports. Fall back to OS assignment (0)
		// only after repeated conflicts in the preferred range.
		hint := randomPreferredPort(ports)
		if conflicts >= 8 && (!alternate || conflicts%4 < 2) {
			hint = 0
		}
		port, err := reserve(choose, network, hint)
		if err != nil {
			if hint == 0 || !isPortRetryableError(err) {
				return RuntimePorts{}, err
			}
			conflicts++
			if alternate && paired {
				primary, other = other, primary
			}
			continue
		}
		if paired {
			_, err = reserve(match, other, port)
		}
		if err != nil {
			conflicts++
			if alternate && paired {
				primary, other = other, primary
			}
			continue
		}
		conflicts = 0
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
	verifiedCore     *verifiedCore // owned by Service.opMu
	userDataDir      string
	platform         PlatformAdapter
	logLine          func(string)
	onUnexpectedExit func(string)
	usageSequence    atomic.Uint64
	beforeReload     selectionSample
	beforeModeChange func(context.Context)
	routeHint        chan struct{}

	cmd              *exec.Cmd
	done             chan struct{}
	stopping         bool
	ports            RuntimePorts
	secret           string
	loadedSubURL     string
	liveMode         string
	lastFetchPath    string
	lastFetchedAt    time.Time
	acceptedConfig   *acceptedConfig
	lastAcceptedMeta *subscriptionAcceptedMeta
	pendingRemoval   map[string]bool // opMu
	uncertainConfig  bool            // opMu
	loadedInterface  string
	httpClient       *http.Client

	cacheMu            sync.Mutex
	generation         uint64
	replacing          chan struct{}
	hasProviders       bool
	probeContext       context.Context
	cancelProbes       context.CancelFunc
	cancelDownload     context.CancelFunc
	catalog            *nodeCatalog
	nodeRevision       uint64
	failover           routeRecovery
	delayCache         map[string]nodeDelay
	pendingDelays      map[string]context.Context
	batch              *delayBatch
	providerCache      map[string]string
	delayTarget        string
	delayTimeoutMs     int
	customDelayTargets []string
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
		routeHint:        make(chan struct{}, 1),
		httpClient: &http.Client{
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Timeout:       5 * time.Second,
			Transport:     &http.Transport{DisableCompression: true, IdleConnTimeout: 30 * time.Second, MaxIdleConns: delayTestConcurrency * len(delayTargets), MaxIdleConnsPerHost: delayTestConcurrency * len(delayTargets)},
		},
		delayCache:     map[string]nodeDelay{},
		pendingDelays:  map[string]context.Context{},
		providerCache:  map[string]string{},
		delayTarget:    defaultDelayTestTarget,
		delayTimeoutMs: defaultDelayTestTimeoutMs,
	}
}

func (m *MihomoProcess) ConfigureDelayTest(target string, timeoutMs int) {
	if !validDelayTestTarget(target) {
		target = defaultDelayTestTarget
	}
	if !validDelayTestTimeoutMs(timeoutMs) {
		timeoutMs = defaultDelayTestTimeoutMs
	}
	m.cacheMu.Lock()
	if m.delayTarget != target || m.delayTimeoutMs != timeoutMs {
		m.delayTarget, m.delayTimeoutMs = target, timeoutMs
		m.batch, m.catalog = nil, nil
		clear(m.delayCache)
		clear(m.pendingDelays)
		m.nodeRevision++
	}
	m.cacheMu.Unlock()
}

func (m *MihomoProcess) delayTestConfig() ([]string, int) {
	m.cacheMu.Lock()
	target := m.delayTarget
	timeoutMs := m.delayTimeoutMs
	targets := m.customDelayTargets
	m.cacheMu.Unlock()
	if len(targets) == 0 {
		targets = delayTargets
	}
	if !validDelayTestTimeoutMs(timeoutMs) {
		timeoutMs = defaultDelayTestTimeoutMs
	}
	switch target {
	case "gstatic":
		if len(targets) >= 1 {
			return []string{targets[0]}, timeoutMs
		}
		return []string{secureHealthCheckURL}, timeoutMs
	case "cloudflare":
		if len(targets) >= 2 {
			return []string{targets[1]}, timeoutMs
		}
		return []string{secureCloudflareHealthCheckURL}, timeoutMs
	default:
		return slices.Clone(targets), timeoutMs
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

func (m *MihomoProcess) localProxyURL() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cmd == nil || m.stopping || m.ports.MixedPort <= 0 {
		return ""
	}
	return fmt.Sprintf("http://127.0.0.1:%d", m.ports.MixedPort)
}

func (m *MihomoProcess) consumeAcceptedMeta() *subscriptionAcceptedMeta {
	m.mu.Lock()
	defer m.mu.Unlock()
	meta := m.lastAcceptedMeta
	m.lastAcceptedMeta = nil
	return meta
}

func (m *MihomoProcess) bumpNodeRevision() {
	m.cacheMu.Lock()
	m.nodeRevision++
	m.cacheMu.Unlock()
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

// Keep one Windows handle after hashing. Only an OS-enforced deny-write
// and deny-delete handle can authorize reuse. File metadata alone cannot.
type verifiedCore struct {
	file   *os.File
	info   os.FileInfo
	digest string
}

func (m *MihomoProcess) releaseCore() {
	if m.verifiedCore != nil {
		m.verifiedCore.file.Close()
		m.verifiedCore = nil
	}
}

func (m *MihomoProcess) verifyBinary() error {
	if len(m.expectedHash) != 64 {
		return errors.New("缺少内核校验信息")
	}
	info, err := os.Lstat(m.binaryPath)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("未找到内置代理内核")
	}
	if prior := m.verifiedCore; prior != nil {
		if prior.digest == m.expectedHash && os.SameFile(prior.info, info) {
			return nil
		}
		m.releaseCore()
	}
	f, pinned, err := openCoreFile(m.binaryPath)
	if err != nil {
		return errors.New("无法读取内置代理内核")
	}
	actual, err := f.Stat()
	if err != nil || !actual.Mode().IsRegular() || !os.SameFile(info, actual) {
		f.Close()
		return errCoreIntegrity
	}
	hash := sha256.New()
	if _, err = io.Copy(hash, f); err != nil || hex.EncodeToString(hash.Sum(nil)) != m.expectedHash {
		f.Close()
		return errCoreIntegrity
	}
	if pinned {
		m.verifiedCore = &verifiedCore{file: f, info: actual, digest: m.expectedHash}
	} else {
		f.Close()
	}
	return nil
}

// A parent directory could have changed during a subscription download.
// Match the execution path to the protected file directly before launch.
func (m *MihomoProcess) startCoreProcess(cmd *exec.Cmd) (func(), error) {
	if pinned := m.verifiedCore; pinned != nil {
		if info, err := os.Lstat(cmd.Path); err != nil || !info.Mode().IsRegular() || !os.SameFile(info, pinned.info) {
			m.releaseCore()
			return nil, errCoreIntegrity
		}
	}
	return m.platform.StartChildProcess(cmd)
}

var (
	errCoreIntegrity       = errors.New("内核校验失败，请重新安装")
	errRejectedConfig      = errors.New("订阅配置校验失败")
	errEarlyExit           = errors.New("代理内核启动后提前退出")
	allocateRuntimePortsFn = AllocateRuntimePorts
)

func allocateStartupPorts(customMixedPort int, allowLan bool) (RuntimePorts, error) {
	ports, err := allocateRuntimePortsFn(customMixedPort, allowLan)
	if err != nil {
		if strings.HasPrefix(err.Error(), "端口 ") || strings.HasPrefix(err.Error(), "自定义端口") {
			return RuntimePorts{}, err
		}
		return RuntimePorts{}, fmt.Errorf("分配本地端口失败: %w", err)
	}
	return ports, nil
}

func (m *MihomoProcess) lastAutoPort() int {
	data, err := regularFile(filepath.Join(m.workDir(), "auto-port"), 5)
	n, parseErr := strconv.Atoi(string(data))
	if err != nil || parseErr != nil || !isPreferredAutoPort(n) {
		return 0
	}
	return n
}

func (m *MihomoProcess) start(ctx context.Context, settings AppSettings, remoteCfg *RemoteControlConfig, source subscriptionSource) (RuntimePorts, error) {
	m.ConfigureDelayTest(settings.DelayTestTarget, settings.DelayTestTimeoutMs)
	allocatePorts := func() (RuntimePorts, error) {
		// Long-lived HTTP clients may cache their original proxy URL. Only
		// the public mixed port is sticky, and never at the expense of a bind check.
		if settings.CustomMixedPort == 0 {
			if hint := m.lastAutoPort(); hint != 0 {
				if ports, err := allocateStartupPorts(hint, settings.AllowLan); err == nil {
					return ports, nil
				}
			}
		}
		return allocateStartupPorts(settings.CustomMixedPort, settings.AllowLan)
	}
	// Defer runtime port allocation until after subscription fetch and ruleset preheat
	// so freshly probed ports are bound by Mihomo immediately with minimal race window.
	candidate, err := m.prepareConfigurationWithAllocator(ctx, settings, remoteCfg, RuntimePorts{}, allocatePorts, source, nil, nil)
	if err != nil {
		return RuntimePorts{}, err
	}
	if err = m.Stop(); err != nil {
		return RuntimePorts{}, err
	}
	result, err := m.launch(ctx, settings, candidate.ports, candidate)
	// Only a definite parse refusal is eligible for fallback. Do not retry
	// a cancelled operation, an ownership conflict or a process failure.
	if !errors.Is(err, errRejectedConfig) || source != startupSubscription || candidate.cached || ctx.Err() != nil {
		return result, err
	}
	saved, e := m.prepareConfigurationWithAllocator(ctx, settings, remoteCfg, RuntimePorts{}, allocatePorts, currentSubscription, nil, nil)
	if e != nil {
		if ctx.Err() != nil {
			return RuntimePorts{}, ctx.Err()
		}
		return RuntimePorts{}, err
	}
	result, err = m.launch(ctx, settings, saved.ports, saved)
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
	release, err := m.startCoreProcess(cmd)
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
		sc := coreLogScanner(r)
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
			if output && bytes.Equal(sc.Bytes(), []byte("YouYu route check")) {
				// Only a wake-up. The tracker must still read a matching,
				// authenticated failure from the active controller.
				select {
				case m.routeHint <- struct{}{}:
				default:
				}
				continue
			}
			if line := bytes.TrimSpace(sc.Bytes()); len(line) != 0 && m.logLine != nil {
				m.logLine("[mihomo] " + string(line))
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

	if err := m.waitForController(ctx, uint32(cmd.Process.Pid), ports, settings.ControllerSecret, settings.AllowLan, done, ready); err != nil {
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
		m.loadedSubURL = settings.EffectiveSourceKey()
		m.liveMode = settings.Mode
		m.loadedInterface = candidate.physicalInterface
	}
	accepted.Store(running)
	m.mu.Unlock()
	if !running {
		return RuntimePorts{}, errEarlyExit
	}
	m.cacheMu.Lock()
	m.hasProviders = candidate.hasProviders
	m.cacheMu.Unlock()

	if err = ctx.Err(); err != nil {
		_ = m.Stop()
		return RuntimePorts{}, err
	}
	if err = m.restoreSelection(ctx, settings, candidate); err != nil {
		return RuntimePorts{}, errors.Join(err, m.Stop())
	}
	// Only admitted configurations become the rollback payload for hot reload.
	if err = writeFileAtomic(filepath.Join(workDir, "config.yaml"), candidate.config); err != nil {
		return RuntimePorts{}, errors.Join(err, m.Stop())
	}
	if settings.CustomMixedPort == 0 && m.lastAutoPort() != ports.MixedPort {
		if err := writeFileAtomic(filepath.Join(workDir, "auto-port"), []byte(strconv.Itoa(ports.MixedPort))); err != nil && m.logLine != nil {
			m.logLine("无法记住自动端口，下次启动时可能变化")
		}
	}
	if err = m.acceptSubscription(candidate, nil); err != nil && m.logLine != nil {
		m.logLine("无法保存已验证的订阅")
	}
	return ports, nil
}

func (m *MihomoProcess) applySelection(ctx context.Context, settings AppSettings, sample selectionSample) error {
	if settings.Strategy == "manual" {
		if settings.SelectedNode == "" {
			return m.selectStrategy(ctx, "auto", sample)
		}
		_, _, err := m.selectNode(ctx, settings.SelectedNode, sample, nil)
		return err
	}
	return m.selectStrategy(ctx, settings.Strategy, sample)
}

func (m *MihomoProcess) restoreSelection(ctx context.Context, settings AppSettings, candidate *configurationCandidate) error {
	if candidate.managed && settings.Strategy == "auto" {
		return nil // Already the default of the freshly created groups.
	}
	err := m.applySelection(ctx, settings, nil)
	if errors.Is(err, errNodeMissing) && ctx.Err() == nil {
		// Preserve the saved preference in case the node reappears.
		err = m.selectStrategy(ctx, "auto", nil)
		if err == nil && m.logLine != nil {
			m.logLine("原节点不可用，已使用自动节点")
		}
	}
	return err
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

func (m *MihomoProcess) waitForController(ctx context.Context, pid uint32, ports RuntimePorts, secret string, allowLan bool, done, ready <-chan struct{}) error {
	port := ports.ControllerPort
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
		// Do not send the controller credential until the spawned core owns
		// the loopback listeners. Platform wrappers cannot opt out of this.
		if ownsRuntimePortsWithLAN(pid, ports, allowLan) {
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

// One oversized diagnostic must not stop the reader and eventually block
// the child on a full pipe. Discard every fragment up to the next newline.
func coreLogScanner(r io.Reader) *bufio.Scanner {
	const limit = 256 << 10
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 8192), limit)
	dropping := false
	sc.Split(func(data []byte, eof bool) (int, []byte, error) {
		n, line, err := bufio.ScanLines(data, eof)
		if n == 0 && len(data) >= limit {
			dropping = true
			return len(data), nil, nil
		}
		if dropping && n != 0 {
			dropping = false
			return n, nil, err
		}
		return n, line, err
	})
	return sc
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
	if resp.ContentLength > limit {
		return errors.New("内核响应过大")
	}
	data := controllerBuffers.Get().(*bytes.Buffer)
	if resp.ContentLength > 0 {
		data.Grow(int(resp.ContentLength) + bytes.MinRead)
	}
	_, err = data.ReadFrom(io.LimitReader(resp.Body, limit+1))
	if err == nil {
		if data.Len() > limit {
			return errors.New("内核响应过大")
		}
		if decode, ok := out.(func([]byte, http.Header) error); ok {
			err = decode(data.Bytes(), resp.Header)
		} else {
			err = json.Unmarshal(data.Bytes(), out)
		}
	}
	if data.Cap() <= 512<<10 {
		clear(data.Bytes())
		data.Reset()
		controllerBuffers.Put(data)
	}
	return err
}

type controllerStatus int

func (s controllerStatus) Error() string { return fmt.Sprintf("mihomo api failed: %d", s) }

var controllerBuffers = sync.Pool{New: func() any { return new(bytes.Buffer) }}

type mihomoProxyItem struct {
	Hidden  bool     `json:"hidden"`
	Delay   int      `json:"delay"`
	Type    string   `json:"type"`
	Now     string   `json:"now"`
	Fixed   string   `json:"fixed"`
	All     []string `json:"all"`
	History []struct {
		Delay int `json:"delay"`
	} `json:"history"`
}

func (item mihomoProxyItem) releaseSelector(name string) bool {
	return name == releaseGroup && item.Hidden && item.Type == "Selector" && len(item.All) > 0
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

// During a single controller read, groups can overlap or form cycles.
// Each traversal gets a fresh mark. Only name eligibility is shared across
// groups, so every candidate receives its own exact unique node count.
type groupMembers struct {
	groups map[string]mihomoProxyItem
	seen   map[string]int // -1 for an excluded name, positive for a traversal
	pass   int
	nodes  []string
}

func (g *groupMembers) visit(names []string) {
	for _, name := range names {
		stamp := g.seen[name]
		if stamp < 0 || stamp == g.pass {
			continue
		}
		item, isGroup := g.groups[name]
		if stamp == 0 && (builtInProxyNames[name] || item.releaseSelector(name) || len(item.All) == 0 && (isGroup || strategyTargetSet[name] || IsBlockedSelectableNodeName(name))) {
			g.seen[name] = -1
			continue
		}
		g.seen[name] = g.pass
		if len(item.All) != 0 {
			g.visit(item.All)
		} else {
			g.nodes = append(g.nodes, name)
		}
	}
}

func (g *groupMembers) collect(names []string, others ...[]string) []string {
	if g.seen == nil {
		g.seen = make(map[string]int, len(names))
		g.nodes = make([]string, 0, len(names))
	}
	g.pass++
	g.nodes = g.nodes[:0]
	g.visit(names)
	for _, group := range others {
		g.visit(group)
	}
	return g.nodes
}

func findSelector(proxies map[string]mihomoProxyItem) (string, mihomoProxyItem, bool) {
	members := groupMembers{groups: proxies}
	return members.selector()
}

func (g *groupMembers) selector() (string, mihomoProxyItem, bool) {
	return g.selectorExcluding(nil)
}

func (g *groupMembers) selectorExcluding(excluded map[string]bool) (string, mihomoProxyItem, bool) {
	proxies := g.groups
	if !excluded[SelectorName] {
		if item, ok := proxies[SelectorName]; ok && len(item.All) > 0 && len(g.collect(item.All)) > 0 {
			return SelectorName, item, true
		}
	}
	pick := func(skipManaged bool) (string, int) {
		var bestName string
		var bestScore int
		for name, item := range proxies {
			if excluded[name] || (skipManaged && builtInRuleGroupSet[name]) || len(item.All) == 0 || builtInProxyNames[name] || item.releaseSelector(name) {
				continue
			}
			nodes := g.collect(item.All)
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
		return bestName, bestScore
	}
	bestName, _ := pick(true)
	if bestName == "" {
		bestName, _ = pick(false)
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

// A load-balancing group may not expose a single current child. In that
// case stop at the first selectable leaf instead of materializing all of them.
func firstSelectableNode(proxies map[string]mihomoProxyItem, names []string, seen map[string]bool) string {
	for _, name := range names {
		if seen[name] || builtInProxyNames[name] || proxies[name].releaseSelector(name) {
			continue
		}
		if item, group := proxies[name]; group {
			seen[name] = true
			if n := firstSelectableNode(proxies, item.All, seen); n != "" {
				return n
			}
		} else if !strategyTargetSet[name] && !IsBlockedSelectableNodeName(name) {
			return name
		}
	}
	return ""
}

func resolveProxyNode(proxies map[string]mihomoProxyItem, name string, visited map[string]bool) string {
	if name == "DIRECT" {
		return name
	}
	item, ok := proxies[name]
	if !ok {
		if builtInProxyNames[name] || strategyTargetSet[name] || IsBlockedSelectableNodeName(name) {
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
	return firstSelectableNode(proxies, item.All, map[string]bool{})
}

func autoGroupTarget(proxies map[string]mihomoProxyItem) string {
	if _, ok := proxies[StrategyTargets["auto"]]; ok {
		return StrategyTargets["auto"]
	}
	if _, ok := proxies[legacyAutoTarget]; ok {
		return legacyAutoTarget
	}
	return StrategyTargets["auto"]
}

func resolveCurrentNode(proxies map[string]mihomoProxyItem, sel mihomoProxyItem) string {
	cur := sel.Now
	if cur == "" {
		cur = autoGroupTarget(proxies)
	}
	if r := resolveProxyNode(proxies, cur, map[string]bool{}); r != "" {
		return r
	}
	if name := firstSelectableNode(proxies, sel.All, map[string]bool{}); name != "" {
		return name
	}
	return cur
}

func latestDelayFromItem(item mihomoProxyItem, maxDelay int) int {
	if maxDelay <= 0 {
		maxDelay = delayTestTimeoutMs
	}
	if item.Delay > 0 && item.Delay < maxDelay {
		return item.Delay
	}
	if n := len(item.History); n > 0 {
		d := item.History[n-1].Delay
		if d > 0 && d < maxDelay {
			return d
		}
	}
	return 0
}

func strategiesFromProxies(proxies map[string]mihomoProxyItem, sel mihomoProxyItem, maxDelay int) []StrategyGroup {
	selected := sel.Now
	if selected == "" {
		selected = autoGroupTarget(proxies)
	}
	out := make([]StrategyGroup, 0, len(StrategyOrder))
	for _, key := range StrategyOrder {
		tgt := StrategyTargets[key]
		item := proxies[tgt]
		active := selected == tgt
		if key == "auto" {
			if _, hasNew := proxies[tgt]; !hasNew {
				if legacy, hasLegacy := proxies[legacyAutoTarget]; hasLegacy {
					item = legacy
				}
			}
			active = selected == tgt || selected == legacyAutoTarget
		}
		out = append(out, StrategyGroup{
			Key:    key,
			Label:  StrategyLabels[key],
			Target: tgt,
			Active: active,
			Now:    item.Now,
			Delay:  latestDelayFromItem(item, maxDelay),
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
	read, err := m.readableCatalog(ctx)
	if err != nil {
		return "", err
	}
	var current string
	if read.catalog != nil && read.catalog.providerVersion == 0 {
		_, current, err = m.readGroupState(ctx, read.catalog, false)
	} else {
		current, err = m.fullCurrentNode(ctx)
	}
	m.cacheMu.Lock()
	stale := read.generation != m.generation
	m.cacheMu.Unlock()
	if stale {
		return "", context.Canceled
	}
	return current, err
}

func (m *MihomoProcess) fullCurrentNode(ctx context.Context) (string, error) {
	proxies, err := m.readGroups(ctx)
	if err != nil {
		return "", err
	}
	sel, _ := findCurrentSelector(proxies)
	return resolveCurrentNode(proxies, sel), nil
}

type controllerStats struct {
	RuntimeStats
	Rates       []RateSample      `json:"rates"`
	Release     *releaseTransfer  `json:"release"`
	FailedGroup string            `json:"failedGroup"`
	FailedAt    int64             `json:"failedAt"`
	FailedCount int               `json:"failedCount"`
	FailedTotal int               `json:"failedTotal"`
	FailedBurst bool              `json:"failedBurst"`
	Selected    map[string]string `json:"selected"`
}

func (m *MihomoProcess) readStats(ctx context.Context, sample bool) (controllerStats, error) {
	if sample {
		return m.readSummary(ctx, "?sample=1")
	}
	return m.readSummary(ctx, "")
}

func (m *MihomoProcess) readSummary(ctx context.Context, query string) (controllerStats, error) {
	var result controllerStats
	result.UploadTotal, result.DownloadTotal = -1, -1
	started := time.Now()
	if err := m.ctrlRequest(ctx, http.MethodGet, "/connections/summary"+query, nil, &result); err != nil {
		return controllerStats{}, err
	}
	if !result.finishRead(started) {
		return controllerStats{}, errors.New("内核流量计数缺失")
	}
	return result, nil
}

func (rt *RuntimeStats) finishRead(started time.Time) bool {
	if rt.UploadTotal < 0 || rt.DownloadTotal < 0 {
		return false
	}
	// Older summaries have no clock. A wall clock correction during the
	// round trip must not move the accounting baseline into the future.
	finished := time.Now()
	if rt.SampledAt < started.UnixMilli() || rt.SampledAt > finished.UnixMilli() {
		rt.SampledAt = started.Add(finished.Sub(started) / 2).UnixMilli()
	}
	return true
}

func (m *MihomoProcess) sampledNode(selected map[string]string) string {
	return m.usageNode(len(selected), func(n string) (string, bool) { child, ok := selected[n]; return child, ok })
}

func (m *MihomoProcess) groupUsageNode(groups map[string]mihomoProxyItem) string {
	return m.usageNode(len(groups), func(n string) (string, bool) { item, ok := groups[n]; return item.Now, ok })
}

// A chooser can display its first available row when a group has no
// current child. That row is not evidence that it carried any traffic.
func (m *MihomoProcess) usageNode(depth int, child func(string) (string, bool)) string {
	m.mu.Lock()
	mode := m.liveMode
	m.mu.Unlock()
	root := SelectorName
	switch mode {
	case "direct":
		return ""
	case "global":
		root = "GLOBAL"
	default:
		if _, ok := child(root); !ok {
			for _, candidate := range effectiveCurrentGroups {
				if _, ok := child(candidate); ok {
					root = candidate
					break
				}
			}
		}
	}
	name := followSelection(root, depth, child)
	if name == "DIRECT" || strategyTargetSet[name] {
		return ""
	}
	return name
}

// Follow only names read together, never the last displayed selection.
func followSelection(name string, depthLimit int, child func(string) (string, bool)) string {
	for depth := 0; name != "" && depth <= depthLimit; depth++ {
		next, group := child(name)
		if !group {
			if depth == 0 {
				return ""
			}
			if name == "DIRECT" || (!builtInProxyNames[name] && !IsBlockedSelectableNodeName(name)) {
				return name
			}
			break
		}
		name = next
	}
	return ""
}

func (m *MihomoProcess) SetMode(ctx context.Context, mode string) error {
	if mode != "rule" && mode != "global" && mode != "direct" {
		return errors.New("无效的代理模式")
	}
	m.mu.Lock()
	changed := mode != m.liveMode
	m.mu.Unlock()
	if changed && m.beforeModeChange != nil {
		m.beforeModeChange(ctx)
	}
	if err := m.ctrlRequest(ctx, http.MethodPatch, "/configs", map[string]string{"mode": mode}, nil); err != nil {
		return err
	}
	m.mu.Lock()
	m.liveMode = mode
	m.mu.Unlock()
	return nil
}

func (m *MihomoProcess) CloseConnection(ctx context.Context, id string) error {
	return m.ctrlRequest(ctx, http.MethodDelete, "/connections/"+url.PathEscape(id), nil, nil)
}

func (m *MihomoProcess) CloseConnections(ctx context.Context) error {
	return m.ctrlRequest(ctx, http.MethodDelete, "/connections", nil, nil)
}

func (m *MihomoProcess) ReadConnections(ctx context.Context) (ConnectionsSnapshot, error) {
	return m.readConnections(ctx, false)
}

func (m *MihomoProcess) readConnections(ctx context.Context, preview bool) (ConnectionsSnapshot, error) {
	empty := ConnectionsSnapshot{Connections: []ActiveConnection{}}
	if !m.IsRunning() {
		return empty, nil
	}
	path := "/connections/desktop"
	if preview {
		path = "/connections/preview"
	}
	result := ConnectionsSnapshot{TotalCount: -1}
	decode := func(data []byte, header http.Header) error {
		rows, _ := strconv.Atoi(header.Get("YouYu-Connection-Rows"))
		if rows > 0 {
			capacity := min(rows, 16_384)
			if preview {
				capacity = min(capacity, 24)
			}
			result.Connections = make([]ActiveConnection, 0, capacity)
		}
		if err := json.Unmarshal(data, &result); err != nil {
			return err
		}
		count := result.TotalCount
		if preview {
			count = min(count, 24)
		}
		if result.Connections == nil || len(result.Connections) != count || (rows > 0 && rows != count) {
			return errors.New("内核连接列表不完整")
		}
		return nil
	}
	if err := m.ctrlRequest(ctx, http.MethodGet, path, nil, decode); err != nil {
		return empty, err
	}
	return result, nil
}

func isDirectOrBuiltInChain(chains []string) bool {
	if len(chains) == 0 {
		return true
	}
	for _, item := range chains {
		upper := strings.ToUpper(strings.TrimSpace(item))
		if upper == "DIRECT" || builtInProxyNames[upper] {
			return true
		}
	}
	return false
}

func (m *MihomoProcess) CloseGroupConnections(ctx context.Context, targets ...string) error {
	if !m.IsRunning() {
		return nil
	}
	snap, err := m.ReadConnections(ctx)
	if err != nil {
		return err
	}
	targetSet := make(map[string]bool, len(targets))
	for _, t := range targets {
		if trimmed := strings.TrimSpace(t); trimmed != "" && !strings.EqualFold(trimmed, "DIRECT") {
			targetSet[trimmed] = true
		}
	}
	var closeErr error
	for _, conn := range snap.Connections {
		if conn.ID == "" || isDirectOrBuiltInChain(conn.Chains) {
			continue
		}
		matched := len(targetSet) == 0
		if !matched {
			for _, item := range conn.Chains {
				if targetSet[item] {
					matched = true
					break
				}
			}
		}
		if !matched {
			continue
		}
		if err := m.CloseConnection(ctx, conn.ID); err != nil && !errors.Is(err, controllerStatus(http.StatusNotFound)) {
			closeErr = errors.Join(closeErr, err)
		}
	}
	return closeErr
}

func (m *MihomoProcess) FlushDNSCache(ctx context.Context) error {
	return m.ctrlRequest(ctx, http.MethodPost, "/cache/dns/flush", nil, nil)
}

func (m *MihomoProcess) UpdateProviders(ctx context.Context) error {
	var resp struct{ Names []string }
	if err := m.ctrlRequest(ctx, http.MethodGet, "/providers/proxies?view=youyu-http", nil, &resp); err != nil {
		return err
	}
	update := func(name string) error {
		return m.ctrlRequest(ctx, http.MethodPut, "/providers/proxies/"+url.PathEscape(name), nil, nil)
	}
	if len(resp.Names) == 0 {
		return nil
	}
	if len(resp.Names) == 1 {
		return update(resp.Names[0])
	}

	// Each HTTP provider owns a distinct scoped cache. Limit downloads and
	// parse buffers, and drain started PUTs on failure before releasing opMu.
	queue, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	var next atomic.Uint64
	var wg sync.WaitGroup
	for range min(3, len(resp.Names)) {
		wg.Go(func() {
			for queue.Err() == nil {
				i := int(next.Add(1)) - 1
				if i >= len(resp.Names) {
					return
				}
				if err := update(resp.Names[i]); err != nil {
					stop(err)
					return
				}
			}
		})
	}
	wg.Wait()
	return context.Cause(queue)
}

type nodeDelay struct {
	region    string
	ms        int
	successes int
	targets   int
	checkedAt int64
}

func (d nodeDelay) unstable() bool {
	return d.successes > 0 && d.targets > 1 && d.successes < d.targets
}

// A batch belongs to the current subscription. Resetting it cancels both
// pending HTTP work and the queue, including requests that have not begun.
func (m *MihomoProcess) probeSession(parent context.Context) (context.Context, uint64, func()) {
	m.cacheMu.Lock()
	if m.replacing != nil {
		m.cacheMu.Unlock()
		ctx, cancel := context.WithCancel(parent)
		cancel()
		return ctx, 0, cancel
	}
	if m.probeContext == nil {
		m.probeContext, m.cancelProbes = context.WithCancel(context.Background())
	}
	scope, generation := m.probeContext, m.generation
	m.cacheMu.Unlock()
	ctx, cancel := context.WithCancel(parent)
	stop := context.AfterFunc(scope, cancel)
	return ctx, generation, func() { stop(); cancel() }
}

func (m *MihomoProcess) TestNodeDelay(parent context.Context, name string, timeoutMs int) (*int, error) {
	delay, _, err := m.TestNodeDelayDetail(parent, name, timeoutMs)
	return delay, err
}

func (m *MihomoProcess) TestNodeDelayDetail(parent context.Context, name string, timeoutMs int) (*int, bool, error) {
	ctx, generation, done := m.probeSession(parent)
	defer done()
	targets, configuredTimeout := m.delayTestConfig()
	if timeoutMs <= 0 {
		timeoutMs = configuredTimeout
	}
	m.cacheMu.Lock()
	valid := m.catalog == nil && !m.hasProviders || m.catalog != nil && slices.ContainsFunc(m.catalog.rows, func(node ProxyNode) bool { return node.Name == name })
	m.cacheMu.Unlock()
	if !valid || builtInProxyNames[name] || strategyTargetSet[name] || IsBlockedSelectableNodeName(name) {
		return nil, false, errors.New("节点列表已更新，请重新选择")
	}
	return m.measureDelayDetail(ctx, generation, name, timeoutMs, targets, true)
}

func (m *MihomoProcess) measureDelay(ctx context.Context, generation uint64, name string, timeoutMs int, targets []string, manual bool) (*int, error) {
	delay, _, err := m.measureDelayDetail(ctx, generation, name, timeoutMs, targets, manual)
	return delay, err
}

func (m *MihomoProcess) measureDelayDetail(ctx context.Context, generation uint64, name string, timeoutMs int, targets []string, manual bool) (*int, bool, error) {
	m.cacheMu.Lock()
	if m.generation != generation || ctx.Err() != nil {
		m.cacheMu.Unlock()
		return nil, false, context.Canceled
	}
	if active := m.pendingDelays[name]; active != nil && active.Err() == nil {
		m.cacheMu.Unlock()
		return nil, false, errDelayBusy
	}
	m.pendingDelays[name] = ctx
	provider := m.providerCache[name]
	var providerVersion uint64
	if m.catalog != nil {
		providerVersion = m.catalog.providerVersion
	}
	m.cacheMu.Unlock()

	path := proxyResource(name, provider)
	if provider != "" {
		path += "/healthcheck"
	} else {
		path += "/delay"
	}
	path += "?timeout=" + strconv.Itoa(timeoutMs)
	if manual {
		path += "&view=youyu"
		if providerVersion != 0 {
			path += "&ifProviders=" + strconv.FormatUint(providerVersion, 10)
		}
	}
	path += "&url="
	client := m.httpClient
	if need := time.Duration(timeoutMs)*time.Millisecond + 2*time.Second; need > client.Timeout {
		client = &http.Client{
			Transport:     m.httpClient.Transport,
			CheckRedirect: m.httpClient.CheckRedirect,
			Timeout:       need,
		}
	}
	results := make([]int, len(targets))
	var obsolete atomic.Bool
	var wg sync.WaitGroup
	probe := func(i int) {
		var res struct{ Delay int }
		err := m.controller(ctx, client, http.MethodGet, path+url.QueryEscape(targets[i]), nil, &res)
		if err == nil && res.Delay > 0 && res.Delay < timeoutMs {
			results[i] = res.Delay
		} else if err == controllerStatus(http.StatusConflict) || err == controllerStatus(http.StatusNotFound) {
			obsolete.Store(true)
		}
	}
	for i := range targets {
		if i == len(targets)-1 {
			probe(i)
		} else {
			wg.Go(func() { probe(i) })
		}
	}
	wg.Wait()
	sum, successes := 0, 0
	for _, delay := range results {
		if delay > 0 {
			sum += delay
			successes++
		}
	}
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	if m.generation != generation || m.pendingDelays[name] != ctx {
		return nil, false, context.Canceled
	}
	delete(m.pendingDelays, name)
	if obsolete.Load() {
		return nil, false, context.Canceled
	}
	if err := ctx.Err(); err != nil {
		return nil, false, err
	}
	measured := nodeDelay{successes: successes, targets: len(targets), checkedAt: time.Now().UnixNano()}
	if successes != 0 {
		measured.ms = (sum + successes/2) / successes
	}
	if m.batch != nil && m.batch.ctx == ctx {
		m.batch.results[name] = measured
	} else {
		m.delayCache[name] = measured
		m.nodeRevision++
	}
	if successes == 0 {
		return nil, false, nil
	}
	return &measured.ms, measured.unstable(), nil
}

// confirmNodeDelay runs a lightweight second-target verification for an
// autoBatch candidate that passed a single initial probe.
func (m *MihomoProcess) confirmNodeDelay(ctx context.Context, generation uint64, name string, timeoutMs int, target string) (confirmed bool, err error) {
	m.cacheMu.Lock()
	if m.generation != generation || ctx.Err() != nil {
		m.cacheMu.Unlock()
		return false, context.Canceled
	}
	if active := m.pendingDelays[name]; active != nil && active.Err() == nil {
		m.cacheMu.Unlock()
		return false, errDelayBusy
	}
	prev := m.delayCache[name]
	m.pendingDelays[name] = ctx
	provider := m.providerCache[name]
	m.cacheMu.Unlock()

	path := proxyResource(name, provider)
	if provider != "" {
		path += "/healthcheck"
	} else {
		path += "/delay"
	}
	path += "?timeout=" + strconv.Itoa(timeoutMs) + "&url=" + url.QueryEscape(target)
	client := m.httpClient
	if need := time.Duration(timeoutMs)*time.Millisecond + 2*time.Second; need > client.Timeout {
		client = &http.Client{
			Transport:     m.httpClient.Transport,
			CheckRedirect: m.httpClient.CheckRedirect,
			Timeout:       need,
		}
	}
	var res struct{ Delay int }
	reqErr := m.controller(ctx, client, http.MethodGet, path, nil, &res)

	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	if m.generation != generation || m.pendingDelays[name] != ctx {
		return false, context.Canceled
	}
	delete(m.pendingDelays, name)
	if reqErr == controllerStatus(http.StatusConflict) || reqErr == controllerStatus(http.StatusNotFound) {
		return false, context.Canceled
	}
	if ctxErr := ctx.Err(); errors.Is(ctxErr, context.Canceled) {
		return false, ctxErr
	}
	if prev.ms <= 0 || prev.successes <= 0 {
		return false, nil
	}
	next := prev
	next.checkedAt = time.Now().UnixNano()
	next.targets = max(prev.targets+1, 2)
	if ctx.Err() == nil && reqErr == nil && res.Delay > 0 && res.Delay < timeoutMs {
		next.successes = prev.successes + 1
		next.ms = (prev.ms*prev.successes + res.Delay + next.successes/2) / next.successes
		confirmed = true
	}
	m.delayCache[name] = next
	m.nodeRevision++
	return confirmed, nil
}

func proxyResource(name, provider string) string {
	if provider != "" {
		return "/providers/proxies/" + url.PathEscape(provider) + "/" + url.PathEscape(name)
	}
	return "/proxies/" + url.PathEscape(name)
}

func (m *MihomoProcess) pickBest(nodes []ProxyNode) string {
	m.cacheMu.Lock()
	defer m.cacheMu.Unlock()
	var best string
	var successes, delay int
	cutoff := time.Now().Add(-autoDelayAge).UnixNano()
	for _, n := range nodes {
		measured := m.delayCache[n.Name]
		d := measured.ms
		if d <= 0 || measured.checkedAt < cutoff {
			continue
		}
		count := measured.successes
		if best == "" || count > successes || count == successes && d < delay {
			best, successes, delay = n.Name, count, d
		}
	}
	return best
}
