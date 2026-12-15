package biz

import (
	"context"
	"crypto/tls"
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

var connectivityServices = []connectivityServiceDef{
	{"steam", "Steam", "https://store.steampowered.com", "https://store.steampowered.com/robots.txt", "special", "http"},
	{"steamNetwork", "Steam 联机", "https://api.steampowered.com", "https://api.steampowered.com/ISteamDirectory/GetCMList/v1/?cellid=0&format=json", "special", "http"},
	{"steamCloud", "Steam 云同步", "https://steamcloud-ugc.storage.googleapis.com", "https://steamcloud-ugc.storage.googleapis.com", "special", "http"},
	{"chatgpt", "ChatGPT", "https://chatgpt.com", "https://chatgpt.com/cdn-cgi/trace", "ai", "trace"},
	{"claude", "Claude", "https://claude.ai", "https://claude.ai/cdn-cgi/trace", "ai", "trace"},
	{"gemini", "Gemini", "https://gemini.google.com", "https://gemini.google.com", "ai", "http"},
	{"flow", "Flow", "https://labs.google/fx/tools/flow", "https://labs.google/fx/tools/flow", "special", "flow"},
	{"pixverse", "PixVerse", "https://app.pixverse.ai", "https://app.pixverse.ai", "ai", "http"},
	{"microsoftStore", "Microsoft 商店", "https://apps.microsoft.com", "https://apps.microsoft.com", "special", "http"},
	{"discord", "Discord", "https://discord.com", "https://discord.com/api/v10/gateway", "special", "http"},
	{"turnstile", "Cloudflare 验证", "https://challenges.cloudflare.com", "https://challenges.cloudflare.com/turnstile/v0/api.js", "special", "http"},
	{"recaptcha", "Google 验证", "https://www.recaptcha.net", "https://www.recaptcha.net/recaptcha/api.js", "special", "http"},
	{"hcaptcha", "hCaptcha", "https://js.hcaptcha.com", "https://js.hcaptcha.com/1/api.js", "special", "http"},
	{"google", "Google", "https://www.google.com", "https://www.google.com/generate_204", "global", "http"},
	{"cloudflare", "Cloudflare", "https://www.cloudflare.com", "https://www.cloudflare.com/cdn-cgi/trace", "global", "trace"},
}

// Optional extra diagnostic service (t.co short-link redirect check) for
// detecting nodes/Carriers that block X/Twitter short links.
var shortLinkService = connectivityServiceDef{
	Key: "tco", Name: "t.co 短链", URL: "https://t.co", ProbeURL: "https://t.co",
	Category: "special", Kind: "http",
}

var regionDisplayNames = map[string]string{
	"JP": "日本", "HK": "中国香港", "TW": "中国台湾", "SG": "新加坡", "US": "美国", "KR": "韩国",
	"GB": "英国", "DE": "德国", "FR": "法国", "NL": "荷兰", "CA": "加拿大", "AU": "澳大利亚",
	"CN": "中国", "IN": "印度", "MY": "马来西亚", "TH": "泰国", "VN": "越南", "PH": "菲律宾",
	"ID": "印度尼西亚", "TR": "土耳其", "BR": "巴西", "AR": "阿根廷", "RU": "俄罗斯", "UA": "乌克兰",
	"SE": "瑞典", "CH": "瑞士", "IT": "意大利", "ES": "西班牙", "PL": "波兰", "FI": "芬兰",
}

func ConnectivityServiceCount() int { return len(connectivityServices) }

func findConnectivityService(key string) (connectivityServiceDef, bool) {
	if key == shortLinkService.Key {
		return shortLinkService, true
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

func TestConnectivityService(ctx context.Context, mihomo *MihomoProcess, key string) (ConnectivityResult, error) {
	svc, ok := findConnectivityService(key)
	if !ok {
		return ConnectivityResult{}, fmt.Errorf("unknown connectivity service: %s", key)
	}
	if !mihomo.IsRunning() {
		return ConnectivityResult{
			Key: svc.Key, Name: svc.Name, URL: svc.URL, Category: svc.Category,
			Status: "failed", StatusText: "未启动", Reachability: "unknown", Error: "先启动代理",
		}, nil
	}
	checkedAt := time.Now().UTC().Format(time.RFC3339Nano)
	attempts := 1
	if svc.Key == "steam" || svc.Key == "steamNetwork" || svc.Key == "steamCloud" {
		attempts = 2
	}
	var response probeResponse
	var probeErr error
	for i := 0; i < attempts; i++ {
		if ctx.Err() != nil {
			return ConnectivityResult{}, ctx.Err()
		}
		response, probeErr = mihomo.runHTTPProbe(ctx, svc.ProbeURL, svc.Kind == "trace")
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

func TestAllConnectivity(ctx context.Context, mihomo *MihomoProcess) ([]ConnectivityResult, error) {
	results := make([]ConnectivityResult, len(connectivityServices))
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	var firstErr error
	var errMu sync.Mutex
	for i, svc := range connectivityServices {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(idx int, key string) {
			defer wg.Done()
			defer func() { <-sem }()
			r, err := TestConnectivityService(ctx, mihomo, key)
			if err != nil {
				errMu.Lock()
				if firstErr == nil {
					firstErr = err
				}
				errMu.Unlock()
				return
			}
			results[idx] = r
		}(i, svc.Key)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	return results, nil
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

func (m *MihomoProcess) runHTTPProbe(ctx context.Context, probeURL string, captureBody bool) (probeResponse, error) {
	client, err := newProxiedHTTPClient(fmt.Sprintf("http://127.0.0.1:%d", m.Ports().MixedPort), 20*time.Second)
	if err != nil {
		return probeResponse{}, err
	}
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
					route = m.probeRoute(ctx, addr.Port)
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
	resp, err := client.Do(req)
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
	mu       sync.Mutex
	filePath string
	delays   map[string]struct {
		delay     *int
		status    string
		checkedAt string
	}
}

func NewNodeHealthStore(baseDir string) *NodeHealthStore {
	return &NodeHealthStore{
		filePath: filepath.Join(baseDir, "node-health.json"),
		delays: map[string]struct {
			delay     *int
			status    string
			checkedAt string
		}{},
	}
}

func (s *NodeHealthStore) RecordDelay(nodeName string, delay *int) {
	if nodeName == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st := "failed"
	if delay != nil && *delay > 0 {
		st = "measured"
	}
	s.delays[nodeName] = struct {
		delay     *int
		status    string
		checkedAt string
	}{delay: delay, status: st, checkedAt: time.Now().UTC().Format(time.RFC3339Nano)}
}

func (s *NodeHealthStore) SaveAvailability(nodeName string, results []ConnectivityResult) {
	if nodeName == "" || len(results) == 0 {
		return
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
	rec := StoredNodeAvailability{
		NodeName:       nodeName,
		Date:           now.Format("2006-01-02"),
		CheckedAt:      now.UTC().Format(time.RFC3339Nano),
		AvailableCount: avail,
		TotalCount:     total,
		Percent:        pct,
		Tone:           tone,
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.readLocked()
	f.AvailabilityByNode[nodeName] = rec
	_ = writeJSONAtomic(s.filePath, f)
}

func (s *NodeHealthStore) Snapshot(nodeName string, running bool) CurrentNodeHealth {
	out := CurrentNodeHealth{
		NodeName:    nodeName,
		DelayStatus: "untested",
		Availability: NodeAvailabilitySnapshot{
			Status:     "untested",
			TotalCount: ConnectivityServiceCount(),
		},
	}
	if !running || nodeName == "" {
		return out
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if d, ok := s.delays[nodeName]; ok {
		out.DelayStatus = d.status
		out.Delay = d.delay
		out.DelayCheckedAt = d.checkedAt
	}
	f := s.readLocked()
	if rec, ok := f.AvailabilityByNode[nodeName]; ok && rec.Date == time.Now().Format("2006-01-02") {
		avail := rec.AvailableCount
		pct := rec.Percent
		out.Availability = NodeAvailabilitySnapshot{
			Status:         "measured",
			TotalCount:     rec.TotalCount,
			AvailableCount: &avail,
			Percent:        &pct,
			Tone:           rec.Tone,
			CheckedAt:      rec.CheckedAt,
		}
	}
	return out
}

func (s *NodeHealthStore) readLocked() nodeHealthFile {
	def := nodeHealthFile{Version: 2, AvailabilityByNode: map[string]StoredNodeAvailability{}}
	data, err := os.ReadFile(s.filePath)
	if err != nil {
		return def
	}
	var f nodeHealthFile
	if err := json.Unmarshal(data, &f); err != nil || f.Version != 2 || f.AvailabilityByNode == nil {
		return def
	}
	return f
}
