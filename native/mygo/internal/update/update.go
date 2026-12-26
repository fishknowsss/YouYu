// Package update handles the public software channel. It has no dependency on
// identity, registration, usage reporting or subscription storage.
package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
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
	defaultMirrorDownloadTimeout = 90 * time.Second
	defaultProxyDownloadTimeout  = 150 * time.Second
	defaultDownloadStallTimeout  = 15 * time.Second
)

type Release struct {
	Target          string `json:"target"`
	Version         string `json:"version"`
	URL             string `json:"url"`
	Size            int64  `json:"size"`
	SHA256          string `json:"sha256"`
	Signature       string `json:"metadataSignature"`
	TunnelHost      string `json:"tunnelHost,omitempty"`
	TunnelHelper    string `json:"tunnelHelper,omitempty"`
	TunnelSignature string `json:"tunnelSignature,omitempty"`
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
	publicKey, target     string
	http                  *http.Client
	direct                *http.Client
	checkTimeout          time.Duration
	mirrorCheckTimeout    time.Duration
	proxyCheckTimeout     time.Duration
	mirrorDownloadTimeout time.Duration
	proxyDownloadTimeout  time.Duration
	stallTimeout          time.Duration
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

func New(key, target string, port int) *Client {
	c := &Client{
		publicKey:             key,
		target:                target,
		checkTimeout:          defaultCheckTotalTimeout,
		mirrorCheckTimeout:    defaultMirrorCheckTimeout,
		proxyCheckTimeout:     defaultProxyCheckTimeout,
		mirrorDownloadTimeout: defaultMirrorDownloadTimeout,
		proxyDownloadTimeout:  defaultProxyDownloadTimeout,
		stallTimeout:          defaultDownloadStallTimeout,
	}
	if port > 0 && port <= 65535 {
		proxyURL := &url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port)}
		c.http = &http.Client{Transport: newTransport(http.ProxyURL(proxyURL)), CheckRedirect: redirect}
		c.direct = &http.Client{Transport: newTransport(nil), CheckRedirect: redirect}
	} else {
		c.http = &http.Client{Transport: newTransport(http.ProxyFromEnvironment), CheckRedirect: redirect}
	}
	return c
}

func redirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 || req.URL.Scheme != "https" || req.URL.User != nil || req.URL.Host == "" {
		return errors.New("更新地址无效")
	}
	req.Header.Del("Referer")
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

func (c *Client) downloadRoutes(mirrorURL, originURL string) []routeAttempt {
	if c.direct != nil {
		return []routeAttempt{
			{client: c.http, url: mirrorURL, budget: c.mirrorDownloadTimeout},
			{client: c.http, url: originURL, budget: c.proxyDownloadTimeout},
			{client: c.direct, url: mirrorURL, budget: c.mirrorDownloadTimeout},
			{client: c.direct, url: originURL, budget: 0},
		}
	}
	return []routeAttempt{
		{client: c.http, url: mirrorURL, budget: c.mirrorDownloadTimeout},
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

func doGet(ctx context.Context, client *http.Client, addr string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return nil, errors.New("更新地址无效")
	}
	req.Header.Set("User-Agent", "YouYu Desktop")
	res, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("无法连接更新服务")
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, errors.New("更新文件暂不可用")
	}
	return res, nil
}

type Offer struct{ release Release }

func (o Offer) Release() Release { return o.release }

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
	return &Offer{release: r}, nil
}

func (c *Client) checkOnce(ctx context.Context, client *http.Client, addr, current string) (*Offer, error) {
	res, err := doGet(ctx, client, addr)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 16385))
	var r Release
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("更新信息读取失败")
	}
	if len(body) > 16384 || json.Unmarshal(body, &r) != nil {
		return nil, errors.New("更新信息签名无效")
	}
	return VerifyOffer(r, c.publicKey, c.target, current)
}

func (c *Client) Check(ctx context.Context, current string) (*Offer, error) {
	if !bundle.ValidVersion(current) {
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
	for i, rt := range routes {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		attemptCtx, attemptCancel := withSubBudget(ctx, rt.budget, i < len(routes)-1)
		offer, err := c.checkOnce(attemptCtx, rt.client, rt.url, current)
		attemptCancel()
		if err == nil {
			return offer, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			err = errors.New("连接更新服务超时")
		}
		lastErr = err
	}
	if lastErr == nil {
		return nil, errors.New("无法连接更新服务")
	}
	return nil, lastErr
}

type progressWriter struct {
	total, written int64
	last           time.Time
	report         func(int64, int64)
}

func (p *progressWriter) Write(b []byte) (int, error) {
	p.written += int64(len(b))
	if p.report != nil && p.written <= p.total && (p.written == p.total || time.Since(p.last) >= 150*time.Millisecond) {
		p.last = time.Now()
		p.report(p.written, p.total)
	}
	return len(b), nil
}

type stallReader struct {
	r       io.Reader
	timeout time.Duration
	cancel  context.CancelFunc
	mu      sync.Mutex
	timer   *time.Timer
	stopped bool
}

func newStallReader(r io.Reader, timeout time.Duration, cancel context.CancelFunc) *stallReader {
	sr := &stallReader{r: r, timeout: timeout, cancel: cancel}
	if timeout > 0 && cancel != nil {
		sr.timer = time.AfterFunc(timeout, cancel)
	}
	return sr
}

func (s *stallReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if n > 0 && s.timer != nil {
		s.mu.Lock()
		if !s.stopped {
			s.timer.Reset(s.timeout)
		}
		s.mu.Unlock()
	}
	return n, err
}

func (s *stallReader) Stop() {
	if s.timer == nil {
		return
	}
	s.mu.Lock()
	s.stopped = true
	s.timer.Stop()
	s.mu.Unlock()
}

// File owns a private temporary directory until handed to the installer.
type File struct {
	Path string
	dir  string
}

func (f *File) Remove() error { return os.RemoveAll(f.dir) }

func (c *Client) downloadOnce(ctx context.Context, attemptCancel context.CancelFunc, client *http.Client, addr string, r Release, progress func(int64, int64)) (file *File, reported bool, err error) {
	res, err := doGet(ctx, client, addr)
	if err != nil {
		return nil, false, err
	}
	defer res.Body.Close()
	bad := errors.New("更新文件不完整或已损坏")
	if res.ContentLength >= 0 && res.ContentLength != r.Size {
		return nil, false, bad
	}
	dir, err := os.MkdirTemp("", "YouYu-update-")
	if err != nil {
		return nil, false, errors.New("无法创建更新目录")
	}
	dest := &File{Path: filepath.Join(dir, r.Filename()), dir: dir}
	defer func() {
		if err != nil {
			_ = dest.Remove()
		}
	}()
	f, err := os.OpenFile(dest.Path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, false, errors.New("无法写入更新目录")
	}
	h := sha256.New()
	wrappedProgress := func(n, total int64) {
		reported = true
		if progress != nil {
			progress(n, total)
		}
	}
	counter := progressWriter{total: r.Size, report: wrappedProgress}
	sr := newStallReader(res.Body, c.stallTimeout, attemptCancel)
	defer sr.Stop()
	n, copyErr := io.Copy(io.MultiWriter(f, h, &counter), io.LimitReader(sr, r.Size+1))
	writeErr := errors.Join(copyErr, f.Close())
	if ctx.Err() != nil {
		return nil, reported, ctx.Err()
	}
	if writeErr != nil || n != r.Size || hex.EncodeToString(h.Sum(nil)) != r.SHA256 {
		return nil, reported, bad
	}
	return dest, reported, nil
}

// Download consumes an authenticated release returned by Check. The digest is
// computed in the same pass as the write, before touching the active service.
func (c *Client) Download(ctx context.Context, offer Offer, progress func(int64, int64)) (*File, error) {
	r := offer.release
	if r.Target != c.target || r.Size < 1 {
		return nil, errors.New("没有可用的更新")
	}
	routes := c.downloadRoutes(downloadMirror+"/v"+r.Version+"/"+r.Filename(), r.URL)
	var lastErr error
	for i, rt := range routes {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		attemptCtx, attemptCancel := withSubBudget(ctx, rt.budget, i < len(routes)-1)
		file, reported, err := c.downloadOnce(attemptCtx, attemptCancel, rt.client, rt.url, r, progress)
		attemptCancel()
		if err == nil {
			return file, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if reported && progress != nil && i < len(routes)-1 {
			progress(0, r.Size)
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			err = errors.New("下载更新超时，请稍后重试")
		}
		lastErr = err
	}
	if lastErr == nil {
		return nil, errors.New("无法连接更新服务")
	}
	return nil, lastErr
}
