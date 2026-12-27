package biz

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"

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
	for _, restricted := range []string{"香港 01", "澳门 01", "俄罗斯 01"} {
		if slices.Contains(candidates, restricted) {
			t.Fatalf("restricted node %q leaked into %s: %v", restricted, aiFallbackGroupName, candidates)
		}
	}
	for _, allowed := range []string{"日本 01", "美国 01", "新加坡 01"} {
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
	changed, err := m.syncAIRoute(context.Background(), nil, "香港 01", defaultSettings())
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
	changed, err = m.syncAIRoute(context.Background(), nil, "日本 01", defaultSettings())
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

func TestLocalSubscriptionSSRFBoundaryAndLocalYAMLImport(t *testing.T) {
	// Default public validation still rejects LAN/HTTP URLs.
	for _, blocked := range []string{"http://127.0.0.1:3001/sub", "http://192.168.1.5:25500/sub", "http://sub.example.com/sub"} {
		if err := validateSubscriptionAddress(blocked, false); err == nil {
			t.Fatalf("strict public validation unexpectedly accepted %q", blocked)
		}
		if err := validateLocalSubscriptionAddress(blocked); err != nil {
			t.Fatalf("explicit local validation unexpectedly rejected %q: %v", blocked, err)
		}
	}
	// Local validation still blocks dangerous schemes, userinfo, and HTTPS downgrade redirects.
	for _, bad := range []string{"file:///etc/passwd", "gopher://127.0.0.1/1", "http://user:pass@127.0.0.1/sub", "http://127.0.0.1/sub\r\n"} {
		if err := validateLocalSubscriptionAddress(bad); err == nil {
			t.Fatalf("local validation accepted unsafe URL %q", bad)
		}
	}
	downgradeReq, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1/next", nil)
	origHTTPS, _ := http.NewRequest(http.MethodGet, "https://127.0.0.1/start", nil)
	if err := localSubscriptionRedirect(downgradeReq, []*http.Request{origHTTPS}); err == nil {
		t.Fatal("localSubscriptionRedirect allowed HTTPS -> HTTP downgrade")
	}

	// Service saves explicit allowLocal URL and local YAML profile cleanly.
	localSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "proxies:\n  - { name: \"日本 01\", type: direct }\n")
	}))
	defer localSrv.Close()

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

	// Save explicit allowLocal HTTP subscription profile.
	snap := callSnapshot(t, svc, "saveSubscriptionProfile", `[{"name":"本机 Sub-Store","kind":"url","url":"`+localSrv.URL+`/sub","allowLocal":true,"activate":true}]`)
	if len(snap.Subscriptions) != 1 || !snap.Subscriptions[0].AllowLocal {
		t.Fatalf("allowLocal subscription profile not saved: %+v", snap.Subscriptions)
	}

	// Import local YAML file profile.
	yamlBody := "proxies:\n  - { name: \"香港 01\", type: direct }\n  - { name: \"日本 01\", type: direct }\n"
	payload, _ := json.Marshal([]any{map[string]any{
		"name":        "本地配置",
		"kind":        "yaml",
		"yamlContent": yamlBody,
		"activate":    true,
	}})
	snap = callSnapshot(t, svc, "saveSubscriptionProfile", string(payload))
	if len(snap.Subscriptions) != 2 || snap.Subscriptions[1].Kind != "yaml" || snap.Subscriptions[1].NodeCount != 2 {
		t.Fatalf("local YAML subscription profile not saved: %+v", snap.Subscriptions)
	}
	if snap.ActiveSubscriptionID != snap.Subscriptions[1].ID {
		t.Fatalf("local YAML profile was not activated: active=%q want=%q", snap.ActiveSubscriptionID, snap.Subscriptions[1].ID)
	}
}
