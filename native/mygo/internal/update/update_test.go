package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type testRoute struct {
	dest      *url.URL
	transport http.RoundTripper
}

func (r testRoute) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host != "github.com" || req.URL.Scheme != "https" {
		return nil, errors.New("invalid destination")
	}
	q := req.Clone(req.Context())
	q.URL.Host = r.dest.Host
	return r.transport.RoundTrip(q)
}

func TestSignedUpdateOverLocalTLS(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	const payload = "an isolated download"
	for _, target := range []string{bundle.Windows, bundle.Mac} {
		t.Run(target, func(t *testing.T) {
			desc := Release{Version: "2.0.11", Target: target, Size: int64(len(payload)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(payload)))}
			desc.URL = releases + "/download/v" + desc.Version + "/" + desc.Filename()
			desc.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, desc.signedBytes()))
			var mode atomic.Int32
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/fishknowsss/YouYu/releases/latest/download/latest-" + target + ".json":
					copy := desc
					switch mode.Load() {
					case 1:
						copy.Version = "9.9.9"
					case 2:
						copy.Size++
					case 3:
						copy.URL = "https://example.test/fake"
					case 4:
						copy.Target = "other"
					case 5:
						copy.Signature = "bad"
					case 6:
						http.Redirect(w, r, "http://127.0.0.1/secret", http.StatusFound)
						return
					}
					_ = json.NewEncoder(w).Encode(copy)
				case "/fishknowsss/YouYu/releases/download/v2.0.11/" + desc.Filename():
					w.(http.Flusher).Flush()
					switch mode.Load() {
					case 7:
						io.WriteString(w, payload+"x")
					case 8:
						io.WriteString(w, payload[2:])
					case 9:
						io.WriteString(w, strings.Repeat("x", len(payload)))
					default:
						io.WriteString(w, payload)
					}
				default:
					http.NotFound(w, r)
				}
			}))
			defer server.Close()
			dest, _ := url.Parse(server.URL)
			c := New(base64.StdEncoding.EncodeToString(pub), target)
			defer c.Close()
			c.http.Transport = testRoute{dest, server.Client().Transport}
			for i := int32(1); i <= 6; i++ {
				mode.Store(i)
				if item, e := c.Check(t.Context(), "2.0.1"); item != nil || e == nil || strings.Contains(e.Error(), "secret") {
					t.Fatal("untrusted metadata", i, e)
				}
			}
			mode.Store(0)
			for _, v := range []string{"2.0.11", "2.0.12"} {
				if item, e := c.Check(t.Context(), v); item != nil || e != nil {
					t.Fatal("downgrade", e)
				}
			}
			item, err := c.Check(t.Context(), "2.0.9")
			if err != nil || item == nil || !reflect.DeepEqual(item.Release(), desc) {
				t.Fatal(err)
			}
			dir := t.TempDir()
			for _, k := range []string{"TEMP", "TMP", "TMPDIR"} {
				t.Setenv(k, dir)
			}
			for i := int32(7); i <= 9; i++ {
				mode.Store(i)
				if f, e := c.Download(t.Context(), *item, nil); f != nil || e == nil {
					t.Fatal("damaged payload", i, e)
				}
				if list, e := os.ReadDir(dir); e != nil || len(list) != 0 {
					t.Fatal("leaked staging", list, e)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if _, e := c.Download(ctx, *item, nil); !errors.Is(e, context.Canceled) {
				t.Fatal(e)
			}
			mode.Store(0)
			var progress int64
			f, err := c.Download(t.Context(), *item, func(n, total int64) {
				if total != desc.Size {
					t.Error(total)
				}
				progress = n
			})
			if err != nil {
				t.Fatal(err)
			}
			defer f.Remove()
			data, err := os.ReadFile(f.Path)
			if err != nil || string(data) != payload || progress != desc.Size || filepath.Base(f.Path) != desc.Filename() {
				t.Fatal("incomplete")
			}
		})
	}
}

func TestMirrorPreferredOverGitHub(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	const payload = "mirror download payload"
	desc := Release{Version: "2.0.12", Target: bundle.Windows, Size: int64(len(payload)), SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(payload)))}
	desc.URL = releases + "/download/v" + desc.Version + "/" + desc.Filename()
	desc.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, desc.signedBytes()))
	var mirrorHits atomic.Int32
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mirrorHits.Add(1)
		switch r.URL.Path {
		case "/latest/latest-windows-x64.json":
			_ = json.NewEncoder(w).Encode(desc)
		case "/v2.0.12/" + desc.Filename():
			_, _ = io.WriteString(w, payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	dest, _ := url.Parse(server.URL)
	c := New(base64.StdEncoding.EncodeToString(pub), bundle.Windows)
	defer c.Close()
	c.http.Transport = mirrorRoute{dest, server.Client().Transport}
	offer, err := c.Check(t.Context(), "2.0.5")
	if err != nil || offer == nil || !reflect.DeepEqual(offer.Release(), desc) {
		t.Fatalf("mirror check failed: offer=%v err=%v", offer, err)
	}
	f, err := c.Download(t.Context(), *offer, nil)
	if err != nil {
		t.Fatalf("mirror download failed: %v", err)
	}
	defer f.Remove()
	if mirrorHits.Load() != 2 {
		t.Fatalf("expected 2 mirror requests, got %d", mirrorHits.Load())
	}
}

type mirrorRoute struct {
	dest      *url.URL
	transport http.RoundTripper
}

func (r mirrorRoute) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host != "dl.fishknowsss.com" || req.URL.Scheme != "https" {
		return nil, errors.New("unexpected fallback to non-mirror host: " + req.URL.Host)
	}
	q := req.Clone(req.Context())
	q.URL.Host = r.dest.Host
	return r.transport.RoundTrip(q)
}

type splitHostRoute struct {
	mirrorDest, githubDest *url.URL
	mirrorTR, githubTR     http.RoundTripper
}

func (r splitHostRoute) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Scheme != "https" {
		return nil, errors.New("invalid scheme")
	}
	q := req.Clone(req.Context())
	switch req.URL.Host {
	case "dl.fishknowsss.com":
		q.URL.Host = r.mirrorDest.Host
		return r.mirrorTR.RoundTrip(q)
	case "github.com":
		q.URL.Host = r.githubDest.Host
		return r.githubTR.RoundTrip(q)
	default:
		return nil, errors.New("unexpected host: " + req.URL.Host)
	}
}

func signedTestRelease(t *testing.T, target, version, payload string) (string, Release) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	desc := Release{
		Version: version,
		Target:  target,
		Size:    int64(len(payload)),
		SHA256:  fmt.Sprintf("%x", sha256.Sum256([]byte(payload))),
	}
	desc.URL = releases + "/download/v" + desc.Version + "/" + desc.Filename()
	desc.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, desc.signedBytes()))
	return base64.StdEncoding.EncodeToString(pub), desc
}

func TestFallbackOnCorrupt200SignatureAndTruncatedDownload(t *testing.T) {
	const payload = "authentic-release-binary-payload"
	pub, desc := signedTestRelease(t, bundle.Mac, "2.1.1", payload)

	var mirrorCheckMode, mirrorDownloadMode atomic.Int32
	var mirrorHits, githubHits atomic.Int32

	mirrorSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mirrorHits.Add(1)
		switch r.URL.Path {
		case "/latest/latest-mac-arm64.json":
			switch mirrorCheckMode.Load() {
			case 0:
				_, _ = io.WriteString(w, "<html>captive portal 200</html>")
			case 1:
				bad := desc
				bad.Signature = base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))
				_ = json.NewEncoder(w).Encode(bad)
			}
		case "/v2.1.1/" + desc.Filename():
			switch mirrorDownloadMode.Load() {
			case 0:
				// HTTP 200 with wrong SHA-256 (same size).
				_, _ = io.WriteString(w, strings.Repeat("Z", len(payload)))
			case 1:
				// HTTP 200 with truncated body.
				w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
				_, _ = io.WriteString(w, payload[:8])
			case 2:
				// HTTP 200 with mismatched Content-Length header.
				w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)+10))
				_, _ = io.WriteString(w, payload)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer mirrorSrv.Close()

	githubSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		githubHits.Add(1)
		switch r.URL.Path {
		case "/fishknowsss/YouYu/releases/latest/download/latest-mac-arm64.json":
			_ = json.NewEncoder(w).Encode(desc)
		case "/fishknowsss/YouYu/releases/download/v2.1.1/" + desc.Filename():
			_, _ = io.WriteString(w, payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer githubSrv.Close()

	mDest, _ := url.Parse(mirrorSrv.URL)
	gDest, _ := url.Parse(githubSrv.URL)
	c := New(pub, bundle.Mac)
	defer c.Close()
	c.http.Transport = splitHostRoute{mDest, gDest, mirrorSrv.Client().Transport, githubSrv.Client().Transport}

	for _, mode := range []int32{0, 1} {
		mirrorCheckMode.Store(mode)
		offer, err := c.Check(t.Context(), "2.1.0")
		if err != nil || offer == nil || !reflect.DeepEqual(offer.Release(), desc) {
			t.Fatalf("check mode %d did not fall back to GitHub: offer=%v err=%v", mode, offer, err)
		}
	}

	offer, err := VerifyOffer(desc, pub, bundle.Mac, "2.1.0")
	if err != nil || offer == nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, k := range []string{"TEMP", "TMP", "TMPDIR"} {
		t.Setenv(k, dir)
	}
	for _, mode := range []int32{0, 1, 2} {
		mirrorDownloadMode.Store(mode)
		f, err := c.Download(t.Context(), *offer, nil)
		if err != nil {
			t.Fatalf("download mode %d did not fall back to GitHub: %v", mode, err)
		}
		got, readErr := os.ReadFile(f.Path)
		_ = f.Remove()
		if readErr != nil || string(got) != payload {
			t.Fatalf("download mode %d payload mismatch: %q %v", mode, got, readErr)
		}
		if entries, e := os.ReadDir(dir); e != nil || len(entries) != 0 {
			t.Fatalf("download mode %d leaked temp dir: %v %v", mode, entries, e)
		}
	}
	if mirrorHits.Load() < 5 || githubHits.Load() < 5 {
		t.Fatalf("expected both mirror and github hits: mirror=%d github=%d", mirrorHits.Load(), githubHits.Load())
	}
}

func TestMirrorSubBudgetAndMidStreamStallFallback(t *testing.T) {
	const payload = "fast-github-fallback-after-mirror-stall"
	pub, desc := signedTestRelease(t, bundle.Windows, "2.1.1", payload)

	mirrorSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest/latest-windows-x64.json":
			// Hang until request context is canceled by the short mirror sub-budget.
			<-r.Context().Done()
		case "/v2.1.1/" + desc.Filename():
			// Send 4 bytes then stall mid-stream.
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(payload)))
			_, _ = io.WriteString(w, payload[:4])
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			<-r.Context().Done()
		default:
			http.NotFound(w, r)
		}
	}))
	defer mirrorSrv.Close()

	githubSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/fishknowsss/YouYu/releases/latest/download/latest-windows-x64.json":
			_ = json.NewEncoder(w).Encode(desc)
		case "/fishknowsss/YouYu/releases/download/v2.1.1/" + desc.Filename():
			_, _ = io.WriteString(w, payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer githubSrv.Close()

	mDest, _ := url.Parse(mirrorSrv.URL)
	gDest, _ := url.Parse(githubSrv.URL)
	c := New(pub, bundle.Windows)
	defer c.Close()
	c.checkTimeout = 3 * time.Second
	c.mirrorCheckTimeout = 120 * time.Millisecond
	c.mirrorDownloadTimeout = 2 * time.Second
	c.stallTimeout = 120 * time.Millisecond
	c.http.Transport = splitHostRoute{mDest, gDest, mirrorSrv.Client().Transport, githubSrv.Client().Transport}

	start := time.Now()
	offer, err := c.Check(t.Context(), "2.1.0")
	if err != nil || offer == nil {
		t.Fatalf("slow mirror should have fallen back to github: %v", err)
	}
	if time.Since(start) > 1500*time.Millisecond {
		t.Fatalf("slow mirror ate too much budget on Check: %v", time.Since(start))
	}

	dlStart := time.Now()
	f, err := c.Download(t.Context(), *offer, nil)
	if err != nil {
		t.Fatalf("stalled mirror download should have fallen back to github: %v", err)
	}
	defer f.Remove()
	if time.Since(dlStart) > 1500*time.Millisecond {
		t.Fatalf("stalled mirror ate too much budget on Download: %v", time.Since(dlStart))
	}
	if got, err := os.ReadFile(f.Path); err != nil || string(got) != payload {
		t.Fatalf("unexpected fallback payload: %q %v", got, err)
	}
}

func TestDeadAndHangingLocalProxyFallbackToDirect(t *testing.T) {
	const payload = "direct-fallback-after-dead-proxy"
	pub, desc := signedTestRelease(t, bundle.Windows, "2.1.1", payload)

	directSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest/latest-windows-x64.json":
			_ = json.NewEncoder(w).Encode(desc)
		case "/v2.1.1/" + desc.Filename():
			_, _ = io.WriteString(w, payload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer directSrv.Close()
	dDest, _ := url.Parse(directSrv.URL)

	// Subcase 1: Closed local proxy port (immediate connection refused).
	closedLn, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	dial := func(addr net.Addr) func(context.Context, string, string) (net.Conn, error) {
		return func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, addr.String())
		}
	}
	_ = closedLn.Close()

	c := New(pub, bundle.Windows).WithProxy(false, dial(closedLn.Addr()))
	defer c.Close()
	if c.direct == nil {
		t.Fatal("expected direct fallback client when proxy port is configured")
	}
	c.direct.Transport = mirrorRoute{dDest, directSrv.Client().Transport}

	offer, err := c.Check(t.Context(), "2.1.0")
	if err != nil || offer == nil || !reflect.DeepEqual(offer.Release(), desc) {
		t.Fatalf("dead local proxy did not fall back to direct on Check: %v", err)
	}
	f, err := c.Download(t.Context(), *offer, nil)
	if err != nil {
		t.Fatalf("dead local proxy did not fall back to direct on Download: %v", err)
	}
	defer f.Remove()

	// Subcase 2: Blackhole local proxy (accepts TCP connection and never replies).
	hangLn, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer hangLn.Close()
	stopHang := make(chan struct{})
	defer close(stopHang)
	go func() {
		for {
			conn, err := hangLn.Accept()
			if err != nil {
				return
			}
			go func(nc net.Conn) {
				defer nc.Close()
				<-stopHang
			}(conn)
		}
	}()

	c2 := New(pub, bundle.Windows).WithProxy(false, dial(hangLn.Addr()))
	defer c2.Close()
	c2.checkTimeout = 3 * time.Second
	c2.mirrorCheckTimeout = 100 * time.Millisecond
	c2.proxyCheckTimeout = 100 * time.Millisecond
	c2.mirrorDownloadTimeout = 100 * time.Millisecond
	c2.proxyDownloadTimeout = 100 * time.Millisecond
	c2.direct.Transport = mirrorRoute{dDest, directSrv.Client().Transport}

	offer2, err := c2.Check(t.Context(), "2.1.0")
	if err != nil || offer2 == nil {
		t.Fatalf("hanging local proxy did not fall back to direct on Check: %v", err)
	}
	dlCtx, dlCancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer dlCancel()
	f2, err := c2.Download(dlCtx, *offer2, nil)
	if err != nil {
		t.Fatalf("hanging local proxy did not fall back to direct on Download: %v", err)
	}
	defer f2.Remove()
}

func TestSignedTunnelSuccessor(t *testing.T) {
	pub, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	key := base64.StdEncoding.EncodeToString(pub)
	r := Release{Version: "2.4.2", Target: bundle.Mac, Size: 4, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte("test"))), TunnelHost: strings.Repeat("a", 40), TunnelHelper: strings.Repeat("b", 40)}
	r.URL = releases + "/download/v" + r.Version + "/" + r.Filename()
	r.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(private, r.signedBytes()))
	if r.TunnelSuccessor(key, r.TunnelHelper) != "" {
		t.Fatal("unsigned grant")
	}
	msg := fmt.Appendf(nil, "YouYu TUN grant v1\n%s\n%s\n%s\n", r.SHA256, r.TunnelHost, r.TunnelHelper)
	r.TunnelSignature = base64.StdEncoding.EncodeToString(ed25519.Sign(private, msg))
	if r.TunnelSuccessor(key, r.TunnelHelper) != r.TunnelHost || r.TunnelSuccessor(key, strings.Repeat("c", 40)) != "" {
		t.Fatal("wrong helper binding")
	}
	for _, field := range []*string{&r.TunnelHost, &r.Signature, &r.SHA256, &r.TunnelSignature} {
		prev := *field
		*field = strings.Repeat("d", len(prev))
		if r.TunnelSuccessor(key, r.TunnelHelper) != "" {
			t.Fatal("altered grant accepted")
		}
		*field = prev
	}
}
