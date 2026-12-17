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
		{"testNodeBandwidth", `["东京 1",4]`, []string{`["x",10]`, `["x",3.5]`, `["x","4"]`}},
		{"saveSettings", `[{"tunEnabled":false,"petWindow":{"x":-34,"y":56},"subscriptionRefreshIntervalHours":12},"advanced-save",null]`, []string{`[{"remoteSubscriptionUrl":"x"},"advanced-save"]`, `[{"controllerSecret":"na"},"advanced-save"]`, `[{"TUNENABLED":true},"advanced-save"]`, `[{"allowLan":true},"easy-start"]`, `[{"tunEnabled":true,"tunEnabled":false},"advanced-save"]`, `[{"petWindow":{"x":null,"y":6}},"advanced-save"]`, `[{},"bad-intent"]`}},
		{"saveCloudConfig", `[{"subscriptionUrl":"","ruleProfile":"subscription"}]`, []string{`[{"tunEnabled":true}]`, `[{}]`}},
		{"testAllConnectivity", `[{"requestId":"op-12345678"}]`, []string{`[{"requestId":"x"}]`, `["https://example.invalid"]`}},
		{"testConnectivity", `["pixverse"]`, []string{`["http://localhost"]`, `["invalid"]`}},
		{"registerTrafficIdentity", `[{"name":"测试","passphrase":"demo","deviceName":"笔记本"}]`, []string{`[{"name":"X"}]`, `[{"name":"demo","passphrase":"x","deviceKey":"fake"}]`}},
		{"setCloudEnabled", `[false]`, []string{`["false"]`, `[0]`, `[null]`}},
		{"acknowledgeUserNotice", `[2]`, []string{`[-1]`, `[0]`, `[9007199254740992]`}},
		{"getSnapshot", `[]`, []string{`[null]`, `null`, `{}`, `[` + strings.Repeat(" ", 64<<10) + `]`}},
	} {
		if _, err := ParseWindowRequest(tc.method, []byte(tc.valid)); err != nil {
			t.Errorf("%s rejected %s", tc.method, tc.valid)
		}
		for i, input := range tc.invalid {
			if _, err := ParseWindowRequest(tc.method, []byte(input)); err == nil {
				t.Errorf("%s accepted case %d", tc.method, i)
			}
		}
	}
	for _, m := range []string{"prepareSleep", "prepareUpdate", "cancelUpdate", "resumeNetwork", "publishNotice", "notAnAPI"} {
		if _, err := ParseWindowRequest(m, []byte("[]")); err == nil {
			t.Errorf("renderer reached %s", m)
		}
	}
}
