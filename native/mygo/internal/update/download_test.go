package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

type downloadReads []string

func (r *downloadReads) Read(p []byte) (int, error) {
	if len(*r) == 0 {
		return 0, io.EOF
	}
	data := (*r)[0]
	*r = (*r)[1:]
	return copy(p, data), nil
}

func TestStreamRetainsChunkAcrossEmptyRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		body := downloadReads{"first", "", "later"}
		client := &http.Client{Transport: feedTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, ContentLength: 10, Body: io.NopCloser(&body)}, nil
		})}
		s := &stream{chunks: make(chan chunk)}
		go func() {
			defer close(s.chunks)
			if err := s.read(t.Context(), client, releases+"/download/v2.4.7/YouYu-2.4.7-x64.exe", 0, 10, false, func() {}); err != io.EOF {
				t.Error(err)
			}
		}()
		var data strings.Builder
		for part := range s.chunks {
			synctest.Wait() // Let the producer reach its next send before consuming this chunk.
			data.Write(part.data)
		}
		if data.String() != "firstlater" {
			t.Fatalf("stream delivered %q", data.String())
		}
	})
}

func testSources(t *testing.T, key string, mirror, origin http.HandlerFunc) *Client {
	t.Helper()
	m, g := httptest.NewTLSServer(mirror), httptest.NewTLSServer(origin)
	t.Cleanup(m.Close)
	t.Cleanup(g.Close)
	mu, _ := url.Parse(m.URL)
	gu, _ := url.Parse(g.URL)
	c := New(key, bundle.Windows)
	t.Cleanup(c.Close)
	c.http.Transport = splitHostRoute{mu, gu, m.Client().Transport, g.Client().Transport}
	return c
}

// Range handoff tests assume a live prefix. Pay the first loopback TLS
// handshake before starting the stall clock. TestAdaptiveBeforeFirstByte
// covers the separate case in which the initial source hasn't sent data.
func testStreamingSources(t *testing.T, key string, mirror, origin http.HandlerFunc) *Client {
	t.Helper()
	c := testSources(t, key, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead && r.URL.Path == "/ready" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		mirror(w, r)
	}, origin)
	res, err := c.http.Head(downloadMirror + "/ready")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatal(res.Status)
	}
	return c
}

func serveSuffix(w http.ResponseWriter, body string, start int) {
	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(body)-1, len(body)))
	w.Header().Set("Content-Length", fmt.Sprint(len(body)-start))
	w.WriteHeader(http.StatusPartialContent)
	_, _ = io.WriteString(w, body[start:])
}

func requireDownload(t *testing.T, c *Client, desc Release, body string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var last int64
	file, err := c.Download(ctx, Offer{desc}, func(n, total int64) {
		if n <= last || total != desc.Size || n > total {
			t.Errorf("progress %d -> %d/%d", last, n, total)
		}
		last = n
	})
	if err != nil {
		t.Fatal(err)
	}
	defer file.Remove()
	data, err := os.ReadFile(file.Path)
	if err != nil || string(data) != body || last != desc.Size {
		t.Fatal("bad file or progress", last, err)
	}
}

func TestResumeAcrossSources(t *testing.T) {
	const cut = 72 << 10
	body := strings.Repeat("bytes to verify!", 65536)
	key, desc := signedTestRelease(t, bundle.Windows, "2.4.5", body)
	for _, mode := range []string{"partial", "ignored", "rejected", "wrong-offset", "wrong-length", "bad-prefix", "bad-suffix", "bad-full"} {
		t.Run(mode, func(t *testing.T) {
			var calls atomic.Int32
			c := testSources(t, key, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Length", fmt.Sprint(len(body)))
				prefix := body[:cut]
				if mode == "bad-prefix" {
					prefix = strings.Repeat("!", cut)
				}
				_, _ = io.WriteString(w, prefix)
			}, func(w http.ResponseWriter, r *http.Request) {
				header := r.Header.Get("Range")
				if calls.Add(1) != 1 {
					if header != "" {
						t.Error("expected fresh download", header)
					}
					if mode == "bad-full" {
						_, _ = io.WriteString(w, strings.Repeat("!", len(body)))
						return
					}
					_, _ = io.WriteString(w, body)
					return
				}
				if header != fmt.Sprintf("bytes=%d-", cut) {
					t.Error("missing resume", header)
				}
				switch mode {
				case "ignored":
					_, _ = io.WriteString(w, body)
				case "rejected":
					w.WriteHeader(416)
				case "wrong-offset":
					serveSuffix(w, body, cut-1)
				case "wrong-length":
					serveSuffix(w, body[:len(body)-1], cut)
				case "bad-suffix", "bad-full":
					serveSuffix(w, strings.Repeat("!", len(body)), cut)
				default:
					serveSuffix(w, body, cut)
				}
			})
			if mode == "bad-full" {
				var last int64
				file, err := c.Download(t.Context(), Offer{desc}, func(n, total int64) { last = n })
				if file != nil || err == nil || last == desc.Size {
					t.Fatal("corruption accepted", err, last)
				}
			} else {
				requireDownload(t, c, desc, body)
			}
			want := int32(2)
			if mode == "partial" || mode == "ignored" {
				want = 1
			}
			if calls.Load() != want {
				t.Fatalf("origin used %d times, want %d", calls.Load(), want)
			}
		})
	}
}

func TestSlowSourceHandoff(t *testing.T) {
	const cut = 64 << 10
	body := strings.Repeat("delivery", 128<<10)
	key, desc := signedTestRelease(t, bundle.Windows, "2.4.5", body)
	for _, mode := range []string{"stall", "faster-then-drop", "loser", "invalid", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var mirrorHits, originHits atomic.Int32
			probe := make(chan struct{})
			c := testStreamingSources(t, key, func(w http.ResponseWriter, r *http.Request) {
				if mirrorHits.Add(1) > 1 {
					if r.Header.Get("Range") != fmt.Sprintf("bytes=%d-", cut+2*sampleBytes) {
						t.Error("wrong return range", r.Header.Get("Range"))
					}
					serveSuffix(w, body, cut+2*sampleBytes)
					return
				}
				w.Header().Set("Content-Length", fmt.Sprint(len(body)))
				_, _ = io.WriteString(w, body[:cut])
				w.(http.Flusher).Flush()
				if mode == "loser" || mode == "invalid" {
					select {
					case <-probe:
						_, _ = io.WriteString(w, body[cut:])
					case <-r.Context().Done():
					}
					return
				}
				<-r.Context().Done()
			}, func(w http.ResponseWriter, r *http.Request) {
				if originHits.Add(1) > 1 {
					t.Error("unexpected extra probe")
					w.WriteHeader(503)
					return
				}
				if r.Header.Get("Range") != fmt.Sprintf("bytes=%d-", cut) {
					t.Error("wrong range", r.Header.Get("Range"))
				}
				close(probe)
				switch mode {
				case "stall":
					serveSuffix(w, body, cut)
				case "faster-then-drop":
					w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", cut, len(body)-1, len(body)))
					w.Header().Set("Content-Length", fmt.Sprint(len(body)-cut))
					w.WriteHeader(206)
					_, _ = io.WriteString(w, body[cut:cut+2*sampleBytes])
				case "invalid":
					serveSuffix(w, body, cut+1)
				case "cancel":
					cancel()
					<-r.Context().Done()
				case "loser":
					<-r.Context().Done()
				}
			})
			c.fallbackDelay = 80 * time.Millisecond
			if mode == "cancel" {
				root := t.TempDir()
				for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
					t.Setenv(name, root)
				}
				f, err := c.Download(ctx, Offer{desc}, nil)
				if f != nil || !errors.Is(err, context.Canceled) {
					t.Fatal("cancel", err)
				}
				if entries, err := os.ReadDir(root); err != nil || len(entries) > 0 {
					t.Fatal("leaked temporary files", entries, err)
				}
			} else {
				requireDownload(t, c, desc, body)
			}
			want := int32(1)
			if mode == "faster-then-drop" {
				want = 2
			}
			if mirrorHits.Load() != want || originHits.Load() != 1 {
				t.Fatal(mirrorHits.Load(), originHits.Load())
			}
		})
	}
}

func TestSlowFeedWaitsForVerifiedResult(t *testing.T) {
	key, desc := signedTestRelease(t, bundle.Windows, "2.4.5", "test")
	for _, valid := range []bool{true, false} {
		probe := make(chan struct{})
		c := testSources(t, key, func(w http.ResponseWriter, r *http.Request) {
			if valid {
				<-r.Context().Done()
				return
			}
			select {
			case <-probe:
				_ = json.NewEncoder(w).Encode(desc)
			case <-r.Context().Done():
			}
		}, func(w http.ResponseWriter, r *http.Request) {
			defer close(probe)
			data := desc
			if !valid {
				data.Version = "9.9.9"
			}
			_ = json.NewEncoder(w).Encode(data)
		})
		c.fallbackDelay = 40 * time.Millisecond
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		got, err := c.Check(ctx, "2.4.3")
		cancel()
		if err != nil || got == nil || !reflect.DeepEqual(got.Release(), desc) {
			t.Fatal("lost verified result", got, err)
		}
	}
}

func TestDelayedFastSourceCanCatchUp(t *testing.T) {
	data := make([]byte, sampleBytes)
	var trial comparison
	// The first source continued downloading during the second TLS handshake.
	if _, decided := trial.compare(chunk{data: data}, sampleBytes+60000, 8*sampleBytes); decided {
		t.Fatal("stopped while catching up")
	}
	part, decided := trial.compare(chunk{offset: sampleBytes, data: data}, sampleBytes+80000, 8*sampleBytes)
	if !decided || part.offset != sampleBytes || len(part.data) != sampleBytes {
		t.Fatal("missed faster source")
	}
	var slower comparison
	_, _ = slower.compare(chunk{data: data}, sampleBytes+60000, 8*sampleBytes)
	if part, done := slower.compare(chunk{offset: sampleBytes, data: data}, 2*sampleBytes+80000, 8*sampleBytes); !done || part.data != nil {
		t.Fatal("kept slower source")
	}
}

func TestNoProxyBypassWhenBothSourcesAreActive(t *testing.T) {
	key, desc := signedTestRelease(t, bundle.Windows, "2.4.5", "verified body")
	var requests atomic.Int32
	hang := func(_ http.ResponseWriter, r *http.Request) { requests.Add(1); <-r.Context().Done() }
	c := testSources(t, key, hang, hang)
	c.fallbackDelay = 60 * time.Millisecond
	c.proxyDownloadTimeout = 300 * time.Millisecond
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if requests.Load() != 2 {
			t.Error("unexpected attempts", requests.Load())
		}
		_, _ = io.WriteString(w, "verified body")
	}))
	defer srv.Close()
	dest, _ := url.Parse(srv.URL)
	c.direct = &http.Client{Transport: mirrorRoute{dest, srv.Client().Transport}}
	requireDownload(t, c, desc, "verified body")
}

func TestResumeWhenOnlyOneSourceIsReachable(t *testing.T) {
	body := strings.Repeat("resume", 64<<10)
	key, desc := signedTestRelease(t, bundle.Windows, "2.4.5", body)
	const cut = 96 << 10
	for _, host := range []string{"mirror", "origin"} {
		t.Run(host, func(t *testing.T) {
			var live, offline atomic.Int32
			working := func(w http.ResponseWriter, r *http.Request) {
				if live.Add(1) == 1 {
					w.Header().Set("Content-Length", fmt.Sprint(len(body)))
					_, _ = io.WriteString(w, body[:cut])
					return
				}
				if r.Header.Get("Range") != fmt.Sprintf("bytes=%d-", cut) {
					t.Error("expected resume", r.Header.Get("Range"))
				}
				serveSuffix(w, body, cut)
			}
			down := func(w http.ResponseWriter, r *http.Request) {
				offline.Add(1)
				w.WriteHeader(http.StatusServiceUnavailable)
			}
			mirror, origin := working, down
			if host == "origin" {
				mirror, origin = down, working
			}
			c := testSources(t, key, mirror, origin)
			requireDownload(t, c, desc, body)
			if live.Load() != 2 || offline.Load() != 1 {
				t.Fatal("unexpected attempts", live.Load(), offline.Load())
			}
		})
	}
}
