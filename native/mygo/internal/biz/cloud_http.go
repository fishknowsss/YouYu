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

// requestJSONWithFallback tries direct HTTPS first (with one clean retry on transient EOF/reset),
// falling back to YouYu's local proxy when running or the host environment proxy when stopped.
func requestJSONWithFallback(ctx context.Context, direct *http.Transport, method, rawURL string, bodyText string, headers map[string]string, proxyURL string, maxBytes int64) (int, []byte, error) {
	doOnce := func(transport *http.Transport) (int, []byte, error) {
		client := http.Client{Transport: transport, Timeout: 15 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		var r io.Reader
		if bodyText != "" {
			r = strings.NewReader(bodyText)
		}
		req, err := http.NewRequestWithContext(ctx, method, rawURL, r)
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

	status, data, err := doOnce(direct)
	if err != nil && isTransientConnectionReset(err) && ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-time.After(250 * time.Millisecond):
			status, data, err = doOnce(direct)
		}
	}
	if err == nil && status < 500 {
		return status, data, nil
	}
	if ctx.Err() != nil || isLoopbackURL(rawURL) {
		return status, data, err
	}
	if proxyURL != "" {
		if u, pErr := url.Parse(proxyURL); pErr == nil {
			pStatus, pData, pDoErr := doOnce(newHTTPTransport(http.ProxyURL(u)))
			if pDoErr == nil {
				return pStatus, pData, nil
			}
		}
	} else if hasEnvProxy() {
		eStatus, eData, eErr := doOnce(newHTTPTransport(http.ProxyFromEnvironment))
		if eErr == nil && eStatus < 500 {
			return eStatus, eData, nil
		}
	}
	return status, data, err
}
