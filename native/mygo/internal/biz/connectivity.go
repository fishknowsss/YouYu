package biz

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptrace"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type connectivityServiceDef struct {
	Key      string
	Name     string
	URL      string
	ProbeURL string
	Category string
	Kind     string // "trace" | "http" | "flow"
}

// The native probe queue, React page and website demo use the same order.
//
//go:embed connectivity.json
var serviceCatalog []byte

var connectivityServices = func() []connectivityServiceDef {
	var services []connectivityServiceDef
	if err := json.Unmarshal(serviceCatalog, &services); err != nil {
		panic(err)
	}
	return services
}()

// Retain the standalone Windows diagnostic without adding a site to Mac's
// 15-row dashboard or visiting it as part of a normal batch.
var pixverseService = connectivityServiceDef{"pixverse", "PixVerse", "https://app.pixverse.ai", "https://app.pixverse.ai", "ai", "http"}

var regionDisplayNames = map[string]string{
	"JP": "日本", "HK": "中国香港", "TW": "中国台湾", "SG": "新加坡", "US": "美国", "KR": "韩国",
	"GB": "英国", "DE": "德国", "FR": "法国", "NL": "荷兰", "CA": "加拿大", "AU": "澳大利亚",
	"CN": "中国", "IN": "印度", "MY": "马来西亚", "TH": "泰国", "VN": "越南", "PH": "菲律宾",
	"ID": "印度尼西亚", "TR": "土耳其", "BR": "巴西", "AR": "阿根廷", "RU": "俄罗斯", "UA": "乌克兰",
	"SE": "瑞典", "CH": "瑞士", "IT": "意大利", "ES": "西班牙", "PL": "波兰", "FI": "芬兰",
}

func ConnectivityServiceCount() int { return len(connectivityServices) }

func findConnectivityService(key string) (connectivityServiceDef, bool) {
	if key == pixverseService.Key {
		return pixverseService, true
	}
	for _, s := range connectivityServices {
		if s.Key == key {
			return s, true
		}
	}
	return connectivityServiceDef{}, false
}

type TraceData struct {
	IP   string
	Loc  string
	Colo string
}

func ParseTraceData(body string) TraceData {
	var d TraceData
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "ip":
			d.IP = strings.TrimSpace(v)
		case "loc":
			d.Loc = strings.TrimSpace(v)
		case "colo":
			d.Colo = strings.TrimSpace(v)
		}
	}
	return d
}

func formatRegionCode(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if len(code) != 2 {
		return ""
	}
	if zh, ok := regionDisplayNames[code]; ok {
		return zh
	}
	return code
}

func (p *connectivityProbe) test(ctx context.Context, svc connectivityServiceDef) (ConnectivityResult, error) {
	checkedAt := time.Now().UTC().Format(time.RFC3339Nano)
	attempts := 1
	if svc.steam() {
		attempts = 2
	}
	var response probeResponse
	var probeErr error
	for i := 0; i < attempts; i++ {
		if ctx.Err() != nil {
			return ConnectivityResult{}, ctx.Err()
		}
		response, probeErr = p.runHTTPProbe(ctx, svc.ProbeURL, svc.Kind == "trace")
		if probeErr == nil {
			break
		}
	}
	if probeErr != nil {
		if ctx.Err() != nil {
			return ConnectivityResult{}, ctx.Err()
		}
		msg := formatProbeError(probeErr)
		isTimeout := strings.Contains(msg, "超时") || strings.Contains(strings.ToLower(probeErr.Error()), "timeout")
		status, text := "failed", "失败"
		if isTimeout {
			status, text = "timeout", "超时"
		}
		return ConnectivityResult{
			Key: svc.Key, Name: svc.Name, URL: svc.URL, Category: svc.Category,
			Status: status, StatusText: text, Reachability: "unknown", CheckedAt: checkedAt, Error: msg,
		}, nil
	}

	status, reachability, statusText := classifyHTTPProbe(svc.Key, response.code, response.finalURL)
	var trace TraceData
	var region string
	if svc.Kind == "trace" {
		trace = ParseTraceData(response.body)
		region = formatRegionCode(trace.Loc)
	}
	return ConnectivityResult{
		Key:          svc.Key,
		Name:         svc.Name,
		URL:          svc.URL,
		Category:     svc.Category,
		Status:       status,
		StatusText:   statusText,
		Reachability: reachability,
		CheckedAt:    checkedAt,
		HTTPCode:     &response.code,
		FinalURL:     response.finalURL,
		Region:       region,
		IP:           trace.IP,
		Colo:         trace.Colo,
		Timings:      response.timings,
		Rule:         response.route.Rule,
		RulePayload:  response.route.RulePayload,
		Chains:       response.route.Chains,
	}, nil
}

type ConnectivityProgress struct {
	RequestID string             `json:"requestId"`
	Result    ConnectivityResult `json:"result"`
}

// Keep Steam's three diagnostics sequential, followed by at most three
// concurrent sites. A canceled page stops dispatch and joins active probes.
func (s *Service) connectivityBatch(parent context.Context, req *OperationRequest) ([]ConnectivityResult, error) {
	m := s.mihomo
	ctx, generation, done := m.probeSession(parent)
	defer done()
	probe, err := m.newConnectivityProbe()
	if err != nil {
		return nil, err
	}
	origin := m.connectivityOrigin(ctx, generation)
	results := make([]ConnectivityResult, len(connectivityServices))
	run := func(i int) {
		if ctx.Err() != nil {
			return
		}
		r, err := probe.test(ctx, connectivityServices[i])
		if err != nil || ctx.Err() != nil {
			return
		}
		results[i] = r
		if req != nil && s.opts.OnConnectivity != nil {
			s.opts.OnConnectivity(ctx, ConnectivityProgress{RequestID: req.RequestID, Result: r})
		}
	}
	first := 0
	for first < len(connectivityServices) && connectivityServices[first].steam() {
		run(first)
		first++
	}
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(3, len(results)-first) {
		wg.Go(func() {
			for i := range jobs {
				run(i)
			}
		})
	}
	for i := first; i < len(results) && ctx.Err() == nil; i++ {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.saveConnectivity(ctx, origin, results, true)
	return results, ctx.Err()
}

func (s *Service) testConnectivity(parent context.Context, key string) (ConnectivityResult, error) {
	service, ok := findConnectivityService(key)
	if !ok {
		return ConnectivityResult{}, fmt.Errorf("unknown connectivity service: %s", key)
	}
	m := s.mihomo
	ctx, generation, done := m.probeSession(parent)
	defer done()
	probe, err := m.newConnectivityProbe()
	if err != nil {
		return ConnectivityResult{}, err
	}
	var origin connectivityOrigin
	if service.Kind == "trace" {
		origin = m.connectivityOrigin(ctx, generation)
	}
	result, err := probe.test(ctx, service)
	if err != nil {
		return ConnectivityResult{}, err
	}
	if service.Kind == "trace" {
		s.saveConnectivity(ctx, origin, []ConnectivityResult{result}, false)
	}
	return result, ctx.Err()
}

type connectivityOrigin struct {
	scope, node string
	generation  uint64
}

func (m *MihomoProcess) connectivityOrigin(ctx context.Context, generation uint64) connectivityOrigin {
	scope := m.LoadedSubscriptionURL()
	node, err := m.GetCurrentNode(ctx)
	if err != nil {
		return connectivityOrigin{}
	}
	return connectivityOrigin{scope, node, generation}
}

func (s *Service) saveConnectivity(ctx context.Context, origin connectivityOrigin, results []ConnectivityResult, batch bool) {
	if ctx.Err() != nil || origin.scope == "" || origin.node == "" {
		return
	}
	// Serialize only the final local check and commit with manual switches.
	s.opMu.Lock()
	defer s.opMu.Unlock()
	m := s.mihomo
	if ctx.Err() != nil || !s.isRunning() || m.LoadedSubscriptionURL() != origin.scope {
		return
	}
	check, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	node, err := m.GetCurrentNode(check)
	if err != nil || node != origin.node {
		return
	}
	m.cacheMu.Lock()
	current := m.generation == origin.generation
	m.cacheMu.Unlock()
	if !current || ctx.Err() != nil {
		return
	}
	best, ok := selectNetworkOverviewResult(results)
	notify := ok && s.rememberConnectivity(best)
	if batch {
		if err := s.health.SaveAvailability(origin.scope, node, results); err != nil {
			s.logs.Append("无法保存本次节点测试结果")
		} else {
			notify = true
		}
	}
	if notify {
		s.notifyDesktop()
	}
}

func selectNetworkOverviewResult(results []ConnectivityResult) (ConnectivityResult, bool) {
	var fallback ConnectivityResult
	hasFallback := false
	for _, r := range results {
		if _, ok := networkOverviewFrom(r); !ok {
			continue
		}
		if r.Key == "cloudflare" {
			return r, true
		}
		if !hasFallback {
			fallback = r
			hasFallback = true
		}
	}
	return fallback, hasFallback
}

type connectivityProbe struct {
	core   *MihomoProcess
	client *http.Client
}

func (m *MihomoProcess) newConnectivityProbe() (*connectivityProbe, error) {
	port := m.Ports().MixedPort
	if port <= 0 {
		return nil, errors.New("请先启动代理")
	}
	client, err := newProxiedHTTPClient(fmt.Sprintf("http://127.0.0.1:%d", port), 20*time.Second)
	if err != nil {
		return nil, err
	}
	return &connectivityProbe{core: m, client: client}, nil
}

func (s connectivityServiceDef) steam() bool {
	return s.Key == "steam" || s.Key == "steamNetwork" || s.Key == "steamCloud"
}

type probeRoute struct {
	Rule, RulePayload string
	Chains            []string
}

type probeResponse struct {
	code           int
	body, finalURL string
	timings        ConnectivityTimings
	route          probeRoute
}

// Read the route before sending the first HTTPS request. Even a fast 204
// can close the tunnel by the time we've returned from client.Do. The
// controller round trip must not inflate the displayed network timings.
func (m *MihomoProcess) probeRoute(ctx context.Context, port int) probeRoute {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	var info probeRoute
	if err := m.ctrlRequest(ctx, http.MethodGet, fmt.Sprintf("/connections/route?port=%d", port), nil, &info); err != nil {
		return probeRoute{}
	}
	return info
}

func (p *connectivityProbe) runHTTPProbe(ctx context.Context, probeURL string, captureBody bool) (probeResponse, error) {
	started := time.Now()
	var connectDone, tlsDone, firstByte time.Time
	var lookup sync.Once
	var route probeRoute
	var lookupDuration time.Duration
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	trace := &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			lookup.Do(func() {
				if addr, ok := info.Conn.LocalAddr().(*net.TCPAddr); ok {
					start := time.Now()
					route = p.core.probeRoute(ctx, addr.Port)
					lookupDuration = time.Since(start)
				}
			})
		},
		ConnectDone: func(_, _ string, _ error) {
			if connectDone.IsZero() {
				connectDone = time.Now()
			}
		},
		TLSHandshakeDone: func(_ tls.ConnectionState, _ error) {
			if tlsDone.IsZero() {
				tlsDone = time.Now()
			}
		},
		GotFirstResponseByte: func() {
			if firstByte.IsZero() {
				firstByte = time.Now()
			}
		},
	}
	reqCtx := httptrace.WithClientTrace(ctx, trace)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, probeURL, nil)
	if err != nil {
		return probeResponse{}, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 YouYu Connectivity Check")
	resp, err := p.client.Do(req)
	if err != nil {
		return probeResponse{}, err
	}
	defer resp.Body.Close()

	var bodyStr string
	if captureBody {
		data, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024+1))
		if err != nil {
			return probeResponse{}, err
		}
		if len(data) > 64*1024 {
			return probeResponse{}, errors.New("connectivity trace response too large")
		}
		bodyStr = string(data)
	} else {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	}
	total := time.Since(started)
	msPtr := func(d time.Duration) *int {
		if d <= 0 {
			return nil
		}
		v := int(d.Milliseconds())
		if v <= 0 {
			v = 1
		}
		return &v
	}
	var timings ConnectivityTimings
	if !connectDone.IsZero() {
		timings.ConnectMs = msPtr(connectDone.Sub(started))
	}
	if !tlsDone.IsZero() {
		timings.TLSMs = msPtr(tlsDone.Sub(started))
	}
	if !firstByte.IsZero() {
		timings.FirstByteMs = msPtr(firstByte.Sub(started) - lookupDuration)
	}
	timings.TotalMs = msPtr(total - lookupDuration)
	finalURL := probeURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	return probeResponse{code: resp.StatusCode, finalURL: finalURL, body: bodyStr, timings: timings, route: route}, nil
}

func classifyHTTPProbe(key string, code int, finalURL string) (status, reachability, statusText string) {
	if key == "flow" && strings.Contains(finalURL, "/unsupported-country") {
		return "blocked", "blocked", "地区受限"
	}
	if code == 0 {
		return "failed", "unknown", "失败"
	}
	if key == "steamCloud" && code == 404 {
		return "available", "ok", "可用"
	}
	if code == 403 {
		return "available", "guarded", "可达"
	}
	if (code >= 200 && code < 400) || code == 401 {
		return "available", "ok", "可用"
	}
	if code == 451 {
		return "blocked", "blocked", "受限"
	}
	if code >= 500 {
		return "failed", "unknown", "失败"
	}
	return "blocked", "unknown", "受限"
}

func formatProbeError(err error) string {
	msg := err.Error()
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "no such host") || strings.Contains(low, "lookup"):
		return "DNS 解析失败"
	case strings.Contains(low, "x509") || strings.Contains(low, "certificate"):
		return "TLS 证书校验失败"
	case strings.Contains(low, "tls") || strings.Contains(low, "handshake"):
		if strings.Contains(low, "timeout") || strings.Contains(low, "deadline") {
			return "TLS 握手超时"
		}
		return "TLS 握手失败"
	case strings.Contains(low, "timeout") || strings.Contains(low, "deadline"):
		return "TCP 连接超时"
	default:
		return msg
	}
}

// NodeHealthStore persists daily node availability summaries in node-health.json v2.
type StoredNodeAvailability struct {
	NodeName       string `json:"nodeName"`
	Date           string `json:"date"`
	CheckedAt      string `json:"checkedAt"`
	AvailableCount int    `json:"availableCount"`
	TotalCount     int    `json:"totalCount"`
	Percent        int    `json:"percent"`
	Tone           string `json:"tone"`
}

type nodeHealthFile struct {
	Version            int                               `json:"version"`
	AvailabilityByNode map[string]StoredNodeAvailability `json:"availabilityByNode"`
}

type NodeHealthStore struct {
	mu        sync.Mutex
	filePath  string
	file      *nodeHealthFile
	loadError error
}

func NewNodeHealthStore(baseDir string) *NodeHealthStore {
	return &NodeHealthStore{filePath: filepath.Join(baseDir, "node-health.json")}
}

// Windows 1.8.7 used SHA256(JSON.stringify([subscriptionUrl,nodeName])).
// In particular '&' in a signed address must not be HTML-escaped.
func availabilityKey(scope, nodeName string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode([2]string{scope, nodeName})
	sum := sha256.Sum256(bytes.TrimSuffix(buf.Bytes(), []byte{'\n'}))
	return hex.EncodeToString(sum[:])
}

func (s *NodeHealthStore) SaveAvailability(scope, nodeName string, results []ConnectivityResult) error {
	if nodeName == "" || scope == "" || len(results) == 0 {
		return nil
	}
	avail := 0
	for _, r := range results {
		if r.Status == "available" {
			avail++
		}
	}
	total := len(results)
	pct := int(math.Round(float64(avail) * 100 / float64(total)))
	tone := "success"
	if pct < 60 {
		tone = "danger"
	} else if pct < 85 {
		tone = "warning"
	}
	now := time.Now()
	rec := StoredNodeAvailability{NodeName: nodeName, Date: now.Format("2006-01-02"), CheckedAt: now.UTC().Format(time.RFC3339Nano), AvailableCount: avail, TotalCount: total, Percent: pct, Tone: tone}
	s.mu.Lock()
	defer s.mu.Unlock()
	// A later explicit test can recover from a transient read failure.
	if s.loadError != nil {
		s.file = nil
		s.loadError = nil
	}
	f := s.readLocked()
	if s.loadError != nil {
		return s.loadError
	}
	key := availabilityKey(scope, nodeName)
	old, exists := f.AvailabilityByNode[key]
	f.AvailabilityByNode[key] = rec
	if err := writeJSONAtomic(s.filePath, f); err != nil {
		if exists {
			f.AvailabilityByNode[key] = old
		} else {
			delete(f.AvailabilityByNode, key)
		}
		return err
	}
	return nil
}

func (s *NodeHealthStore) Snapshot(scope, nodeName string, running bool, nodes []ProxyNode) CurrentNodeHealth {
	out := CurrentNodeHealth{NodeName: nodeName, DelayStatus: "untested", Availability: NodeAvailabilitySnapshot{Status: "untested", TotalCount: ConnectivityServiceCount()}}
	if !running || nodeName == "" || scope == "" {
		return out
	}
	// Share the exact result shown in the list, including the core's own
	// measurement when no manual probe has run. No extra network request.
	for i := range nodes {
		n := &nodes[i]
		if !n.Active || n.Name != nodeName {
			continue
		}
		switch {
		case n.TestState == "testing":
			out.DelayStatus = "testing"
		case n.TestState == "failed":
			out.DelayStatus = "failed"
		case n.Delay > 0:
			out.DelayStatus = "measured"
			out.Delay = n.Delay
		}
		if n.checkedAt != 0 {
			out.DelayCheckedAt = time.Unix(0, n.checkedAt).UTC().Format(time.RFC3339Nano)
		}
		break
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.readLocked()
	if len(f.AvailabilityByNode) == 0 {
		return out
	}
	if rec, ok := f.AvailabilityByNode[availabilityKey(scope, nodeName)]; ok && rec.NodeName == nodeName && rec.Date == time.Now().Format("2006-01-02") {
		out.Availability = NodeAvailabilitySnapshot{Status: "measured", TotalCount: rec.TotalCount, AvailableCount: &rec.AvailableCount, Percent: &rec.Percent, Tone: rec.Tone, CheckedAt: rec.CheckedAt}
	}
	return out
}

// The locked single-instance profile has a single writer. Opening the
// health file on every snapshot is especially expensive on Windows.
func (s *NodeHealthStore) readLocked() *nodeHealthFile {
	if s.file != nil {
		return s.file
	}
	s.file = &nodeHealthFile{Version: 2, AvailabilityByNode: map[string]StoredNodeAvailability{}}
	data, err := os.ReadFile(s.filePath)
	if errors.Is(err, os.ErrNotExist) {
		return s.file
	}
	var f nodeHealthFile
	if err != nil || json.Unmarshal(data, &f) != nil || f.Version != 2 || f.AvailabilityByNode == nil {
		s.loadError = errors.New("无法读取已有节点记录")
		return s.file
	}
	s.file = &f
	return s.file
}
