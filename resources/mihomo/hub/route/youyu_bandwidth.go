// SPDX-License-Identifier: GPL-3.0-only
// YouYu's per-proxy download test. Mounted under Mihomo's authenticated controller.
package route

import (
	"context"
	"errors"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"
	"github.com/metacubex/mihomo/component/ca"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/tunnel/statistic"
	"github.com/metacubex/tls"
)

const bandwidthBytes = 10_000_000

var bandwidthBusy atomic.Bool

type bandwidthSample struct {
	Bytes      int64 `json:"bytes"`
	DurationMs int64 `json:"durationMs"`
}

func measureBandwidth(w http.ResponseWriter, r *http.Request) {
	seconds, err := strconv.Atoi(r.URL.Query().Get("seconds"))
	if err != nil || seconds < 3 || seconds > 5 {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		return
	}
	if !bandwidthBusy.CompareAndSwap(false, true) {
		render.Status(r, http.StatusConflict)
		render.JSON(w, r, newError("Bandwidth test in progress"))
		return
	}
	defer bandwidthBusy.Store(false)

	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(seconds)*time.Second)
	defer cancel()
	proxy := r.Context().Value(CtxKeyProxy).(C.Proxy)
	config, err := ca.GetTLSConfig(ca.Option{})
	var sample bandwidthSample
	if err == nil {
		sample, err = downloadSample(ctx, proxy, config)
	}
	if err != nil {
		render.Status(r, http.StatusBadGateway)
		render.JSON(w, r, newError("Bandwidth test failed"))
		return
	}
	render.JSON(w, r, sample)
}

// The HTTP transport can finish a TLS handshake after RoundTrip returns.
// Own the socket through cancellation and make the two close paths idempotent.
type probeConn struct {
	net.Conn
	once sync.Once
}

func (c *probeConn) Close() (err error) {
	c.once.Do(func() { err = c.Conn.Close() })
	return
}

// Use the named outbound directly. A single RoundTrip never follows redirects,
// changes the user's group selection or reuses a connection from another node.
func downloadSample(ctx context.Context, proxy C.Proxy, config *tls.Config) (bandwidthSample, error) {
	var sample bandwidthSample
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://speed.cloudflare.com/__down?bytes="+strconv.Itoa(bandwidthBytes), nil)
	if err != nil {
		return sample, err
	}
	req.Header.Set("User-Agent", "YouYu Bandwidth Check")
	req.Header.Set("Accept-Encoding", "identity")
	start := time.Now()
	md := &C.Metadata{NetWork: C.TCP, Type: C.INNER, Host: req.URL.Hostname(), DstPort: 443}
	out, err := proxy.DialContext(ctx, md)
	if err != nil {
		return sample, err
	}
	conn := &probeConn{Conn: statistic.NewTCPTracker(out, statistic.DefaultManager, md, nil, 0, 0, true)}
	defer conn.Close()
	transport := &http.Transport{
		TLSClientConfig:    config,
		DisableCompression: true,
		DisableKeepAlives:  true,
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			return conn, nil
		},
	}
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return sample, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || (resp.Header.Get("Content-Encoding") != "" && resp.Header.Get("Content-Encoding") != "identity") {
		return sample, errors.New("unexpected bandwidth response")
	}
	sample.Bytes, err = io.Copy(io.Discard, io.LimitReader(resp.Body, bandwidthBytes))
	sample.DurationMs = time.Since(start).Milliseconds()
	if sample.DurationMs < 1 {
		sample.DurationMs = 1
	}
	if sample.Bytes == 0 || (err != nil && ctx.Err() != context.DeadlineExceeded) {
		return bandwidthSample{}, errors.New("incomplete bandwidth response")
	}
	return sample, nil
}
