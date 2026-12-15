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

	"github.com/metacubex/mihomo/adapter/outbound"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/tunnel/statistic"
	"github.com/metacubex/tls"
)

// Route the real client and TLS handshake only to this local test server.
type loopbackProbe struct {
	C.Proxy
	addr string
}

func (p loopbackProbe) DialContext(ctx context.Context, md *C.Metadata) (C.Conn, error) {
	if md.Host != "speed.cloudflare.com" || md.DstPort != 443 || md.NetWork != C.TCP {
		return nil, fmt.Errorf("wrong target")
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", p.addr)
	if err != nil {
		return nil, err
	}
	return outbound.NewConn(conn, outbound.NewDirect()), nil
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
			roots := x509.NewCertPool()
			roots.AddCert(srv.Certificate())
			cfg := &tls.Config{RootCAs: roots, ServerName: srv.Certificate().DNSNames[0]}
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			defer cancel()
			_, before := statistic.DefaultManager.Total()
			result, err := downloadSample(ctx, loopbackProbe{addr: srv.Listener.Addr().String()}, cfg)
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
			if result.Bytes != bandwidthBytes || result.DurationMs <= 0 || after-before < result.Bytes {
				t.Fatalf("invalid transfer or metering: %+v, counted %d", result, after-before)
			}
		})
	}
}
