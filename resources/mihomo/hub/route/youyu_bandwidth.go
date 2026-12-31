// SPDX-License-Identifier: GPL-3.0-only
// YouYu's per-proxy download test. Mounted under Mihomo's authenticated controller.
package route

import (
	"bufio"
	"context"
	"errors"
	"github.com/metacubex/mihomo/tunnel"
	"io"
	"net"
	"strconv"
	"strings"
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
	NodeName    string  `json:"nodeName"`
	Bytes       int64   `json:"bytes"`
	SampleBytes int64   `json:"sampleBytes"`
	SetupMs     int64   `json:"setupMs"`
	DurationMs  float64 `json:"durationMs"`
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
	start := time.Now()
	target := "https://speed.cloudflare.com/__down?bytes=" + strconv.Itoa(bandwidthBytes)
	err := probeOutbound(ctx, proxy, config, target, "YouYu Bandwidth Check", func(body io.Reader, node string) error {
		// Exclude setup and the first buffered bytes from both sides of the
		// rate calculation. They still count against the same body limit.
		var first [4096]byte
		n, err := io.ReadAtLeast(body, first[:], 1)
		if err != nil {
			return err
		}
		ready := time.Now()
		sample.NodeName = node
		sample.SetupMs = ready.Sub(start).Milliseconds()
		sample.SampleBytes, err = io.Copy(io.Discard, io.LimitReader(body, bandwidthBytes-int64(n)))
		sample.Bytes = int64(n) + sample.SampleBytes
		sample.DurationMs = float64(time.Since(ready)) / float64(time.Millisecond)
		return err
	})
	timedOut := ctx.Err() == context.DeadlineExceeded
	if sample.NodeName == "" || sample.SampleBytes <= 0 || sample.DurationMs <= 0 ||
		ctx.Err() == context.Canceled || (!timedOut && (err != nil || sample.Bytes != bandwidthBytes)) ||
		(sample.Bytes < bandwidthBytes && sample.DurationMs < 250) {
		return bandwidthSample{}, errors.New("incomplete bandwidth response")
	}
	return sample, nil
}

// Only the two-letter location leaves the core. Never return the address,
// cookies, or the trace body to the controller.
func measureRegion(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	proxy := r.Context().Value(CtxKeyProxy).(C.Proxy)
	config, err := ca.GetTLSConfig(ca.Option{})
	var code string
	if err == nil {
		code, err = exitRegion(ctx, proxy, config)
	}
	if err != nil {
		render.Status(r, http.StatusBadGateway)
		render.JSON(w, r, newError("Region unavailable"))
		return
	}
	render.JSON(w, r, render.M{"region": code})
}

func exitRegion(ctx context.Context, proxy C.Proxy, config *tls.Config) (string, error) {
	var code string
	err := probeOutbound(ctx, proxy, config, "https://www.cloudflare.com/cdn-cgi/trace", "YouYu Connectivity Check", func(body io.Reader, _ string) error {
		lines := bufio.NewScanner(io.LimitReader(body, 8192))
		for lines.Scan() {
			value, ok := strings.CutPrefix(lines.Text(), "loc=")
			if ok && len(value) == 2 && value[0] >= 'A' && value[0] <= 'Z' && value[1] >= 'A' && value[1] <= 'Z' {
				code = value
				return nil
			}
		}
		return errors.New("missing region")
	})
	return code, err
}

func probeOutbound(ctx context.Context, proxy C.Proxy, config *tls.Config, target, agent string, read func(io.Reader, string) error) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Accept-Encoding", "identity")
	md := &C.Metadata{NetWork: C.TCP, Type: C.INNER, Host: req.URL.Hostname(), DstPort: 443}
	out, err := dialNamedOutbound(ctx, proxy, md, false)
	if err != nil {
		return err
	}
	conn := &probeConn{Conn: out}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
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
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || (resp.Header.Get("Content-Encoding") != "" && resp.Header.Get("Content-Encoding") != "identity") {
		return errors.New("unexpected probe response")
	}
	return read(resp.Body, out.Chains().Last())
}

func dialNamedOutbound(ctx context.Context, proxy C.Proxy, md *C.Metadata, proxyOnly bool) (C.Conn, error) {
	// Resolve exactly once using the probe destination. Dial only the
	// resulting leaf, avoiding group retries, health checks and round-robin
	// advancement on behalf of the user's next connection.
	var groups []C.Proxy
	seen := make(map[string]bool)
	for {
		next := proxy.Unwrap(md, false)
		if next == nil {
			break
		}
		if seen[proxy.Name()] {
			return nil, errors.New("cyclic probe route")
		}
		seen[proxy.Name()] = true
		groups = append(groups, proxy)
		proxy = next
	}
	// Pinned Mihomo orders concrete client outbounds after built-ins and groups.
	// Refuse DIRECT (including aliases), unresolved groups and unknown types.
	if proxyOnly && (proxy.Type() < C.Shadowsocks || proxy.Type() > C.GostRelay) {
		return nil, errors.New("update requires a proxy outbound")
	}
	md.YouYuOwner = tunnel.DesktopOwner()
	md.Process = "YouYu"
	out, err := proxy.DialContext(ctx, md)
	if err != nil {
		return nil, err
	}
	for i := len(groups) - 1; i >= 0; i-- {
		out.AppendToChains(groups[i])
	}
	return statistic.NewTCPTracker(out, statistic.DefaultManager, md, nil, 0, 0, true), nil
}
