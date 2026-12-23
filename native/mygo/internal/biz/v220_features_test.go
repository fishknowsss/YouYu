package biz

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestNoticeNodeFilterV220BoundariesAndEmojiPreservation(t *testing.T) {
	excludeRe := regexp.MustCompile(noticeExcludeFilter)

	blocked := []string{
		"Telegram群组：@demo",
		"加入 Telegram 群获取最新通知",
		"TG群：@airport_chat",
		"官方TG群防失联",
		"TG 频道订阅",
		"电报群 t.me/demo",
		"电报通知频道",
		"通知群 @demo",
		"交流群 @demo",
		"官方频道：@demo",
		"联系客服",
		"在线客服处理工单",
		"防失联地址：example.com",
		"失联备用入口",
		"防走失导航页",
		"最新网址：demo.com",
		"永久导航页",
		"邀请返利 30%",
		"套餐即将到期请及时续费",
		"TG Group Official",
		"Telegram Channel",
	}
	for _, name := range blocked {
		if !IsBlockedSelectableNodeName(name) {
			t.Errorf("IsBlockedSelectableNodeName failed to block promo/notice %q", name)
		}
		if !excludeRe.MatchString(name) {
			t.Errorf("noticeExcludeFilter failed to match promo/notice %q", name)
		}
	}

	allowed := []string{
		"香港 TG 专线 01",
		"日本 TG 节点",
		"新加坡 01 🎞",
		"台湾 02 🇹🇼 🎞 流媒体",
		"香港 Telegram 专线 02",
		"日本 Telegram 节点",
		"美国 GPT 专线 01",
		"丛雨云 01",
		"JP Unofficial 02",
		"Automobile 01",
		"香港 电信联通中转 01",
	}
	for _, name := range allowed {
		if IsBlockedSelectableNodeName(name) {
			t.Errorf("IsBlockedSelectableNodeName false positive on real node %q", name)
		}
		if excludeRe.MatchString(name) {
			t.Errorf("noticeExcludeFilter false positive on real node %q", name)
		}
	}

	cfgText, err := BuildMihomoConfig(MihomoConfigInput{
		SubscriptionURL: "https://example.invalid/sub",
		Secret:          "0123456789abcdef",
		Mode:            "rule",
		RuleProfile:     "ruleset",
		AdBlockEnabled:  true,
		SubscriptionConfigText: `
proxies:
  - { name: "香港 TG 专线 01", type: direct }
  - { name: "日本 TG 节点", type: direct }
  - { name: "新加坡 01 🎞", type: direct }
  - { name: "台湾 02 🇹🇼 🎞", type: direct }
  - { name: "Telegram群组 @demo", type: direct }
  - { name: "防失联导航页", type: direct }
  - { name: "邀请返利 20%", type: direct }
  - { name: "请及时续费", type: direct }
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
	gotNames := map[string]bool{}
	for _, raw := range parsed["proxies"].([]any) {
		m := raw.(map[string]any)
		gotNames[m["name"].(string)] = true
	}
	for _, keep := range []string{"香港 TG 专线 01", "日本 TG 节点", "新加坡 01 🎞", "台湾 02 🇹🇼 🎞"} {
		if !gotNames[keep] {
			t.Fatalf("expected node %q preserved verbatim (including emojis), got %v", keep, gotNames)
		}
	}
	for _, drop := range []string{"Telegram群组 @demo", "防失联导航页", "邀请返利 20%", "请及时续费"} {
		if gotNames[drop] {
			t.Fatalf("notice node %q was not filtered out", drop)
		}
	}
}

func TestUserRulesNormalizationPriorityAndOfflinePersistence(t *testing.T) {
	// 1. Normalization and injection checks.
	if val, err := normalizeUserRuleValue("DOMAIN-SUFFIX", "*.Example.COM."); err != nil || val != "example.com" {
		t.Fatalf("unexpected domain-suffix normalization: val=%q err=%v", val, err)
	}
	if val, err := normalizeUserRuleValue("PROCESS-NAME", "Google Chrome Helper"); err != nil || val != "Google Chrome Helper" {
		t.Fatalf("process name with spaces rejected: val=%q err=%v", val, err)
	}
	for _, bad := range []struct{ typ, val string }{
		{"DOMAIN", "example.com,DIRECT"},
		{"DOMAIN", "bad domain.com"},
		{"DOMAIN", "1.2.3.4"},
		{"DOMAIN-SUFFIX", "example.com;REJECT"},
		{"PROCESS-NAME", "../bin/curl"},
		{"PROCESS-NAME", "curl,DIRECT"},
		{"PROCESS-NAME", "curl\nMATCH"},
	} {
		if _, err := normalizeUserRuleValue(bad.typ, bad.val); err == nil {
			t.Errorf("expected error for (%s, %q)", bad.typ, bad.val)
		}
	}

	// 2. Top precedence in both ruleset and subscription profiles.
	userRules := []UserRule{
		{ID: "rule-1", Type: "DOMAIN", Value: "api.openai.com", Action: "DIRECT"},
		{ID: "rule-2", Type: "DOMAIN-SUFFIX", Value: "internal.corp", Action: "PROXY"},
		{ID: "rule-3", Type: "PROCESS-NAME", Value: "curl", Action: "REJECT"},
	}
	remote := &RemoteControlConfig{
		DirectRules: []string{"DOMAIN,remote-direct.example"},
		ProxyRules:  []string{"DOMAIN,remote-proxy.example"},
	}
	rsRules := buildRuleSetRules("主节点", remote, true, userRules...)
	if !slices.Equal(rsRules[:3], []string{
		"DOMAIN,api.openai.com,DIRECT",
		"DOMAIN-SUFFIX,internal.corp,主节点",
		"PROCESS-NAME,curl,REJECT",
	}) {
		t.Fatalf("ruleset user rules not at highest priority: %v", rsRules[:5])
	}
	subRules := buildRulesForFullSubscription([]any{"DOMAIN,sub.example,主节点", "MATCH,主节点"}, "主节点", remote, nil, userRules...)
	if !slices.Equal(subRules[:3], []string{
		"DOMAIN,api.openai.com,DIRECT",
		"DOMAIN-SUFFIX,internal.corp,主节点",
		"PROCESS-NAME,curl,REJECT",
	}) {
		t.Fatalf("subscription user rules not at highest priority: %v", subRules[:5])
	}

	// 3. Offline service add/dedup/remove and non-nil JSON slice check.
	svc, err := NewService(Options{DataDir: t.TempDir(), ResourcesDir: t.TempDir(), Platform: testPlatform()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	snap0 := callSnapshot(t, svc, "getSnapshot", "[]")
	raw0, err := json.Marshal(snap0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw0), `"userRules":[]`) {
		t.Fatalf("empty userRules must marshal as [], got: %s", string(raw0))
	}

	snap1 := callSnapshot(t, svc, "addUserRule", `[{"type":"DOMAIN-SUFFIX","value":"*.Example.COM","action":"DIRECT"}]`)
	if len(snap1.UserRules) != 1 || snap1.UserRules[0].Value != "example.com" || snap1.UserRules[0].Action != "DIRECT" {
		t.Fatalf("unexpected user rule after add: %+v", snap1.UserRules)
	}
	firstID := snap1.UserRules[0].ID

	// Duplicate type + normalized value updates action without adding a second row.
	snap2 := callSnapshot(t, svc, "addUserRule", `[{"type":"DOMAIN-SUFFIX","value":"EXAMPLE.COM.","action":"REJECT"}]`)
	if len(snap2.UserRules) != 1 || snap2.UserRules[0].ID != firstID || snap2.UserRules[0].Action != "REJECT" {
		t.Fatalf("dedup did not update action in place: %+v", snap2.UserRules)
	}

	// Reload from disk to verify persistence.
	st, err := NewSettingsStore(svc.opts.DataDir).Read()
	if err != nil || len(st.UserRules) != 1 || st.UserRules[0].Action != "REJECT" {
		t.Fatalf("user rule not persisted: %+v err=%v", st.UserRules, err)
	}

	snap3 := callSnapshot(t, svc, "removeUserRule", fmt.Sprintf(`[%q]`, firstID))
	if len(snap3.UserRules) != 0 {
		t.Fatalf("user rule not removed: %+v", snap3.UserRules)
	}
}

func TestOfflineMatchRuleDiagnostics(t *testing.T) {
	dataDir := t.TempDir()
	svc, err := NewService(Options{DataDir: dataDir, ResourcesDir: t.TempDir(), Platform: testPlatform()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	callMatch := func(query string) RuleMatchResult {
		t.Helper()
		rawArg, _ := json.Marshal([]string{query})
		out, err := svc.Dispatch(t.Context(), "matchRule", rawArg)
		if err != nil {
			t.Fatalf("matchRule(%q) failed: %v", query, err)
		}
		var res RuleMatchResult
		if err := json.Unmarshal(out, &res); err != nil {
			t.Fatal(err)
		}
		return res
	}

	// Default: rule mode, ruleset profile, adBlock=true.
	rOpenAI := callMatch("https://API.OpenAI.COM:443/v1/chat?model=gpt")
	if rOpenAI.Query != "api.openai.com" || !rOpenAI.Matched || rOpenAI.RuleType != "RULE-SET" || rOpenAI.RulePayload != "OpenAI" || rOpenAI.Target != "AI" || rOpenAI.Source != "ruleset" || rOpenAI.Mode != "rule" {
		t.Fatalf("unexpected OpenAI match: %+v", rOpenAI)
	}
	rAd := callMatch("pagead2.googlesyndication.com")
	if rAd.Target != "REJECT" || rAd.ExitNode != "REJECT" || rAd.RulePayload != "Advertising" {
		t.Fatalf("expected Advertising REJECT: %+v", rAd)
	}
	rLan := callMatch("192.168.1.25")
	if rLan.Target != "DIRECT" || rLan.ExitNode != "DIRECT" || rLan.RuleType != "IP-CIDR" {
		t.Fatalf("expected LAN IP direct: %+v", rLan)
	}
	rIPv6 := callMatch("[2001:4860:4860::8888]:443")
	if rIPv6.Query != "2001:4860:4860::8888" || rIPv6.RulePayload != "Google-IP" || rIPv6.Target != SelectorName {
		t.Fatalf("expected Google IPv6 match: %+v", rIPv6)
	}
	rTGIP := callMatch("149.154.167.50")
	if rTGIP.RulePayload != "Telegram-IP" || rTGIP.Target != "Telegram" {
		t.Fatalf("expected Telegram-IP match: %+v", rTGIP)
	}
	rCN := callMatch("www.bilibili.com")
	if rCN.RulePayload != "China" || rCN.Target != "DIRECT" || rCN.ExitNode != "DIRECT" {
		t.Fatalf("expected China DIRECT match: %+v", rCN)
	}
	rFallback := callMatch("unknown-service-xyz.example")
	if rFallback.RuleType != "MATCH" || rFallback.Source != "fallback" || rFallback.Target != SelectorName {
		t.Fatalf("expected MATCH fallback: %+v", rFallback)
	}

	// Custom policy group selection is reflected in offline exitNode.
	callSnapshot(t, svc, "selectGroupNode", `["AI","US-01"]`)
	rAICustom := callMatch("claude.ai")
	if rAICustom.Target != "AI" || rAICustom.ExitNode != "US-01" {
		t.Fatalf("expected custom AI group exitNode US-01, got %+v", rAICustom)
	}

	// User custom rule overrides ruleset.
	callSnapshot(t, svc, "addUserRule", `[{"type":"DOMAIN-SUFFIX","value":"openai.com","action":"DIRECT"}]`)
	rOverride := callMatch("api.openai.com")
	if rOverride.Source != "user" || rOverride.RuleType != "DOMAIN-SUFFIX" || rOverride.Target != "DIRECT" || rOverride.ExitNode != "DIRECT" {
		t.Fatalf("expected user rule override: %+v", rOverride)
	}

	// AdBlock off skips Advertising ruleset.
	callSnapshot(t, svc, "saveSettings", `[{"adBlockEnabled":false},"advanced-save"]`)
	rAdOff := callMatch("doubleclick.net")
	if rAdOff.Target == "REJECT" {
		t.Fatalf("expected adBlock=false to stop rejecting doubleclick.net: %+v", rAdOff)
	}

	// Direct & Global mode short-circuit.
	callSnapshot(t, svc, "setMode", `["direct"]`)
	rDirect := callMatch("github.com")
	if rDirect.Source != "mode" || rDirect.Mode != "direct" || rDirect.Target != "DIRECT" || rDirect.ExitNode != "DIRECT" {
		t.Fatalf("unexpected direct mode match: %+v", rDirect)
	}
	callSnapshot(t, svc, "setMode", `["global"]`)
	rGlobal := callMatch("www.baidu.com")
	if rGlobal.Source != "mode" || rGlobal.Mode != "global" || rGlobal.Target != "GLOBAL" {
		t.Fatalf("unexpected global mode match: %+v", rGlobal)
	}

	// Subscription mode reads cached YAML rules and inline rule-providers offline.
	subURL := "https://sub.example.invalid/profile.yaml"
	subYAML := `
proxies:
  - { name: "JP-01", type: direct }
proxy-groups:
  - { name: "主组", type: select, proxies: ["JP-01"] }
rule-providers:
  corp:
    type: inline
    behavior: domain
    payload:
      - "+.corp.internal"
rules:
  - RULE-SET,corp,DIRECT
  - DOMAIN-KEYWORD,specialkw,REJECT
  - MATCH,主组
`
	workDir := svc.mihomo.workDir()
	if err := os.MkdirAll(workDir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, subscriptionCacheName(subURL)), []byte(subYAML), 0600); err != nil {
		t.Fatal(err)
	}
	st, err := svc.settings.Read()
	if err != nil {
		t.Fatal(err)
	}
	st.Mode = "rule"
	st.RuleProfile = "subscription"
	st.LocalSubscriptionURL = subURL
	st.SubscriptionURL = subURL
	if err := svc.settings.save(st); err != nil {
		t.Fatal(err)
	}
	snapSub := callSnapshot(t, svc, "getSnapshot", "[]")
	if len(snapSub.PolicyGroups) != 0 {
		t.Fatalf("subscription mode must expose empty policyGroups, got %+v", snapSub.PolicyGroups)
	}
	if _, err := svc.Dispatch(t.Context(), "selectGroupNode", []byte(`["AI","JP-01"]`)); err == nil {
		t.Fatal("selectGroupNode must fail in subscription mode")
	}

	rCorp := callMatch("git.corp.internal")
	if rCorp.Source != "subscription" || rCorp.RuleType != "RULE-SET" || rCorp.RulePayload != "corp" || rCorp.Target != "DIRECT" {
		t.Fatalf("expected inline rule-provider match in subscription mode: %+v", rCorp)
	}
	rKW := callMatch("foo-specialkw-bar.example")
	if rKW.Source != "subscription" || rKW.RuleType != "DOMAIN-KEYWORD" || rKW.Target != "REJECT" {
		t.Fatalf("expected subscription DOMAIN-KEYWORD match: %+v", rKW)
	}
	// User rule still wins in subscription mode!
	rUserInSub := callMatch("api.openai.com")
	if rUserInSub.Source != "user" || rUserInSub.Target != "DIRECT" {
		t.Fatalf("user rule must win in subscription mode: %+v", rUserInSub)
	}
}

func TestLiveUserRulesHotReloadAndPolicyGroupSwitching(t *testing.T) {
	// Serve minimal valid .mrs files on loopback so real Mihomo loads ruleset mode 100% offline.
	mrsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/octet-stream")
		if strings.Contains(r.URL.Path, "-IP.mrs") {
			_, _ = w.Write(testMinimalIPCIDRMRS)
			return
		}
		_, _ = w.Write(testMinimalDomainMRS)
	}))
	t.Cleanup(mrsSrv.Close)

	subSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/sub" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		fmt.Fprint(w, `proxies:
  - { name: "JP-01", type: direct }
  - { name: "US-01", type: direct }
  - { name: "新加坡 01 🎞", type: direct }
  - { name: "Telegram群组 @demo", type: direct }
`)
	}))
	t.Cleanup(subSrv.Close)

	origEdge, origFallback, origDelay := ruleEdgeBaseURL, ruleFallbackBaseURL, delayTargets
	ruleEdgeBaseURL = mrsSrv.URL
	ruleFallbackBaseURL = ""
	delayTargets = []string{subSrv.URL + "/a", subSrv.URL + "/b"}
	t.Cleanup(func() {
		ruleEdgeBaseURL, ruleFallbackBaseURL, delayTargets = origEdge, origFallback, origDelay
	})

	svc, _ := realCore(t, subSrv.URL)
	var deleteConnCalls atomic.Int32
	var mu sync.Mutex
	var closedConnPaths []string
	origTransport := svc.mihomo.httpClient.Transport
	svc.mihomo.httpClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodDelete && strings.HasPrefix(req.URL.Path, "/connections") {
			deleteConnCalls.Add(1)
			mu.Lock()
			closedConnPaths = append(closedConnPaths, req.URL.Path)
			mu.Unlock()
		}
		return origTransport.RoundTrip(req)
	})

	st := defaultSettings()
	st.LocalSubscriptionURL = subSrv.URL + "/sub"
	st.RuleProfile = "ruleset"
	st.Strategy = "manual"
	st.SelectedNode = "JP-01"
	if err := svc.settings.save(st); err != nil {
		t.Fatal(err)
	}

	started := callSnapshot(t, svc, "start", "[]")
	if started.CurrentNode != "JP-01" {
		t.Fatalf("expected main node JP-01, got %q", started.CurrentNode)
	}
	// Verify emoji node survived and promo node was filtered.
	nodeNames := make([]string, len(started.Nodes))
	for i, n := range started.Nodes {
		nodeNames[i] = n.Name
	}
	if !slices.Contains(nodeNames, "新加坡 01 🎞") || slices.Contains(nodeNames, "Telegram群组 @demo") {
		t.Fatalf("unexpected live nodes: %v", nodeNames)
	}

	// Verify exact 5 fine-grained policy groups with concise options (not node list).
	if len(started.PolicyGroups) != 5 {
		t.Fatalf("expected 5 fine-grained policy groups, got %d: %+v", len(started.PolicyGroups), started.PolicyGroups)
	}
	groupByName := func(snap AppSnapshot, name string) PolicyGroupView {
		for _, g := range snap.PolicyGroups {
			if g.Name == name {
				return g
			}
		}
		t.Fatalf("policy group %q missing from snapshot", name)
		return PolicyGroupView{}
	}
	ai0 := groupByName(started, "AI")
	if ai0.DefaultTarget != SelectorName || ai0.Current != SelectorName || ai0.IsCustom || ai0.ResolvedNode != "JP-01" || !slices.Equal(ai0.Options, []string{SelectorName, "DIRECT"}) {
		t.Fatalf("unexpected initial AI policy group: %+v", ai0)
	}

	// 1. Switch AI -> US-01 and 国际媒体 -> DIRECT.
	afterAI := callSnapshot(t, svc, "selectGroupNode", `["AI","US-01"]`)
	ai1 := groupByName(afterAI, "AI")
	if ai1.Current != "US-01" || !ai1.IsCustom || ai1.ResolvedNode != "US-01" {
		t.Fatalf("AI switch not applied: %+v", ai1)
	}
	afterMedia := callSnapshot(t, svc, "selectGroupNode", `["国际媒体","DIRECT"]`)
	media1 := groupByName(afterMedia, "国际媒体")
	if media1.Current != "DIRECT" || !media1.IsCustom || media1.ResolvedNode != "DIRECT" {
		t.Fatalf("国际媒体 DIRECT switch not applied: %+v", media1)
	}

	// 2. Switch main group -> 新加坡 01 🎞 must NOT overwrite AI or 国际媒体, while Telegram follows main group.
	afterMain := callSnapshot(t, svc, "selectNode", `["新加坡 01 🎞"]`)
	if afterMain.CurrentNode != "新加坡 01 🎞" {
		t.Fatalf("main node switch failed: %q", afterMain.CurrentNode)
	}
	if g := groupByName(afterMain, "AI"); g.Current != "US-01" || !g.IsCustom || g.ResolvedNode != "US-01" {
		t.Fatalf("main switch overwrote custom AI group: %+v", g)
	}
	if g := groupByName(afterMain, "国际媒体"); g.Current != "DIRECT" || !g.IsCustom || g.ResolvedNode != "DIRECT" {
		t.Fatalf("main switch overwrote custom 国际媒体 group: %+v", g)
	}
	if g := groupByName(afterMain, "Telegram"); g.Current != SelectorName || g.IsCustom || g.ResolvedNode != "新加坡 01 🎞" {
		t.Fatalf("default Telegram group did not follow main switch: %+v", g)
	}

	// Live matchRule reflects custom AI exitNode = US-01.
	rawMatch, err := svc.Dispatch(t.Context(), "matchRule", []byte(`["chatgpt.com"]`))
	if err != nil {
		t.Fatal(err)
	}
	var matchRes RuleMatchResult
	if err := json.Unmarshal(rawMatch, &matchRes); err != nil {
		t.Fatal(err)
	}
	if matchRes.Target != "AI" || matchRes.ExitNode != "US-01" {
		t.Fatalf("live matchRule did not resolve custom AI exitNode: %+v", matchRes)
	}

	// 3. Add and remove user rule live: hot reloads without closing unrelated connections, AND preserves custom policy groups!
	deleteConnCalls.Store(0)
	afterAddRule := callSnapshot(t, svc, "addUserRule", `[{"type":"DOMAIN-SUFFIX","value":"custom-live.example","action":"DIRECT"}]`)
	if deleteConnCalls.Load() != 0 {
		t.Fatalf("addUserRule closed active connections (%d calls: %v)", deleteConnCalls.Load(), closedConnPaths)
	}
	if len(afterAddRule.UserRules) != 1 {
		t.Fatalf("expected 1 user rule, got %+v", afterAddRule.UserRules)
	}
	// Verify Mihomo live /rules has the new user rule at index 0.
	var liveRules struct {
		Rules []struct {
			Type    string `json:"type"`
			Payload string `json:"payload"`
			Proxy   string `json:"proxy"`
		} `json:"rules"`
	}
	if err := svc.mihomo.ctrlRequest(t.Context(), http.MethodGet, "/rules", nil, &liveRules); err != nil {
		t.Fatal(err)
	}
	if len(liveRules.Rules) == 0 || liveRules.Rules[0].Type != "DomainSuffix" && liveRules.Rules[0].Type != "DOMAIN-SUFFIX" || liveRules.Rules[0].Payload != "custom-live.example" || liveRules.Rules[0].Proxy != "DIRECT" {
		t.Fatalf("live Mihomo rules[0] did not reflect user rule: %+v", liveRules.Rules[:min(3, len(liveRules.Rules))])
	}
	// Policy groups survived hot reload!
	if g := groupByName(afterAddRule, "AI"); g.Current != "US-01" || !g.IsCustom {
		t.Fatalf("hot reload lost custom AI group: %+v", g)
	}
	if g := groupByName(afterAddRule, "国际媒体"); g.Current != "DIRECT" || !g.IsCustom {
		t.Fatalf("hot reload lost custom 国际媒体 group: %+v", g)
	}

	// Remove user rule live without closing connections.
	ruleID := afterAddRule.UserRules[0].ID
	deleteConnCalls.Store(0)
	afterRemoveRule := callSnapshot(t, svc, "removeUserRule", fmt.Sprintf(`[%q]`, ruleID))
	if deleteConnCalls.Load() != 0 {
		t.Fatalf("removeUserRule closed active connections (%d calls)", deleteConnCalls.Load())
	}
	if len(afterRemoveRule.UserRules) != 0 {
		t.Fatalf("user rule still present after remove: %+v", afterRemoveRule.UserRules)
	}

	// 4. Full stop + restart restores persisted policy group selections.
	callSnapshot(t, svc, "stop", "[]")
	restarted := callSnapshot(t, svc, "start", "[]")
	if g := groupByName(restarted, "AI"); g.Current != "US-01" || !g.IsCustom || g.ResolvedNode != "US-01" {
		t.Fatalf("restart did not restore custom AI group: %+v", g)
	}
	if g := groupByName(restarted, "国际媒体"); g.Current != "DIRECT" || !g.IsCustom || g.ResolvedNode != "DIRECT" {
		t.Fatalf("restart did not restore custom 国际媒体 group: %+v", g)
	}

	// 5. Reset AI back to follow main group via empty string "".
	afterReset := callSnapshot(t, svc, "selectGroupNode", `["AI",""]`)
	if g := groupByName(afterReset, "AI"); g.Current != SelectorName || g.IsCustom || g.ResolvedNode != "新加坡 01 🎞" {
		t.Fatalf("resetting AI with empty string failed: %+v", g)
	}
	savedSettings, err := svc.settings.Read()
	if err != nil {
		t.Fatal(err)
	}
	if _, stillSaved := savedSettings.PolicyGroupSelections["AI"]; stillSaved {
		t.Fatalf("reset AI still present in PolicyGroupSelections: %+v", savedSettings.PolicyGroupSelections)
	}
	if savedSettings.PolicyGroupSelections["国际媒体"] != "DIRECT" {
		t.Fatalf("unrelated group selection lost: %+v", savedSettings.PolicyGroupSelections)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestRuleMatchNeverTouchesNetwork(t *testing.T) {
	// Ensure matchRule works instantaneously even with no subscription and canceled-free offline context.
	svc, err := NewService(Options{DataDir: t.TempDir(), ResourcesDir: t.TempDir(), Platform: testPlatform()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	res, err := svc.matchRule(context.Background(), "github.com")
	if err != nil {
		t.Fatal(err)
	}
	if res.Target != "开发平台" || res.RulePayload != "GitHub" || res.Source != "ruleset" {
		t.Fatalf("unexpected GitHub match: %+v", res)
	}
}

func TestMockRuntimeUserRulesHotReloadAndPolicyGroupIsolation(t *testing.T) {
	// Always-on runtime test using an isolated loopback mock controller.
	// Exercises: policy group switching, selective group connection close,
	// main node switching NOT overwriting custom policy groups, ?state=1 fast
	// snapshot resolution, live matchRule exitNode, and addUserRule/removeUserRule
	// hot reload with ZERO unrelated connection drops and automatic policy restoration.
	var mu sync.Mutex
	selected := map[string]string{
		SelectorName: "JP-01",
		"自动选择":       "JP-01",
		"GLOBAL":     SelectorName,
		"AI":         SelectorName,
		"开发平台":       SelectorName,
		"Telegram":   SelectorName,
		"Discord":    SelectorName,
		"国际媒体":       SelectorName,
	}
	allMap := map[string][]string{
		SelectorName: {"自动选择", "JP-01", "US-01", "新加坡 01 🎞"},
		"自动选择":       {"JP-01", "US-01", "新加坡 01 🎞"},
		"GLOBAL":     {SelectorName},
		"AI":         {SelectorName, "自动选择", "DIRECT", "JP-01", "US-01", "新加坡 01 🎞"},
		"开发平台":       {SelectorName, "自动选择", "DIRECT", "JP-01", "US-01", "新加坡 01 🎞"},
		"Telegram":   {SelectorName, "自动选择", "DIRECT", "JP-01", "US-01", "新加坡 01 🎞"},
		"Discord":    {SelectorName, "自动选择", "DIRECT", "JP-01", "US-01", "新加坡 01 🎞"},
		"国际媒体":       {SelectorName, "自动选择", "DIRECT", "JP-01", "US-01", "新加坡 01 🎞"},
	}
	var closedConnIDs []string
	var closedAllConns atomic.Int32
	var reloadPayloads []string

	ctrl := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/group":
			mu.Lock()
			var proxies []any
			for name, all := range allMap {
				typ := "Selector"
				if name == "自动选择" {
					typ = "URLTest"
				}
				proxies = append(proxies, map[string]any{
					"name": name, "type": typ, "now": selected[name], "all": all,
				})
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"proxies": proxies})
		case r.Method == http.MethodGet && r.URL.Path == "/proxies":
			stateOnly := r.URL.Query().Get("state") == "1"
			mu.Lock()
			groups := map[string]any{}
			for name, all := range allMap {
				if stateOnly {
					groups[name] = map[string]any{"now": selected[name]}
				} else {
					typ := "Selector"
					if name == "自动选择" {
						typ = "URLTest"
					}
					groups[name] = map[string]any{"type": typ, "now": selected[name], "all": all}
				}
			}
			mu.Unlock()
			resp := map[string]any{"Groups": groups}
			if !stateOnly {
				resp["Delays"] = map[string]int{"JP-01": 35, "US-01": 120, "新加坡 01 🎞": 55}
			}
			if r.URL.Query().Get("runtime") == "1" {
				resp["Runtime"] = map[string]any{"activeConnections": 2, "uploadTotal": 100, "downloadTotal": 200}
			}
			_ = json.NewEncoder(w).Encode(resp)
		case r.Method == http.MethodPut && strings.HasPrefix(r.URL.Path, "/proxies/"):
			group := strings.TrimPrefix(r.URL.Path, "/proxies/")
			var body struct{ Name string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			selected[group] = body.Name
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPut && r.URL.Path == "/configs":
			var body struct{ Payload string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			reloadPayloads = append(reloadPayloads, body.Payload)
			// Simulate Mihomo resetting selectors to All[0] upon fresh config load,
			// verifying restoreSelection restores main + custom policy groups!
			for name, all := range allMap {
				if len(all) > 0 {
					selected[name] = all[0]
				}
			}
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodGet && r.URL.Path == "/connections":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"uploadTotal":   100,
				"downloadTotal": 200,
				"connections": []any{
					map[string]any{"id": "conn-ai", "chains": []string{"JP-01", SelectorName, "AI"}, "metadata": map[string]any{"host": "api.openai.com", "network": "tcp", "destinationPort": "443"}},
					map[string]any{"id": "conn-tg", "chains": []string{"JP-01", SelectorName, "Telegram"}, "metadata": map[string]any{"host": "t.me", "network": "tcp", "destinationPort": "443"}},
				},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/connections":
			closedAllConns.Add(1)
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/connections/"):
			mu.Lock()
			closedConnIDs = append(closedConnIDs, strings.TrimPrefix(r.URL.Path, "/connections/"))
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPost && r.URL.Path == "/cache/dns/flush":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(ctrl.Close)

	dataDir := t.TempDir()
	svc, err := NewService(Options{DataDir: dataDir, ResourcesDir: t.TempDir(), Platform: testPlatform()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	subURL := "https://sub.example.invalid/v220"
	subYAML := `
proxies:
  - { name: "JP-01", type: direct }
  - { name: "US-01", type: direct }
  - { name: "新加坡 01 🎞", type: direct }
`
	st := defaultSettings()
	st.LocalSubscriptionURL = subURL
	st.SubscriptionURL = subURL
	st.RuleProfile = "ruleset"
	st.Strategy = "manual"
	st.SelectedNode = "JP-01"
	if err := svc.settings.save(st); err != nil {
		t.Fatal(err)
	}
	attachMockRunningCore(t, svc, ctrl, subURL)
	if err := os.WriteFile(filepath.Join(svc.mihomo.workDir(), subscriptionCacheName(subURL)), []byte(subYAML), 0600); err != nil {
		t.Fatal(err)
	}

	groupByName := func(snap AppSnapshot, name string) PolicyGroupView {
		for _, g := range snap.PolicyGroups {
			if g.Name == name {
				return g
			}
		}
		t.Fatalf("missing policy group %q", name)
		return PolicyGroupView{}
	}

	// Prime catalog (full read), then verify fast ?state=1 read too.
	snapInit := callSnapshot(t, svc, "getSnapshot", "[]")
	if len(snapInit.PolicyGroups) != 5 || groupByName(snapInit, "AI").ResolvedNode != "JP-01" {
		t.Fatalf("initial snapshot policy groups mismatch: %+v", snapInit.PolicyGroups)
	}

	// Switch AI -> US-01: should only close conn-ai, NOT conn-tg!
	afterAI := callSnapshot(t, svc, "selectGroupNode", `["AI","US-01"]`)
	if g := groupByName(afterAI, "AI"); g.Current != "US-01" || !g.IsCustom || g.ResolvedNode != "US-01" {
		t.Fatalf("AI switch mismatch: %+v", g)
	}
	mu.Lock()
	if !slices.Equal(closedConnIDs, []string{"conn-ai"}) || closedAllConns.Load() != 0 {
		t.Fatalf("expected only conn-ai closed, got ids=%v all=%d", closedConnIDs, closedAllConns.Load())
	}
	closedConnIDs = nil
	mu.Unlock()

	// Switch 国际媒体 -> DIRECT.
	afterMedia := callSnapshot(t, svc, "selectGroupNode", `["国际媒体","DIRECT"]`)
	if g := groupByName(afterMedia, "国际媒体"); g.Current != "DIRECT" || !g.IsCustom || g.ResolvedNode != "DIRECT" {
		t.Fatalf("国际媒体 switch mismatch: %+v", g)
	}

	// Fast ?state=1 getSnapshot accurately preserves custom groups & resolvedNode.
	snapFast := callSnapshot(t, svc, "getSnapshot", "[]")
	if g := groupByName(snapFast, "AI"); g.Current != "US-01" || !g.IsCustom || g.ResolvedNode != "US-01" {
		t.Fatalf("?state=1 snapshot lost AI state: %+v", g)
	}
	if g := groupByName(snapFast, "国际媒体"); g.Current != "DIRECT" || !g.IsCustom || g.ResolvedNode != "DIRECT" {
		t.Fatalf("?state=1 snapshot lost 国际媒体 state: %+v", g)
	}

	// Switching main node -> 新加坡 01 🎞 must NOT touch AI or 国际媒体!
	afterMain := callSnapshot(t, svc, "selectNode", `["新加坡 01 🎞"]`)
	if afterMain.CurrentNode != "新加坡 01 🎞" {
		t.Fatalf("main node not switched: %q", afterMain.CurrentNode)
	}
	if g := groupByName(afterMain, "AI"); g.Current != "US-01" || g.ResolvedNode != "US-01" {
		t.Fatalf("selectNode overwrote custom AI: %+v", g)
	}
	if g := groupByName(afterMain, "国际媒体"); g.Current != "DIRECT" || g.ResolvedNode != "DIRECT" {
		t.Fatalf("selectNode overwrote custom 国际媒体: %+v", g)
	}
	if g := groupByName(afterMain, "Telegram"); g.Current != SelectorName || g.IsCustom || g.ResolvedNode != "新加坡 01 🎞" {
		t.Fatalf("Telegram did not follow new main node: %+v", g)
	}

	// Live matchRule resolves AI -> US-01 and Telegram -> 新加坡 01 🎞.
	rawMatch, err := svc.Dispatch(t.Context(), "matchRule", []byte(`["api.openai.com"]`))
	if err != nil {
		t.Fatal(err)
	}
	var mRes RuleMatchResult
	if err := json.Unmarshal(rawMatch, &mRes); err != nil {
		t.Fatal(err)
	}
	if mRes.Target != "AI" || mRes.ExitNode != "US-01" {
		t.Fatalf("live matchRule wrong exitNode for AI: %+v", mRes)
	}

	// addUserRule hot reloads via PUT /configs?force=true, closes ZERO connections,
	// places user rule at top of rendered payload, AND restores AI=US-01 & 国际媒体=DIRECT!
	mu.Lock()
	closedConnIDs = nil
	reloadPayloads = nil
	mu.Unlock()
	closedAllConns.Store(0)

	afterAdd := callSnapshot(t, svc, "addUserRule", `[{"type":"DOMAIN-SUFFIX","value":"custom-hot.example","action":"DIRECT"}]`)
	mu.Lock()
	gotClosed := slices.Clone(closedConnIDs)
	gotPayloads := slices.Clone(reloadPayloads)
	mu.Unlock()
	if len(gotClosed) != 0 || closedAllConns.Load() != 0 {
		t.Fatalf("addUserRule must not close active connections, got ids=%v all=%d", gotClosed, closedAllConns.Load())
	}
	if len(gotPayloads) != 1 {
		t.Fatalf("expected 1 hot reload payload, got %d", len(gotPayloads))
	}
	var reloaded map[string]any
	if err := yaml.Unmarshal([]byte(gotPayloads[0]), &reloaded); err != nil {
		t.Fatal(err)
	}
	reloadedRules := stringSliceField(reloaded["rules"])
	if len(reloadedRules) == 0 || reloadedRules[0] != "DOMAIN-SUFFIX,custom-hot.example,DIRECT" {
		t.Fatalf("hot-reloaded rules[0] mismatch: %v", reloadedRules[:min(3, len(reloadedRules))])
	}
	if g := groupByName(afterAdd, "AI"); g.Current != "US-01" || !g.IsCustom || g.ResolvedNode != "US-01" {
		t.Fatalf("hot reload failed to restore AI=US-01: %+v", g)
	}
	if g := groupByName(afterAdd, "国际媒体"); g.Current != "DIRECT" || !g.IsCustom || g.ResolvedNode != "DIRECT" {
		t.Fatalf("hot reload failed to restore 国际媒体=DIRECT: %+v", g)
	}

	// removeUserRule hot reloads without closing connections and drops the rule.
	ruleID := afterAdd.UserRules[0].ID
	afterRemove := callSnapshot(t, svc, "removeUserRule", fmt.Sprintf(`[%q]`, ruleID))
	mu.Lock()
	gotClosed2 := slices.Clone(closedConnIDs)
	mu.Unlock()
	if len(gotClosed2) != 0 || closedAllConns.Load() != 0 {
		t.Fatalf("removeUserRule closed active connections: ids=%v all=%d", gotClosed2, closedAllConns.Load())
	}
	if len(afterRemove.UserRules) != 0 {
		t.Fatalf("user rule remained after remove: %+v", afterRemove.UserRules)
	}

	// Reset AI via empty string restores default follow-main behavior.
	afterReset := callSnapshot(t, svc, "selectGroupNode", `["AI",""]`)
	if g := groupByName(afterReset, "AI"); g.Current != SelectorName || g.IsCustom || g.ResolvedNode != "新加坡 01 🎞" {
		t.Fatalf("AI reset failed: %+v", g)
	}

	// Verify policyGroupNoticeExcludeFilter never excludes built-in selector/strategy names.
	pgExclude := regexp.MustCompile(policyGroupNoticeExcludeFilter)
	for _, safe := range []string{SelectorName, "自动选择", "故障转移", "负载均衡", "DIRECT", "香港 TG 专线 01", "新加坡 01 🎞"} {
		if pgExclude.MatchString(safe) {
			t.Fatalf("policyGroupNoticeExcludeFilter matched safe entry %q", safe)
		}
	}
}
