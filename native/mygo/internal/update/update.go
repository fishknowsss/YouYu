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
	"sync"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

const (
	releases       = "https://github.com/fishknowsss/YouYu/releases"
	downloadMirror = "https://dl.fishknowsss.com"

	defaultDialTimeout           = 8 * time.Second
	defaultCheckTotalTimeout     = 20 * time.Second
	defaultMirrorCheckTimeout    = 5 * time.Second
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
		tr.DialContext = dial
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

type routeAttempt struct {
	client *http.Client
	url    string
	budget time.Duration
}

func (c *Client) checkRoutes(mirrorURL, originURL string) []routeAttempt {
	if c.direct != nil {
		return []routeAttempt{
			{client: c.http, url: mirrorURL, budget: c.mirrorCheckTimeout},
			{client: c.http, url: originURL, budget: c.proxyCheckTimeout},
			{client: c.direct, url: mirrorURL, budget: c.mirrorCheckTimeout},
			{client: c.direct, url: originURL, budget: 0},
		}
	}
	return []routeAttempt{
		{client: c.http, url: mirrorURL, budget: c.mirrorCheckTimeout},
		{client: c.http, url: originURL, budget: 0},
	}
}

func withSubBudget(parent context.Context, capDuration time.Duration, hasNext bool) (context.Context, context.CancelFunc) {
	if !hasNext && capDuration <= 0 {
		return context.WithCancel(parent)
	}
	budget := capDuration
	if deadline, ok := parent.Deadline(); ok {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return context.WithCancel(parent)
		}
		if hasNext {
			// Reserve at least half the remaining budget for subsequent fallback routes.
			share := remaining / 2
			if share < 50*time.Millisecond {
				share = remaining
			}
			if budget <= 0 || share < budget {
				budget = share
			}
		} else if budget <= 0 || remaining < budget {
			budget = remaining
		}
	}
	if budget > 0 {
		return context.WithTimeout(parent, budget)
	}
	return context.WithCancel(parent)
}

func doGet(ctx context.Context, client *http.Client, addr string, offset int64) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil || !officialUpdateURL(req.URL) {
		return nil, errors.New("更新地址无效")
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
		return nil, errors.New("无法连接更新服务")
	}
	if offset > 0 && res.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		res.Body.Close()
		return nil, errDamaged
	}
	if res.StatusCode != http.StatusOK && !(offset > 0 && res.StatusCode == http.StatusPartialContent) {
		res.Body.Close()
		return nil, errors.New("更新文件暂不可用")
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
		return nil, errors.New("更新信息签名无效")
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

func (c *Client) checkOnce(ctx context.Context, client *http.Client, addr, current string) (*Offer, error) {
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
		return nil, errors.New("更新信息读取失败")
	}
	if len(body) > 16384 || json.Unmarshal(body, &feed) != nil {
		return nil, errors.New("更新信息签名无效")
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
	return VerifyOffer(feed.Release, c.publicKey, c.target, current)
}

func (c *Client) Check(ctx context.Context, current string) (*Offer, error) {
	if err := c.routeError(); err != nil {
		return nil, err
	}
	if !bundle.ValidVersion(current) || c.target != bundle.Windows && c.target != bundle.Mac {
		return nil, errors.New("当前版本无效")
	}
	totalTimeout := c.checkTimeout
	if totalTimeout <= 0 {
		totalTimeout = defaultCheckTotalTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, totalTimeout)
	defer cancel()
	feed := "latest-" + c.target + ".json"
	routes := c.checkRoutes(downloadMirror+"/latest/"+feed, releases+"/latest/download/"+feed)
	var lastErr error
	for len(routes) > 0 {
		offer, err := c.checkPair(ctx, current, routes)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err == nil {
			return offer, nil
		}
		lastErr = err
		routes = routes[2:]
	}
	if errors.Is(lastErr, context.DeadlineExceeded) {
		lastErr = errors.New("连接更新服务超时")
	}
	return nil, lastErr
}

// Only race sources on the same path. A live proxy gets both attempts before direct fallback.
func (c *Client) checkPair(parent context.Context, current string, routes []routeAttempt) (*Offer, error) {
	type result struct {
		offer *Offer
		err   error
	}
	results := make(chan result, 2)
	ctx, cancel := context.WithCancel(parent)
	var wg sync.WaitGroup
	defer func() { cancel(); wg.Wait() }()
	start := func(i int) {
		rt := routes[i]
		wg.Go(func() {
			attempt, stop := withSubBudget(ctx, rt.budget, i+1 < len(routes))
			defer stop()
			offer, err := c.checkOnce(attempt, rt.client, rt.url, current)
			results <- result{offer, err}
		})
	}
	start(0)
	timer := time.NewTimer(c.fallbackDelay)
	defer timer.Stop()
	pending := 1
	delay := timer.C
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case res := <-results:
			pending--
			if res.err == nil || pending == 0 && delay == nil {
				return res.offer, res.err
			}
			if pending > 0 {
				continue
			}
		case <-delay:
		}
		delay = nil
		start(1)
		pending++
	}
}
