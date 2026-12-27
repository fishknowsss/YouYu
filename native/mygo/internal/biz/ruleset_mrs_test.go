package biz

import (
	"encoding/base64"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Converted by the bundled core from +.example.org, *.member.org and
// only.example.net, and from 198.51.100.0/24 and 2001:db8::/32.
var domainMRS, _ = base64.StdEncoding.DecodeString("KLUv/QQAhQIAtANNUlMBAAMBAAAAIogAAqpVVAAGrQAlZ3RyZW9uLi5lcmVsZWxwYnBtbW1hZWF4bXhlLmUuKi4reWxubwgAYAa4gWsIhIEANcliIYLMaQGztAIi")
var ipMRS, _ = base64.StdEncoding.DecodeString("KLUv/QQAdQEAZAFNUlMBAQACAAAAAP//xjNk/yABDbj/CQA4ExCA5wBg6EwShiIMzYkqmDE4OBZg/l4=")

func fixtureMRS(path string) []byte {
	if strings.HasSuffix(path, "-IP.mrs") || strings.HasPrefix(path, "/geoip/") {
		return ipMRS
	}
	return domainMRS
}

func TestMRSTypeContentsAndLookup(t *testing.T) {
	for target, want := range map[string]bool{"example.org": true, "child.example.org": true, "deep.child.example.org": true, "x.member.org": true, "deep.x.member.org": false, "member.org": false, "only.example.net": true, "sub.only.example.net": false, "198.51.100.5": true, "198.51.101.5": false, "2001:db8::123": true, "2001:db9::1": false} {
		host, addr, isIP := normalizeRuleTestTarget(target)
		data, behavior := domainMRS, "domain"
		if isIP {
			data, behavior = ipMRS, "ipcidr"
		}
		valid, matched := readMRS(data, behavior, host, addr)
		if !valid || matched != want {
			t.Errorf("%s valid %t matched %t", target, valid, matched)
		}
	}
	for _, data := range [][]byte{ipMRS, domainMRS[:len(domainMRS)-1], append([]byte{0x28, 0xb5, 0x2f, 0xfd}, []byte("not a rule set")...)} {
		if valid, _ := readMRS(data, "domain", "", netip.Addr{}); valid {
			t.Fatal("accepted corrupt or wrong behavior rule set")
		}
	}
}

func TestLiveRepairReadsMRSWithCore(t *testing.T) {
	s, _ := realCore(t, "")
	m := s.mihomo
	for _, def := range ruleSetDefs {
		if err := writeFileAtomic(filepath.Join(m.workDir(), "rulesets", def.Name+".mrs"), fixtureMRS(def.Name+".mrs")); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.repairRulesets(t.Context(), true, ""); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(m.workDir(), "rulesets", "Google.mrs")
	if err := os.WriteFile(path, ipMRS, 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.repairRulesets(t.Context(), true, ""); err == nil || !strings.Contains(err.Error(), "Google") {
		t.Fatal("reported successful repair with incompatible Google rules", err)
	}
}
