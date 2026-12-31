package biz

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// Minimal valid Mihomo v1.19.28 MRS fixtures generated via `mihomo convert-ruleset`.
var (
	testMinimalDomainMRS = []byte{
		0x28, 0xb5, 0x2f, 0xfd, 0x04, 0x00, 0x4d, 0x01, 0x00, 0x94, 0x01, 0x4d, 0x52, 0x53, 0x01, 0x00,
		0x20, 0x06, 0xaa, 0xaa, 0xaa, 0x00, 0x0d, 0x64, 0x69, 0x6c, 0x61, 0x76, 0x6e, 0x69, 0x2e, 0x6c,
		0x61, 0x63, 0x6f, 0x6c, 0x05, 0x00, 0x60, 0xa0, 0x9d, 0xe7, 0x68, 0x66, 0xc1, 0x32, 0x01, 0xae,
		0xd3, 0x02, 0x22, 0xea, 0x8f, 0x35,
	}
	testMinimalIPCIDRMRS = []byte{
		0x28, 0xb5, 0x2f, 0xfd, 0x04, 0x00, 0x2d, 0x01, 0x00, 0x72, 0x41, 0x05, 0x0c, 0xe0, 0x41, 0x01,
		0x3f, 0xd8, 0x3f, 0x63, 0x97, 0xfc, 0xae, 0xde, 0xf7, 0xcd, 0x51, 0x9f, 0xa3, 0x5e, 0x44, 0x04,
		0x10, 0x05, 0x00, 0x43, 0x11, 0x06, 0x24, 0x58, 0x0a, 0xac, 0x10, 0xc0, 0xe0, 0x8a, 0x72, 0xef,
		0x6a, 0x10,
	}
)

func TestMRSRulesetsAdBlockToggleAndFakeIPFilter(t *testing.T) {
	if len(ruleSetDefs) != 21 {
		t.Fatalf("expected 21 MRS rulesets, got %d", len(ruleSetDefs))
	}
	wantIPCIDR := map[string]bool{
		"Telegram-IP": true,
		"Google-IP":   true,
		"Netflix-IP":  true,
		"China-IP":    true,
	}
	for _, def := range ruleSetDefs {
		if wantIPCIDR[def.Name] {
			if def.Behavior != "ipcidr" || !strings.HasPrefix(def.File, "geoip/") || !strings.HasSuffix(def.File, ".mrs") {
				t.Fatalf("ipcidr ruleset %s invalid: %+v", def.Name, def)
			}
		} else {
			if def.Behavior != "domain" || !strings.HasPrefix(def.File, "geosite/") || !strings.HasSuffix(def.File, ".mrs") {
				t.Fatalf("domain ruleset %s invalid: %+v", def.Name, def)
			}
		}
	}

	rulesOn := buildRuleSetRules(SelectorName, MihomoConfigInput{AdBlockEnabled: true, UserRules: []UserRule{
		{Type: "DOMAIN", Value: "custom-direct.example", Action: "DIRECT"},
		{Type: "DOMAIN", Value: "custom-proxy.example", Action: "PROXY"},
	}}, nil)
	rulesOff := buildRuleSetRules(SelectorName, MihomoConfigInput{}, nil)

	if !slices.Contains(rulesOn, "RULE-SET,Advertising,REJECT") {
		t.Fatal("adBlockEnabled=true missing RULE-SET,Advertising,REJECT")
	}
	if slices.Contains(rulesOff, "RULE-SET,Advertising,REJECT") {
		t.Fatal("adBlockEnabled=false unexpectedly included RULE-SET,Advertising,REJECT")
	}
	for _, ipRule := range []string{
		"RULE-SET,Telegram-IP," + SelectorName + ",no-resolve",
		"RULE-SET,Google-IP," + SelectorName + ",no-resolve",
		"RULE-SET,Netflix-IP," + SelectorName + ",no-resolve",
		"RULE-SET,China-IP,DIRECT,no-resolve",
	} {
		if !slices.Contains(rulesOn, ipRule) {
			t.Fatalf("missing no-resolve ipcidr rule %q", ipRule)
		}
	}
	idx := func(r string) int { return slices.Index(rulesOn, r) }
	order := []string{
		"DOMAIN,custom-direct.example,DIRECT",
		"DOMAIN,custom-proxy.example," + SelectorName,
		"IP-CIDR,192.168.0.0/16,DIRECT,no-resolve",
		"DOMAIN-SUFFIX,apps.microsoft.com,DIRECT",
		"DOMAIN-SUFFIX,captive.apple.com,DIRECT",
		"DOMAIN-SUFFIX,msftconnecttest.com,DIRECT",
		"RULE-SET,Advertising,REJECT",
		"RULE-SET,OpenAI,AI",
		"RULE-SET,Telegram-IP," + SelectorName + ",no-resolve",
		"RULE-SET,China,DIRECT",
		"RULE-SET,China-IP,DIRECT,no-resolve",
		"RULE-SET,Proxy," + SelectorName,
		"MATCH," + SelectorName,
	}
	for i := 1; i < len(order); i++ {
		a, b := idx(order[i-1]), idx(order[i])
		if a < 0 || b < 0 || a >= b {
			t.Fatalf("rule precedence broken between %q (%d) and %q (%d)", order[i-1], a, order[i], b)
		}
	}

	dns := buildDNSConfig(1053, false, false, true)
	fakeFilter := stringSliceField(dns["fake-ip-filter"])
	for _, want := range []string{
		"+.lan", "+.local", "+.home.arpa",
		"+.msftconnecttest.com", "+.msftncsi.com", "+.captive.apple.com",
		"+.ntp.org", "+.time.apple.com", "+.time.windows.com",
		"+.stun.*.*", "+.stun.*.*.*",
		"+.apps.microsoft.com", "+.steampowered.com",
	} {
		if !slices.Contains(fakeFilter, want) {
			t.Fatalf("fake-ip-filter missing %q: %v", want, fakeFilter)
		}
	}
	for _, legacy := range []string{"*.lan", "*.local", "*.msftncsi.com", "*.msftconnecttest.com", "*.apps.microsoft.com"} {
		if slices.Contains(fakeFilter, legacy) {
			t.Fatalf("fake-ip-filter retained legacy single-level wildcard %q", legacy)
		}
	}
}

func TestRulesetPreheatPoolReuseCircuitBreakerAndTimeoutBudget(t *testing.T) {
	// 1. Verify single pooled transport reuses connections across all files.
	var newConns atomic.Int32
	var edgeHits atomic.Int32
	edgeSrv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		edgeHits.Add(1)
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(fixtureMRS(r.URL.Path))
	}))
	edgeSrv.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			newConns.Add(1)
		}
	}
	edgeSrv.Start()
	defer edgeSrv.Close()

	origEdge, origFallback := ruleEdgeBaseURL, ruleFallbackBaseURL
	origEdgeTimeout, origFallbackTimeout, origTotalTimeout := rulesetEdgeTimeout, rulesetFallbackTimeout, rulesetTotalTimeout
	t.Cleanup(func() {
		ruleEdgeBaseURL, ruleFallbackBaseURL = origEdge, origFallback
		rulesetEdgeTimeout, rulesetFallbackTimeout, rulesetTotalTimeout = origEdgeTimeout, origFallbackTimeout, origTotalTimeout
	})

	ruleEdgeBaseURL = edgeSrv.URL
	ruleFallbackBaseURL = ""
	dir := t.TempDir()
	m := NewMihomoProcess(filepath.Join(dir, "mihomo"), dir, testPlatform(), nil, nil)
	if fb := m.prefetchMissingRulesets(context.Background(), "", true); len(fb) != 0 {
		t.Fatalf("expected no fallback on healthy edge, got %+v", fb)
	}
	if int(edgeHits.Load()) != len(ruleSetDefs) {
		t.Fatalf("expected %d edge fetches, got %d", len(ruleSetDefs), edgeHits.Load())
	}
	if conns := newConns.Load(); conns > rulesetPrefetchConcurrency {
		t.Fatalf("pooled transport opened %d connections (concurrency=%d)", conns, rulesetPrefetchConcurrency)
	}

	// 2. Verify edge circuit breaker skips edge after consecutive failures and goes straight to fallback.
	var failEdgeHits, fallbackHits atomic.Int32
	brokenEdge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		failEdgeHits.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer brokenEdge.Close()

	fastFallback := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fallbackHits.Add(1)
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(fixtureMRS(r.URL.Path))
	}))
	defer fastFallback.Close()

	ruleEdgeBaseURL = brokenEdge.URL
	ruleFallbackBaseURL = fastFallback.URL
	m2 := NewMihomoProcess(filepath.Join(t.TempDir(), "mihomo"), t.TempDir(), testPlatform(), nil, nil)
	fb2 := m2.prefetchMissingRulesets(context.Background(), "", true)
	if len(fb2) != len(ruleSetDefs) || int(fallbackHits.Load()) != len(ruleSetDefs) {
		t.Fatalf("expected all %d rulesets from fallback, got fb=%d fallbackHits=%d", len(ruleSetDefs), len(fb2), fallbackHits.Load())
	}
	if got := failEdgeHits.Load(); got < rulesetEdgeFailureLimit || int(got) >= len(ruleSetDefs) {
		t.Fatalf("edge circuit breaker did not short-circuit: edgeHits=%d (limit=%d)", got, rulesetEdgeFailureLimit)
	}

	// 3. Verify total timeout budget bounds a stalled server without waiting per file.
	stalled := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	}))
	defer stalled.Close()

	ruleEdgeBaseURL = stalled.URL
	ruleFallbackBaseURL = stalled.URL
	rulesetEdgeTimeout = 2 * time.Second
	rulesetFallbackTimeout = 2 * time.Second
	rulesetTotalTimeout = 150 * time.Millisecond

	start := time.Now()
	m3 := NewMihomoProcess(filepath.Join(t.TempDir(), "mihomo"), t.TempDir(), testPlatform(), nil, nil)
	_ = m3.prefetchMissingRulesets(context.Background(), "", true)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("prefetch exceeded total timeout budget: %v", elapsed)
	}
}

func TestAllocateRuntimePortsRunsAfterRulesetPreheat(t *testing.T) {
	var events []string
	var mu sync.Mutex
	record := func(ev string) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}

	edgeSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/OpenAI.mrs" {
			record("preheat")
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(fixtureMRS(r.URL.Path))
	}))
	defer edgeSrv.Close()

	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		record("subscription")
		_, _ = io.WriteString(w, "proxies:\n  - {name: JP-01, type: direct}\n")
	}))
	defer subSrv.Close()

	origEdge, origFallback, origAlloc := ruleEdgeBaseURL, ruleFallbackBaseURL, allocateRuntimePortsFn
	ruleEdgeBaseURL = edgeSrv.URL
	ruleFallbackBaseURL = ""
	sentinelErr := errors.New("stop-after-port-alloc")
	allocateRuntimePortsFn = func(customMixedPort int, allowLan bool, used ...int) (RuntimePorts, error) {
		record("allocate-ports")
		return RuntimePorts{}, sentinelErr
	}
	t.Cleanup(func() {
		ruleEdgeBaseURL = origEdge
		ruleFallbackBaseURL = origFallback
		allocateRuntimePortsFn = origAlloc
	})

	dir := t.TempDir()
	bin := filepath.Join(t.TempDir(), "mihomo")
	binary := []byte("fixture-core")
	if err := os.WriteFile(bin, binary, 0600); err != nil {
		t.Fatal(err)
	}
	m := NewMihomoProcess(bin, dir, testPlatform(), nil, nil)
	defer m.releaseCore()
	m.expectedHash = fmt.Sprintf("%x", sha256.Sum256(binary))

	st := defaultSettings()
	st.SubscriptionURL = subSrv.URL + "/sub"
	st.LocalSubscriptionURL = st.SubscriptionURL
	st.RuleProfile = "ruleset"

	_, err := m.start(context.Background(), st, startupSubscription)
	if !errors.Is(err, sentinelErr) {
		t.Fatalf("expected sentinel error from deferred port allocator, got %v", err)
	}
	mu.Lock()
	gotEvents := slices.Clone(events)
	mu.Unlock()
	iSub := slices.Index(gotEvents, "subscription")
	iPreheat := slices.Index(gotEvents, "preheat")
	iAlloc := slices.Index(gotEvents, "allocate-ports")
	if iSub < 0 || iPreheat < 0 || iAlloc < 0 || !(iSub < iPreheat && iPreheat < iAlloc) {
		t.Fatalf("expected subscription -> preheat -> allocate-ports, got %v", gotEvents)
	}
}

func TestMihomoRuntimeOptionsFixedFirstFieldMatchesYouYuPolicy(t *testing.T) {
	sub := "proxies:\n  - { name: \"JP 01\", type: direct }\n"
	for _, allowLan := range []bool{false, true} {
		cfgText, err := BuildMihomoConfig(MihomoConfigInput{
			SubscriptionURL:        "https://example.com/sub",
			Secret:                 "secret-0123456789abcdef",
			Mode:                   "rule",
			RuleProfile:            "ruleset",
			AdBlockEnabled:         true,
			DNSEnhanced:            true,
			SnifferEnabled:         true,
			AllowLan:               allowLan,
			SubscriptionConfigText: sub,
			Ports:                  RuntimePorts{MixedPort: 17890, ControllerPort: 19090, DNSPort: 11053},
		})
		if err != nil {
			t.Fatalf("BuildMihomoConfig(allowLan=%v) failed: %v", allowLan, err)
		}
		buf := []byte(cfgText)
		n := bytes.IndexByte(buf, '\n')
		wantPrefix := fmt.Sprintf(`"allow-lan":%t,`, allowLan)
		if n < 2 || buf[n-1] != ',' || !bytes.HasPrefix(buf[n+1:], []byte(wantPrefix)) {
			t.Fatalf("allowLan=%v: runtime tail does not start with %s: %q", allowLan, wantPrefix, string(buf[max(0, n-10):min(len(buf), n+40)]))
		}
		var parsed map[string]any
		if err := yaml.Unmarshal(buf, &parsed); err != nil {
			t.Fatalf("yaml.Unmarshal failed: %v", err)
		}
		if parsed["allow-lan"] != allowLan {
			t.Fatalf("parsed allow-lan = %v, want %v", parsed["allow-lan"], allowLan)
		}
	}
}

func seedLocalRulesets(t *testing.T, s *Service) {
	t.Helper()
	rulesetDir := filepath.Join(s.mihomo.workDir(), "rulesets")
	if err := os.MkdirAll(rulesetDir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, rule := range ruleSetDefs {
		payload := testMinimalDomainMRS
		if rule.Behavior == "ipcidr" {
			payload = testMinimalIPCIDRMRS
		}
		if err := os.WriteFile(filepath.Join(rulesetDir, rule.Name+".mrs"), payload, 0600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestLiveSystemProxyDisabledAndAdBlockReload(t *testing.T) {
	t.Parallel()
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "proxies:\n  - {name: local-a, type: direct}\nproxy-groups:\n  - {name: 节点选择, type: select, proxies: [local-a]}\nrules: [\"MATCH,节点选择\"]\n")
	}))
	t.Cleanup(sub.Close)

	s, p := realCore(t)
	seedLocalRulesets(t, s)

	callSnapshot(t, s, "saveSettings", fmt.Sprintf(`[{"subscriptionUrl":%q,"ruleProfile":"ruleset","systemProxyEnabled":false,"adBlockEnabled":true},"advanced-save"]`, sub.URL+"/sub"))
	started := callSnapshot(t, s, "start", "[]")
	if started.Status != "running" || started.Features.SystemProxyEnabled || !started.Features.AdBlockEnabled {
		t.Fatalf("unexpected live start snapshot: status=%s features=%+v", started.Status, started.Features)
	}
	if p.claims.Load() != 0 {
		t.Fatalf("systemProxyEnabled=false unexpectedly claimed system proxy (%d times)", p.claims.Load())
	}
	ports := s.mihomo.Ports()
	cfgBytes, err := os.ReadFile(filepath.Join(s.mihomo.workDir(), "config.yaml"))
	if err != nil || !strings.Contains(string(cfgBytes), "RULE-SET,Advertising,REJECT") {
		t.Fatalf("expected Advertising rule in config.yaml, err=%v", err)
	}

	// Toggle adBlockEnabled=false live -> hot reloads in place on the same ports.
	adOff := callSnapshot(t, s, "saveSettings", `[{"adBlockEnabled":false},"advanced-save"]`)
	if adOff.Status != "running" || adOff.Features.AdBlockEnabled || s.mihomo.Ports() != ports {
		t.Fatalf("live adBlockEnabled=false reload failed: status=%s adBlock=%v ports=%+v", adOff.Status, adOff.Features.AdBlockEnabled, s.mihomo.Ports())
	}
	cfgBytes, err = os.ReadFile(filepath.Join(s.mihomo.workDir(), "config.yaml"))
	if err != nil || strings.Contains(string(cfgBytes), "RULE-SET,Advertising,REJECT") {
		t.Fatalf("expected Advertising rule removed after reload, err=%v", err)
	}

	// Toggle systemProxyEnabled=true live -> claims proxy in place without restarting core.
	proxyOn := callSnapshot(t, s, "saveSettings", `[{"systemProxyEnabled":true},"advanced-save"]`)
	if proxyOn.Status != "running" || !proxyOn.Features.SystemProxyEnabled || p.claims.Load() != 1 || s.mihomo.Ports() != ports {
		t.Fatalf("live systemProxyEnabled=true failed: features=%+v claims=%d ports=%+v", proxyOn.Features, p.claims.Load(), s.mihomo.Ports())
	}
}

func TestInternalDNSPolicy(t *testing.T) {
	for _, smart := range []bool{true, false} {
		dns := buildDNSConfig(1053, true, true, smart)
		for _, name := range []string{"*", "+.corp", "+.lan", "+.internal", "+.arpa"} {
			for _, key := range []string{"nameserver-policy", "proxy-server-nameserver-policy"} {
				policy, _ := dns[key].(map[string]any)
				if !slices.Equal(stringSliceField(policy[name]), []string{"system"}) {
					t.Fatalf("%s: %s may reach a public resolver", key, name)
				}
			}
		}
		if buildDNSConfig(1053, true, false, smart)["proxy-server-nameserver-policy"] != nil {
			t.Fatal("forced system DNS despite user preference")
		}
	}
}
