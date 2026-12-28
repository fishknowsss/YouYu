package update

import (
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

func TestRouteHistoryIsolation(t *testing.T) {
	h := &RouteHistory{}
	patch := [2]string{"patch.yyd"}
	full := [2]string{"full.exe"}
	client := func(g uint64) *Client {
		c := New("", bundle.Windows).WithHistory(h, g)
		c.direct = &http.Client{}
		return c
	}
	old := client(1)
	old.remember(patch, otherPath)
	if old.preferred(patch) != otherPath || old.preferred(full) != 0 {
		t.Fatal("asset groups share a preference")
	}
	if old.WithProxy(true, nil).preferred(patch) != 0 {
		t.Fatal("strict mode inherited a direct route")
	}
	fresh := client(2)
	if fresh.preferred(patch) != 0 {
		t.Fatal("stale network preference")
	}
	fresh.remember(patch, otherSource)
	old.remember(patch, 0)
	if fresh.preferred(patch) != otherSource {
		t.Fatal("late result replaced new network")
	}
	h.patches.expires = time.Now().Add(-time.Second)
	if fresh.preferred(patch) != 0 {
		t.Fatal("expired route reused")
	}
}

func TestBothPathsRecoverSameCheckpoint(t *testing.T) {
	const off = 64 << 10
	body := strings.Repeat("payload", 200000)
	key, r := signedTestRelease(t, bundle.Windows, "2.4.7", body)
	cache := filepath.Join(t.TempDir(), "updates")
	p, err := openResume(t.Context(), cache, r)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.file.WriteString(body[:off]); err != nil {
		t.Fatal(err)
	}
	if err = p.close(true); err != nil {
		t.Fatal(err)
	}
	var count atomic.Int32
	handler := func(w http.ResponseWriter, req *http.Request) {
		if requestOffset(t, req) != off {
			t.Error("lost checkpoint")
		}
		switch count.Add(1) {
		case 1, 2:
			_, _ = w.Write([]byte(body))
		case 3:
			w.WriteHeader(503)
		case 4:
			serveSuffix(w, body, off)
		default:
			t.Error("too many attempts")
		}
	}
	c := testSources(t, key, handler, handler).ForInstallation("2.4.6", "", cache)
	direct := testSources(t, key, handler, handler)
	c.direct = direct.http
	requireDownload(t, c, r, body)
	if count.Load() != 4 {
		t.Fatal(count.Load())
	}
}

func TestFailedDirectProbeKeepsProxyAndFindsOtherSource(t *testing.T) {
	body := strings.Repeat("payload", 1<<20)
	key, r := signedTestRelease(t, bundle.Windows, "2.4.7", body)
	var failed, won atomic.Int32
	slow := func(w http.ResponseWriter, q *http.Request) {
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		streamSlowly(w, q, body, 0, 4096, 20*time.Millisecond)
	}
	fast := func(w http.ResponseWriter, q *http.Request) {
		won.Add(1)
		serveSuffix(w, body, requestOffset(t, q))
	}
	down := func(w http.ResponseWriter, q *http.Request) {
		failed.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	c := testStreamingSources(t, key, slow, fast)
	c.direct = testSources(t, key, down, down).http
	c.fallbackDelay = 100 * time.Millisecond
	c.WithHistory(&RouteHistory{}, 1)
	requireDownload(t, c, r, body)
	if failed.Load() != 1 || won.Load() != 1 || c.preferred([2]string{r.URL}) != otherSource {
		t.Fatal("failed to recover via proxy", failed.Load(), won.Load())
	}
}

func TestPreviouslyFastDirectCanYieldToProxy(t *testing.T) {
	body := strings.Repeat("update", 1<<20)
	key, r := signedTestRelease(t, bundle.Windows, "2.4.7", body)
	var direct, proxy atomic.Int32
	start := time.Now()
	slow := func(w http.ResponseWriter, q *http.Request) {
		direct.Add(1)
		t.Logf("direct at %v: %s %s", time.Since(start), q.Host, q.Header.Get("Range"))
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		streamSlowly(w, q, body, 0, 4096, 20*time.Millisecond)
	}
	fast := func(w http.ResponseWriter, q *http.Request) {
		proxy.Add(1)
		t.Logf("proxy at %v: %s %s", time.Since(start), q.Host, q.Header.Get("Range"))
		serveSuffix(w, body, requestOffset(t, q))
	}
	c := testSources(t, key, fast, fast)
	c.direct = testStreamingSources(t, key, slow, slow).http
	c.fallbackDelay = 120 * time.Millisecond
	c.WithHistory(&RouteHistory{}, 1)
	urls := [2]string{r.URL}
	c.remember(urls, otherPath)
	requireDownload(t, c, r, body)
	if direct.Load() != 1 || proxy.Load() != 1 || c.preferred(urls) != 0 {
		t.Fatal("did not return to the proxy", direct.Load(), proxy.Load())
	}
}

func TestEmptyProbeDoesNotDelayAlternateSource(t *testing.T) {
	const delay = 1200 * time.Millisecond
	start := time.Now()
	budget := probeBudget{last: start, left: 3 * sampleBytes, noResponse: true, attempts: 1, misses: 1}
	w := rateWindow{start: start, lastByte: start.Add(delay / 2)}
	d := downloadSink{written: 64 << 10, release: Release{Size: 2 << 20}}
	tick := start.Add(delay / 2)
	if !w.slow(tick, &d, delay, budget.noResponse) || !budget.begin(tick, delay, false) {
		t.Fatal("empty response blocked an available source")
	}
	budget.spend(sampleBytes)
	budget.finish(false)
	if budget.begin(budget.last.Add(delay), delay, false) {
		t.Fatal("data-bearing rejection ignored cooldown")
	}
	w = rateWindow{start: start, lastByte: tick}
	d.written = 1 << 20
	if w.slow(tick, &d, delay, true) {
		t.Fatal("recovered primary caused another probe")
	}
}
