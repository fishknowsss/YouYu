package biz

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func checkRule(t *testing.T, s *Service, target string) RuleMatchResult {
	t.Helper()
	r, err := s.testRuleMatch(t.Context(), RuleMatchInput{Target: target})
	if err != nil || !r.Matched {
		t.Fatal(target, r, err)
	}
	return r
}

func TestOfflineSubscriptionPolicyAndRuleSources(t *testing.T) {
	s := cloudTestService(t, t.TempDir(), "")
	const source = `proxies:
  - {name: HK, type: direct}
  - {name: JP, type: direct}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [HK,JP]}
  - {name: Dev, type: select, proxies: [JP]}
rule-providers:
  members:
    type: inline
    behavior: domain
    payload: ["+.unit.org", "*.provider.unit"]
  ranges:
    type: http
    behavior: ipcidr
    format: mrs
    url: https://example.org/rules
rules:
  - DOMAIN-WILDCARD,*.glob.unit,REJECT
  - DOMAIN-WILDCARD,+.literal.unit,REJECT
  - DOMAIN-SUFFIX,policy.unit,Dev
  - RULE-SET,members,REJECT
  - RULE-SET,ranges,REJECT,no-resolve
  - MATCH,DIRECT`
	if _, err := s.saveSubscriptionProfile(t.Context(), SubscriptionProfileInput{Name: "fixture", Kind: "yaml", YamlContent: source, Activate: true}); err != nil {
		t.Fatal(err)
	}
	category := "subscription"
	st, err := s.settings.Update(AppSettingsInput{RuleProfile: &category})
	if err != nil {
		t.Fatal(err)
	}
	cfg, _, err := s.ruleConfiguration(st, false)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.mihomo.workDir(), cfg.Providers["ranges"].Path)
	if err := writeFileAtomic(path, ipMRS); err != nil {
		t.Fatal(err)
	}
	for host, want := range map[string]string{"a.b.glob.unit": "REJECT", "a.literal.unit": "DIRECT", "a.provider.unit": "REJECT", "a.b.provider.unit": "DIRECT"} {
		if got := checkRule(t, s, host); got.Policy != want {
			t.Errorf("%s: got %s, want %s", host, got.Policy, want)
		}
	}
	if got := checkRule(t, s, "https://a.policy.unit/"); got.Source != "subscription" || got.Policy != "Dev" || !got.Inferred || !slices.Equal(got.Chain, []string{"Dev", "JP"}) {
		t.Fatal(got)
	}
	for _, target := range []string{"sub.unit.org", "198.51.100.88", "[2001:db8::88]:443"} {
		got := checkRule(t, s, target)
		if got.Policy != "REJECT" || got.Inferred || got.RuleType != "RULE-SET" {
			t.Fatal(target, got)
		}
	}
	if got := checkRule(t, s, "198.51.101.88"); got.Policy != "DIRECT" || got.Inferred {
		t.Fatal(got)
	}
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := checkRule(t, s, "198.51.100.88"); got.Policy != "DIRECT" || !got.Inferred || got.Note == "" {
		t.Fatal("missing provider appeared conclusive", got)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = s.testRuleMatch(ctx, RuleMatchInput{Target: "unit.org"}); err != context.Canceled {
		t.Fatal(err)
	}
}

func TestOfflineSmartMRSAdToggleAndAIFallback(t *testing.T) {
	s := cloudTestService(t, t.TempDir(), "")
	sub := SubscriptionProfileInput{Name: "smart", Kind: "yaml", YamlContent: "proxies: [{name: 香港节点, type: direct}, {name: 日本节点, type: direct}]", Activate: true}
	if _, err := s.saveSubscriptionProfile(t.Context(), sub); err != nil {
		t.Fatal(err)
	}
	st, err := s.settings.Update(AppSettingsInput{Strategy: new("manual"), SelectedNode: NullableString{Set: true, Valid: true, Value: "香港节点"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Advertising", "OpenAI"} {
		if err = writeFileAtomic(filepath.Join(s.mihomo.workDir(), "rulesets", name+".mrs"), domainMRS); err != nil {
			t.Fatal(err)
		}
	}
	if got := checkRule(t, s, "api.example.org"); got.Policy != "REJECT" || got.Inferred || got.RulePayload != "Advertising" {
		t.Fatal(got)
	}
	if _, err = s.settings.Update(AppSettingsInput{AdBlockEnabled: new(false)}); err != nil {
		t.Fatal(err)
	}
	if got := checkRule(t, s, "api.example.org"); got.Policy != aiGroupName || !got.Inferred || !slices.Contains(got.Chain, aiFallbackGroupName) {
		t.Fatal(got)
	}
	sub.ID = st.ActiveSubscriptionID
	sub.YamlContent = "proxies: [{name: 香港节点, type: direct}]"
	if _, err = s.saveSubscriptionProfile(t.Context(), sub); err != nil {
		t.Fatal(err)
	}
	if got := checkRule(t, s, "api.example.org"); slices.Contains(got.Chain, aiFallbackGroupName) || got.ResolvedNode != "香港节点" {
		t.Fatal("invented fallback", got)
	}
}

func TestProcessOnlyRuleMatch(t *testing.T) {
	s := cloudTestService(t, t.TempDir(), "")
	callSnapshot(t, s, "addUserRule", `[{"type":"PROCESS-NAME","value":"Steam.exe","action":"DIRECT"}]`)
	callSnapshot(t, s, "addUserRule", `[{"type":"DOMAIN-KEYWORD","value":"steam","action":"REJECT"}]`)
	args, err := ParseWindowRequest("testRuleMatch", []byte(`[{"target":"","process":"Steam.exe"}]`))
	if err != nil {
		t.Fatal(err)
	}
	result, err := s.Execute(t.Context(), "testRuleMatch", args)
	if err != nil {
		t.Fatal(err)
	}
	got := result.(RuleMatchResult)
	if got.Target != "Steam.exe" || got.RuleType != "PROCESS-NAME" || got.Policy != "DIRECT" || !got.Inferred {
		t.Fatal(got)
	}
	if got := checkRule(t, s, "store.steam.example"); got.Policy != "REJECT" || got.Inferred {
		t.Fatal(got)
	}
}
