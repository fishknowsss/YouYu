package update

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type onlyFeed struct {
	next          http.RoundTripper
	permit, route string
	calls         atomic.Int32
	body          []byte
}

func (x *onlyFeed) RoundTrip(q *http.Request) (*http.Response, error) {
	if q.URL.Host != x.permit {
		return nil, fmt.Errorf("lab: unavailable upstream")
	}
	if q.URL.Scheme != "https" || q.URL.Path != x.route || q.URL.RawQuery != "" || q.Method != "GET" {
		return nil, fmt.Errorf("lab: unexpected path")
	}
	x.calls.Add(1)
	if x.body != nil {
		return &http.Response{StatusCode: 200, Header: make(http.Header), Request: q, Body: io.NopCloser(bytes.NewReader(x.body))}, nil
	}
	return x.next.RoundTrip(q)
}
func TestIsolatedChannel(t *testing.T) {
	target := "mac-arm64"
	if runtime.GOOS == "windows" {
		target = "windows-x64"
	}
	name := "latest-" + target + ".json"
	file := func(path string) []byte {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	var cfg struct{ PublicKey string }
	if json.Unmarshal(file("../../product/update-channel.json"), &cfg) != nil || cfg.PublicKey == "" {
		t.Fatal("missing key")
	}
	base, version := "2.4.11", "2.4.12"
	real := os.Getenv("LIVE_SITES") == "1"
	dir := "../../../../.github/lab/"
	if real {
		dir = "../../../../docs/feeds/"
		base, version = "2.4.12", "2.4.13"
	}
	reference := file(dir + name)
	var r Release
	if json.Unmarshal(reference, &r) != nil || r.Version != version || !r.Authentic(cfg.PublicKey, target) {
		t.Fatal("bad reference")
	}
	for _, host := range []string{"ordinary", "youyu.fishknowsss.com", "fishknowsss.github.io"} {
		t.Run(host, func(t *testing.T) {
			trace := func(s string) {
				fmt.Println("TRACE", s)
				if strings.Contains(s, "https:") || strings.Contains(s, "?") {
					t.Error("unsafe diagnostic")
				}
			}
			c := New(cfg.PublicKey, target).WithCheckObserver(trace)
			defer c.Close()
			tr := newTransport(nil)
			defer tr.CloseIdleConnections()
			gate := &onlyFeed{next: tr, permit: host, route: "/feeds/" + name}
			if host == "fishknowsss.github.io" {
				gate.route = "/YouYu" + gate.route
			}
			if !real {
				gate.body = reference
			}
			if host != "ordinary" {
				c.http.Transport = gate
			}
			ctx, release := context.WithTimeout(t.Context(), 60*time.Second)
			defer release()
			offer, e := c.Check(ctx, base)
			if e != nil || offer == nil || offer.Release().Signature != r.Signature {
				t.Fatal("public check", e)
			}
			fresh, e := c.CheckAtLeast(ctx, base, offer.Release().Version)
			if e != nil || fresh == nil || fresh.Release().Signature != r.Signature || fresh.Release().SHA256 != r.SHA256 {
				t.Fatal("pre-install recheck", e)
			}
			if host != "ordinary" && gate.calls.Load() != 2 {
				t.Fatal("not a fresh request", gate.calls.Load())
			}
			fmt.Println("CHECKED", target, host, base, version, "live", real, "same signed identity twice")
		})
	}
}
