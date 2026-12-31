// SPDX-License-Identifier: GPL-3.0-only
package route

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	stdhttp "net/http"
	stdtest "net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/metacubex/http/httptest"
	"github.com/metacubex/mihomo/adapter"
	"github.com/metacubex/mihomo/adapter/outbound"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/transport/anytls"
	"github.com/metacubex/mihomo/transport/anytls/padding"
	"github.com/metacubex/mihomo/transport/anytls/session"
	"github.com/metacubex/mihomo/transport/vmess"
	M "github.com/metacubex/sing/common/metadata"
	N "github.com/metacubex/sing/common/network"
)

// Accept one real TLS session. Later handshakes stall, while new streams on
// the existing session still receive a valid response.
func TestYouYuAnyTLS(t *testing.T) {
	cert := stdtest.NewTLSServer(nil)
	defer cert.Close()
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	ln.SetDeadline(time.Now().Add(5 * time.Second))
	node, err := outbound.NewAnyTLS(outbound.AnyTLSOption{
		Name: "Test", Server: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, Password: "local", SkipCertVerify: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer node.Close()
	proxy := adapter.NewProxy(node)
	go func() {
		raw, err := ln.Accept()
		if err != nil {
			return
		}
		conn := tls.Server(raw, cert.TLS)
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(10 * time.Second))
		var header [34]byte
		if _, err := io.ReadFull(conn, header[:]); err != nil {
			return
		}
		if _, err := io.CopyN(io.Discard, conn, int64(binary.BigEndian.Uint16(header[32:]))); err != nil {
			return
		}
		var scheme atomic.Pointer[padding.PaddingFactory]
		padding.UpdatePaddingScheme(padding.DefaultPaddingScheme, &scheme)
		session.NewServerSession(conn, func(s *session.Stream) {
			if _, err := M.SocksaddrSerializer.ReadAddrPort(s); err != nil || s.HandshakeSuccess() != nil {
				return
			}
			if _, err := stdhttp.ReadRequest(bufio.NewReader(s)); err == nil {
				fmt.Fprint(s, "HTTP/1.1 204 No Content\r\n\r\n")
			}
		}, &scheme).Run()
	}()

	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	md := &C.Metadata{Host: "test.invalid", DstPort: 80, NetWork: C.TCP}
	first, err := proxy.DialContext(ctx, md)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	if _, err := io.WriteString(first, "HEAD / HTTP/1.1\r\nHost: test.invalid\r\n\r\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := stdhttp.ReadResponse(bufio.NewReader(first), nil); err != nil {
		t.Fatal(err)
	}

	probe := func(ctx context.Context) error {
		_, err := proxy.URLTest(ctx, "http://test.invalid/", nil)
		return err
	}
	t.Run("returned session rescues a pending request", func(t *testing.T) {
		wait, stop := context.WithTimeout(ctx, 1500*time.Millisecond)
		defer stop()
		done := make(chan error, 1)
		go func() { done <- probe(wait) }()
		pending, err := ln.Accept()
		if err != nil {
			t.Fatal(err)
		}
		defer pending.Close()
		first.Close()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
	t.Run("desktop probe cannot borrow an idle session", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/delay?view=youyu&timeout=250&url=http://test.invalid/", nil)
		res := httptest.NewRecorder()
		getProxyDelay(res, req.WithContext(context.WithValue(ctx, CtxKeyProxy, proxy)))
		if res.Code != 504 {
			t.Fatalf("new connections are blocked, got %d %s", res.Code, res.Body)
		}
		if err := probe(ctx); err != nil {
			t.Fatalf("lost usable session: %v", err)
		}
	})
}

// The peer drains writes but never initiates a close. A local Close should
// finish its stream cleanly, including on a one-use latency probe.
func TestYouYuAnyTLSStreamClose(t *testing.T) {
	var scheme atomic.Pointer[padding.PaddingFactory]
	padding.UpdatePaddingScheme(padding.DefaultPaddingScheme, &scheme)
	dial := func(context.Context) (net.Conn, error) {
		a, b := net.Pipe()
		go func() { defer b.Close(); io.Copy(io.Discard, b) }()
		return a, nil
	}
	c := session.NewClient(t.Context(), dial, &scheme, 0, 0, 0)
	defer c.Close()
	t.Run("independent probe", func(t *testing.T) {
		conn, err := c.CreateStream(session.WithFreshSession(t.Context()))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Write([]byte("test")); err != nil {
			t.Fatal(err)
		}
		if err := conn.Close(); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("write during close", func(t *testing.T) {
		for range 20 {
			conn, err := c.CreateStream(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			start, done := make(chan struct{}), make(chan struct{})
			go func() { defer close(done); <-start; conn.Write([]byte("test")) }()
			close(start)
			if err := conn.Close(); err != nil {
				t.Fatal(err)
			}
			<-done
			if _, err := conn.Write([]byte("late")); err == nil {
				t.Fatal("write after close")
			}
		}
	})
}

func TestYouYuAnyTLSImmediateDisconnect(t *testing.T) {
	var scheme atomic.Pointer[padding.PaddingFactory]
	padding.UpdatePaddingScheme(padding.DefaultPaddingScheme, &scheme)
	c := session.NewClient(t.Context(), func(context.Context) (net.Conn, error) {
		a, b := net.Pipe()
		b.Close()
		return a, nil
	}, &scheme, 0, 0, 0)
	defer c.Close()
	for range 40 {
		conn, err := c.CreateStream(t.Context())
		if err != nil {
			continue
		}
		conn.SetReadDeadline(time.Now().Add(time.Second))
		if _, err := conn.Read(make([]byte, 1)); err == nil {
			t.Fatal("missing disconnect")
		}
		conn.Close()
	}
}

func TestYouYuAnyTLSRapidReuse(t *testing.T) {
	var scheme atomic.Pointer[padding.PaddingFactory]
	padding.UpdatePaddingScheme(padding.DefaultPaddingScheme, &scheme)
	c := session.NewClient(t.Context(), func(context.Context) (net.Conn, error) {
		a, b := net.Pipe()
		go session.NewServerSession(b, func(s *session.Stream) { io.Copy(io.Discard, s) }, &scheme).Run()
		return a, nil
	}, &scheme, 0, 0, 0)
	defer c.Close()
	for range 20 {
		conn, err := c.CreateStream(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := conn.Write([]byte("test")); err != nil {
			t.Fatal(err)
		}
		if err := conn.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

type prefacePipe struct {
	N.Dialer
	net.Conn
	writing chan struct{}
}

func (p *prefacePipe) DialContext(context.Context, string, M.Socksaddr) (net.Conn, error) {
	return p, nil
}

func (p *prefacePipe) Write(b []byte) (int, error) {
	if len(b) > 0 && b[0] == 23 { // TLS 1.2 application data
		select {
		case p.writing <- struct{}{}:
		default:
		}
	}
	return p.Conn.Write(b)
}

func TestYouYuAnyTLSPrefaceCancellation(t *testing.T) {
	cert := stdtest.NewTLSServer(nil)
	defer cert.Close()
	a, b := net.Pipe()
	defer b.Close()
	serverTLS := cert.TLS.Clone()
	serverTLS.MaxVersion = tls.VersionTLS12
	go tls.Server(b, serverTLS).Handshake()
	p := &prefacePipe{Conn: a, writing: make(chan struct{}, 1)}
	c := anytls.NewClient(t.Context(), anytls.ClientConfig{
		Dialer: p, TLSConfig: &vmess.TLSConfig{Host: "test.invalid", SkipCertVerify: true},
	})
	defer c.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		conn, err := c.CreateProxy(ctx, M.ParseSocksaddr("test.invalid:443"))
		if conn != nil {
			conn.Close()
		}
		done <- err
	}()
	select {
	case <-p.writing:
	case err := <-done:
		t.Fatal("failed before preface", err)
	case <-time.After(3 * time.Second):
		t.Fatal("did not reach preface")
	}
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("wrong cancellation", err)
		}
	case <-time.After(time.Second):
		t.Fatal("canceled dial stuck writing preface")
	}
}
