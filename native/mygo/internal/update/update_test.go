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
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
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
			c := New(base64.StdEncoding.EncodeToString(pub), target, 0)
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
			if err != nil || item == nil || item.Release() != desc {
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
	c := New(base64.StdEncoding.EncodeToString(pub), bundle.Windows, 0)
	defer c.Close()
	c.http.Transport = mirrorRoute{dest, server.Client().Transport}
	offer, err := c.Check(t.Context(), "2.0.5")
	if err != nil || offer == nil || offer.Release() != desc {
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
