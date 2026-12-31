package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/bundle"
)

type feedTransport func(*http.Request) (*http.Response, error)

func (f feedTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func feedReply(r Release) (*http.Response, error) {
	b, _ := json.Marshal(r)
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(b))}, nil
}

func TestStaticFeedPolicy(t *testing.T) {
	for _, base := range []string{"https://youyu.fishknowsss.com/", "https://fishknowsss.github.io/YouYu/"} {
		for _, target := range []string{bundle.Mac, bundle.Windows} {
			addr := base + "feeds/latest-" + target + ".json"
			u, _ := url.Parse(addr)
			if !officialUpdateURL(u) {
				t.Fatal("rejected signed feed", addr)
			}
			bad := []string{addr + "?", addr + "?v=2", addr + "#x", strings.Replace(addr, "https:", "http:", 1), strings.Replace(addr, "/feeds/", "/%66eeds/", 1), strings.Replace(addr, "/feeds/", "/../feeds/", 1), strings.Replace(addr, "/feeds/", "/YouYu/feeds/", 1), base + "feeds/latest.json", base + "feeds/latest-linux.json"}
			for _, v := range bad {
				u, err := url.Parse(v)
				if err == nil && officialUpdateURL(u) {
					t.Error("accepted", v)
				}
			}
			req := &http.Request{URL: u}
			if redirect(req, []*http.Request{req}) == nil {
				t.Fatal("redirect allowed")
			}
		}
	}
}

func TestCheckTraceSameTick(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, early := range []bool{false, true} {
			var trace checkTrace
			hooks := httptrace.ContextClientTrace(trace.context(t.Context()))
			if early {
				hooks.GotFirstResponseByte()
			}
			hooks.WroteRequest(httptrace.WroteRequestInfo{})
			if !early {
				hooks.GotFirstResponseByte()
			}
			stage, summary := trace.finish()
			if stage != phaseBody || !strings.Contains(summary, "首字节=0ms") || strings.Contains(summary, "TLS=") {
				t.Errorf("early response=%v: stage=%v summary=%q", early, stage, summary)
			}
		}
	})
}

func TestProxyOnlyRecoversAtIndependentFeed(t *testing.T) {
	pub, desc := signedTestRelease(t, bundle.Mac, "2.4.13", "release")
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Host != "youyu.fishknowsss.com" || q.URL.Path != "/feeds/latest-mac-arm64.json" {
			t.Error("unexpected request", q.Host, q.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(desc)
	}))
	defer server.Close()
	var logs []string
	client := New(pub, bundle.Mac).WithProxy(true, func(ctx context.Context, network, address string) (net.Conn, error) {
		switch address {
		case "github.com:443", "dl.fishknowsss.com:443":
			return nil, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("private-credential")}
		case "youyu.fishknowsss.com:443":
			return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
		default:
			t.Error("unexpected destination", address)
			return nil, errors.New("unknown destination")
		}
	}).WithCheckObserver(func(s string) { logs = append(logs, s) })
	defer client.Close()
	tr := client.http.Transport.(*http.Transport)
	tr.TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	tr.TLSClientConfig.ServerName = "127.0.0.1"
	offer, err := client.CheckAtLeast(t.Context(), "2.4.12", "2.4.13")
	if err != nil || offer == nil || offer.Release().Signature != desc.Signature || client.direct != nil {
		t.Fatal("lost signed fallback", err, logs)
	}
	events := strings.Join(logs, " ")
	if len(logs) != 3 || strings.Contains(events, "private-credential") || strings.Contains(events, "127.0.0.1") || !strings.Contains(events, "TLS=") || !strings.Contains(events, "首字节=") {
		t.Error("unexpected trace", logs)
	}
}

func TestSignedFeedLagAndMinimum(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	makeDesc := func(version string) Release {
		r := Release{Version: version, Target: bundle.Windows, Size: 111, SHA256: strings.Repeat("a", 64)}
		r.URL = releases + "/download/v" + version + "/" + r.Filename()
		r.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, r.signedBytes()))
		return r
	}
	prior, good := makeDesc("2.4.12"), makeDesc("2.4.13")
	client := New(base64.StdEncoding.EncodeToString(pub), bundle.Windows)
	defer client.Close()
	client.fallbackDelay = 80 * time.Millisecond
	t.Run("current mirror waits for publisher", func(t *testing.T) {
		client.http.Transport = feedTransport(func(q *http.Request) (*http.Response, error) {
			if q.URL.Host == "github.com" {
				time.Sleep(25 * time.Millisecond)
				return feedReply(good)
			}
			return feedReply(prior)
		})
		o, e := client.CheckAtLeast(t.Context(), prior.Version, prior.Version)
		if e != nil || o == nil || o.Release().Version != good.Version {
			t.Fatal(o, e)
		}
		client.http.Transport = feedTransport(func(q *http.Request) (*http.Response, error) { return feedReply(prior) })
		if _, e = client.CheckAtLeast(t.Context(), good.Version, good.Version); e != errBehind {
			t.Fatal("older than installed is not a withdrawal", e)
		}
	})
	t.Run("manual check also waits when a newer mirror still lags", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			client.http.Transport = feedTransport(func(q *http.Request) (*http.Response, error) {
				if q.URL.Host == "github.com" {
					time.Sleep(time.Second)
					return feedReply(good)
				}
				return feedReply(prior)
			})
			o, e := client.CheckAtLeast(t.Context(), "2.4.11", "2.4.11")
			if e != nil || o == nil || o.Release().Version != good.Version {
				t.Fatal("early mirror response", o, e)
			}
		})
	})
	t.Run("background notices an older mirror", func(t *testing.T) {
		next := makeDesc("2.4.14")
		client.http.Transport = feedTransport(func(q *http.Request) (*http.Response, error) {
			if q.URL.Host == "github.com" {
				return feedReply(next)
			}
			return feedReply(prior)
		})
		o, e := client.Check(t.Context(), good.Version)
		if e != nil || o == nil || o.Release().Version != next.Version {
			t.Fatal("signed stale mirror ended background check", e)
		}
	})
	t.Run("primary can still win after a replica responds", func(t *testing.T) {
		ready := make(chan struct{})
		client.WithCheckObserver(func(s string) {
			if strings.Contains(s, "官网") {
				close(ready)
			}
		})
		defer client.WithCheckObserver(nil)
		client.http.Transport = feedTransport(func(q *http.Request) (*http.Response, error) {
			switch q.URL.Host {
			case "dl.fishknowsss.com":
				select {
				case <-ready:
					return feedReply(good)
				case <-q.Context().Done():
					return nil, q.Context().Err()
				}
			case "youyu.fishknowsss.com":
				return feedReply(prior)
			}
			return nil, io.ErrUnexpectedEOF
		})
		o, e := client.Check(t.Context(), "2.4.11")
		if e != nil || o == nil || o.Release().Version != good.Version {
			t.Fatal("replica won", o, e)
		}
	})
	t.Run("signed old responses cannot revoke known release", func(t *testing.T) {
		var count atomic.Int32
		client.http.Transport = feedTransport(func(q *http.Request) (*http.Response, error) {
			count.Add(1)
			if q.URL.Host == "github.com" {
				return nil, io.ErrUnexpectedEOF
			}
			if q.URL.Host == "fishknowsss.github.io" && q.URL.Path == "/YouYu/feeds/latest-windows-x64.json" {
				return feedReply(good)
			}
			return feedReply(prior)
		})
		o, e := client.CheckAtLeast(t.Context(), "2.4.11", good.Version)
		if e != nil || o == nil || o.Release().Version != good.Version || count.Load() != 4 {
			t.Fatal("wrong release", e, count.Load())
		}
		o, e = client.CheckAtLeast(t.Context(), "2.4.12", "2.4.14")
		if !errors.Is(e, errBehind) || o != nil {
			t.Fatal("stale copies accepted", o, e)
		}
	})
	t.Run("withdrawals override pending mirrors and never fall through to direct", func(t *testing.T) {
		for _, gone := range []bool{false, true} {
			c := New(client.publicKey, client.target)
			var direct atomic.Int32
			c.direct = &http.Client{Transport: feedTransport(func(q *http.Request) (*http.Response, error) { direct.Add(1); return feedReply(good) })}
			c.http.Transport = feedTransport(func(q *http.Request) (*http.Response, error) {
				if q.URL.Host == "github.com" {
					if gone {
						return &http.Response{StatusCode: 410, Body: http.NoBody, Request: q}, nil
					}
					return feedReply(prior)
				}
				return feedReply(good)
			})
			o, e := c.CheckAtLeast(t.Context(), "2.4.11", good.Version)
			if o != nil || !errors.Is(e, errWithdrawn) || direct.Load() != 0 {
				t.Fatal("withdrawal bypassed", o, e, direct.Load())
			}
			c.Close()
		}
	})
	t.Run("only the origin can reinstate the same release", func(t *testing.T) {
		var restored bool
		c := New(client.publicKey, client.target).RejectWithdrawn(good.Version)
		defer c.Close()
		c.http.Transport = feedTransport(func(q *http.Request) (*http.Response, error) {
			if q.URL.Host == "github.com" && !restored {
				return nil, io.ErrUnexpectedEOF
			}
			return feedReply(good)
		})
		if o, e := c.Check(t.Context(), "2.4.11"); o != nil || e == nil {
			t.Fatal("stale copy revived withdrawal", o, e)
		}
		restored = true
		if o, e := c.Check(t.Context(), "2.4.11"); o == nil || e != nil {
			t.Fatal("origin unavailable", o, e)
		}
	})
}

func TestBoundedFeedRecovery(t *testing.T) {
	pub, r := signedTestRelease(t, bundle.Windows, "2.4.13", "release")
	for _, mode := range []string{"reset", "stall", "offline", "bad signature", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			c := New(pub, r.Target)
			defer c.Close()
			c.checkTimeout = 2 * time.Second
			c.fallbackDelay = 20 * time.Millisecond
			var hits, active atomic.Int32
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			c.http.Transport = feedTransport(func(q *http.Request) (*http.Response, error) {
				active.Add(1)
				defer active.Add(-1)
				if q.URL.Host == "dl.fishknowsss.com" {
					n := hits.Add(1)
					if n > 1 && mode != "offline" {
						return feedReply(r)
					}
					switch mode {
					case "stall":
						<-q.Context().Done()
					case "cancel":
						cancel()
						return feedReply(r)
					case "bad signature":
						return feedReply(Release{})
					}
				}
				return nil, io.ErrUnexpectedEOF
			})
			o, e := c.Check(ctx, "2.4.12")
			if active.Load() != 0 || hits.Load() > 2 {
				t.Fatal("leaked requests or unbounded retry", active.Load(), hits.Load())
			}
			switch mode {
			case "cancel":
				if !errors.Is(e, context.Canceled) || o != nil {
					t.Error("canceled check published", e)
				}
			case "bad signature":
				if !errors.Is(e, errBadFeed) || o != nil || hits.Load() != 1 {
					t.Error("signature failure masked", e, hits.Load())
				}
			case "offline":
				var temporary interface{ Temporary() bool }
				if !errors.As(e, &temporary) || !temporary.Temporary() || o != nil {
					t.Error("lost transient error", e)
				}
			default:
				if e != nil || o == nil || o.Release().Signature != r.Signature {
					t.Fatal("recovery failed", e)
				}
			}
		})
	}
}

func TestEnvironmentProxyFailure(t *testing.T) {
	c := New("", bundle.Windows)
	defer c.Close()
	tr := c.http.Transport.(*http.Transport)
	proxy, _ := url.Parse("http://127.0.0.1:3000")
	tr.Proxy = http.ProxyURL(proxy)
	tr.DialContext = func(_ context.Context, _, addr string) (net.Conn, error) {
		if addr != proxy.Host {
			t.Errorf("bypassed environment proxy: %s", addr)
		}
		return nil, errors.New("offline")
	}
	if _, err := c.Check(t.Context(), "2.5.6"); err != errEnvironmentProxy {
		t.Fatal(err)
	}
	tr.Proxy = func(*http.Request) (*url.URL, error) { return nil, nil }
	tr.DialContext = func(_ context.Context, _, _ string) (net.Conn, error) {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("offline")}
	}
	if _, err := c.Check(t.Context(), "2.5.6"); err != errTarget {
		t.Fatal("direct dial failure incorrectly attributed to proxy", err)
	}
}
