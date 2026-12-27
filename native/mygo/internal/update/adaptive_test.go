package update

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

func requestOffset(t *testing.T, r *http.Request) int {
	t.Helper()
	value := r.Header.Get("Range")
	var offset int
	if _, err := fmt.Sscanf(value, "bytes=%d-", &offset); err != nil || offset <= 0 || value != fmt.Sprintf("bytes=%d-", offset) {
		t.Errorf("expected a non-empty suffix, got %q", value)
		return 0
	}
	return offset
}

func TestAdaptiveBeforeFirstByte(t *testing.T) {
	body := strings.Repeat("adaptive", 1<<17)
	key, desc := signedTestRelease(t, bundle.Windows, "2.4.6", body)
	var probes atomic.Int32
	c := testSources(t, key, func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}, func(w http.ResponseWriter, r *http.Request) {
		probes.Add(1)
		if r.Header.Get("Range") != "" {
			t.Error("sent a range without a prefix")
		}
		_, _ = io.WriteString(w, body)
	})
	c.fallbackDelay = 100 * time.Millisecond
	requireDownload(t, c, desc, body)
	if probes.Load() != 1 {
		t.Fatalf("unexpected probes: %d", probes.Load())
	}
}

func TestAdaptiveReturnAfterRejectedThenPromotedSource(t *testing.T) {
	const first = 64 << 10
	const second = first + 2*sampleBytes
	body := strings.Repeat("adaptive", 1<<20)
	key, desc := signedTestRelease(t, bundle.Windows, "2.4.6", body)
	var mirror, origin atomic.Int32
	c := testSources(t, key, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead && r.URL.Path == "/ready" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if mirror.Add(1) == 1 {
			w.Header().Set("Content-Length", fmt.Sprint(len(body)))
			_, _ = io.WriteString(w, body[:first])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		if start := requestOffset(t, r); start != second {
			t.Errorf("unexpected offset after second stall %d", start)
		}
		serveSuffix(w, body, second)
	}, func(w http.ResponseWriter, r *http.Request) {
		if start := requestOffset(t, r); start != first {
			t.Errorf("probe replaced live prefix, offset %d", start)
		}
		if origin.Add(1) == 1 {
			// This server ignored Range. A speculative 200 must leave the
			// current file untouched, even if its body arrives first.
			w.Header().Set("Content-Length", fmt.Sprint(len(body)))
			_, _ = io.WriteString(w, strings.Repeat("!", 2*sampleBytes))
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", first, len(body)-1, len(body)))
		w.Header().Set("Content-Length", fmt.Sprint(len(body)-first))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = io.WriteString(w, body[first:second])
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	})
	// Start with the loopback TLS connection ready. A slow initial handshake
	// would instead exercise the zero-offset case above.
	res, err := c.http.Head(downloadMirror + "/ready")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatal(res.Status)
	}
	c.fallbackDelay = 100 * time.Millisecond
	requireDownload(t, c, desc, body)
	if mirror.Load() != 2 || origin.Load() != 2 {
		t.Fatalf("expected a second look at both sources, mirror=%d origin=%d", mirror.Load(), origin.Load())
	}
}

// Continue delivering bytes so that recovery cannot rely on an idle timeout.
func streamSlowly(w http.ResponseWriter, r *http.Request, body string, start, size int, pause time.Duration) {
	if start > 0 {
		w.Header().Set("Content-Length", fmt.Sprint(len(body)-start))
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(body)-1, len(body)))
		w.WriteHeader(http.StatusPartialContent)
	}
	ticker := time.NewTicker(pause)
	defer ticker.Stop()
	for start < len(body) {
		end := min(len(body), start+size)
		if _, err := io.WriteString(w, body[start:end]); err != nil {
			return
		}
		w.(http.Flusher).Flush()
		start = end
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
		}
	}
}

func TestAdaptiveSlowdownAfterHealthyStart(t *testing.T) {
	const fast = 1 << 20
	body := strings.Repeat("delivery", 1<<20)
	key, desc := signedTestRelease(t, bundle.Windows, "2.4.6", body)
	var probes atomic.Int32
	c := testSources(t, key, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		_, _ = io.WriteString(w, body[:fast])
		streamSlowly(w, r, body[fast:], 0, 4096, 25*time.Millisecond)
	}, func(w http.ResponseWriter, r *http.Request) {
		start := requestOffset(t, r)
		if start <= fast {
			t.Errorf("early probe at %d", start)
		}
		if probes.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		serveSuffix(w, body, start)
	})
	c.fallbackDelay = 120 * time.Millisecond
	requireDownload(t, c, desc, body)
	if probes.Load() != 2 {
		t.Fatal(probes.Load())
	}
}

type captureRequest struct {
	http.RoundTripper
	first chan context.Context
}

func (c captureRequest) RoundTrip(r *http.Request) (*http.Response, error) {
	select {
	case c.first <- r.Context():
	default:
	}
	return c.RoundTripper.RoundTrip(r)
}

func TestAdaptiveProxyRecovery(t *testing.T) {
	body := strings.Repeat("transfer", 1<<20)
	key, desc := signedTestRelease(t, bundle.Windows, "2.4.6", body)
	for _, mode := range []string{"short-ramp", "persistent"} {
		t.Run(mode, func(t *testing.T) {
			var direct, alternate atomic.Int32
			c := testSources(t, key, func(w http.ResponseWriter, r *http.Request) {
				if mode == "short-ramp" {
					w.Header().Set("Content-Length", fmt.Sprint(len(body)))
					_, _ = io.WriteString(w, body[:8192])
					w.(http.Flusher).Flush()
					select {
					case <-time.After(350 * time.Millisecond):
						_, _ = io.WriteString(w, body[8192:])
					case <-r.Context().Done():
					}
					return
				}
				w.Header().Set("Content-Length", fmt.Sprint(len(body)))
				streamSlowly(w, r, body, 0, 8192, 20*time.Millisecond)
			}, func(w http.ResponseWriter, r *http.Request) {
				alternate.Add(1)
				start := requestOffset(t, r)
				streamSlowly(w, r, body, start, 8192, 30*time.Millisecond)
			})
			c.fallbackDelay = 80 * time.Millisecond
			first := make(chan context.Context, 1)
			competing := make(chan context.Context, 1)
			c.http.Transport = captureRequest{c.http.Transport, first}
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				direct.Add(1)
				select {
				case req := <-first:
					if req.Err() != nil {
						t.Errorf("cancelled a live download before the alternative proved faster: %v", req.Err())
					}
					competing <- req
				default:
					t.Error("unexpected direct request")
				}
				serveSuffix(w, body, requestOffset(t, r))
			}))
			defer srv.Close()
			dest, _ := url.Parse(srv.URL)
			c.direct = &http.Client{Transport: mirrorRoute{dest, srv.Client().Transport}}
			requireDownload(t, c, desc, body)
			if mode == "persistent" {
				select {
				case req := <-competing:
					if req.Err() != context.Canceled {
						t.Error("losing proxy stream still alive")
					}
				default:
					t.Error("missing parallel comparison")
				}
			}
			if mode == "short-ramp" && (alternate.Load() != 1 || direct.Load() != 0) || mode == "persistent" && (direct.Load() != 1 || alternate.Load() != 0) {
				t.Fatalf("alternate=%d direct=%d", alternate.Load(), direct.Load())
			}
		})
	}
}

func TestAdaptiveProbeLimits(t *testing.T) {
	const delay = time.Second
	p := probeBudget{left: maxProbeWaste}
	for i := 0; i < maxProbes; i++ {
		if !p.begin(p.last.Add(90*delay), delay, false) {
			t.Fatal("premature stop", i)
		}
		p.finish(false)
		if p.begin(p.last.Add(7*delay), delay, false) {
			t.Fatal("no cooldown after rejection")
		}
	}
	if p.begin(p.last.Add(time.Hour), delay, true) {
		t.Fatal("exceeded count limit")
	}
	p = probeBudget{left: sampleBytes + 2*readBytes - 1}
	if p.begin(time.Now(), delay, true) {
		t.Fatal("exceeded volume limit")
	}
	p = probeBudget{left: 3 * sampleBytes}
	for i := 0; i < 2; i++ {
		if !p.begin(p.last.Add(15*delay), delay, true) {
			t.Fatal("previous probe starved a later comparison", i)
		}
		for n := 0; p.spend(readBytes - 1); n++ {
			if n > 10 {
				t.Fatal("probe exceeded share")
			}
		}
		p.finish(false)
	}
	if p.left < 0 || p.begin(p.last.Add(time.Hour), delay, true) {
		t.Fatal("probe byte count", p.left)
	}
}
