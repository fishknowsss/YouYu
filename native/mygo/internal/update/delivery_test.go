package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

type channelRoute struct {
	dest      *url.URL
	transport http.RoundTripper
}

func (r channelRoute) RoundTrip(req *http.Request) (*http.Response, error) {
	switch req.URL.Host {
	case "dl.fishknowsss.com", "github.com", "youyu.fishknowsss.com", "fishknowsss.github.io":
	default:
		return nil, errors.New("unexpected host")
	}
	q := req.Clone(req.Context())
	q.URL.Host = r.dest.Host
	return r.transport.RoundTrip(q)
}

func loopbackClient(t *testing.T, key, target, from, app, cache string, h http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewTLSServer(h)
	t.Cleanup(server.Close)
	dest, _ := url.Parse(server.URL)
	c := New(key, target, 0).ForInstallation(from, app, cache)
	t.Cleanup(c.Close)
	c.http.Transport = channelRoute{dest, server.Client().Transport}
	return c
}

func signPair(t *testing.T, full, patch []byte) (string, Release) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	r := Release{Target: bundle.Mac, Version: "2.4.6", Size: int64(len(full)), SHA256: fmt.Sprintf("%x", sha256.Sum256(full))}
	r.URL = releases + "/download/v" + r.Version + "/" + r.Filename()
	r.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, r.signedBytes()))
	r.Delta = &Delta{From: "2.4.5", Size: int64(len(patch)), SHA256: fmt.Sprintf("%x", sha256.Sum256(patch))}
	r.Delta.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, r.deltaBytes()))
	return base64.StdEncoding.EncodeToString(pub), r
}

func TestOptionalDeltaNeverOverridesFullSignature(t *testing.T) {
	full, patch := bytes.Repeat([]byte("complete"), 32768), []byte("an unusable patch")
	key, r := signPair(t, full, patch)
	from := "2.4.5"
	for _, mode := range []string{"bad-signature", "unavailable", "wrong-version", "bad-size", "corrupt", "unusable", "invalid-json-type", "absent", "cached-full"} {
		t.Run(mode, func(t *testing.T) {
			p := *r.Delta
			feed := r
			feed.Delta = &p
			var expectPatch bool
			switch mode {
			case "bad-signature":
				p.Signature = r.Signature
			case "wrong-version":
				p.From = "2.4.3"
			case "bad-size":
				p.Size++
			case "absent":
				feed.Delta = nil
			case "unavailable", "corrupt", "unusable":
				expectPatch = true
			}
			data, err := json.Marshal(feed)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "invalid-json-type" {
				var fields map[string]any
				if err = json.Unmarshal(data, &fields); err != nil {
					t.Fatal(err)
				}
				fields["delta"] = "bad"
				data, err = json.Marshal(fields)
				if err != nil {
					t.Fatal(err)
				}
			}
			cache := filepath.Join(t.TempDir(), "private")
			if mode == "cached-full" {
				f, err := openResume(t.Context(), cache, r)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = f.file.Write(full); err != nil {
					t.Fatal(err)
				}
				if err = f.close(true); err != nil {
					t.Fatal(err)
				}
			}
			var patches, packages atomic.Int32
			c := loopbackClient(t, key, r.Target, from, t.TempDir(), cache, func(w http.ResponseWriter, q *http.Request) {
				switch {
				case strings.HasSuffix(q.URL.Path, ".json"):
					_, _ = w.Write(data)
				case strings.HasSuffix(q.URL.Path, ".yyd"):
					patches.Add(1)
					if mode == "unavailable" {
						w.WriteHeader(404)
						return
					}
					if mode == "corrupt" {
						_, _ = w.Write(bytes.Repeat([]byte("x"), len(patch)))
						return
					}
					_, _ = w.Write(patch)
				default:
					packages.Add(1)
					_, _ = w.Write(full)
				}
			})
			o, err := c.Check(t.Context(), from)
			if err != nil || o == nil {
				t.Fatal(err)
			}
			f, err := c.Download(t.Context(), *o, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Remove()
			if verifyFile(t.Context(), f.Path, r) != nil || (patches.Load() > 0) != expectPatch || (packages.Load() == 0) != (mode == "cached-full") {
				t.Fatal("unverified result or unexpected source", patches.Load(), packages.Load())
			}
		})
	}
	bad := r
	bad.Size++
	if _, err := VerifyOffer(bad, key, r.Target, from); err == nil {
		t.Fatal("accepted invalid full package")
	}
}

func TestCanceledInstallResumesVerifiedPrefix(t *testing.T) {
	body := strings.Repeat("0123456789abcdef", 65536)
	key, r := signedTestRelease(t, bundle.Windows, "2.4.6", body)
	cache := filepath.Join(t.TempDir(), "resume")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	c := loopbackClient(t, key, r.Target, "2.4.5", "", cache, func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		_, _ = w.Write([]byte(body[:64<<10]))
		w.(http.Flusher).Flush()
		<-req.Context().Done()
	})
	var received int64
	f, err := c.Download(ctx, Offer{r}, func(n, _ int64) { received = n; cancel() })
	if f != nil || !errors.Is(err, context.Canceled) || received <= 0 || !hasPartial(cache, r) {
		t.Fatal(received, err)
	}
	fresh := loopbackClient(t, key, r.Target, "2.4.5", "", cache, func(w http.ResponseWriter, q *http.Request) {
		if q.Header.Get("Range") != fmt.Sprintf("bytes=%d-", received) {
			t.Error("missed checkpoint", q.Header.Get("Range"), received)
		}
		serveSuffix(w, body, int(received))
	})
	requireDownload(t, fresh, r, body)
	if hasPartial(cache, r) {
		t.Fatal("stale prefix after success")
	}
}

func TestRestorePrefersRangeBeforeRestart(t *testing.T) {
	body := strings.Repeat("range", 100000)
	key, desc := signedTestRelease(t, bundle.Windows, "2.4.6", body)
	for _, mode := range []string{"supported", "ignored", "offline"} {
		t.Run(mode, func(t *testing.T) {
			cache := filepath.Join(t.TempDir(), "private")
			p, e := openResume(t.Context(), cache, desc)
			if e != nil {
				t.Fatal(e)
			}
			const offset = 131072
			if _, e = p.file.WriteString(body[:offset]); e != nil {
				t.Fatal(e)
			}
			if e = p.close(true); e != nil {
				t.Fatal(e)
			}
			var calls atomic.Int32
			handler := func(w http.ResponseWriter, q *http.Request) {
				if q.Header.Get("Range") != "bytes=131072-" {
					t.Error("lost the checkpoint")
				}
				if calls.Add(1) == 2 {
					switch mode {
					case "supported":
						serveSuffix(w, body, offset)
						return
					case "offline":
						w.WriteHeader(503)
						return
					}
				}
				_, _ = w.Write([]byte(body))
			}
			c := testSources(t, key, handler, handler).ForInstallation("2.4.5", "", cache)
			requireDownload(t, c, desc, body)
			want := int32(2)
			if mode == "offline" {
				want++
			}
			if calls.Load() != want {
				t.Fatal("unexpected attempts", calls.Load())
			}
		})
	}
}

func TestPatchBudgetAllowsLowSpeedWithoutConsumingFallback(t *testing.T) {
	for _, test := range []struct {
		size      int64
		remaining time.Duration
	}{
		{2300000, 9 * time.Minute},
		{4400000, 12 * time.Minute},
	} {
		ctx, cancel := context.WithTimeout(t.Context(), test.remaining)
		budget := deltaTimeout(ctx, test.size)
		cancel()
		if budget < time.Duration(test.size)*time.Second/(10<<10)+30*time.Second || budget > test.remaining*3/4 {
			t.Fatalf("%d bytes need a bounded transfer and fallback, got %s", test.size, budget)
		}
	}
	short, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if deltaTimeout(short, 16<<20) > 45*time.Second || deltaTimeout(context.Background(), 16<<20) > 10*time.Minute {
		t.Fatal("patch consumed the full update budget")
	}
}
