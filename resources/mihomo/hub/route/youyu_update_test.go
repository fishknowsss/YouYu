// SPDX-License-Identifier: GPL-3.0-only
package route

import (
	"context"
	"io"
	stdhttp "net/http"
	stdtest "net/http/httptest"
	"testing"
	"time"

	"github.com/metacubex/http"
	"github.com/metacubex/http/httptest"
	C "github.com/metacubex/mihomo/constant"
)

type updateTestProxy struct{ loopbackProbe }

func (updateTestProxy) Type() C.AdapterType { return C.Http }

type updateTestGroup struct{ C.Proxy }

func (g updateTestGroup) Unwrap(*C.Metadata, bool) C.Proxy { return g.Proxy }

func TestYouYuUpdate(t *testing.T) {
	dest := stdtest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		conn, rw, err := stdhttp.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		_, _ = rw.WriteString("pong")
		_ = rw.Flush()
	}))
	defer dest.Close()
	direct := probeServer(dest, "github.com", "aliased")
	for _, tc := range []struct {
		label, host, token string
		proxy              C.Proxy
		status             int
	}{
		{"upgrade", "github.com", "test", updateTestGroup{updateTestProxy{direct}}, 101},
		{"direct in group", "github.com", "test", updateTestGroup{direct}, 502},
		{"forbidden host", "github.com.invalid", "test", updateTestProxy{direct}, 400},
		{"forbidden port", "github.com:8443", "test", updateTestProxy{direct}, 400},
		{"authentication", "github.com", "wrong", updateTestProxy{direct}, 401},
	} {
		t.Run(tc.label, func(t *testing.T) {
			router := authentication("test")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				openDesktopUpdate(w, r.WithContext(context.WithValue(r.Context(), CtxKeyProxy, tc.proxy)))
			}))
			srv := httptest.NewServer(router)
			defer srv.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			req, err := stdhttp.NewRequestWithContext(ctx, "POST", srv.URL, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+tc.token)
			req.Header.Set("Connection", "Upgrade")
			req.Header.Set("Upgrade", "youyu-update")
			req.Header.Set("YouYu-Update-Host", tc.host)
			resp, err := stdhttp.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != tc.status {
				t.Fatalf("got %d, want %d", resp.StatusCode, tc.status)
			}
			if tc.status == 101 {
				if _, err := io.WriteString(resp.Body.(io.Writer), "GET / HTTP/1.0\r\n\r\n"); err != nil {
					t.Fatal(err)
				}
				var data [4]byte
				if _, err := io.ReadFull(resp.Body, data[:]); err != nil || string(data[:]) != "pong" {
					t.Fatalf("relay: %q, %v", data, err)
				}
			}
		})
	}
}
