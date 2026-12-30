package biz

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func TestPolicyGroupsPrunedAndAIAutoAvoidanceConfig(t *testing.T) {
	subYAML := `
proxies:
  - { name: "香港 01", type: direct }
  - { name: "澳门 01", type: direct }
  - { name: "俄罗斯 01", type: direct }
  - { name: "日本 01", type: direct }
  - { name: "美国 01", type: direct }
  - { name: "新加坡 01", type: direct }
  - { name: "香港中转日本 01", type: direct }
  - { name: "日本中转香港 01", type: direct }
  - { name: "日本中转俄罗斯 01 IEPL", type: direct }
  - { name: "香港中转日本 01 IPLC", type: direct }
`
	cfgText, err := BuildMihomoConfig(MihomoConfigInput{
		SubscriptionURL:        "https://sub.example.com/list",
		Secret:                 "secret-0123456789abcdef",
		Mode:                   "rule",
		RuleProfile:            "ruleset",
		AdBlockEnabled:         true,
		DNSEnhanced:            true,
		SnifferEnabled:         true,
		SubscriptionConfigText: subYAML,
		Ports:                  RuntimePorts{MixedPort: 17890, ControllerPort: 19090, DNSPort: 11053},
	})
	if err != nil {
		t.Fatalf("BuildMihomoConfig failed: %v", err)
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(cfgText), &parsed); err != nil {
		t.Fatalf("yaml.Unmarshal failed: %v", err)
	}

	groupMap := map[string]map[string]any{}
	for _, raw := range parsed["proxy-groups"].([]any) {
		g := raw.(map[string]any)
		groupMap[stringField(g["name"])] = g
	}

	// Five shell groups must be removed.
	for _, removed := range []string{"Telegram", "Discord", "开发平台", "验证码", "国际媒体"} {
		if _, exists := groupMap[removed]; exists {
			t.Fatalf("shell policy group %q should be removed", removed)
		}
	}

	// Apple / Microsoft remain DIRECT-first.
	for _, directGroup := range []string{"苹果服务", "微软服务"} {
		g, ok := groupMap[directGroup]
		if !ok {
			t.Fatalf("missing retained group %q", directGroup)
		}
		proxies := stringSliceField(g["proxies"])
		if len(proxies) == 0 || proxies[0] != "DIRECT" {
			t.Fatalf("%s must default to DIRECT, got %v", directGroup, proxies)
		}
	}

	// AI group contains main selector first and hidden AI auto-avoidance url-test group second.
	aiGroup, ok := groupMap[aiGroupName]
	if !ok {
		t.Fatalf("missing AI group")
	}
	aiProxies := stringSliceField(aiGroup["proxies"])
	if len(aiProxies) < 2 || aiProxies[0] != SelectorName || aiProxies[1] != aiFallbackGroupName {
		t.Fatalf("unexpected AI group proxies: %v", aiProxies)
	}

	fallbackGroup, ok := groupMap[aiFallbackGroupName]
	if !ok {
		t.Fatalf("missing hidden %s url-test group", aiFallbackGroupName)
	}
	if fallbackGroup["type"] != "url-test" || fallbackGroup["hidden"] != true {
		t.Fatalf("unexpected %s definition: %+v", aiFallbackGroupName, fallbackGroup)
	}
	candidates := stringSliceField(fallbackGroup["proxies"])
	for _, restricted := range []string{"香港 01", "澳门 01", "俄罗斯 01", "日本中转香港 01", "日本中转俄罗斯 01 IEPL"} {
		if slices.Contains(candidates, restricted) {
			t.Fatalf("restricted node %q leaked into %s: %v", restricted, aiFallbackGroupName, candidates)
		}
	}
	for _, allowed := range []string{"日本 01", "美国 01", "新加坡 01", "香港中转日本 01", "香港中转日本 01 IPLC"} {
		if !slices.Contains(candidates, allowed) {
			t.Fatalf("usable node %q missing from %s: %v", allowed, aiFallbackGroupName, candidates)
		}
	}

	// Rules for pruned groups route directly to main selector; AI ruleset goes to AI.
	rules := stringSliceField(parsed["rules"])
	for _, want := range []string{
		"RULE-SET,OpenAI,AI",
		"RULE-SET,Claude,AI",
		"RULE-SET,Gemini,AI",
		"RULE-SET,Telegram," + SelectorName,
		"RULE-SET,Discord," + SelectorName,
		"RULE-SET,GitHub," + SelectorName,
		"RULE-SET,YouTube," + SelectorName,
		"RULE-SET,Netflix," + SelectorName,
		"RULE-SET,Apple,苹果服务",
		"RULE-SET,Microsoft,微软服务",
	} {
		if !slices.Contains(rules, want) {
			t.Fatalf("missing expected rule %q", want)
		}
	}

	// When all nodes are restricted, do not emit an empty AI fallback group.
	onlyRestrictedYAML := "proxies:\n  - { name: \"香港 01\", type: direct }\n  - { name: \"俄罗斯 01\", type: direct }\n"
	cfgRestricted, err := BuildMihomoConfig(MihomoConfigInput{
		SubscriptionURL:        "https://sub.example.com/hk",
		Secret:                 "secret-0123456789abcdef",
		Mode:                   "rule",
		RuleProfile:            "ruleset",
		SubscriptionConfigText: onlyRestrictedYAML,
		Ports:                  RuntimePorts{MixedPort: 17890, ControllerPort: 19090, DNSPort: 11053},
	})
	if err != nil {
		t.Fatalf("BuildMihomoConfig(only restricted) failed: %v", err)
	}
	if strings.Contains(cfgRestricted, aiFallbackGroupName) {
		t.Fatalf("expected no %s group when all nodes are AI-restricted", aiFallbackGroupName)
	}
}

func TestLiveAIRelayExit(t *testing.T) {
	const jpNode = "香港中转日本 01 [IEPL] 倍率1"
	const hkNode = "日本中转香港 01 IPLC"
	s, _ := realCore(t)
	jp, hk := mediaGateway(t, "JP"), mediaGateway(t, "HK")
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/nodes" {
			fmt.Fprintf(w, "proxies:\n  - {name: %q, type: http, server: 127.0.0.1, port: %s}\n", hkNode, hk)
			return
		}
		fmt.Fprintf(w, `proxies:
  - {name: %q, type: http, server: 127.0.0.1, port: %s}
proxy-providers:
  remote: {type: http, url: "http://%s/nodes"}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [%[1]q], use: [remote]}
rules: ["MATCH,节点选择"]`, jpNode, jp, r.Host)
	}))
	t.Cleanup(sub.Close)
	seedLocalRulesets(t, s)
	st := defaultSettings()
	st.SystemProxyEnabled = false
	st.LocalSubscriptionURL, st.Strategy, st.SelectedNode = sub.URL+"/sub", "manual", jpNode
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	snap := callSnapshot(t, s, "start", "[]")
	proxy, _ := url.Parse(s.proxyURL())
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}}
	check := func(snap AppSnapshot, main string) {
		t.Helper()
		groups, err := s.mihomo.readGroups(t.Context())
		if err != nil || snap.CurrentNode != main || routeLeaf(groups, aiGroupName) != jpNode ||
			(main == jpNode && groups[aiGroupName].Now != SelectorName) {
			t.Fatalf("main=%s AI=%+v fallback=%+v error=%v", snap.CurrentNode, groups[aiGroupName], groups[aiFallbackGroupName], err)
		}
		stats, err := s.mihomo.readStats(t.Context(), true)
		if err != nil || s.needsServiceSync(stats.Selected, main) {
			t.Fatal("stable AI route would trigger another sync", stats.Selected, err)
		}
		resp, err := client.Get("http://api.openai.com/route")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if body, err := io.ReadAll(resp.Body); err != nil || string(body) != "JP" {
			t.Errorf("AI route under %q went to %q: %v", main, body, err)
		}
	}
	check(snap, st.SelectedNode)
	check(callSnapshot(t, s, "selectNode", fmt.Sprintf(`[%q]`, hkNode)), hkNode)
}

func TestSyncAIRouteSwitchesAutomaticallyByMainNodeRegion(t *testing.T) {
	var mu sync.Mutex
	selected := map[string]string{
		SelectorName:        "香港 01",
		aiGroupName:         SelectorName,
		aiFallbackGroupName: "日本 01",
	}
	ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/group":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"proxies": []map[string]any{
					{"name": SelectorName, "type": "Selector", "now": selected[SelectorName], "all": []string{"香港 01", "日本 01", "美国 01"}},
					{"name": aiGroupName, "type": "Selector", "now": selected[aiGroupName], "all": []string{SelectorName, aiFallbackGroupName, "DIRECT"}},
					{"name": aiFallbackGroupName, "type": "URLTest", "hidden": true, "now": selected[aiFallbackGroupName], "all": []string{"日本 01", "美国 01"}},
				},
			})
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/proxies/"):
			group := strings.TrimPrefix(r.URL.Path, "/proxies/")
			var body struct{ Name string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			selected[group] = body.Name
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer ctrl.Close()

	m := NewMihomoProcess("mihomo", t.TempDir(), testPlatform(), nil, nil)
	m.mu.Lock()
	m.cmd = &exec.Cmd{}
	m.ports = RuntimePorts{ControllerPort: ctrl.Listener.Addr().(*net.TCPAddr).Port}
	m.mu.Unlock()

	// Main node in HK -> AI switches to AI 自动避坑.
	changed, err := m.syncServiceRoutes(context.Background(), nil, "香港 01", defaultSettings())
	if err != nil || !changed {
		t.Fatalf("expected AI route switch for HK node: changed=%v err=%v", changed, err)
	}
	mu.Lock()
	gotHK := selected[aiGroupName]
	mu.Unlock()
	if gotHK != aiFallbackGroupName {
		t.Fatalf("AI target under HK node = %q, want %q", gotHK, aiFallbackGroupName)
	}

	// Main node in JP -> AI reuses main selector directly.
	mu.Lock()
	selected[SelectorName] = "日本 01"
	mu.Unlock()
	changed, err = m.syncServiceRoutes(context.Background(), nil, "日本 01", defaultSettings())
	if err != nil || !changed {
		t.Fatalf("expected AI route restore for JP node: changed=%v err=%v", changed, err)
	}
	mu.Lock()
	gotJP := selected[aiGroupName]
	mu.Unlock()
	if gotJP != SelectorName {
		t.Fatalf("AI target under JP node = %q, want %q", gotJP, SelectorName)
	}
}

func TestAdvancedNetworkOptionsAndExtendedUserRulesAndRuleMatcher(t *testing.T) {
	cfgText, err := BuildMihomoConfig(MihomoConfigInput{
		SubscriptionURL:        "https://sub.example.com/list",
		Secret:                 "secret-0123456789abcdef",
		Mode:                   "rule",
		RuleProfile:            "ruleset",
		DNSEnhanced:            true,
		DNSSystemFallback:      true,
		SnifferEnabled:         false,
		IPv6Enabled:            true,
		SubscriptionConfigText: "proxies:\n  - { name: \"日本 01\", type: direct }\n",
		UserRules: []UserRule{
			{ID: "r1", Type: "DOMAIN-KEYWORD", Value: "internal", Action: "DIRECT"},
			{ID: "r2", Type: "IP-CIDR", Value: "10.20.0.0/16", Action: "DIRECT"},
			{ID: "r3", Type: "IP-CIDR", Value: "2001:db8::/32", Action: "PROXY"},
			{ID: "r4", Type: "PROCESS-PATH", Value: "/Applications/Cursor.app/Contents/MacOS/Cursor", Action: "PROXY"},
		},
		Ports: RuntimePorts{MixedPort: 17890, ControllerPort: 19090, DNSPort: 11053},
	})
	if err != nil {
		t.Fatalf("BuildMihomoConfig failed: %v", err)
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(cfgText), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["ipv6"] != true {
		t.Fatalf("expected ipv6=true, got %v", parsed["ipv6"])
	}
	if _, hasSniffer := parsed["sniffer"]; hasSniffer {
		t.Fatal("expected sniffer omitted when SnifferEnabled=false")
	}
	dnsMap := parsed["dns"].(map[string]any)
	if dnsMap["ipv6"] != true {
		t.Fatalf("expected dns.ipv6=true, got %v", dnsMap["ipv6"])
	}
	if !slices.Contains(stringSliceField(dnsMap["direct-nameserver"]), "system") {
		t.Fatalf("expected system in direct-nameserver: %v", dnsMap["direct-nameserver"])
	}
	if !slices.Contains(stringSliceField(dnsMap["fallback"]), "system") {
		t.Fatalf("expected system in dns fallback: %v", dnsMap["fallback"])
	}

	rules := stringSliceField(parsed["rules"])
	for _, want := range []string{
		"DOMAIN-KEYWORD,internal,DIRECT",
		"IP-CIDR,10.20.0.0/16,DIRECT,no-resolve",
		"IP-CIDR6,2001:db8::/32," + SelectorName + ",no-resolve",
		"PROCESS-PATH,/Applications/Cursor.app/Contents/MacOS/Cursor," + SelectorName,
	} {
		if !slices.Contains(rules, want) {
			t.Fatalf("missing generated user rule %q in %v", want, rules[:min(10, len(rules))])
		}
	}

	// Verify persistence of toggled-off DNSEnhanced & SnifferEnabled across SettingsStore reload.
	dir := t.TempDir()
	store := NewSettingsStore(dir)
	f, tr := false, true
	if _, err := store.Update(AppSettingsInput{
		DNSEnhanced:       &f,
		SnifferEnabled:    &f,
		IPv6Enabled:       &tr,
		DNSSystemFallback: &tr,
	}); err != nil {
		t.Fatalf("SettingsStore.Update failed: %v", err)
	}
	reloaded, err := NewSettingsStore(dir).Read()
	if err != nil {
		t.Fatalf("reloaded SettingsStore.Read failed: %v", err)
	}
	if reloaded.DNSEnhanced || reloaded.SnifferEnabled || !reloaded.IPv6Enabled || !reloaded.DNSSystemFallback {
		t.Fatalf("advanced flags did not persist: %+v", reloaded.FeatureSettings)
	}

	// Verify offline rule matcher & kernel log buffer through Service.
	svc, err := NewService(Options{
		Platform:     testPlatform(),
		ResourcesDir: t.TempDir(),
		DataDir:      t.TempDir(),
		AppVersion:   "2.4.0",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	callSnapshot(t, svc, "addUserRule", `[{"type":"DOMAIN-KEYWORD","value":"corp-api","action":"DIRECT"}]`)
	rawMatch, err := svc.Dispatch(context.Background(), "testRuleMatch", []byte(`[{"target":"https://corp-api.example.com/v1"}]`))
	if err != nil {
		t.Fatalf("testRuleMatch failed: %v", err)
	}
	var res RuleMatchResult
	if err := json.Unmarshal(rawMatch, &res); err != nil {
		t.Fatal(err)
	}
	if res.Source != "user" || res.RuleType != "DOMAIN-KEYWORD" || res.Policy != "DIRECT" {
		t.Fatalf("unexpected user rule match result: %+v", res)
	}

	rawAI, err := svc.Dispatch(context.Background(), "testRuleMatch", []byte(`[{"target":"chatgpt.com"}]`))
	if err != nil {
		t.Fatalf("testRuleMatch(chatgpt.com) failed: %v", err)
	}
	var aiRes RuleMatchResult
	_ = json.Unmarshal(rawAI, &aiRes)
	if aiRes.Policy != aiGroupName || aiRes.RulePayload != "OpenAI" {
		t.Fatalf("unexpected AI rule match result: %+v", aiRes)
	}

	svc.kernelLogs.Append(`[mihomo] time="2026-12-26T12:00:00Z" level=info msg="[TCP] match OpenAI"`)
	rawLogs, err := svc.Dispatch(context.Background(), "getKernelLogs", []byte(`[0]`))
	if err != nil {
		t.Fatalf("getKernelLogs failed: %v", err)
	}
	var logsSnap KernelLogsSnapshot
	_ = json.Unmarshal(rawLogs, &logsSnap)
	if len(logsSnap.Entries) != 1 || logsSnap.Entries[0].Level != "info" || !strings.Contains(logsSnap.Entries[0].Message, "OpenAI") {
		t.Fatalf("unexpected kernel logs snapshot: %+v", logsSnap)
	}
}

func TestGeneratedRoutingReferences(t *testing.T) {
	const nodes = `proxies: [{name: " 日本 01 ", type: direct}, {name: "日本 01", type: direct}]`
	const providers = `proxy-providers:
  " provider ": {type: http, url: "https://example.invalid/p.yaml"}
`
	for _, tc := range []struct {
		name, body       string
		inline, provider bool
	}{
		{"nodes", nodes, true, false},
		{"provider", providers + `proxy-groups: [{name: 主线路, type: select, use: [" provider "]}]
rules: ["MATCH,主线路"]`, false, true},
		{"mixed-with-collisions", nodes + "\n" + providers + `proxy-groups:
  - {name: 主线路, type: select, proxies: [" 日本 01 ", "日本 01"], use: [" provider "]}
  - {name: AI, type: select, proxies: [REJECT]}
  - {name: AI 自动避坑, type: select, proxies: [REJECT]}
rules: ["MATCH,主线路"]`, true, true},
	} {
		for _, profile := range []string{"ruleset", "subscription"} {
			t.Run(tc.name+"/"+profile, func(t *testing.T) {
				text, err := BuildMihomoConfig(MihomoConfigInput{
					SubscriptionURL: "https://example.invalid/list", SubscriptionConfigText: tc.body,
					RuleProfile: profile, Ports: RuntimePorts{DNSPort: 11053},
				})
				if err != nil {
					t.Fatal(err)
				}
				type group struct {
					Name         string
					Proxies, Use []string
					Hidden       bool
				}
				var cfg struct {
					Groups    []group        `yaml:"proxy-groups"`
					Providers map[string]any `yaml:"proxy-providers"`
					Proxies   []group
					Rules     []string
					DNS       map[string]any
				}
				if err := yaml.Unmarshal([]byte(text), &cfg); err != nil {
					t.Fatal(err)
				}
				if cfg.DNS["enable"] != true || cfg.DNS["listen"] != "127.0.0.1:11053" || cfg.DNS["enhanced-mode"] != "redir-host" || cfg.DNS["fake-ip-range"] != nil {
					t.Fatal("real-IP mode lost its loopback DNS listener or retained fake IPs")
				}
				byName := map[string]group{"DIRECT": {}, "REJECT": {}}
				for _, g := range append(cfg.Proxies, cfg.Groups...) {
					if _, exists := byName[g.Name]; exists || g.Name == "" {
						t.Fatalf("ambiguous name %q", g.Name)
					}
					byName[g.Name] = g
				}
				for _, g := range cfg.Groups {
					for _, name := range g.Proxies {
						if _, exists := byName[name]; !exists || name == g.Name {
							t.Errorf("%q references missing or recursive target %q", g.Name, name)
						}
					}
					for _, name := range g.Use {
						if _, ok := cfg.Providers[name]; !ok {
							t.Errorf("%q references missing provider %q", g.Name, name)
						}
					}
				}
				if tc.inline && (byName[" 日本 01 "].Name == "" || byName["日本 01"].Name == "") {
					t.Error("distinct names collapsed during import")
				}
				if tc.provider && cfg.Providers[" provider "] == nil {
					t.Error("provider lost its original name")
				}
				if profile != "ruleset" {
					return
				}
				i := slices.IndexFunc(cfg.Rules, func(r string) bool { return strings.HasPrefix(r, "RULE-SET,OpenAI,") })
				if i < 0 {
					t.Fatal("no AI route")
				}
				ai := byName[strings.TrimPrefix(cfg.Rules[i], "RULE-SET,OpenAI,")]
				if !ai.Hidden {
					t.Fatalf("AI rule captured by imported group: %+v", ai)
				}
				for _, target := range ai.Proxies {
					backup := byName[target]
					if !backup.Hidden {
						continue
					}
					if tc.inline && (!slices.Contains(backup.Proxies, " 日本 01 ") || !slices.Contains(backup.Proxies, "日本 01")) {
						continue
					}
					if tc.provider && !slices.Contains(backup.Use, " provider ") {
						continue
					}
					return
				}
				t.Fatalf("no managed fallback preserves original identities for %+v", ai)
			})
		}
	}
}

func TestRulesetOrderingAntiExit78AndDNS(t *testing.T) {
	// 1. Ruleset ordering: custom -> LAN/RFC1918 -> msDirect -> policy groups -> fallback & MATCH.
	cfgText, err := BuildMihomoConfig(MihomoConfigInput{
		SubscriptionURL: "https://sub.example.com/main",
		Secret:          "0123456789abcdef0123456789abcdef",
		Mode:            "rule",
		RuleProfile:     "ruleset",
		AdBlockEnabled:  true,
		DNSEnhanced:     true,
		UserRules: []UserRule{
			{Type: "DOMAIN-SUFFIX", Value: "openai.com", Action: "DIRECT"},
			{Type: "DOMAIN", Value: "internal-override.example.com", Action: "PROXY"},
		},
		SubscriptionConfigText: `
proxies:
  - { name: "AI", type: direct }
  - { name: "香港 电信联通中转 01", type: direct }
  - { name: "US Preset 01", type: direct }
  - { name: "剩余流量：100GB", type: direct }
  - { name: "联通电信中转", type: direct }
proxy-groups:
  - { name: 广告拦截, type: select, proxies: [REJECT, DIRECT] }
  - { name: 全球直连, type: select, proxies: [DIRECT, 主力出口] }
  - { name: 链式中转, type: relay, proxies: ["香港 电信联通中转 01"] }
  - { name: 公告组, type: select, proxies: ["剩余流量：100GB"] }
  - { name: 官网直连, type: select, proxies: [DIRECT] }
  - { name: ai, type: select, proxies: ["香港 电信联通中转 01"] }
  - { name: 主力出口, type: select, proxies: ["AI", "香港 电信联通中转 01", "US Preset 01", "官网直连"] }
rules:
  - MATCH,主力出口
`,
		Ports: RuntimePorts{MixedPort: 17890, ControllerPort: 19090, DNSPort: 11053},
	})
	if err != nil {
		t.Fatalf("BuildMihomoConfig failed: %v", err)
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(cfgText), &parsed); err != nil {
		t.Fatal(err)
	}

	rules := stringSliceField(parsed["rules"])
	idx := func(target string) int { return slices.Index(rules, target) }
	iCustomDirect := idx("DOMAIN-SUFFIX,openai.com,DIRECT")
	iLocal := idx("DOMAIN-SUFFIX,localhost,DIRECT")
	iRFC1918 := idx("IP-CIDR,192.168.0.0/16,DIRECT,no-resolve")
	iMSDirect := idx("DOMAIN-SUFFIX,apps.microsoft.com,DIRECT")
	iAppleDirect := idx("DOMAIN-SUFFIX,captive.apple.com,DIRECT")
	iAdBlock := idx("RULE-SET,Advertising,REJECT")
	iOpenAIRuleSet := idx("RULE-SET,OpenAI,AI")
	iRelease := idx("DOMAIN,release-assets.githubusercontent.com," + releaseGroup)
	iGitHubRuleSet := idx("RULE-SET,GitHub,主力出口")
	iFallbackGitHub := idx("DOMAIN-SUFFIX,github.com,主力出口")
	iChina := idx("RULE-SET,China,DIRECT")
	iChinaIP := idx("RULE-SET,China-IP,DIRECT,no-resolve")
	iProxy := idx("RULE-SET,Proxy,主力出口")
	iMatch := idx("MATCH,主力出口")

	if iCustomDirect < 0 || iLocal < 0 || iRFC1918 < 0 || iMSDirect < 0 || iAppleDirect < 0 || iAdBlock < 0 || iOpenAIRuleSet < 0 || iRelease < 0 || iGitHubRuleSet < 0 || iFallbackGitHub < 0 || iChina < 0 || iChinaIP < 0 || iProxy < 0 || iMatch < 0 {
		t.Fatalf("missing expected rules: custom=%d local=%d rfc1918=%d ms=%d apple=%d ad=%d openaiRS=%d rel=%d ghRS=%d fb=%d china=%d chinaIP=%d proxy=%d match=%d",
			iCustomDirect, iLocal, iRFC1918, iMSDirect, iAppleDirect, iAdBlock, iOpenAIRuleSet, iRelease, iGitHubRuleSet, iFallbackGitHub, iChina, iChinaIP, iProxy, iMatch)
	}
	if !(iCustomDirect < iLocal && iLocal < iRFC1918 && iRFC1918 < iMSDirect && iMSDirect < iAppleDirect && iAppleDirect < iAdBlock && iAdBlock < iOpenAIRuleSet && iOpenAIRuleSet < iRelease && iRelease < iGitHubRuleSet && iGitHubRuleSet < iFallbackGitHub && iFallbackGitHub < iChina && iChina < iChinaIP && iChinaIP < iProxy && iProxy < iMatch) {
		t.Fatalf("unexpected ruleset precedence order: custom=%d local=%d rfc1918=%d ms=%d apple=%d ad=%d openaiRS=%d rel=%d ghRS=%d fb=%d china=%d chinaIP=%d proxy=%d match=%d",
			iCustomDirect, iLocal, iRFC1918, iMSDirect, iAppleDirect, iAdBlock, iOpenAIRuleSet, iRelease, iGitHubRuleSet, iFallbackGitHub, iChina, iChinaIP, iProxy, iMatch)
	}

	// Verify proxies: notice node & pure carrier placeholder dropped, real carrier+transit & word-boundary nodes kept, colliding "AI" disambiguated.
	proxyNames := map[string]bool{}
	for _, item := range parsed["proxies"].([]any) {
		proxyNames[item.(map[string]any)["name"].(string)] = true
	}
	if !proxyNames["AI (节点)"] || proxyNames["AI"] {
		t.Fatalf("inline proxy colliding with AI policy group not disambiguated: %v", proxyNames)
	}
	if !proxyNames["香港 电信联通中转 01"] || !proxyNames["US Preset 01"] {
		t.Fatalf("valid nodes falsely filtered: %v", proxyNames)
	}
	if proxyNames["剩余流量：100GB"] || proxyNames["联通电信中转"] {
		t.Fatalf("notice nodes survived filtering: %v", proxyNames)
	}

	// Verify groups: exact case keeps both "ai" and "AI"; empty notice group gets DIRECT fallback; sub-group ref "官网直连" kept.
	groupMap := map[string]map[string]any{}
	for _, g := range parsed["proxy-groups"].([]any) {
		m := g.(map[string]any)
		groupMap[m["name"].(string)] = m
	}
	if groupMap["ai"] == nil || groupMap["AI"] == nil {
		t.Fatalf("policy groups lost distinct names: has ai=%v has AI=%v", groupMap["ai"] != nil, groupMap["AI"] != nil)
	}
	if noticeProxies := stringSliceField(groupMap["公告组"]["proxies"]); !slices.Equal(noticeProxies, []string{"DIRECT"}) {
		t.Fatalf("emptied notice group missing DIRECT fallback: %v", noticeProxies)
	}
	mainProxies := stringSliceField(groupMap["主力出口"]["proxies"])
	if !slices.Contains(mainProxies, "官网直连") || !slices.Contains(mainProxies, "AI (节点)") {
		t.Fatalf("main group lost sub-group ref or renamed proxy: %v", mainProxies)
	}

	// Verify DNS fake-ip-filter uses +. prefix for steamAccelDomains.
	dns := parsed["dns"].(map[string]any)
	fakeFilter := stringSliceField(dns["fake-ip-filter"])
	if !slices.Contains(fakeFilter, "+.steampowered.com") || !slices.Contains(fakeFilter, "+.api.steampowered.com") || slices.Contains(fakeFilter, "*.steampowered.com") {
		t.Fatalf("steamAccelDomains fake-ip-filter does not use +. prefix: %v", fakeFilter)
	}

	// 2. Full subscription mode preserves relative order of non-MATCH rules.
	fullRules := buildSubscriptionRules("Proxy", nil, []any{
		"DOMAIN,api.example.com,Proxy",
		"DOMAIN-SUFFIX,example.com,DIRECT",
		"DOMAIN,ads.example.com,REJECT",
		"MATCH,Proxy",
	}, nil)
	iAPI := slices.Index(fullRules, "DOMAIN,api.example.com,Proxy")
	iDomain := slices.Index(fullRules, "DOMAIN-SUFFIX,example.com,DIRECT")
	iAds := slices.Index(fullRules, "DOMAIN,ads.example.com,REJECT")
	iFullMatch := slices.Index(fullRules, "MATCH,Proxy")
	if !(iAPI >= 0 && iAPI < iDomain && iDomain < iAds && iAds < iFullMatch) {
		t.Fatalf("buildSubscriptionRules scrambled relative order: api=%d domain=%d ads=%d match=%d", iAPI, iDomain, iAds, iFullMatch)
	}

	// 3. Hardcoded airport/personal node names removed.
	if IsBlockedSelectableNodeName("丛雨云 01") {
		t.Fatal("hardcoded airport name still blocked")
	}
	if IsBlockedSelectableNodeName("JP Unofficial 02") || IsBlockedSelectableNodeName("Automobile 01") {
		t.Fatal("word-boundary false positive in IsBlockedSelectableNodeName")
	}
}

func TestInlineDialerReferences(t *testing.T) {
	const nodes = `proxies:
  - {name: JP, type: socks5, server: 127.0.0.1, port: 1, dialer-proxy: AI}
  - {name: AI, type: socks5, server: 127.0.0.1, port: 2, dialer-proxy: 订阅入口}
  - {name: 订阅入口, type: socks5, server: 127.0.0.1, port: 3, dialer-proxy: 官网}
  - {name: 官网, type: direct}
  - {name: 订阅到期, type: direct}
`
	for _, groups := range []string{"", "proxy-groups: [{name: 主线路, type: select, proxies: [JP, AI, 官网]}]"} {
		body, err := BuildMihomoConfig(MihomoConfigInput{RuleProfile: "ruleset", SubscriptionConfigText: nodes + groups})
		if err != nil {
			t.Fatal(err)
		}
		var cfg map[string]any
		if err := yaml.Unmarshal([]byte(body), &cfg); err != nil {
			t.Fatal(err)
		}
		via := map[string]string{}
		for _, p := range cfg["proxies"].([]any) {
			m := p.(map[string]any)
			via[stringField(m["name"])] = stringField(m["dialer-proxy"])
		}
		first := via["JP"]
		second := via[first]
		last := via[second]
		if end, ok := via[last]; !ok || end != "" || len(via) != 4 || first != "AI (节点)" || !IsBlockedSelectableNodeName(second) || !IsBlockedSelectableNodeName(last) {
			t.Errorf("lost or redirected a dialer in %q: %v", groups, via)
		}
		for _, g := range cfg["proxy-groups"].([]any) {
			group := g.(map[string]any)
			for _, member := range stringSliceField(group["proxies"]) {
				if member == second || member == last {
					t.Errorf("dialer became selectable in %v", group)
				}
			}
		}
	}
	if _, err := BuildMihomoConfig(MihomoConfigInput{SubscriptionConfigText: nodes + "  - {name: AI, type: direct}"}); err == nil {
		t.Fatal("ambiguous dialer silently chose a node")
	}
}

func TestProviderDialerReferences(t *testing.T) {
	const source = `proxies:
  - {name: AI, type: direct}
  - {name: 官网, type: socks5, server: 127.0.0.1, port: 1, dialer-proxy: 订阅入口}
  - {name: 订阅入口, type: direct}
  - {name: HK, type: direct}
  - {name: HK, type: direct}
proxy-groups: [{name: 主线路, type: select, use: [base, custom, cleared, removed]}]
proxy-providers:
  base: {type: http, url: https://example.org/a, dialer-proxy: AI}
  custom: {type: http, url: https://example.org/b, dialer-proxy: HK, override: {dialer-proxy: 官网}}
  cleared: {type: http, url: https://example.org/c, dialer-proxy: HK, override: {dialer-proxy: ""}}
  removed: {type: file, path: ./unused.yaml, dialer-proxy: HK}
`
	body, err := BuildMihomoConfig(MihomoConfigInput{SubscriptionConfigText: source})
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Providers map[string]map[string]any `yaml:"proxy-providers"`
		Proxies   []map[string]any          `yaml:"proxies"`
	}
	if err := yaml.Unmarshal([]byte(body), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.Providers["base"]["dialer-proxy"] != "AI (节点)" {
		t.Errorf("provider still targets the AI group: %v", cfg.Providers["base"])
	}
	if cfg.Providers["removed"] != nil || cfg.Providers["cleared"]["override"].(map[string]any)["dialer-proxy"] != "" {
		t.Errorf("discarded or cleared provider dialer restored: %v", cfg.Providers)
	}
	via := map[string]string{}
	for _, p := range cfg.Proxies {
		via[stringField(p["name"])] = stringField(p["dialer-proxy"])
	}
	first := stringField(cfg.Providers["custom"]["override"].(map[string]any)["dialer-proxy"])
	second := via[first]
	if end, ok := via[second]; !ok || end != "" || !IsBlockedSelectableNodeName(first) || !IsBlockedSelectableNodeName(second) {
		t.Errorf("lost hidden provider dialers: %q -> %v", first, via)
	}
	ambiguous := strings.Replace(source, "dialer-proxy: AI", "dialer-proxy: HK", 1)
	if _, err := BuildMihomoConfig(MihomoConfigInput{SubscriptionConfigText: ambiguous}); err == nil {
		t.Error("accepted ambiguous provider dialer")
	}
}

func TestRuleProvidersUseDisambiguatedTargetAndSubRulesSanitized(t *testing.T) {
	// 1. In ruleset mode, if primary target collides with an injected built-in policy group,
	//    rule-providers must reference the disambiguated target name.
	yamlRuleset := `
proxies:
  - { name: "苹果服务", type: ss, server: 1.2.3.4, port: 443, cipher: aes-128-gcm, password: p }
rules:
  - MATCH,苹果服务
`
	parsed := parseSubscription([]byte(yamlRuleset))
	if parsed == nil {
		t.Fatal("parseSubscription returned nil for yamlRuleset")
	}
	out := buildSubscriptionMap(MihomoConfigInput{
		RuleProfile:     "ruleset",
		SubscriptionURL: "https://sub.example.com/s",
	}, parsed)
	if out == nil {
		t.Fatal("buildSubscriptionMap returned nil")
	}
	rps, _ := out["rule-providers"].(map[string]any)
	china, _ := rps["China"].(map[string]any)
	gotProxy, _ := china["proxy"].(string)
	if gotProxy != "苹果服务 (节点)" {
		t.Fatalf("rule-providers proxy used pre-disambiguation target %q, want %q", gotProxy, "苹果服务 (节点)")
	}

	// 2. In subscription mode, sub-rules referencing a stripped type:file rule-provider are cleaned.
	yamlSub := `
proxies:
  - { name: "JP-01", type: ss, server: 1.2.3.4, port: 443, cipher: aes-128-gcm, password: p }
proxy-groups:
  - { name: "节点选择", type: select, proxies: ["JP-01"] }
rule-providers:
  secret_file:
    type: file
    behavior: domain
    path: /etc/passwd
  ok_http:
    type: http
    behavior: domain
    url: https://rules.example.com/list.yaml
    path: ./list.yaml
sub-rules:
  nested:
    - RULE-SET,secret_file,节点选择
    - RULE-SET,ok_http,节点选择
    - DOMAIN-SUFFIX,example.com,DIRECT
rules:
  - SUB-RULE,(NETWORK,TCP),nested
  - MATCH,节点选择
`
	parsedSub := parseSubscription([]byte(yamlSub))
	if parsedSub == nil {
		t.Fatal("parseSubscription returned nil for yamlSub")
	}
	outSub := buildSubscriptionMap(MihomoConfigInput{
		RuleProfile:     "subscription",
		SubscriptionURL: "https://sub.example.com/s",
	}, parsedSub)
	subRules, _ := outSub["sub-rules"].(map[string]any)
	nested, _ := subRules["nested"].([]any)
	for _, item := range nested {
		if s, _ := item.(string); strings.Contains(s, "secret_file") {
			t.Fatalf("sub-rules retained dangling reference to stripped rule-provider: %v", nested)
		}
	}
	if len(nested) != 2 {
		t.Fatalf("expected 2 valid sub-rules retained, got %v", nested)
	}
}
