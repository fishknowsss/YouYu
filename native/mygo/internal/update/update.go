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
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

const (
	releases       = "https://github.com/fishknowsss/YouYu/releases"
	downloadMirror = "https://dl.fishknowsss.com"
)

type Release struct {
	Target    string `json:"target"`
	Version   string `json:"version"`
	URL       string `json:"url"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	Signature string `json:"metadataSignature"`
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

type Client struct {
	publicKey, target string
	http              *http.Client
}

func New(key, target string, port int) *Client {
	tr := &http.Transport{
		Proxy: http.ProxyFromEnvironment, TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: 15 * time.Second,
		ForceAttemptHTTP2: true, IdleConnTimeout: 15 * time.Second, DisableCompression: true,
	}
	if port > 0 && port <= 65535 {
		tr.Proxy = http.ProxyURL(&url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port)})
	}
	return &Client{publicKey: key, target: target, http: &http.Client{Transport: tr, CheckRedirect: redirect}}
}

func redirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 5 || req.URL.Scheme != "https" || req.URL.User != nil || req.URL.Host == "" {
		return errors.New("更新地址无效")
	}
	req.Header.Del("Referer")
	return nil
}

func (c *Client) Close() { c.http.CloseIdleConnections() }

func (c *Client) get(ctx context.Context, addr string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return nil, errors.New("更新地址无效")
	}
	req.Header.Set("User-Agent", "YouYu Desktop")
	res, err := c.http.Do(req)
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

func (c *Client) Check(ctx context.Context, current string) (*Offer, error) {
	if !bundle.ValidVersion(current) {
		return nil, errors.New("当前版本无效")
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	feed := "latest-" + c.target + ".json"
	res, err := c.get(ctx, downloadMirror+"/latest/"+feed)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		res, err = c.get(ctx, releases+"/latest/download/"+feed)
	}
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(io.LimitReader(res.Body, 16385))
	var r Release
	if err != nil || len(body) > 16384 || json.Unmarshal(body, &r) != nil || !r.Authentic(c.publicKey, c.target) {
		return nil, errors.New("更新信息签名无效")
	}
	if !bundle.Newer(r.Version, current) {
		return nil, nil
	}
	return &Offer{release: r}, nil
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

// File owns a private temporary directory until handed to the installer.
type File struct {
	Path string
	dir  string
}

func (f *File) Remove() error { return os.RemoveAll(f.dir) }

// Download consumes an authenticated release returned by Check. The digest is
// computed in the same pass as the write, before touching the active service.
func (c *Client) Download(ctx context.Context, offer Offer, progress func(int64, int64)) (file *File, err error) {
	r := offer.release
	if r.Target != c.target || r.Size < 1 {
		return nil, errors.New("没有可用的更新")
	}
	res, err := c.get(ctx, downloadMirror+"/v"+r.Version+"/"+r.Filename())
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		res, err = c.get(ctx, r.URL)
	}
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	bad := errors.New("更新文件不完整或已损坏")
	if res.ContentLength >= 0 && res.ContentLength != r.Size {
		return nil, bad
	}
	dir, err := os.MkdirTemp("", "YouYu-update-")
	if err != nil {
		return nil, errors.New("无法创建更新目录")
	}
	dest := &File{Path: filepath.Join(dir, r.Filename()), dir: dir}
	defer func() {
		if err != nil {
			_ = dest.Remove()
		}
	}()
	f, err := os.OpenFile(dest.Path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return nil, errors.New("无法写入更新目录")
	}
	h := sha256.New()
	counter := progressWriter{total: r.Size, report: progress}
	n, copyErr := io.Copy(io.MultiWriter(f, h, &counter), io.LimitReader(res.Body, r.Size+1))
	writeErr := errors.Join(copyErr, f.Close())
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if writeErr != nil || n != r.Size || hex.EncodeToString(h.Sum(nil)) != r.SHA256 {
		return nil, bad
	}
	return dest, nil
}
