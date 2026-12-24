// SPDX-License-Identifier: GPL-3.0-only
package route

import (
	"context"
	"crypto/x509"
	"fmt"
	"net"
	stdhttp "net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/adapter/outbound"
	"github.com/metacubex/mihomo/adapter/outboundgroup"
	"github.com/metacubex/mihomo/adapter/provider"
	C "github.com/metacubex/mihomo/constant"
	P "github.com/metacubex/mihomo/constant/provider"
	"github.com/metacubex/mihomo/tunnel/statistic"
	"github.com/metacubex/tls"
)

// Route the real client and TLS handshake only to this local test server.
type loopbackProbe struct {
	C.Proxy
	addr string
	host string
}

func (p loopbackProbe) DialContext(ctx context.Context, md *C.Metadata) (C.Conn, error) {
	if md.Host != p.host || md.DstPort != 443 || md.NetWork != C.TCP {
		return nil, fmt.Errorf("wrong target")
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", p.addr)
	if err != nil {
		return nil, err
	}
	return outbound.NewConn(conn, p.Proxy), nil
}

func probeServer(srv *httptest.Server, host, name string) loopbackProbe {
	return loopbackProbe{Proxy: adapter.NewProxy(outbound.NewDirectWithOption(outbound.DirectOption{Name: name})), addr: srv.Listener.Addr().String(), host: host}
}

func probeTLS(srv *httptest.Server) *tls.Config {
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	return &tls.Config{RootCAs: roots, ServerName: srv.Certificate().DNSNames[0]}
}

func TestYouYuBandwidth(t *testing.T) {
	for _, code := range []int{200, 307, 503} {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			srv := httptest.NewTLSServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
				if r.Method != "GET" || r.Host != "speed.cloudflare.com" || r.URL.RequestURI() != "/__down?bytes=10000000" || r.Header.Get("Accept-Encoding") != "identity" {
					t.Error("unexpected request")
				}
				if code == 307 {
					w.Header().Set("Location", "https://example.invalid")
				}
				w.WriteHeader(code)
				payload := make([]byte, 64<<10)
				for sent := 0; sent <= bandwidthBytes; sent += len(payload) {
					if _, err := w.Write(payload); err != nil || code != 200 {
						return
					}
				}
			}))
			defer srv.Close()
			cfg := probeTLS(srv)
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			_, before := statistic.DefaultManager.Total()
			result, err := downloadSample(ctx, probeServer(srv, "speed.cloudflare.com", "Test"), cfg)
			if code != 200 {
				if err == nil || result.Bytes != 0 {
					t.Fatal("accepted failed response")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			_, after := statistic.DefaultManager.Total()
			if result.NodeName != "Test" || result.Bytes != bandwidthBytes || result.SampleBytes >= result.Bytes || result.SampleBytes < result.Bytes-4096 || result.DurationMs <= 0 || after-before < result.Bytes {
				t.Fatalf("invalid transfer or metering: %+v, counted %d", result, after-before)
			}
		})
	}
	t.Run("current route", func(t *testing.T) {
		srv := httptest.NewTLSServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
			time.Sleep(30 * time.Millisecond)
			w.Write(make([]byte, 1024))
			w.(stdhttp.Flusher).Flush()
			time.Sleep(20 * time.Millisecond)
			w.Write(make([]byte, 16384))
			w.(stdhttp.Flusher).Flush()
			<-r.Context().Done()
		}))
		defer srv.Close()
		nodes := []C.Proxy{probeServer(srv, "speed.cloudflare.com", "A"), probeServer(srv, "speed.cloudflare.com", "B")}
		source, err := provider.NewCompatibleProvider("local", nodes, provider.NewHealthCheck(nodes, "", 0, 0, true, nil))
		if err != nil {
			t.Fatal(err)
		}
		defer source.Close()
		providers := []P.ProxyProvider{source}
		lb, err := outboundgroup.NewLoadBalance(outboundgroup.GroupCommonOption{Name: "balance"}, outboundgroup.LoadBalanceOption{Strategy: "round-robin"}, nodes[0], providers)
		if err != nil {
			t.Fatal(err)
		}
		lb.Unwrap(nil, true)
		auto, err := outboundgroup.NewURLTest(outboundgroup.GroupCommonOption{Name: "auto"}, outboundgroup.URLTestOption{}, nodes[0], providers)
		if err != nil {
			t.Fatal(err)
		}
		auto.ForceSet("B")
		for _, group := range []C.ProxyAdapter{lb, auto} {
			ctx, cancel := context.WithTimeout(t.Context(), 600*time.Millisecond)
			result, err := downloadSample(ctx, adapter.NewProxy(group), probeTLS(srv))
			cancel()
			if err != nil || result.NodeName != "B" || result.SetupMs < 25 || result.SampleBytes != 16384 || result.Bytes != 17408 || result.DurationMs < 250 {
				t.Fatalf("wrong route or sample: %+v %v", result, err)
			}
			if group.Unwrap(nil, false).Name() != "B" {
				t.Fatal("probe disturbed the next connection")
			}
			t.Logf("%s: %+v", group.Name(), result)
		}
	})
	t.Run("truncated", func(t *testing.T) {
		srv := httptest.NewTLSServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
			w.Write(make([]byte, 8192))
		}))
		defer srv.Close()
		if _, err := downloadSample(t.Context(), probeServer(srv, "speed.cloudflare.com", "Test"), probeTLS(srv)); err == nil {
			t.Fatal("truncated body produced a speed")
		}
	})
}

func TestYouYuExitRegion(t *testing.T) {
	for _, tc := range []struct{ body, expected string }{
		{"ip=192.0.2.1\nloc=JP\n", "JP"},
		{"ip=192.0.2.1\n", ""},
		{"loc=JP-more\n", ""},
		{"loc=00\n", ""},
	} {
		srv := httptest.NewTLSServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
			if r.Method != "GET" || r.Host != "www.cloudflare.com" || r.URL.RequestURI() != "/cdn-cgi/trace" {
				t.Error("unexpected trace request")
			}
			fmt.Fprint(w, tc.body)
		}))
		cfg := probeTLS(srv)
		code, err := exitRegion(t.Context(), probeServer(srv, "www.cloudflare.com", "Test"), cfg)
		srv.Close()
		if code != tc.expected || (err == nil) != (code != "") {
			t.Fatalf("unexpected region %q, %v", code, err)
		}
	}
}
