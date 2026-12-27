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
	"maps"
	"math"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	connectivityUserAgent  = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	defaultTraceBodyLimit  = 64 * 1024
	geminiProbeBodyLimit   = 256 * 1024
	youtubeProbeBodyLimit  = 512 * 1024
	googleAiProbeBodyLimit = 16 * 1024
	standardCheckBodyLimit = 64 * 1024
	streamReadChunkSize    = 16 * 1024
)

type connectivityServiceDef struct {
	Key      string
	Name     string
	URL      string
	ProbeURL string
	CheckURL string
	Category string
	Kind     string // "trace" | "aiTrace" | "http" | "flow" | "gemini" | "googleAiApi" | "googleSearch" | "youtube"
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
var pixverseService = connectivityServiceDef{
	Key: "pixverse", Name: "PixVerse", URL: "https://app.pixverse.ai", ProbeURL: "https://app.pixverse.ai", Category: "ai", Kind: "http",
}

var aiBlockedRegions = map[string]bool{
	"CN": true, "HK": true, "MO": true, "RU": true,
	"BY": true, "KP": true, "IR": true, "SY": true, "CU": true,
}

var youtubeUnsupportedRegions = map[string]bool{
	"CN": true, "RU": true, "BY": true, "KP": true, "IR": true, "SY": true, "CU": true,
}

var (
	ytInnerTubeGLRe = regexp.MustCompile(`\\?"INNERTUBE_CONTEXT_GL\\?"\s*:\s*\\?"([A-Za-z]{2})\\?"`)
	ytShortGLRe     = regexp.MustCompile(`\\?"GL\\?"\s*:\s*\\?"([A-Za-z]{2})\\?"`)
	ytCountryCodeRe = regexp.MustCompile(`\\?"countryCode\\?"\s*:\s*\\?"([A-Za-z]{2})\\?"`)
)

var regionDisplayNames = map[string]string{
	"JP": "日本", "HK": "中国香港", "MO": "中国澳门", "TW": "中国台湾", "SG": "新加坡", "US": "美国", "KR": "韩国",
	"GB": "英国", "DE": "德国", "FR": "法国", "NL": "荷兰", "CA": "加拿大", "AU": "澳大利亚", "NZ": "新西兰",
	"CN": "中国", "IN": "印度", "MY": "马来西亚", "TH": "泰国", "VN": "越南", "PH": "菲律宾",
	"ID": "印度尼西亚", "TR": "土耳其", "BR": "巴西", "AR": "阿根廷", "MX": "墨西哥", "CL": "智利", "CO": "哥伦比亚",
	"RU": "俄罗斯", "BY": "白俄罗斯", "UA": "乌克兰", "KP": "朝鲜", "IR": "伊朗", "SY": "叙利亚", "CU": "古巴",
	"SE": "瑞典", "NO": "挪威", "DK": "丹麦", "CH": "瑞士", "AT": "奥地利", "BE": "比利时", "IE": "爱尔兰",
	"IT": "意大利", "ES": "西班牙", "PT": "葡萄牙", "PL": "波兰", "CZ": "捷克", "RO": "罗马尼亚", "FI": "芬兰",
	"IL": "以色列", "AE": "阿联酋", "ZA": "南非",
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
	opts := probeOptionsForService(svc)
	var response probeResponse
	var probeErr error
	for i := 0; i < attempts; i++ {
		if ctx.Err() != nil {
			return ConnectivityResult{}, ctx.Err()
		}
		response, probeErr = p.runHTTPProbe(ctx, svc.ProbeURL, opts)
		if probeErr == nil {
			break
		}
	}
	if probeErr != nil {
		if ctx.Err() != nil {
			return ConnectivityResult{}, ctx.Err()
		}
		result := failedConnectivityResult(svc, checkedAt, probeErr, TraceData{}, "")
		result.Rule, result.RulePayload, result.Chains = response.route.Rule, response.route.RulePayload, response.route.Chains
		return result, nil
	}

	var trace TraceData
	var region string
	if svc.hasTrace() {
		trace = ParseTraceData(response.body)
		region = formatRegionCode(trace.Loc)
	}

	if svc.Kind == "aiTrace" {
		return p.finishAITraceProbe(ctx, svc, checkedAt, response, trace, region)
	}

	status, reachability, statusText, detailErr, extraRegion := classifyServiceProbe(svc, response)
	if extraRegion != "" {
		region = extraRegion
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
		Error:        detailErr,
	}, nil
}

func failedConnectivityResult(svc connectivityServiceDef, checkedAt string, probeErr error, trace TraceData, region string) ConnectivityResult {
	msg := formatProbeError(probeErr)
	isTimeout := errors.Is(probeErr, context.DeadlineExceeded) || os.IsTimeout(probeErr) || strings.Contains(msg, "超时") || strings.Contains(strings.ToLower(probeErr.Error()), "timeout")
	status, text := "failed", "失败"
	if isTimeout {
		status, text = "timeout", "超时"
	}
	return ConnectivityResult{
		Key: svc.Key, Name: svc.Name, URL: svc.URL, Category: svc.Category,
		Status: status, StatusText: text, Reachability: "unknown", CheckedAt: checkedAt,
		Region: region, IP: trace.IP, Colo: trace.Colo, Error: msg,
	}
}

func (p *connectivityProbe) finishAITraceProbe(
	ctx context.Context,
	svc connectivityServiceDef,
	checkedAt string,
	traceResp probeResponse,
	trace TraceData,
	region string,
) (ConnectivityResult, error) {
	status, reachability, statusText, detailErr := classifyHTTPResponse(svc.Key, traceResp)
	finalResp := traceResp

	if status == "available" {
		loc := strings.ToUpper(strings.TrimSpace(trace.Loc))
		if shouldRunSecondaryCheck(svc) {
			checkResp, checkErr := p.runHTTPProbe(ctx, svc.CheckURL, probeOptions{
				captureBody: true,
				maxBytes:    standardCheckBodyLimit,
				acceptLang:  "en-US,en;q=0.9",
			})
			if checkErr != nil {
				if ctx.Err() != nil {
					return ConnectivityResult{}, ctx.Err()
				}
				res := failedConnectivityResult(svc, checkedAt, checkErr, TraceData{}, "")
				res.Rule, res.RulePayload, res.Chains = checkResp.route.Rule, checkResp.route.RulePayload, checkResp.route.Chains
				return res, nil
			}
			finalResp = checkResp
			if len(traceResp.route.Chains) > 0 && (len(checkResp.route.Chains) == 0 || traceResp.route.Chains[0] != checkResp.route.Chains[0]) {
				trace, region, loc = TraceData{}, "", ""
			}
			status, reachability, statusText, detailErr = classifyAIBusinessResponse(svc.Key, checkResp)
		} else {
			statusText, reachability = "仅可达", "unknown"
		}
		if status == "available" && aiBlockedRegions[loc] {
			status, reachability, statusText = "blocked", "unknown", "地区受限"
			detailErr = fmt.Sprintf("探测可达，按出口地区（%s）推断可能受限，未验证登录后的服务", region)
		}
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
		HTTPCode:     &finalResp.code,
		FinalURL:     finalResp.finalURL,
		Region:       region,
		IP:           trace.IP,
		Colo:         trace.Colo,
		Timings:      finalResp.timings,
		Rule:         finalResp.route.Rule,
		RulePayload:  finalResp.route.RulePayload,
		Chains:       finalResp.route.Chains,
		Error:        detailErr,
	}, nil
}

func shouldRunSecondaryCheck(svc connectivityServiceDef) bool {
	if strings.TrimSpace(svc.CheckURL) == "" {
		return false
	}
	if isLoopbackURL(svc.CheckURL) {
		return true
	}
	probeU, err1 := url.Parse(svc.ProbeURL)
	baseU, err2 := url.Parse(svc.URL)
	return err1 == nil && err2 == nil && strings.EqualFold(probeU.Hostname(), baseU.Hostname())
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
		s.tests.save(ctx, req, r)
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

func (s *Service) resetExitLocked() {
	if s.exitCancel != nil {
		s.exitCancel()
	}
	s.exitNode, s.exitCancel, s.exitContext = "", nil, nil
	s.lastNetwork = NetworkOverview{}
}

// Coalesce rapid selections. Remember a failed attempt too, so snapshot
// polling cannot trigger repeated third-party requests.
func (s *Service) observeExitLocked(node string) {
	if !s.opts.ProbeExit || s.exitNode == node || s.status != "running" || s.sleeping || s.closing.Load() || s.stopRequested.Load() {
		return
	}
	s.resetExitLocked()
	service, ok := findConnectivityService("cloudflare")
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	s.exitNode, s.exitCancel, s.exitContext = node, cancel, ctx
	go func() {
		defer cancel()
		select {
		case <-ctx.Done():
			return
		case <-time.After(350 * time.Millisecond):
		}
		_, _ = s.probeConnectivity(ctx, service, node)
		s.stateMu.Lock()
		current := s.exitContext == ctx
		if current {
			s.exitCancel, s.exitContext = nil, nil
		}
		s.stateMu.Unlock()
		if current {
			s.notifyDesktop()
		}
	}()
}

func (s *Service) testConnectivity(parent context.Context, key string) (ConnectivityResult, error) {
	service, ok := findConnectivityService(key)
	if !ok {
		return ConnectivityResult{}, fmt.Errorf("unknown connectivity service: %s", key)
	}
	return s.probeConnectivity(parent, service, "")
}

func (s *Service) probeConnectivity(parent context.Context, service connectivityServiceDef, expectedNode string) (ConnectivityResult, error) {
	m := s.mihomo
	ctx, generation, done := m.probeSession(parent)
	defer done()
	probe, err := m.newConnectivityProbe()
	if err != nil {
		return ConnectivityResult{}, err
	}
	var origin connectivityOrigin
	if service.hasTrace() {
		origin = m.connectivityOrigin(ctx, generation)
		if expectedNode != "" {
			if origin.node != expectedNode {
				return ConnectivityResult{}, context.Canceled
			}
			probe.client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		}
	}
	result, err := probe.test(ctx, service)
	if err != nil {
		return ConnectivityResult{}, err
	}
	if service.hasTrace() {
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
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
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
	routed := routedConnectivity(results)
	best, ok := selectNetworkOverviewResult(routed[node])
	notify := ok && s.rememberConnectivity(best)
	if batch && len(routed) > 0 {
		settings, err := s.settings.Read()
		if err != nil {
			s.logs.Append("无法确认节点测试所属订阅")
			return
		}
		scope := m.availabilityScope(settings.ActiveSubscriptionID)
		if scope == "" {
			return
		}
		if err := s.health.saveByNode(scope, routed); err != nil {
			s.logs.Append("无法保存本次节点测试结果")
		} else {
			notify = true
		}
	}
	if notify {
		s.notifyDesktop()
	}
}

// An unchanged profile URL or display name does not prove that a new
// subscription document still points to the same outbound.
func (m *MihomoProcess) availabilityScope(id string) string {
	m.mu.Lock()
	source, profile, receipt := m.loadedSubURL, m.loadedProfileID, m.acceptedConfig
	m.mu.Unlock()
	if source == "" || profile != "" && profile != id {
		return ""
	}
	scope := healthScope(source, id)
	if receipt == nil {
		return scope
	}
	provider, known := m.providerIdentity()
	if !known {
		return ""
	}
	return scope + "\x00" + hex.EncodeToString(receipt.content[:]) + "\x00" + provider
}

func healthScope(source, id string) string {
	if id == "" || source == "" {
		return source
	}
	return source + "\x00" + id
}

func routedConnectivity(results []ConnectivityResult) map[string][]ConnectivityResult {
	routed := make(map[string][]ConnectivityResult)
	for _, result := range results {
		if len(result.Chains) == 0 {
			continue
		}
		name := result.Chains[0]
		if name == "" || builtInProxyNames[name] || strategyTargetSet[name] || builtInRuleGroupSet[name] {
			continue
		}
		routed[name] = append(routed[name], result)
	}
	return routed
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
	core     *MihomoProcess
	proxyURL string
	client   *http.Client
}

func (m *MihomoProcess) newConnectivityProbe() (*connectivityProbe, error) {
	port := m.Ports().MixedPort
	if port <= 0 {
		return nil, errors.New("请先启动代理")
	}
	proxyAddr := fmt.Sprintf("http://127.0.0.1:%d", port)
	client, err := newProxiedHTTPClient(proxyAddr, 20*time.Second)
	if err != nil {
		return nil, err
	}
	return &connectivityProbe{core: m, proxyURL: proxyAddr, client: client}, nil
}

func (s connectivityServiceDef) steam() bool {
	return s.Key == "steam" || s.Key == "steamNetwork"
}

func (s connectivityServiceDef) hasTrace() bool {
	return s.Kind == "trace" || s.Kind == "aiTrace"
}

type probeOptions struct {
	captureBody bool
	strictLimit bool
	maxBytes    int
	forceH2     bool
	acceptLang  string
	stopWhen    func([]byte) bool
}

type probeResponse struct {
	code            int
	body, finalURL  string
	headers         http.Header
	proto           string
	protoMajor      int
	tlsUsed         bool
	negotiatedProto string
	timings         ConnectivityTimings
	route           probeRoute
}

func probeOptionsForService(svc connectivityServiceDef) probeOptions {
	switch svc.Kind {
	case "trace", "aiTrace":
		return probeOptions{captureBody: true, strictLimit: true, maxBytes: defaultTraceBodyLimit}
	case "googleAiApi":
		return probeOptions{captureBody: true, maxBytes: googleAiProbeBodyLimit, forceH2: true}
	case "googleSearch":
		return probeOptions{captureBody: true, maxBytes: standardCheckBodyLimit, acceptLang: "en-US,en;q=0.9"}
	case "gemini":
		return probeOptions{
			captureBody: true,
			maxBytes:    geminiProbeBodyLimit,
			acceptLang:  "en-US,en;q=0.9",
			stopWhen:    func(data []byte) bool { return hasGeminiUnsupportedBody(string(data)) },
		}
	case "youtube":
		return probeOptions{
			captureBody: true,
			maxBytes:    youtubeProbeBodyLimit,
			acceptLang:  "en-US,en;q=0.9",
			stopWhen:    shouldStopYouTubeRead,
		}
	default:
		return probeOptions{captureBody: true, maxBytes: 8 * 1024}
	}
}

func (p *connectivityProbe) runHTTPProbe(ctx context.Context, probeURL string, opts probeOptions) (probeResponse, error) {
	started := time.Now()
	var connectDone, tlsDone, firstByte time.Time
	var traceMu sync.Mutex
	var route probeRoute
	var lookupDuration time.Duration
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	trace := &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) {
			if addr, ok := info.Conn.LocalAddr().(*net.TCPAddr); ok {
				start := time.Now()
				hop := p.core.probeRoute(ctx, addr.Port)
				traceMu.Lock()
				route = hop
				lookupDuration += time.Since(start)
				traceMu.Unlock()
			}
		},
		ConnectDone: func(_, _ string, _ error) {
			traceMu.Lock()
			defer traceMu.Unlock()
			if connectDone.IsZero() {
				connectDone = time.Now()
			}
		},
		TLSHandshakeDone: func(_ tls.ConnectionState, _ error) {
			traceMu.Lock()
			defer traceMu.Unlock()
			if tlsDone.IsZero() {
				tlsDone = time.Now()
			}
		},
		GotFirstResponseByte: func() {
			traceMu.Lock()
			defer traceMu.Unlock()
			if firstByte.IsZero() {
				firstByte = time.Now().Add(-lookupDuration)
			}
		},
	}
	client := p.client
	if opts.forceH2 {
		u, err := url.Parse(p.proxyURL)
		if err != nil {
			return probeResponse{}, err
		}
		tr := newHTTPTransport(http.ProxyURL(u))
		tr.DisableKeepAlives = false
		tr.ForceAttemptHTTP2 = true
		defer tr.CloseIdleConnections()
		client = &http.Client{Timeout: 20 * time.Second, Transport: tr}
	}
	reqCtx := httptrace.WithClientTrace(ctx, trace)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, probeURL, nil)
	if err != nil {
		return probeResponse{}, err
	}
	req.Header.Set("User-Agent", connectivityUserAgent)
	if opts.acceptLang != "" {
		req.Header.Set("Accept-Language", opts.acceptLang)
	}
	resp, err := client.Do(req)
	traceMu.Lock()
	hop, overhead := route, lookupDuration
	connect, tlsAt, first := connectDone, tlsDone, firstByte
	traceMu.Unlock()
	if err != nil {
		return probeResponse{route: hop}, err
	}
	defer resp.Body.Close()

	var bodyStr string
	if opts.captureBody {
		maxBytes := opts.maxBytes
		if maxBytes <= 0 {
			maxBytes = defaultTraceBodyLimit
		}
		data, err := readProbeBody(resp.Body, maxBytes, opts.strictLimit, opts.stopWhen)
		if err != nil {
			return probeResponse{route: hop}, err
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
	if !connect.IsZero() {
		timings.ConnectMs = msPtr(connect.Sub(started))
	}
	if !tlsAt.IsZero() {
		timings.TLSMs = msPtr(tlsAt.Sub(started))
	}
	if !first.IsZero() {
		timings.FirstByteMs = msPtr(first.Sub(started))
	}
	timings.TotalMs = msPtr(total - overhead)
	finalURL := probeURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	tlsUsed := resp.TLS != nil
	negotiatedProto := ""
	if resp.TLS != nil {
		negotiatedProto = resp.TLS.NegotiatedProtocol
	}
	return probeResponse{
		code:            resp.StatusCode,
		finalURL:        finalURL,
		body:            bodyStr,
		headers:         resp.Header.Clone(),
		proto:           resp.Proto,
		protoMajor:      resp.ProtoMajor,
		tlsUsed:         tlsUsed,
		negotiatedProto: negotiatedProto,
		timings:         timings,
		route:           hop,
	}, nil
}

func readProbeBody(r io.Reader, maxBytes int, strictLimit bool, stopWhen func([]byte) bool) ([]byte, error) {
	if strictLimit {
		data, err := io.ReadAll(io.LimitReader(r, int64(maxBytes)+1))
		if err != nil {
			return nil, err
		}
		if len(data) > maxBytes {
			return nil, errors.New("connectivity trace response too large")
		}
		return data, nil
	}
	buf := make([]byte, 0, min(maxBytes, streamReadChunkSize))
	chunk := make([]byte, streamReadChunkSize)
	for len(buf) < maxBytes {
		remain := maxBytes - len(buf)
		n, err := r.Read(chunk[:min(len(chunk), remain)])
		if n > 0 {
			buf = append(buf, chunk[:n]...)
			if stopWhen != nil && stopWhen(buf) {
				break
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			if len(buf) > 0 {
				return buf, nil
			}
			return nil, err
		}
	}
	return buf, nil
}

func isCloudflareChallenge(headers http.Header, code int, body string) bool {
	if headers != nil && strings.Contains(strings.ToLower(headers.Get("Cf-Mitigated")), "challenge") {
		return true
	}
	if code != http.StatusForbidden && code != http.StatusServiceUnavailable {
		return false
	}
	low := strings.ToLower(body)
	return strings.Contains(low, "/cdn-cgi/challenge-platform/") ||
		strings.Contains(low, "cf-challenge") ||
		(strings.Contains(low, "just a moment...") && strings.Contains(low, "cloudflare"))
}

func classifyHTTPProbe(key string, code int, finalURL string) (status, reachability, statusText string) {
	status, reachability, statusText, _ = classifyHTTPResponse(key, probeResponse{code: code, finalURL: finalURL})
	return status, reachability, statusText
}

func classifyHTTPResponse(key string, resp probeResponse) (status, reachability, statusText, detailErr string) {
	lowURL := strings.ToLower(resp.finalURL)
	if key == "flow" && strings.Contains(lowURL, "/unsupported-country") {
		return "blocked", "blocked", "地区受限", "Flow 在当前地区不可用"
	}
	if key == "gemini" && isGeminiUnsupportedURL(resp.finalURL) {
		return "blocked", "blocked", "地区受限", "Gemini 在当前地区不可用"
	}
	if key == "googleSearch" && (resp.code == http.StatusTooManyRequests || strings.Contains(lowURL, "/sorry/")) {
		return "blocked", "guarded", "风控受限", "触发 Google 搜索人机验证或 429 限流"
	}
	if isCloudflareChallenge(resp.headers, resp.code, resp.body) {
		return "blocked", "guarded", "需验证", "触发 Cloudflare 人机验证"
	}
	if resp.code == 0 {
		return "failed", "unknown", "失败", ""
	}
	if resp.code == http.StatusForbidden {
		return "blocked", "guarded", "受限", "HTTP 403 访问受限"
	}
	if resp.code == http.StatusTooManyRequests {
		return "blocked", "guarded", "风控受限", "HTTP 429 请求过于频繁"
	}
	if resp.code == http.StatusUnavailableForLegalReasons {
		return "blocked", "blocked", "地区受限", "HTTP 451 地区受限"
	}
	if (resp.code >= 200 && resp.code < 400) || resp.code == http.StatusUnauthorized {
		return "available", "ok", "可用", ""
	}
	if resp.code >= 500 {
		return "failed", "unknown", "失败", fmt.Sprintf("HTTP %d 服务端异常", resp.code)
	}
	return "blocked", "unknown", "受限", fmt.Sprintf("HTTP %d 访问异常", resp.code)
}

func classifyServiceProbe(svc connectivityServiceDef, resp probeResponse) (status, reachability, statusText, detailErr, region string) {
	switch svc.Kind {
	case "googleAiApi":
		status, reachability, statusText, detailErr = classifyGoogleAIAPIResponse(resp)
		return status, reachability, statusText, detailErr, ""
	case "googleSearch":
		status, reachability, statusText, detailErr = classifyGoogleSearchResponse(resp)
		return status, reachability, statusText, detailErr, ""
	case "gemini":
		status, reachability, statusText, detailErr = classifyGeminiResponse(resp)
		return status, reachability, statusText, detailErr, ""
	case "youtube":
		return classifyYouTubeResponse(resp)
	default:
		status, reachability, statusText, detailErr = classifyHTTPResponse(svc.Key, resp)
		return status, reachability, statusText, detailErr, ""
	}
}

func classifyAIBusinessResponse(key string, resp probeResponse) (status, reachability, statusText, detailErr string) {
	if isCloudflareChallenge(resp.headers, resp.code, resp.body) {
		return "blocked", "guarded", "需验证", "触发 Cloudflare 人机验证"
	}
	lowURL := strings.ToLower(resp.finalURL)
	lowBody := strings.ToLower(resp.body)
	if strings.Contains(lowURL, "/unavailable") ||
		strings.Contains(lowURL, "unsupported") ||
		strings.Contains(lowBody, "unsupported_country") ||
		strings.Contains(lowBody, "unsupported-country") ||
		strings.Contains(lowBody, "not available in your country") ||
		strings.Contains(lowBody, "not available in your region") ||
		strings.Contains(lowBody, "services are not available in your country") ||
		strings.Contains(lowBody, "app unavailable") {
		return "blocked", "blocked", "地区受限", "业务端点提示当前地区不可用"
	}
	return classifyHTTPResponse(key, resp)
}

func classifyGoogleAIAPIResponse(resp probeResponse) (status, reachability, statusText, detailErr string) {
	lowBody := strings.ToLower(resp.body)
	if strings.Contains(lowBody, "user location is not supported") ||
		strings.Contains(lowBody, "not available in your country") ||
		strings.Contains(lowBody, "country is not supported") ||
		strings.Contains(lowBody, "region is not supported") ||
		(strings.Contains(lowBody, "failed_precondition") &&
			(strings.Contains(lowBody, "location") || strings.Contains(lowBody, "country") || strings.Contains(lowBody, "region"))) {
		return "blocked", "blocked", "地区受限", "Google AI API 在当前地区不可用"
	}
	if isCloudflareChallenge(resp.headers, resp.code, resp.body) {
		return "blocked", "guarded", "需验证", "触发 Cloudflare 人机验证"
	}
	if resp.code == http.StatusTooManyRequests {
		return "blocked", "guarded", "风控受限", "HTTP 429 触发限流"
	}
	if resp.code == http.StatusUnavailableForLegalReasons {
		return "blocked", "blocked", "地区受限", "HTTP 451 地区受限"
	}
	if resp.code >= 500 {
		return "failed", "unknown", "失败", fmt.Sprintf("HTTP %d 服务端异常", resp.code)
	}
	if resp.tlsUsed && resp.protoMajor < 2 && resp.negotiatedProto != "h2" {
		proto := resp.proto
		if proto == "" {
			proto = "HTTP/1.1"
		}
		return "blocked", "guarded", "无 H2", fmt.Sprintf("TLS 未协商 HTTP/2（仅 %s），AI/IDE gRPC 可能超时", proto)
	}
	if (resp.code >= 200 && resp.code < 400) || resp.code == http.StatusUnauthorized {
		return "available", "ok", "可用", ""
	}
	if (resp.code == http.StatusBadRequest || resp.code == http.StatusForbidden) && isGoogleAIAPIAuthBody(lowBody) {
		return "available", "ok", "可用", ""
	}
	return classifyHTTPResponse("googleAiApi", resp)
}

func isGoogleAIAPIAuthBody(lowBody string) bool {
	return strings.Contains(lowBody, "unregistered callers") ||
		strings.Contains(lowBody, "api key") ||
		strings.Contains(lowBody, "api_key") ||
		strings.Contains(lowBody, "permission_denied") ||
		strings.Contains(lowBody, "unauthenticated") ||
		strings.Contains(lowBody, "invalid_argument")
}

func classifyGoogleSearchResponse(resp probeResponse) (status, reachability, statusText, detailErr string) {
	lowURL := strings.ToLower(resp.finalURL)
	lowBody := strings.ToLower(resp.body)
	if resp.code == http.StatusTooManyRequests ||
		strings.Contains(lowURL, "/sorry/") ||
		strings.Contains(lowBody, "unusual traffic from your computer network") ||
		strings.Contains(lowBody, "our systems have detected unusual traffic") ||
		strings.Contains(lowBody, "/sorry/index") {
		return "blocked", "guarded", "风控受限", "触发 Google 搜索人机验证或 429 限流"
	}
	return classifyHTTPResponse("googleSearch", resp)
}

func isGeminiUnsupportedURL(raw string) bool {
	low := strings.ToLower(raw)
	return strings.Contains(low, "/unsupported") ||
		strings.Contains(low, "/unavailable") ||
		strings.Contains(low, "/faq") ||
		strings.Contains(low, "support.google.com/gemini")
}

func hasGeminiUnsupportedBody(body string) bool {
	low := strings.ToLower(body)
	for _, marker := range []string{
		"isn't currently supported in your country",
		"is not currently supported in your country",
		"not currently supported in your country",
		"gemini isn't available in your country",
		"gemini is not available in your country",
		"not available in your country",
		"unsupported-country",
		"unsupported_country",
		"country_not_supported",
		"region_not_supported",
		"您所在的国家/地区目前不支持",
		"暂不支持您所在的国家",
		"目前在您所在的国家/地区不可用",
	} {
		if strings.Contains(low, marker) {
			return true
		}
	}
	return false
}

func classifyGeminiResponse(resp probeResponse) (status, reachability, statusText, detailErr string) {
	if isGeminiUnsupportedURL(resp.finalURL) || hasGeminiUnsupportedBody(resp.body) {
		return "blocked", "blocked", "地区受限", "Gemini 在当前地区不可用"
	}
	return classifyHTTPResponse("gemini", resp)
}

func parseYouTubePremiumMarkers(body string) (gl string, unavailable bool, available bool) {
	for _, re := range []*regexp.Regexp{ytInnerTubeGLRe, ytShortGLRe, ytCountryCodeRe} {
		if m := re.FindStringSubmatch(body); len(m) == 2 {
			gl = strings.ToUpper(m[1])
			break
		}
	}
	low := strings.ToLower(body)
	for _, marker := range []string{
		"youtube premium is not available in your country",
		"youtube premium isn't available in your country",
		"this offer is not available in your country",
		"is not available in your country",
		"isn't available in your country",
		"youtube premium 目前在您所在的国家",
		"在您所在的国家/地区不可用",
		"在您所在的国家或地区不可用",
	} {
		if strings.Contains(low, marker) {
			unavailable = true
			break
		}
	}
	if !unavailable {
		for _, marker := range []string{
			"try it free",
			"get youtube premium",
			"family plan",
			"individual plan",
			"student plan",
			"1-month free",
		} {
			if strings.Contains(low, marker) {
				available = true
				break
			}
		}
	}
	return gl, unavailable, available
}

func shouldStopYouTubeRead(data []byte) bool {
	gl, unavailable, available := parseYouTubePremiumMarkers(string(data))
	if gl == "CN" {
		return true
	}
	return gl != "" && (unavailable || available)
}

func extractURLQueryGL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	gl := strings.ToUpper(strings.TrimSpace(u.Query().Get("gl")))
	if len(gl) == 2 && gl[0] >= 'A' && gl[0] <= 'Z' && gl[1] >= 'A' && gl[1] <= 'Z' {
		return gl
	}
	return ""
}

func classifyYouTubeResponse(resp probeResponse) (status, reachability, statusText, detailErr, region string) {
	gl, unavailable, _ := parseYouTubePremiumMarkers(resp.body)
	if gl == "" {
		gl = extractURLQueryGL(resp.finalURL)
	}
	region = formatRegionCode(gl)
	if gl == "CN" {
		return "blocked", "blocked", "已送中", "YouTube 识别出口为中国大陆（送中）", region
	}
	if unavailable || youtubeUnsupportedRegions[gl] {
		return "blocked", "blocked", "地区受限", "YouTube Premium 在当前识别地区不可用", region
	}
	status, reachability, statusText, detailErr = classifyHTTPResponse("youtube", resp)
	return status, reachability, statusText, detailErr, region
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
	return s.saveByNode(scope, map[string][]ConnectivityResult{nodeName: results})
}

func summarizeAvailability(nodeName string, results []ConnectivityResult, now time.Time) StoredNodeAvailability {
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
	return StoredNodeAvailability{NodeName: nodeName, Date: now.Format("2006-01-02"), CheckedAt: now.UTC().Format(time.RFC3339Nano), AvailableCount: avail, TotalCount: total, Percent: pct, Tone: tone}
}

func (s *NodeHealthStore) saveByNode(scope string, results map[string][]ConnectivityResult) error {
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
	next := *f
	next.AvailabilityByNode = maps.Clone(f.AvailabilityByNode)
	now := time.Now()
	for name, rows := range results {
		next.AvailabilityByNode[availabilityKey(scope, name)] = summarizeAvailability(name, rows, now)
	}
	if err := writeJSONAtomic(s.filePath, &next); err != nil {
		return err
	}
	s.file = &next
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
			out.DelayUnstable = n.Unstable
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
