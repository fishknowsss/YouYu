package update

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"time"
)

type phaseClock struct {
	sync.Mutex
	start  time.Time
	stamps map[string]int64
}

func (c *phaseClock) mark(name string) {
	c.Lock()
	defer c.Unlock()
	if _, ok := c.stamps[name]; !ok {
		c.stamps[name] = time.Since(c.start).Milliseconds()
	}
}

type measurePath struct {
	t  *http.Transport
	id string
}

func (p measurePath) CloseIdleConnections() { p.t.CloseIdleConnections() }
func (p measurePath) RoundTrip(q *http.Request) (*http.Response, error) {
	c := &phaseClock{start: time.Now(), stamps: make(map[string]int64)}
	h := &httptrace.ClientTrace{
		DNSStart: func(httptrace.DNSStartInfo) { c.mark("dns") }, DNSDone: func(i httptrace.DNSDoneInfo) {
			if i.Err != nil {
				c.mark("dns-err")
			} else {
				c.mark("resolved")
			}
		},
		ConnectStart: func(_, _ string) { c.mark("dial") }, ConnectDone: func(_, _ string, e error) {
			if e == nil {
				c.mark("tcp")
			} else {
				c.mark("dial-err")
			}
		},
		TLSHandshakeStart: func() { c.mark("handshake") }, TLSHandshakeDone: func(_ tls.ConnectionState, e error) {
			if e == nil {
				c.mark("tls")
			} else {
				c.mark("tls-err")
			}
		},
		GotConn: func(i httptrace.GotConnInfo) {
			c.mark("conn")
			if i.Reused {
				c.mark("reused")
			}
		},
		WroteRequest: func(httptrace.WroteRequestInfo) { c.mark("sent") }, GotFirstResponseByte: func() { c.mark("header") },
	}
	r, err := p.t.RoundTrip(q.WithContext(httptrace.WithClientTrace(q.Context(), h)))
	state := "ok"
	status := 0
	proto := ""
	if err != nil {
		var neterr net.Error
		switch {
		case errors.Is(err, context.Canceled):
			state = "canceled"
		case errors.Is(err, context.DeadlineExceeded):
			state = "deadline"
		case errors.Is(err, io.EOF):
			state = "eof"
		case errors.As(err, &neterr) && neterr.Timeout():
			state = "timeout"
		default:
			state = fmt.Sprintf("%T", err)
		}
	} else {
		status = r.StatusCode
		proto = r.Proto
	}
	c.Lock()
	b, _ := json.Marshal(c.stamps)
	c.Unlock()
	fmt.Printf("WIRE %s %s %d %s %d %s %s\n", p.id, q.URL.Hostname(), time.Since(c.start).Milliseconds(), state, status, proto, b)
	return r, err
}

func measureConfig(t *testing.T) (string, string) {
	b, err := os.ReadFile("../../product/update-channel.json")
	var cfg struct{ PublicKey string }
	if err != nil || json.Unmarshal(b, &cfg) != nil || cfg.PublicKey == "" {
		t.Fatal("key")
	}
	target := map[string]string{"darwin": "mac-arm64", "windows": "windows-x64"}[runtime.GOOS]
	if target == "" {
		t.Fatal("target")
	}
	return cfg.PublicKey, target
}
func TestMeasureNative(t *testing.T) {
	if os.Getenv("MEASURE_FEED") != "1" {
		t.Skip("isolated live lab")
	}
	key, target := measureConfig(t)
	n, _ := strconv.Atoi(os.Getenv("SAMPLES"))
	if n <= 0 || n > 60 {
		n = 12
	}
	var proxy *url.URL
	if m := os.Getenv("LAB_PROXY"); m != "" {
		u, e := url.Parse(m)
		if e != nil || u.Scheme != "http" || u.Hostname() != "127.0.0.1" || u.User != nil {
			t.Fatal("loopback only")
		}
		proxy = u
	}
	fmt.Println("NATIVE", runtime.GOOS, runtime.GOARCH, runtime.Version(), target, "samples", n)
	modes := []string{"native"}
	if proxy != nil {
		modes = append(modes, "proxy")
	}
	for i := 0; i < n; i++ {
		for _, mode := range modes {
			if mode == "proxy" && i%2 != 0 {
				continue
			}
			id := fmt.Sprintf("%s-%d", mode, i)
			client := New(key, target)
			tr := client.http.Transport.(*http.Transport)
			if mode == "proxy" {
				tr.Proxy = http.ProxyURL(proxy)
			} else {
				u, err := tr.Proxy(&http.Request{URL: &url.URL{Scheme: "https", Host: "dl.fishknowsss.com"}})
				if err != nil || u != nil {
					t.Fatal("unexpected environment proxy")
				}
			}
			client.http.Transport = measurePath{tr, id}
			begin := time.Now()
			offer, err := client.Check(t.Context(), "2.4.11")
			elapsed := time.Since(begin).Milliseconds()
			client.Close()
			if err != nil {
				fmt.Println("OBS", id, elapsed, "error", err)
				continue
			}
			if offer == nil || offer.Release().Version != "2.4.12" || !offer.Release().Authentic(key, target) {
				t.Fatal("wrong public release")
			}
			fmt.Println("OBS", id, elapsed, "verified")
		}
		if i+1 < n {
			time.Sleep(450 * time.Millisecond)
		}
	}
}
