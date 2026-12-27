package biz

import (
	"bytes"
	"cmp"
	"context"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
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
	started := time.Now().UnixMilli()
	stats, err := m.readStats(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(full.Connections) != 4 || stats.ActiveConnections != 4 || stats.UploadTotal <= 0 || stats.DownloadTotal <= 0 ||
		stats.UploadTotal != full.UploadTotal || stats.DownloadTotal != full.DownloadTotal || m.sampledNode(stats.Selected) != "Local" {
		t.Fatalf("summary mismatch %+v vs %+v", stats, full.RuntimeStats)
	}
	var totals controllerStats
	if err := m.ctrlRequest(ctx, http.MethodGet, "/connections/summary", nil, &totals); err != nil {
		t.Fatal(err)
	}
	if stats.SampledAt < started || totals.SampledAt < stats.SampledAt || totals.SampledAt > time.Now().UnixMilli() {
		t.Fatal("invalid controller clock", stats.SampledAt, totals.SampledAt)
	}
	totals.SampledAt = stats.SampledAt
	if totals.RuntimeStats != stats.RuntimeStats || totals.Selected != nil || totals.Rates != nil || stats.Rates != nil {
		t.Fatal("ordinary totals differ from sample", totals.RuntimeStats, stats.RuntimeStats)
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
	result, err := probe.runHTTPProbe(ctx, server.URL, probeOptions{captureBody: true, strictLimit: true, maxBytes: defaultTraceBodyLimit})
	if err != nil {
		t.Fatal(err)
	}
	if result.code != 200 || result.body != "loc=JP\n" || result.route.Rule != "IPCIDR" || result.route.RulePayload != "127.0.0.0/8" || !slices.Equal(result.route.Chains, []string{"DIRECT"}) {
		t.Fatalf("TLS route not identified: %+v", result)
	}
}

func TestLiveBackgroundRates(t *testing.T) {
	t.Parallel()
	m, _ := activeSessions(t, 1)
	// No UI reads between establishing the connection and the first two ticks.
	time.Sleep(2100 * time.Millisecond)
	deadline := time.Now().Add(4 * time.Second)
	for {
		stats, err := m.readSummary(t.Context(), "?sample=rates")
		if err != nil {
			t.Fatal(err)
		}
		if len(stats.Rates) >= 2 {
			first, last := stats.Rates[0], stats.Rates[len(stats.Rates)-1]
			if first.At >= last.At || last.At > stats.SampledAt || stats.Selected != nil {
				t.Fatal("expected chronological history without route or connection details", stats.Rates)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("missing background history", stats.Rates)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func TestLiveSessionPreview(t *testing.T) {
	const n = 32
	m, meter := activeSessions(t, n)
	for _, path := range []string{"/connections/preview", "/connections/desktop"} {
		resp, err := m.httpClient.Get(fmt.Sprintf("http://127.0.0.1:%d%s", m.Ports().ControllerPort, path))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatal("unauthenticated response", path, resp.StatusCode)
		}
	}
	meter.bytes.Store(0)
	full, err := m.ReadConnections(t.Context())
	if err != nil || full.TotalCount != n || len(full.Connections) != n {
		t.Fatal("incomplete details", full.TotalCount, len(full.Connections), err)
	}
	detailBytes := meter.bytes.Swap(0)
	preview, err := m.readConnections(t.Context(), true)
	if err != nil || preview.TotalCount != n || len(preview.Connections) != 24 ||
		preview.UploadTotal != full.UploadTotal || preview.DownloadTotal != full.DownloadTotal {
		t.Fatal("invalid preview", preview.TotalCount, len(preview.Connections), err)
	}
	t.Logf("%d live connections: controller bodies preview=%d B detail=%d B", n, meter.bytes.Load(), detailBytes)
	slices.SortFunc(full.Connections, func(a, b ActiveConnection) int {
		return cmp.Or(cmp.Compare(b.Upload+b.Download, a.Upload+a.Download), cmp.Compare(a.ID, b.ID))
	})
	for i, got := range preview.Connections {
		want := full.Connections[i]
		if want.Host != "127.0.0.1" || want.SourceIP != "127.0.0.1" || want.Network != "tcp" ||
			want.Type == "" || want.Start == "" || want.DestinationPort == "" || !slices.Equal(want.Chains, []string{"DIRECT"}) {
			t.Fatal("incomplete connection", want)
		}
		want.Start, want.Type, want.DestinationIP, want.SourceIP = "", "", "", ""
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("different connection at %d: %+v vs %+v", i, got, want)
		}
	}
}

func TestConnectionViewBounds(t *testing.T) {
	var missing atomic.Bool
	ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/connections/preview":
			w.Header().Set("YouYu-Connection-Rows", "24")
			if missing.Load() {
				fmt.Fprint(w, `{"totalCount":0}`)
			} else {
				fmt.Fprint(w, `{"totalCount":5000,"connections":[]}`)
			}
		case "/connections/desktop":
			fmt.Fprint(w, `{"totalCount":0,"connections":[]}`)
			block := bytes.Repeat([]byte(" "), 64<<10)
			for range 129 {
				if _, err := w.Write(block); err != nil {
					break
				}
			}
		default:
			t.Errorf("unexpected endpoint: %s", r.URL)
		}
		return true
	})
	svc := cloudTestService(t, t.TempDir(), "")
	attachMockRunningCore(t, svc, ctrl, "https://sub.invalid")
	if _, err := svc.Dispatch(t.Context(), "getConnections", []byte(`["preview"]`)); err == nil {
		t.Fatal("accepted truncated preview")
	}
	missing.Store(true)
	if _, err := svc.mihomo.readConnections(t.Context(), true); err == nil {
		t.Fatal("preallocation masked the missing connections field")
	}
	if _, err := svc.mihomo.ReadConnections(t.Context()); err == nil {
		t.Fatal("missing controller body limit")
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
		node = m.sampledNode(stats.Selected)
	}
	return stats.RuntimeStats, node, err
}

func TestLargeConnectionFrameAndCounterDelta(t *testing.T) {
	const count = 12000
	ctrl := newMockController(t, func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("YouYu-Connection-Rows", "12000")
		cursor := r.URL.Query().Get("cursor")
		if cursor != "" {
			fmt.Fprintf(w, `{"cursor":"conn-002","basedOn":"%s","totalCount":12000,"connections":[],"counters":[`, cursor)
		} else {
			fmt.Fprint(w, `{"cursor":"conn-001","totalCount":12000,"connections":[`)
		}
		name := string(bytes.Repeat([]byte("a"), 720))
		for i := range count {
			if i != 0 {
				fmt.Fprint(w, ",")
			}
			if cursor == "" {
				fmt.Fprintf(w, `{"id":"%d","chains":["%s"],"download":45}`, i, name)
			} else {
				fmt.Fprintf(w, `{"id":"%d","up":5,"down":80}`, i)
			}
		}
		fmt.Fprint(w, "]}")
		return true
	})
	svc := cloudTestService(t, t.TempDir(), "")
	defer svc.Close()
	attachMockRunningCore(t, svc, ctrl, "https://sub.invalid")
	frame, err := svc.mihomo.ReadConnections(t.Context())
	if err != nil || len(frame.Connections) != count || frame.Cursor != "conn-001" {
		t.Fatal("large frame failed", err)
	}
	next, err := svc.mihomo.connectionFrame(t.Context(), false, frame.Cursor)
	if err != nil || len(next.Counters) != count || next.Counters[100].Download != 80 || next.BasedOn != frame.Cursor {
		t.Fatal("counter delta failed", err)
	}
}
