// Package update handles the public software channel. It has no dependency on
// identity, registration, usage reporting or subscription storage.
package update

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

const (
	releases       = "https://github.com/fishknowsss/YouYu/releases"
	downloadMirror = "https://dl.fishknowsss.com"

	defaultDialTimeout           = 8 * time.Second
	defaultCheckTotalTimeout     = 20 * time.Second
	defaultMirrorCheckTimeout    = 12 * time.Second
	defaultProxyCheckTimeout     = 6 * time.Second
	defaultMirrorDownloadTimeout = 15 * time.Second
	defaultProxyDownloadTimeout  = 8 * time.Second
	defaultDownloadStallTimeout  = 15 * time.Second
	defaultFallbackDelay         = 1200 * time.Millisecond
)

type Release struct {
	Deltas          []ContentDelta `json:"deltas,omitempty"`
	Delta           *Delta         `json:"delta,omitempty"`
	Target          string         `json:"target"`
	Version         string         `json:"version"`
	URL             string         `json:"url"`
	Size            int64          `json:"size"`
	SHA256          string         `json:"sha256"`
	Signature       string         `json:"metadataSignature"`
	TunnelHost      string         `json:"tunnelHost,omitempty"`
	TunnelHelper    string         `json:"tunnelHelper,omitempty"`
	TunnelSignature string         `json:"tunnelSignature,omitempty"`
}

func (r Release) Filename() string {
	if r.Target == bundle.Windows {
		return "YouYu-" + r.Version + "-x64.exe"
	}
	return "YouYu-" + r.Version + "-arm64-update.tar.gz"
}

func (r Release) signedBytes() []byte {
	return fmt.Appendf(nil, "YouYu Desktop Update v2\n%s\n%s\n%s\n%d\n%s\n", r.Version, r.Target, r.URL, r.Size, r.SHA256)
}

func (r Release) Authentic(key string, target string) bool {
	if r.Target != target || target != bundle.Windows && target != bundle.Mac || !bundle.DesktopVersion(r.Version) || r.Size < 1 || r.Size > bundle.MaxDownload || !bundle.Digest(r.SHA256) {
		return false
	}
	if r.URL != releases+"/download/v"+r.Version+"/"+r.Filename() {
		return false
	}
	pub, err := base64.StdEncoding.DecodeString(key)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return false
	}
	sig, err := base64.StdEncoding.DecodeString(r.Signature)
	return err == nil && ed25519.Verify(pub, r.signedBytes(), sig)
}

func (r Release) TunnelSuccessor(key, helper string) string {
	if !r.Authentic(key, bundle.Mac) || len(helper) != 40 || r.TunnelHelper != helper || len(r.TunnelHost) != 40 {
		return ""
	}
	if _, err := hex.DecodeString(helper + r.TunnelHost); err != nil {
		return ""
	}
	pub, _ := base64.StdEncoding.DecodeString(key)
	sig, err := base64.StdEncoding.DecodeString(r.TunnelSignature)
	msg := fmt.Appendf(nil, "YouYu TUN grant v1\n%s\n%s\n%s\n", r.SHA256, r.TunnelHost, helper)
	if err != nil || !ed25519.Verify(pub, msg, sig) {
		return ""
	}
	return r.TunnelHost
}

type Client struct {
	publicKey, target               string
	current, installedDir, cacheDir string
	http                            *http.Client
	direct                          *http.Client
	proxyOnly                       bool
	history                         *RouteHistory
	generation                      uint64
	checkTimeout                    time.Duration
	observeCheck                    func(string)
	withdrawn                       string
	mirrorCheckTimeout              time.Duration
	proxyCheckTimeout               time.Duration
	mirrorDownloadTimeout           time.Duration
	proxyDownloadTimeout            time.Duration
	stallTimeout                    time.Duration
	fallbackDelay                   time.Duration
}

func newTransport(proxy func(*http.Request) (*url.URL, error)) *http.Transport {
	dialer := &net.Dialer{Timeout: defaultDialTimeout, KeepAlive: 30 * time.Second}
	return &http.Transport{
		DialContext:           dialer.DialContext,
		Proxy:                 proxy,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 12 * time.Second,
		ExpectContinueTimeout: time.Second,
		ForceAttemptHTTP2:     true,
		IdleConnTimeout:       15 * time.Second,
		DisableCompression:    true,
	}
}

func New(key, target string) *Client {
	c := &Client{
		publicKey:             key,
		target:                target,
		checkTimeout:          defaultCheckTotalTimeout,
		mirrorCheckTimeout:    defaultMirrorCheckTimeout,
		proxyCheckTimeout:     defaultProxyCheckTimeout,
		mirrorDownloadTimeout: defaultMirrorDownloadTimeout,
		proxyDownloadTimeout:  defaultProxyDownloadTimeout,
		stallTimeout:          defaultDownloadStallTimeout,
		fallbackDelay:         defaultFallbackDelay,
	}
	c.http = &http.Client{Transport: newTransport(http.ProxyFromEnvironment), CheckRedirect: redirect}
	return c
}

// WithProxy is configured before the first request. The core dials the selected
// outbound directly, so a DIRECT rule cannot silently replace the proxy path.
func (c *Client) WithProxy(only bool, dial func(context.Context, string, string) (net.Conn, error)) *Client {
	if dial == nil && !only {
		return c
	}
	c.Close()
	c.proxyOnly = only
	c.http, c.direct = nil, nil
	if dial != nil {
		tr := newTransport(nil)
		tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := dial(ctx, network, addr)
			if err != nil && ctx.Err() == nil {
				var networkErr net.Error
				if !errors.As(err, &networkErr) {
					return nil, errProxyDial
				}
			}
			return conn, err
		}
		c.http = &http.Client{Transport: tr, CheckRedirect: redirect}
		if !only {
			c.direct = &http.Client{Transport: newTransport(nil), CheckRedirect: redirect}
		}
	}
	return c
}

func (c *Client) routeError() error {
	if c.proxyOnly && c.http == nil {
		return errors.New("请先连接代理，再检查或下载更新")
	}
	return nil
}

func (c *Client) Close() {
	if c.http != nil {
		c.http.CloseIdleConnections()
	}
	if c.direct != nil {
		c.direct.CloseIdleConnections()
	}
}

func doGet(ctx context.Context, client *http.Client, addr string, offset int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil || !officialUpdateURL(req.URL) {
		return nil, errInvalidURL
	}
	req.Header.Set("User-Agent", "YouYu Desktop")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
	}
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var op *net.OpError
		if errors.As(err, &op) && op.Op == "proxyconnect" {
			if tr, ok := client.Transport.(*http.Transport); ok && tr.Proxy != nil {
				return nil, errEnvironmentProxy
			}
		}
		if errors.Is(err, errProxyDial) {
			return nil, errProxyDial
		}
		if errors.Is(err, errInvalidURL) {
			return nil, errInvalidURL
		}
		var timed interface{ Timeout() bool }
		if errors.As(err, &timed) && timed.Timeout() {
			return nil, errCheckTimeout
		}
		var dial *net.OpError
		if errors.As(err, &dial) {
			return nil, errTarget
		}
		return nil, errConnect
	}
	if offset > 0 && res.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		res.Body.Close()
		return nil, errDamaged
	}
	if res.StatusCode != http.StatusOK && !(offset > 0 && res.StatusCode == http.StatusPartialContent) {
		res.Body.Close()
		if res.StatusCode == http.StatusGone && req.URL.Host == "github.com" && strings.HasPrefix(req.URL.Path, githubLatest) && (res.Request == nil || res.Request.URL.Host == "github.com") {
			return nil, errWithdrawn
		}
		return nil, responseStatus(res.StatusCode)
	}
	return res, nil
}

type Offer struct{ release Release }

func (o Offer) Release() Release {
	r := o.release
	if r.Delta != nil {
		p := *r.Delta
		r.Delta = &p
	}
	r.Deltas = append([]ContentDelta(nil), r.Deltas...)
	return r
}

// FullOnly preserves the signed release and tunnel grant for one retry if
// the platform couldn't stage a verified content archive.
func (o Offer) FullOnly() Offer {
	o.release.Delta, o.release.Deltas = nil, nil
	return o
}

// VerifyOffer validates a signed release descriptor before constructing an Offer.
func VerifyOffer(r Release, key, target, current string) (*Offer, error) {
	if !bundle.ValidVersion(current) {
		return nil, errors.New("当前版本无效")
	}
	if !r.Authentic(key, target) {
		return nil, errBadFeed
	}
	if !bundle.Newer(r.Version, current) {
		return nil, nil
	}
	if !r.validDelta(key, current) {
		r.Delta = nil
	} else {
		copy := *r.Delta
		r.Delta = &copy
	}
	p := r.contentFor(key, current)
	r.Deltas = nil
	if p != nil {
		r.Deltas = []ContentDelta{*p}
	}
	return &Offer{release: r}, nil
}

func (c *Client) readFeed(ctx context.Context, client *http.Client, addr, current, minimum string) (*Offer, error) {
	res, err := doGet(ctx, client, addr, 0)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 16385))
	var feed struct {
		Release
		Patch   json.RawMessage `json:"delta"`
		Content json.RawMessage `json:"deltas"`
	}
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errFeedRead
	}
	if len(body) > 16384 || json.Unmarshal(body, &feed) != nil {
		return nil, errBadFeed
	}
	// An optional, malformed delta must never hide a valid full update.
	var patch Delta
	if json.Unmarshal(feed.Patch, &patch) == nil {
		feed.Release.Delta = &patch
	}
	var items []ContentDelta
	if json.Unmarshal(feed.Content, &items) == nil {
		feed.Release.Deltas = items
	}
	offer, err := VerifyOffer(feed.Release, c.publicKey, c.target, current)
	if err == nil && bundle.Newer(minimum, feed.Version) {
		return nil, errBehind
	}
	return offer, err
}
