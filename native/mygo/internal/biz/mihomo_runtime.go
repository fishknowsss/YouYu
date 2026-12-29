package biz

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	mihomoUserAgent     = "Clash Verge/2.3.2"
	maxSubscriptionBody = 8 * 1024 * 1024
)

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
	ruleDigests      map[string][32]byte
	verifiedCore     *verifiedCore // owned by Service.lifecycleMu
	userDataDir      string
	platform         PlatformAdapter
	logLine          func(string)
	onUnexpectedExit func(string)
	usageSequence    atomic.Uint64
	beforeReload     selectionSample
	beforeModeChange func(context.Context)
	onProviderChange func(string, string, []ProxyNode)
	routeHint        chan struct{}

	cmd              *exec.Cmd
	done             chan struct{}
	stopping         bool
	ports            RuntimePorts
	secret           string
	loadedSubURL     string
	loadedProfileID  string
	liveMode         string
	logLevel         string
	lastFetchPath    string
	lastFetchedAt    time.Time
	acceptedConfig   *acceptedConfig
	lastAcceptedMeta *subscriptionAcceptedMeta
	pendingRemoval   map[string]bool // lifecycleMu
	uncertainConfig  bool            // lifecycleMu
	loadedInterface  string
	httpClient       *http.Client

	cacheMu      sync.Mutex
	lastDials    map[string]dialTotals
	lastProvider string

	networkSince       int64
	generation         uint64
	replacing          bool
	switching          chan struct{}
	routeSince         uint64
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
	allocateRuntimePortsFn = allocateAvailablePorts
)

func allocateStartupPorts(customMixedPort int, allowLan bool, used ...int) (RuntimePorts, error) {
	ports, err := allocateRuntimePortsFn(customMixedPort, allowLan, used...)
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

func (m *MihomoProcess) start(ctx context.Context, settings AppSettings, source subscriptionSource) (RuntimePorts, error) {
	m.ConfigureDelayTest(settings.DelayTestTarget, settings.DelayTestTimeoutMs)
	var lease startPortLease
	defer lease.release()
	allocatePorts := func() (RuntimePorts, error) {
		// Long-lived HTTP clients may cache their original proxy URL. Only
		// the public mixed port is sticky, and never at the expense of a bind check.
		if settings.CustomMixedPort == 0 {
			if hint := m.lastAutoPort(); hint != 0 {
				if ports, err := lease.allocate(hint, settings.AllowLan); err == nil {
					return ports, nil
				}
			}
		}
		return lease.allocate(settings.CustomMixedPort, settings.AllowLan)
	}
	// Defer runtime port allocation until after subscription fetch and ruleset preheat
	// so freshly probed ports are bound by Mihomo immediately with minimal race window.
	candidate, err := m.prepareConfigurationWithAllocator(ctx, settings, RuntimePorts{}, allocatePorts, source, nil, nil)
	if err != nil {
		return RuntimePorts{}, err
	}
	if err = m.Stop(); err != nil {
		return RuntimePorts{}, err
	}
	launch := func(c *configurationCandidate) (RuntimePorts, error) {
		ports, e := m.launch(ctx, settings, c.ports, c)
		if errors.Is(e, errRejectedConfig) && ctx.Err() == nil && c.removeAIBackup() {
			ports, e = m.launch(ctx, settings, c.ports, c)
			if e == nil {
				m.logAIBackupDisabled()
			}
		}
		return ports, e
	}
	result, err := launch(candidate)
	// Only a definite parse refusal is eligible for fallback. Do not retry
	// a cancelled operation, an ownership conflict or a process failure.
	if !errors.Is(err, errRejectedConfig) || source != startupSubscription || candidate.cached || ctx.Err() != nil {
		return result, err
	}
	saved, e := m.prepareConfigurationWithAllocator(ctx, settings, RuntimePorts{}, allocatePorts, currentSubscription, nil, nil)
	if e != nil {
		if ctx.Err() != nil {
			return RuntimePorts{}, ctx.Err()
		}
		return RuntimePorts{}, err
	}
	result, err = launch(saved)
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
			m.loadedProfileID = ""
		}
		m.mu.Unlock()
		if same {
			m.cacheMu.Lock()
			m.lastDials = nil
			m.lastProvider = ""
			m.cancelMeasurementsLocked()
			m.clearCatalogLocked()
			m.cacheMu.Unlock()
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
		m.loadedProfileID = settings.ActiveSubscriptionID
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

func (m *MihomoProcess) applySelection(ctx context.Context, settings AppSettings, sample selectionSample, undo *rollbackStack) (map[string]mihomoProxyItem, error) {
	if settings.automaticFavorites() {
		groups, _, err := m.restoreFavorite(ctx, settings, sample != nil, sample, undo)
		return groups, err
	}
	if settings.Strategy == "manual" {
		if settings.SelectedNode == "" {
			return nil, m.selectStrategy(ctx, "auto", sample, undo)
		}
		groups, _, err := m.selectNode(ctx, settings.SelectedNode, sample, undo)
		return groups, err
	}
	return nil, m.selectStrategy(ctx, settings.Strategy, sample, undo)
}

func (m *MihomoProcess) restoreSelection(ctx context.Context, settings AppSettings, candidate *configurationCandidate) error {
	var groups map[string]mihomoProxyItem
	var err error
	if candidate.autoNode != "" {
		groups, _, err = m.applyAutomatic(ctx, candidate.autoNode, "", false, nil, nil)
	} else if !candidate.managed || settings.Strategy != "auto" || settings.AutoFavoritesOnly {
		groups, err = m.applySelection(ctx, settings, nil, nil)
	}
	if errors.Is(err, errNodeMissing) && ctx.Err() == nil {
		// Preserve the saved preference in case the node reappears.
		err = m.selectStrategy(ctx, "auto", nil, nil)
		if err == nil && m.logLine != nil {
			m.logLine("原节点不可用，已使用自动节点")
		}
	}
	if err == nil {
		// Static manual and favorite routes were just verified. Providers can
		// change membership between verification and the service selection.
		if candidate.hasProviders {
			groups = nil
		}
		_, _ = m.syncServiceRoutes(ctx, groups, "", settings)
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
	m.loadedProfileID = ""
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
