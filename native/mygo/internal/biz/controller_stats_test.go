package biz

import (
	"context"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

type responseMeter struct {
	http.RoundTripper
	bytes atomic.Int64
}
type meteredBody struct {
	io.ReadCloser
	bytes *atomic.Int64
}

func (r meteredBody) Read(p []byte) (int, error) {
	n, err := r.ReadCloser.Read(p)
	r.bytes.Add(int64(n))
	return n, err
}
func (m *responseMeter) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := m.RoundTripper.RoundTrip(req)
	if err == nil {
		resp.Body = meteredBody{resp.Body, &m.bytes}
	}
	return resp, err
}
func (m *responseMeter) CloseIdleConnections() {
	m.RoundTripper.(*http.Transport).CloseIdleConnections()
}

func activeSessions(t testing.TB, n int) (*MihomoProcess, *responseMeter) {
	t.Helper()
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sub":
			fmt.Fprint(w, "proxies:\n  - {name: Local, type: direct}\nproxy-groups:\n  - {name: 节点选择, type: select, proxies: [group]}\n  - {name: group, type: select, proxies: [Local]}\nrules: [\"MATCH,节点选择\"]\n")
		case "/hold":
			fmt.Fprint(w, "a")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(endpoint.Close)
	s, _ := realCore(t, endpoint.URL)
	m := s.mihomo
	meter := &responseMeter{RoundTripper: m.httpClient.Transport}
	m.httpClient.Transport = meter
	st := defaultSettings()
	st.LocalSubscriptionURL = endpoint.URL + "/sub"
	st.RuleProfile, st.Strategy, st.SelectedNode = "subscription", "manual", "Local"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Dispatch(t.Context(), "start", []byte("[]")); err != nil {
		t.Fatal(err)
	}
	p, err := url.Parse(s.proxyURL())
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{Proxy: http.ProxyURL(p), ResponseHeaderTimeout: 3 * time.Second, DisableKeepAlives: true}
	t.Cleanup(transport.CloseIdleConnections)
	for range n {
		req, err := http.NewRequestWithContext(t.Context(), "GET", endpoint.URL+"/hold", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := transport.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		if resp.StatusCode != 200 {
			t.Fatal(resp.StatusCode)
		}
	}
	return m, meter
}

func TestLiveSessionStats(t *testing.T) {
	m, _ := activeSessions(t, 4)
	ctx := t.Context()
	var full struct {
		RuntimeStats
		Connections []struct{}
	}
	if err := m.ctrlRequest(ctx, http.MethodGet, "/connections", nil, &full); err != nil {
		t.Fatal(err)
	}
	stats, err := m.readStats(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(full.Connections) != 4 || stats.ActiveConnections != 4 || len(stats.Waiting) != 0 || stats.UploadTotal <= 0 || stats.DownloadTotal <= 0 ||
		stats.UploadTotal != full.UploadTotal || stats.DownloadTotal != full.DownloadTotal || m.sampledNode(ctx, stats.Selected) != "Local" {
		t.Fatalf("summary mismatch %+v vs %+v", stats, full.RuntimeStats)
	}
	totals, err := m.readStats(ctx, false)
	if err != nil || totals.RuntimeStats != stats.RuntimeStats || totals.Selected != nil || totals.Waiting != nil {
		t.Fatal("ordinary totals differ from sample", err)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "loc=JP\n")
	}))
	t.Cleanup(server.Close)
	ca := filepath.Join(t.TempDir(), "loopback.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSL_CERT_FILE", ca)
	probe, err := m.newConnectivityProbe()
	if err != nil {
		t.Fatal(err)
	}
	result, err := probe.runHTTPProbe(ctx, server.URL, true)
	if err != nil {
		t.Fatal(err)
	}
	if result.code != 200 || result.body != "loc=JP\n" || result.route.Rule != "IPCIDR" || result.route.RulePayload != "127.0.0.0/8" || !slices.Equal(result.route.Chains, []string{"DIRECT"}) {
		t.Fatalf("TLS route not identified: %+v", result)
	}
}

func BenchmarkActiveSessions(b *testing.B) {
	const n = 128
	m, meter := activeSessions(b, n)
	for _, sample := range []bool{false, true} {
		name := "Totals"
		if sample {
			name = "Sample"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			meter.bytes.Store(0)
			for b.Loop() {
				stats, node, err := sessionRead(b.Context(), m, sample)
				if err != nil || stats.ActiveConnections != n || sample && node != "Local" {
					b.Fatal(err, stats.ActiveConnections, node)
				}
			}
			b.ReportMetric(float64(meter.bytes.Load())/float64(b.N), "body-B/op")
		})
	}
}

func sessionRead(ctx context.Context, m *MihomoProcess, sample bool) (RuntimeStats, string, error) {
	stats, err := m.readStats(ctx, sample)
	var node string
	if sample && err == nil {
		node = m.sampledNode(ctx, stats.Selected)
	}
	return stats.RuntimeStats, node, err
}
