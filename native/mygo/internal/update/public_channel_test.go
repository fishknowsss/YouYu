//go:build releaseqa

package update

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

type cutBody struct {
	io.Reader
	io.Closer
}

type liveTrace struct {
	orig        http.RoundTripper
	drop        bool
	blockedHost string
	blocked     atomic.Int32
	cut         atomic.Bool
	resume      atomic.Bool
}

func (x *liveTrace) RoundTrip(q *http.Request) (*http.Response, error) {
	if x.blockedHost != "" && (x.blockedHost == q.URL.Hostname() || q.URL.Hostname() == "youyu.fishknowsss.com" || q.URL.Hostname() == "fishknowsss.github.io") {
		fmt.Println("simulated unavailable source", x.blockedHost)
		x.blocked.Add(1)
		return nil, fmt.Errorf("simulated destination unavailable")
	}
	r, e := x.orig.RoundTrip(q)
	if e != nil {
		fmt.Println("network end", q.URL.Hostname(), q.Context().Err())
		return r, e
	}
	fmt.Println("public GET", q.URL.Hostname(), r.StatusCode, r.ContentLength, q.Header.Get("Range"), r.Header.Get("Content-Range"))
	if x.drop && r.StatusCode == 200 && r.ContentLength > 1048576 && x.cut.CompareAndSwap(false, true) {
		r.Body = cutBody{io.LimitReader(r.Body, 1048576), r.Body}
	}
	if r.StatusCode == 206 && q.Header.Get("Range") == "bytes=1048576-" {
		x.resume.Store(true)
	}
	return r, e
}

func TestLivePublicChannel(t *testing.T) {
	if os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("YOUYU_PREVIOUS_VERSION") == "" {
		t.Fatal("requires isolated hosted release check")
	}
	data, e := os.ReadFile("../../product/update-channel.json")
	var prod struct{ PublicKey string }
	if e != nil || json.Unmarshal(data, &prod) != nil || prod.PublicKey == "" {
		t.Fatal("no key", e)
	}
	target := bundle.Mac

	if runtime.GOOS == "windows" {
		target = bundle.Windows

	}
	reference, err := os.ReadFile("../../../../release/latest-" + target + ".json")
	var expected Release
	if err != nil || json.Unmarshal(reference, &expected) != nil || !expected.Authentic(prod.PublicKey, target) || expected.Version != os.Getenv("YOUYU_PUBLIC_VERSION") {
		t.Fatal("untrusted expected version", err)
	}
	want := expected.SHA256
	for _, mode := range []string{"ordinary", "midstream", "mirror-only", "github-only"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
			defer cancel()
			c := New(prod.PublicKey, target)
			defer c.Close()
			trace := &liveTrace{orig: c.http.Transport, drop: mode != "ordinary"}
			if mode == "mirror-only" {
				trace.blockedHost = "github.com"
			}
			if mode == "github-only" {
				trace.blockedHost = "dl.fishknowsss.com"
			}
			defer trace.orig.(*http.Transport).CloseIdleConnections()
			c.http.Transport = trace
			start := time.Now()
			offer, err := c.Check(ctx, os.Getenv("YOUYU_PREVIOUS_VERSION"))
			if err != nil || offer == nil || offer.Release().Version != os.Getenv("YOUYU_PUBLIC_VERSION") || offer.Release().SHA256 != want {
				t.Fatal("public check", err)
			}
			fmt.Println("verified feed", target, mode, time.Since(start))
			var last int64
			start = time.Now()
			f, err := c.Download(ctx, *offer, func(n, total int64) {
				if n <= last || total != offer.Release().Size || n > total {
					t.Error("progress", last, n, total)
				}
				last = n
			})
			if err != nil {
				t.Fatal(err)
			}
			defer f.Remove()
			took := time.Since(start)
			bytes, err := os.ReadFile(f.Path)
			if err != nil || int64(len(bytes)) != last || last != offer.Release().Size || fmt.Sprintf("%x", sha256.Sum256(bytes)) != want {
				t.Fatal("checksum", err)
			}
			fmt.Println("verified download", target, mode, took, last, want, "cut", trace.cut.Load(), "resumed", trace.resume.Load())
			if trace.blockedHost != "" && trace.blocked.Load() == 0 {
				t.Fatal("did not test unreachable host")
			}
			if trace.drop && (!trace.cut.Load() || !trace.resume.Load()) {
				t.Fatal("no real 206 resume")
			}
		})
	}
}
