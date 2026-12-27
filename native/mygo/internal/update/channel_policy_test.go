package update

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

const testAsset = "https://release-assets.githubusercontent.com/github-production-release-asset/1226371579/22337931-fcfb-4aef-8cd5-c066580198bf?sig=fixture"

type rejectTransport struct{ t *testing.T }

func (r rejectTransport) RoundTrip(q *http.Request) (*http.Response, error) {
	r.t.Fatalf("disallowed request to %s", q.URL.Host)
	return nil, nil
}

func TestChannelRequestsStayOnOfficialAssets(t *testing.T) {
	feed := releases + "/latest/download/latest-windows-x64.json"
	versioned := releases + "/download/v2.4.7/latest-windows-x64.json"
	file := releases + "/download/v2.4.7/YouYu-2.4.7-x64.exe"
	patch := (Release{Delta: &Delta{SHA256: strings.Repeat("a", 64), Size: 2144}}).patchURLs()
	request := func(addr string) *http.Request {
		t.Helper()
		q, e := http.NewRequest("GET", addr, nil)
		if e != nil {
			t.Fatal(e)
		}
		return q
	}
	client := &http.Client{Transport: rejectTransport{t}}
	for _, addr := range []string{
		"https://127.0.0.1/private", "https://github.com:8080/fishknowsss/YouYu/releases/latest/download/latest-windows-x64.json",
		"https://dl.fishknowsss.com/rulesets/geosite.mrs", "https://youyu.fishknowsss.com/updates/../test",
		"https://fishknowsss.github.io/other/updates/" + strings.Repeat("a", 64) + "-2144.yyd",
		"https://github.com.example/fishknowsss/YouYu/releases/latest/download/latest-windows-x64.json",
		strings.Replace(patch[0], "-2144.", "-16777217.", 1), strings.Replace(patch[1], "/updates/", "/downloads/", 1),
		file + "?other=1", file + "#token", strings.Replace(file, "2.4.7", "2.4.6", 1), strings.Replace(file, "/YouYu/", "/Other/", 1),
		strings.Replace(file, "github.com", "user@github.com", 1), strings.Replace(file, "/YouYu/", "/%59ouYu/", 1), testAsset,
	} {
		if _, e := doGet(t.Context(), client, addr, 0); e == nil {
			t.Fatalf("accepted invalid channel %s", addr)
		}
	}
	for _, pair := range [][2]string{
		{feed, strings.Replace(versioned, "-windows-x64", "-mac-arm64", 1)},
		{feed, strings.Replace(versioned, "/YouYu/", "/Other/", 1)},
		{feed, file}, {file, feed}, {file, "https://10.0.0.1/token"},
		{file, strings.Replace(testAsset, "1226371579", "123", 1)},
		{file, strings.Replace(testAsset, "https:", "http:", 1)},
		{file, strings.Replace(testAsset, ".com/", ".com:8443/", 1)},
		{file, strings.Replace(testAsset, ".com/", ".com.local/", 1)},
		{file, strings.Replace(testAsset, "release-assets", "user@release-assets", 1)},
		{patch[0], testAsset}, {patch[1], feed}, {downloadMirror + "/latest/latest-windows-x64.json", testAsset},
	} {
		if redirect(request(pair[1]), []*http.Request{request(pair[0])}) == nil {
			t.Fatalf("accepted redirect %v", pair)
		}
	}
}

func TestProxyOnlyChannel(t *testing.T) {
	const payload = "verified update package"
	key, desc := signedTestRelease(t, bundle.Windows, "2.4.7", payload)
	disabled := New(key, desc.Target).WithProxy(true, nil)
	defer disabled.Close()
	if disabled.routeError() == nil {
		t.Fatal("missing proxy accepted")
	}
	if o, e := disabled.Check(t.Context(), "2.4.6"); o != nil || e == nil {
		t.Fatal("strict mode allowed a missing proxy")
	}
	if file, e := disabled.Download(t.Context(), Offer{desc}, nil); file != nil || e == nil {
		t.Fatal("download allowed a missing proxy")
	}
	var hits atomic.Int32
	const latest = "latest-windows-x64.json"
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Referer() != "" {
			t.Error("leaked referer")
		}
		switch r.Host {
		case "dl.fishknowsss.com":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "github.com":
			if strings.Contains(r.URL.Path, "/latest/download/") {
				http.Redirect(w, r, releases+"/download/v2.4.7/"+latest, 302)
				return
			}
			dest := testAsset
			if strings.HasSuffix(r.URL.Path, ".exe") {
				dest = strings.Replace(dest, "22337931", "02337931", 1)
			}
			http.Redirect(w, r, dest, 302)
		case "release-assets.githubusercontent.com":
			hits.Add(1)
			if strings.Contains(r.URL.Path, "22337931") {
				_ = json.NewEncoder(w).Encode(desc)
			} else if r.Header.Get("Range") == "bytes=4-" {
				serveSuffix(w, payload, 4)
			} else {
				_, _ = io.WriteString(w, payload)
			}
		default:
			t.Errorf("unexpected host %s", r.Host)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	c := New(key, desc.Target).WithProxy(true, func(ctx context.Context, network, addr string) (net.Conn, error) {
		switch addr {
		case "dl.fishknowsss.com:443", "github.com:443", "release-assets.githubusercontent.com:443":
		default:
			t.Errorf("unexpected proxy target %s", addr)
		}
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	})
	defer c.Close()
	transport := c.http.Transport.(*http.Transport)
	if c.direct != nil || transport.Proxy != nil || transport.DialContext == nil {
		t.Fatal("strict mode must only use the supplied proxy dialer")
	}
	transport.TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	transport.TLSClientConfig.ServerName = "127.0.0.1"
	o, e := c.Check(t.Context(), "2.4.6")
	if o == nil || e != nil || o.Release().SHA256 != desc.SHA256 {
		t.Fatal(e)
	}
	requireDownload(t, c, desc, payload)
	res, e := doGet(t.Context(), c.http, desc.URL, 4)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	got, e := io.ReadAll(res.Body)
	if hits.Load() != 3 || e != nil || res.StatusCode != 206 || string(got) != payload[4:] {
		t.Fatal("redirected range failed", hits.Load(), e)
	}
}

func TestStrictUpdateWithBrokenProxy(t *testing.T) {
	key, desc := signedTestRelease(t, bundle.Mac, "2.4.7", "payload")
	var attempts atomic.Int32
	c := New(key, desc.Target).WithProxy(true, func(context.Context, string, string) (net.Conn, error) {
		attempts.Add(1)
		return nil, errors.New("offline")
	})
	defer c.Close()
	if c.direct != nil || c.http.Transport.(*http.Transport).Proxy != nil {
		t.Fatal("strict mode could bypass a failed proxy")
	}
	if o, e := c.Check(t.Context(), "2.4.6"); e == nil || o != nil || attempts.Load() != 2 {
		t.Fatal("proxy checks", attempts.Load(), e)
	}
	attempts.Store(0)
	if file, e := c.Download(t.Context(), Offer{desc}, nil); file != nil || e == nil || attempts.Load() < 2 {
		t.Fatal("proxy downloads", attempts.Load(), e)
	}
}

func TestStrictFallbackResumesPatchThenVerifiesFullPackage(t *testing.T) {
	full := strings.Repeat("complete", 65536)
	patch := "signed-but-unusable"
	key, release := signPair(t, []byte(full), []byte(patch))
	var requests atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch requests.Add(1) {
		case 1:
			if q.Host != "youyu.fishknowsss.com" || q.Header.Get("Range") != "bytes=6-" {
				t.Error("missing patch checkpoint", q.Host, q.Header.Get("Range"))
			}
			serveSuffix(w, patch, 6)
		case 2:
			if q.Host != "dl.fishknowsss.com" || q.Header.Get("Range") != "" {
				t.Error("patch offset leaked to full download")
			}
			_, _ = io.WriteString(w, strings.Repeat("!", len(full)))
		case 3:
			if q.Host != "github.com" || q.Header.Get("Range") != "" {
				t.Error("corrupt full package reused")
			}
			_, _ = io.WriteString(w, full)
		default:
			t.Error("unexpected retry")
			w.WriteHeader(http.StatusBadGateway)
		}
	}))
	defer srv.Close()
	c := New(key, release.Target).WithProxy(true, func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}).ForInstallation(release.Delta.From, t.TempDir(), filepath.Join(t.TempDir(), "cache"))
	defer c.Close()
	tr := c.http.Transport.(*http.Transport)
	tr.TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	tr.TLSClientConfig.ServerName = "127.0.0.1"
	part, err := openResume(t.Context(), c.cacheDir, Release{Size: release.Delta.Size, SHA256: release.Delta.SHA256})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = part.file.WriteString(patch[:6]); err != nil {
		t.Fatal(err)
	}
	if err = part.close(true); err != nil {
		t.Fatal(err)
	}
	f, err := c.Download(t.Context(), Offer{release}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Remove()
	if c.direct != nil || requests.Load() != 3 || verifyFile(t.Context(), f.Path, release) != nil {
		t.Fatal("incorrect proxy-only fallback", requests.Load())
	}
}
