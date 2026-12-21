package biz

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	cloudRequestBudget     = 15 * time.Second
	cloudDirectSplitBudget = 8 * time.Second
)

// Registration, usage and configuration can share a TLS connection within
// one opt-in session. Other targets (subscription, speed tests, controller)
// have separate transports. Never keep a fallback proxy alive across swaps.
func newCloudTransport() *http.Transport {
	transport := newHTTPTransport(nil)
	transport.DisableKeepAlives = false
	transport.MaxIdleConns = 1
	transport.IdleConnTimeout = 15 * time.Second
	return transport
}

func hasEnvProxy() bool {
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		if strings.TrimSpace(os.Getenv(k)) != "" {
			return true
		}
	}
	return false
}

func isTransientConnectionReset(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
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

func resolveFallbackProxy(rawURL, proxyURL string) (func(*http.Request) (*url.URL, error), bool) {
	if isLoopbackURL(rawURL) {
		return nil, false
	}
	if proxyURL != "" {
		if u, err := url.Parse(proxyURL); err == nil {
			return http.ProxyURL(u), true
		}
		return nil, false
	}
	if hasEnvProxy() {
		return http.ProxyFromEnvironment, true
	}
	return nil, false
}

// requestJSONWithFallback enforces a single unified timeout budget across direct
// HTTPS (with one retry on transient EOF/reset) and proxy fallback.
func requestJSONWithFallback(ctx context.Context, direct *http.Transport, method, rawURL string, bodyText string, headers map[string]string, proxyURL string, maxBytes int64) (int, []byte, error) {
	totalCtx, cancelTotal := context.WithTimeout(ctx, cloudRequestBudget)
	defer cancelTotal()

	doOnce := func(attemptCtx context.Context, transport *http.Transport) (int, []byte, error) {
		client := http.Client{
			Transport:     transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		}
		var r io.Reader
		if bodyText != "" {
			r = strings.NewReader(bodyText)
		}
		req, err := http.NewRequestWithContext(attemptCtx, method, rawURL, r)
		if err != nil {
			return 0, nil, err
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
		if err != nil {
			return resp.StatusCode, nil, err
		}
		if int64(len(data)) > maxBytes {
			return resp.StatusCode, nil, errors.New("response body too large")
		}
		return resp.StatusCode, data, nil
	}

	fallbackProxy, hasFallback := resolveFallbackProxy(rawURL, proxyURL)
	directCtx := totalCtx
	var cancelDirect context.CancelFunc
	if hasFallback {
		directCtx, cancelDirect = context.WithTimeout(totalCtx, cloudDirectSplitBudget)
		defer cancelDirect()
	}

	status, data, err := doOnce(directCtx, direct)
	if err != nil && isTransientConnectionReset(err) && directCtx.Err() == nil {
		select {
		case <-directCtx.Done():
		case <-time.After(250 * time.Millisecond):
			status, data, err = doOnce(directCtx, direct)
		}
	}
	if err == nil && status < 500 {
		return status, data, nil
	}
	if !hasFallback || totalCtx.Err() != nil {
		return status, data, err
	}

	fbTransport := newHTTPTransport(fallbackProxy)
	defer fbTransport.CloseIdleConnections()
	fStatus, fData, fErr := doOnce(totalCtx, fbTransport)
	if fErr == nil && (proxyURL != "" || fStatus < 500) {
		return fStatus, fData, nil
	}
	return status, data, err
}
