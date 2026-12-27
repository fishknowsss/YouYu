package biz

import (
	"strings"
	"testing"
)

func TestWindowRequestBoundary(t *testing.T) {
	for _, tc := range []struct {
		method, valid string
		invalid       []string
	}{
		{"start", `[{"requestId":"op-12345678"}]`, []string{`[{"requestId":"short"}]`, `[{"requestId":"op-12345678","x":true}]`, `[{}]`, `["12345678"]`}},
		{"updateSubscription", `[{"requestId":"op-12345678"},"start"]`, []string{`["start"]`, `[null,"resume"]`, `[{},"start"]`, `[null,"start",true]`}},
		{"cancelOperation", `["abcdefgh"]`, []string{`["../op-12345"]`, `["` + strings.Repeat("a", 81) + `"]`}},
		{"setMode", `["rule"]`, []string{`["manual"]`, `["direct",null]`}},
		{"testNode", `["东京 1"]`, []string{`[" "]`, `["\u0000a"]`, `[{"name":"text"}]`}},
		{"toggleFavoriteNode", `["东京 1"]`, []string{`[" "]`, `["\u0000a"]`, `[]`}},
		{"getThroughput", `[]`, []string{`[null]`, `[true]`}},
		{"getConnections", `["preview"]`, []string{`["preview","preview"]`}},
		{"getConnections", `[]`, []string{`[null]`, `["x"]`}},
		{"closeConnection", `["conn-1234:abcd"]`, []string{`[""]`, `["../all"]`, `["a b"]`, `["a/b"]`, `[123]`}},
		{"setOpenAtLogin", `[true]`, []string{`["true"]`, `[1]`, `[null]`, `[]`}},
		{"saveSubscriptionProfile", `[{"name":"备用机场","kind":"url","url":"https://example.com/sub","allowLocal":false,"activate":true},{"requestId":"op-12345678"}]`, []string{
			`[{"name":"x"}]`,
			`[{"name":"x","kind":"ftp"}]`,
			`[{"name":"x","kind":"manual","nodeLinks":"vless://a\u0000b"}]`,
			`[{"name":"x","kind":"url","id":"../bad"}]`,
			`[{"name":"x","kind":"url","allowLocal":"yes"}]`,
			`[{"name":"x","kind":"url","unknown":1}]`,
		}},
		{"selectSubscriptionProfile", `["sub-abc123",{"requestId":"op-12345678"}]`, []string{`[""]`, `["../bad"]`, `["sub 1"]`}},
		{"deleteSubscriptionProfile", `["sub-abc123"]`, []string{`[""]`, `["../bad"]`, `["sub-abc123",null]`}},
		{"addUserRule", `[{"type":"IP-CIDR","value":"1.1.1.1/32","action":"DIRECT"}]`, []string{
			`[{"type":"GEOIP","value":"CN","action":"DIRECT"}]`,
			`[{"type":"IP-CIDR","value":"999.0.0.1/24","action":"DIRECT"}]`,
			`[{"type":"DOMAIN","value":"evil.com,DIRECT","action":"PROXY"}]`,
			`[{"type":"DOMAIN","value":"1.2.3.4","action":"DIRECT"}]`,
			`[{"type":"PROCESS-NAME","value":"/usr/bin/curl","action":"DIRECT"}]`,
			`[{"type":"PROCESS-PATH","value":"curl","action":"DIRECT"}]`,
			`[{"type":"PROCESS-NAME","value":"curl,DIRECT","action":"DIRECT"}]`,
			`[{"type":"DOMAIN","value":"example.com","action":"ALLOW"}]`,
			`[{"type":"DOMAIN","value":"example.com","action":"DIRECT","extra":1}]`,
			`[{"type":"DOMAIN","value":"example.com"}]`,
		}},
		{"removeUserRule", `["rule-abc123"]`, []string{`[""]`, `["../bad"]`, `["rule 1"]`, `["rule-abc123",null]`}},
		{"getKernelLogs", `[0]`, []string{`[-1]`, `["0"]`, `[0,1]`}},
		{"setKernelLogLevel", `["info"]`, []string{`["trace"]`, `["warning","info"]`, `[123]`}},
		{"testRuleMatch", `[{"target":"chatgpt.com","process":"Chrome"}]`, []string{`[{}]`, `[{"target":""}]`, `[{"target":"a.com","extra":1}]`}},
		{"testNodeBandwidth", `["东京 1",4]`, []string{`["x",10]`, `["x",3.5]`, `["x","4"]`}},
		{"saveSettings", `[{"systemProxyEnabled":false,"adBlockEnabled":false,"dnsEnhanced":false,"dnsSystemFallback":true,"snifferEnabled":false,"ipv6Enabled":true,"tunEnabled":false,"allowLan":true,"customMixedPort":7890,"closeConnectionsOnNodeSwitch":false,"updateProxyOnly":true,"autoConnectOnLaunch":true,"desktopPetEnabled":false,"closeBehavior":"quit","menuBarDisplay":"speed","themePreference":"dark","subscriptionRefreshIntervalHours":12,"delayTestTarget":"cloudflare","delayTestTimeoutMs":3000},"advanced-save",null]`, []string{
			`[{"remoteSubscriptionUrl":"x"},"advanced-save"]`,
			`[{"controllerSecret":"na"},"advanced-save"]`,
			`[{"TUNENABLED":true},"advanced-save"]`,
			`[{"dnsEnhanced":"true"},"advanced-save"]`,
			`[{"dnsSystemFallback":"false"},"advanced-save"]`,
			`[{"snifferEnabled":"true"},"advanced-save"]`,
			`[{"ipv6Enabled":"true"},"advanced-save"]`,
			`[{"strictRouteEnabled":true},"advanced-save"]`,
			`[{"systemProxyEnabled":"true"},"advanced-save"]`,
			`[{"adBlockEnabled":"false"},"advanced-save"]`,
			`[{"allowLan":"true"},"easy-start"]`,
			`[{"updateProxyOnly":null},"advanced-save"]`,
			`[{"updateProxyOnly":"true"},"advanced-save"]`,
			`[{"desktopPetEnabled":"false"},"advanced-save"]`,
			`[{"desktopPetEnabled":1},"advanced-save"]`,
			`[{"delayTestTarget":"bing"},"advanced-save"]`,
			`[{"delayTestTarget":123},"advanced-save"]`,
			`[{"delayTestTimeoutMs":1000},"advanced-save"]`,
			`[{"delayTestTimeoutMs":4000},"advanced-save"]`,
			`[{"delayTestTimeoutMs":"2000"},"advanced-save"]`,
			`[{"customMixedPort":80},"advanced-save"]`,
			`[{"customMixedPort":70000},"advanced-save"]`,
			`[{"customMixedPort":null},"advanced-save"]`,
			`[{"closeBehavior":"minimize"},"advanced-save"]`,
			`[{"menuBarDisplay":"text"},"advanced-save"]`,
			`[{"themePreference":"auto"},"advanced-save"]`,
			`[{"tunEnabled":true,"tunEnabled":false},"advanced-save"]`,
			`[{"petWindow":{"x":-34,"y":56}},"advanced-save"]`,
			`[{"petWindow":null},"advanced-save"]`,
			`[{},"bad-intent"]`,
		}},
		{"resetSettings", `[{"requestId":"op-12345678"}]`, []string{`["all"]`, `[{"requestId":"short"}]`, `[null,null]`}},
		{"testAllConnectivity", `[{"requestId":"op-12345678"}]`, []string{`[{"requestId":"x"}]`, `["https://example.invalid"]`}},
		{"testConnectivity", `["pixverse"]`, []string{`["http://localhost"]`, `["invalid"]`}},
		{"getSnapshot", `[]`, []string{`[null]`, `null`, `{}`, `[` + strings.Repeat(" ", maxWindowRequestBytes) + `]`}},
	} {
		if _, err := ParseWindowRequest(tc.method, []byte(tc.valid)); err != nil {
			t.Errorf("%s rejected %s: %v", tc.method, tc.valid, err)
		}
		for i, input := range tc.invalid {
			if _, err := ParseWindowRequest(tc.method, []byte(input)); err == nil {
				t.Errorf("%s accepted case %d (%s)", tc.method, i, input)
			}
		}
	}
	// Multiline nodeLinks payload up to ~100KB must be accepted.
	bigLinks := strings.Repeat("vless://11111111-1111-1111-1111-111111111111@example.com:443#JP\\n", 1200)
	if _, err := ParseWindowRequest("saveSubscriptionProfile", []byte(`[{"name":"批量节点","kind":"manual","nodeLinks":"`+bigLinks+`"}]`)); err != nil {
		t.Fatalf("large multiline manual links rejected: %v", err)
	}
	for _, m := range []string{"prepareSleep", "prepareUpdate", "cancelUpdate", "resumeNetwork", "publishNotice", "matchRule", "selectGroupNode", "setCloudEnabled", "saveCloudConfig", "registerTrafficIdentity", "acknowledgeUserNotice", "wakeRemoteConfig", "syncRemoteConfig", "notAnAPI"} {
		if _, err := ParseWindowRequest(m, []byte("[]")); err == nil {
			t.Errorf("renderer reached %s", m)
		}
	}
}
