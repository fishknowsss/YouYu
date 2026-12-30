package biz

import (
	"context"
	"errors"
	"net"
	"net/url"
	"os/exec"
	"strconv"
	"strings"
)

// Order matters: enable claims destination before enabling; restore runs in reverse.
var windowsProxyFields = [...]string{"ProxyServer", "ProxyOverride", "ProxyEnable"}

func windowsProxyRestoreFields(claimed int) []string {
	if claimed <= 0 {
		return nil
	}
	if claimed > len(windowsProxyFields) {
		claimed = len(windowsProxyFields)
	}
	out := make([]string, 0, claimed)
	for i := claimed - 1; i >= 0; i-- {
		out = append(out, windowsProxyFields[i])
	}
	return out
}

// PlatformAdapter isolates OS-specific system proxy, credential storage,
// physical uplink discovery, network watcher, and child process-group
// management so internal/biz compiles cleanly across darwin and windows.
type PlatformAdapter interface {
	PlatformName() string
	OSRelease() string
	ReadSecretKey(storageDir string, create bool) ([]byte, error)
	ResolvePhysicalUplink(ctx context.Context) (string, error)
	EnableSystemProxy(ctx context.Context, recordPath string, mixedPort int) error
	RestoreSystemProxy(ctx context.Context, recordPath string) error
	WatchNetwork(ctx context.Context, journal string, emit func(string)) error
	MihomoEnv() []string
	StartChildProcess(cmd *exec.Cmd) (release func(), err error)
	TerminateChildProcess(cmd *exec.Cmd, done <-chan struct{})
}

// systemProxyReader is optional because only the desktop platforms expose a
// user-level proxy preference. It is used while bootstrapping a subscription
// before YouYu owns the system proxy.
type systemProxyReader interface {
	SystemProxyURL(context.Context) (string, error)
}

// parseWindowsProxyServer normalizes a WinINET ProxyServer value (single
// host:port or semicolon-delimited scheme=host:port entries) into a validated
// proxy URL, preferring https -> http -> socks for HTTPS subscription fetches.
func parseWindowsProxyServer(server string) (string, error) {
	var bare, httpsVal, httpVal, socksVal string
	for _, rawPart := range strings.Split(server, ";") {
		part := strings.TrimSpace(rawPart)
		if part == "" {
			continue
		}
		if name, value, ok := strings.Cut(part, "="); ok {
			switch strings.ToLower(strings.TrimSpace(name)) {
			case "https":
				if httpsVal == "" {
					httpsVal = strings.TrimSpace(value)
				}
			case "http":
				if httpVal == "" {
					httpVal = strings.TrimSpace(value)
				}
			case "socks", "socks5":
				if socksVal == "" {
					socksVal = strings.TrimSpace(value)
				}
			}
			continue
		}
		if bare == "" {
			bare = part
		}
	}
	candidates := []struct {
		raw           string
		defaultScheme string
	}{
		{bare, "http"},
		{httpsVal, "http"},
		{httpVal, "http"},
		{socksVal, "socks5"},
	}
	for _, cand := range candidates {
		if cand.raw == "" {
			continue
		}
		if formatted, ok := formatProxyEndpoint(cand.raw, cand.defaultScheme); ok {
			return formatted, nil
		}
	}
	return "", errors.New("系统代理地址不可用")
}

func formatProxyEndpoint(raw, defaultScheme string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if strings.ContainsAny(raw, " \t\r\n\\@?#") {
		return "", false
	}
	scheme := defaultScheme
	hostPort := raw
	if idx := strings.Index(raw, "://"); idx >= 0 {
		prefix := strings.ToLower(raw[:idx])
		hostPort = raw[idx+3:]
		switch prefix {
		case "http", "https":
			// The https= selector names the destination. An explicit URL
			// scheme chooses the transport to the proxy itself.
			scheme = prefix
		case "socks", "socks5", "socks5h":
			scheme = "socks5"
		default:
			return "", false
		}
	}
	hostPort = strings.TrimSuffix(hostPort, "/")
	if strings.Contains(hostPort, "/") {
		return "", false
	}
	host, portStr, err := net.SplitHostPort(hostPort)
	if err != nil || host == "" {
		return "", false
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 1 || port > 65535 {
		return "", false
	}
	formatted := scheme + "://" + net.JoinHostPort(host, strconv.Itoa(port))
	if u, err := url.Parse(formatted); err != nil || u.Host == "" {
		return "", false
	}
	return formatted, true
}
