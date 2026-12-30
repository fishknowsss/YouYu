package biz

import (
	"slices"
	"testing"
)

func TestRegionCatalogGroupsAndStrategies(t *testing.T) {
	groups := RegionGroups()
	wantKeys := []string{"hk", "tw", "jp", "sg", "us", "kr", "eu", "other"}
	gotKeys := make([]string, len(groups))
	for i, g := range groups {
		gotKeys[i] = g.Key
	}
	if !slices.Equal(gotKeys, wantKeys) {
		t.Fatalf("RegionGroups keys = %v, want %v", gotKeys, wantKeys)
	}
	// Mutating returned slice must not affect catalog state.
	groups[0].Key = "mutated"
	if RegionGroups()[0].Key != "hk" {
		t.Fatal("RegionGroups did not return a defensive copy")
	}

	for _, name := range []string{"自动节点", "自动选择", "故障转移", "负载均衡", "DIRECT", "REJECT"} {
		if !IsStrategyGroupName(name) {
			t.Errorf("IsStrategyGroupName(%q) = false, want true", name)
		}
		if got := MatchNodeRegion(name); got.Code != "" || got.MenuCode != "" || got.Group != "other" {
			t.Errorf("MatchNodeRegion(%q) = %+v, want empty other", name, got)
		}
	}
	if IsStrategyGroupName("香港 01") {
		t.Fatal("IsStrategyGroupName matched regular node")
	}
}

func TestMatchNodeRegionDeterministicPasses(t *testing.T) {
	cases := []struct {
		name     string
		node     string
		wantCode string
		wantMenu string
		wantGrp  string
	}{
		// Empty and non-region groups.
		{name: "empty", node: "   ", wantCode: "", wantMenu: "", wantGrp: "other"},
		{name: "non-region", node: "全球直连", wantCode: "", wantMenu: "", wantGrp: "other"},
		{name: "non-region ascii", node: "Telegram", wantCode: "", wantMenu: "", wantGrp: "other"},
		{name: "disconnected", node: "未连接", wantCode: "", wantMenu: "", wantGrp: "other"},

		// Pass 0: Regional flag emojis and tag flags.
		{name: "flag HK", node: "🇭🇰 Relay 01", wantCode: "HK", wantMenu: "HK", wantGrp: "hk"},
		{name: "flag GB", node: "🇬🇧 Node 01", wantCode: "GB", wantMenu: "UK", wantGrp: "eu"},
		{name: "flag UK normalized to GB", node: "🇺🇰 Node 01", wantCode: "GB", wantMenu: "UK", wantGrp: "eu"},
		{name: "flag EU", node: "🇪🇺 Node 01", wantCode: "EU", wantMenu: "EU", wantGrp: "eu"},
		{name: "tag flag England", node: "\U0001F3F4\U000E0067\U000E0062\U000E0065\U000E006E\U000E0067\U000E007F Node", wantCode: "GB", wantMenu: "UK", wantGrp: "eu"},

		// Pass 1: Catalog order (HK/TW/MO before CN; ID before IN).
		{name: "HK before CN", node: "中国香港 01", wantCode: "HK", wantMenu: "HK", wantGrp: "hk"},
		{name: "TW before CN", node: "中国台湾 01", wantCode: "TW", wantMenu: "TW", wantGrp: "tw"},
		{name: "MO before CN", node: "中国澳门 01", wantCode: "MO", wantMenu: "MO", wantGrp: "other"},
		{name: "ID before IN", node: "印度尼西亚 01", wantCode: "ID", wantMenu: "ID", wantGrp: "other"},
		{name: "IN exact", node: "印度 孟买 01", wantCode: "IN", wantMenu: "IN", wantGrp: "other"},
		{name: "CN direct", node: "中国大陆 上海", wantCode: "CN", wantMenu: "CN", wantGrp: "other"},
		{name: "relay to JP", node: "香港中转日本 01", wantCode: "JP", wantMenu: "JP", wantGrp: "jp"},
		{name: "relay with line", node: "香港中转日本 01 IPLC", wantCode: "JP", wantMenu: "JP", wantGrp: "jp"},
		{name: "relay with bracketed line", node: "香港中转日本 01 [IEPL]", wantCode: "JP", wantMenu: "JP", wantGrp: "jp"},
		{name: "relay with rate", node: "香港中转日本倍率1", wantCode: "JP", wantMenu: "JP", wantGrp: "jp"},
		{name: "combined metadata", node: "香港中转日本 01 [IPLC] 倍率1.5", wantCode: "JP", wantMenu: "JP", wantGrp: "jp"},
		{name: "multiple relays", node: "香港中转日本 01 [IEPL]中转新加坡", wantCode: "HK", wantMenu: "HK", wantGrp: "hk"},
		{name: "unknown metadata", node: "香港中转日本 01 [美国]", wantCode: "HK", wantMenu: "HK", wantGrp: "hk"},
		{name: "relay to HK", node: "日本中转香港 01", wantCode: "HK", wantMenu: "HK", wantGrp: "hk"},
		{name: "relay to SG", node: "東京 中轉 新加坡 02", wantCode: "SG", wantMenu: "SG", wantGrp: "sg"},
		{name: "wide spaces", node: "香港　中转　UK 01", wantCode: "GB", wantMenu: "UK", wantGrp: "eu"},
		{name: "relay codes", node: "HK中转JP 03", wantCode: "JP", wantMenu: "JP", wantGrp: "jp"},
		{name: "carrier is not an exit", node: "日本中转CN2", wantCode: "JP", wantMenu: "JP", wantGrp: "jp"},
		{name: "flag before relay", node: "🇹🇼 香港中转日本 01", wantCode: "TW", wantMenu: "TW", wantGrp: "tw"},
		{name: "relay without exit", node: "香港 电信联通中转 01", wantCode: "HK", wantMenu: "HK", wantGrp: "hk"},
		{name: "ambiguous relay", node: "香港中转日本/新加坡", wantCode: "HK", wantMenu: "HK", wantGrp: "hk"},

		// Pass 1: Dedicated lines, names with optional spaces, nameTokens, 3-letter strictUpperCodes.
		{name: "dedicated HK", node: "深港 IEPL 01", wantCode: "HK", wantMenu: "HK", wantGrp: "hk"},
		{name: "dedicated JP", node: "沪日 专线 02", wantCode: "JP", wantMenu: "JP", wantGrp: "jp"},
		{name: "dedicated SG", node: "狮城 BGP 01", wantCode: "SG", wantMenu: "SG", wantGrp: "sg"},
		{name: "dedicated US west", node: "美西 GIA 01", wantCode: "US", wantMenu: "US", wantGrp: "us"},
		{name: "dedicated KR", node: "沪韩 IEPL 01", wantCode: "KR", wantMenu: "KR", wantGrp: "kr"},
		{name: "space-collapsed name", node: "HongKong-01", wantCode: "HK", wantMenu: "HK", wantGrp: "hk"},
		{name: "France name wins over de", node: "Tour de France", wantCode: "FR", wantMenu: "FR", wantGrp: "eu"},
		{name: "nameToken airport", node: "node-nrt-01", wantCode: "JP", wantMenu: "JP", wantGrp: "jp"},
		{name: "3-letter strict upper MAD", node: "MAD-01", wantCode: "ES", wantMenu: "ES", wantGrp: "eu"},
		{name: "3-letter strict upper lowercase rejected", node: "mad-01", wantCode: "", wantMenu: "", wantGrp: "other"},
		{name: "3-letter strict upper PER", node: "PER 01", wantCode: "AU", wantMenu: "AU", wantGrp: "other"},
		{name: "3-letter strict upper lowercase per rejected", node: "per 01", wantCode: "", wantMenu: "", wantGrp: "other"},

		// Pass 1 takes precedence over Pass 2.
		{name: "Pass 1 name beats Pass 2 code", node: "HK-Tokyo 01", wantCode: "JP", wantMenu: "JP", wantGrp: "jp"},
		{name: "Pass 1 CJK beats Pass 2 CN", node: "美西 CN2 01", wantCode: "US", wantMenu: "US", wantGrp: "us"},

		// Pass 2: codes, numberedCodes, 2-letter strictUpperCodes.
		{name: "code with CJK prefix", node: "专线HK02", wantCode: "HK", wantMenu: "HK", wantGrp: "hk"},
		{name: "code uk maps to GB/UK", node: "uk-01", wantCode: "GB", wantMenu: "UK", wantGrp: "eu"},
		{name: "numbered US uppercase", node: "US 01", wantCode: "US", wantMenu: "US", wantGrp: "us"},
		{name: "numbered us digits", node: "us02", wantCode: "US", wantMenu: "US", wantGrp: "us"},
		{name: "numbered us space digits", node: "us 02", wantCode: "US", wantMenu: "US", wantGrp: "us"},
		{name: "numbered us English rejected", node: "Contact us support", wantCode: "", wantMenu: "", wantGrp: "other"},
		{name: "numbered DE uppercase", node: "专线DE", wantCode: "DE", wantMenu: "DE", wantGrp: "eu"},
		{name: "numbered de space digits", node: "de 01", wantCode: "DE", wantMenu: "DE", wantGrp: "eu"},
		{name: "numbered de Spanish rejected", node: "Casa de Papel", wantCode: "", wantMenu: "", wantGrp: "other"},
		{name: "numbered de Portuguese rejected", node: "Rio de Janeiro", wantCode: "", wantMenu: "", wantGrp: "other"},
		{name: "word boundary bonus101 rejected", node: "bonus101", wantCode: "", wantMenu: "", wantGrp: "other"},
		{name: "word boundary code-1 rejected", node: "code-1", wantCode: "", wantMenu: "", wantGrp: "other"},
		{name: "strict upper 2-letter IT", node: "[IT] 01", wantCode: "IT", wantMenu: "IT", wantGrp: "eu"},
		{name: "strict upper 2-letter it rejected", node: "Try it fast", wantCode: "", wantMenu: "", wantGrp: "other"},
		{name: "strict upper 2-letter NO", node: "NO-01", wantCode: "NO", wantMenu: "NO", wantGrp: "eu"},
		{name: "strict upper 2-letter no rejected", node: "no-proxy-01", wantCode: "", wantMenu: "", wantGrp: "other"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := MatchNodeRegion(tc.node)
			if got.Code != tc.wantCode || got.MenuCode != tc.wantMenu || got.Group != tc.wantGrp {
				t.Fatalf("MatchNodeRegion(%q) = {Code:%q MenuCode:%q Group:%q}, want {Code:%q MenuCode:%q Group:%q}",
					tc.node, got.Code, got.MenuCode, got.Group, tc.wantCode, tc.wantMenu, tc.wantGrp)
			}
		})
	}
}

func TestIsNodeInPreferredRegionAndNetworkCode(t *testing.T) {
	if !IsNodeInPreferredRegion("Arbitrary Node", "auto") || !IsNodeInPreferredRegion("Arbitrary Node", "") {
		t.Fatal("auto/empty preferred region must match any node")
	}
	for _, tc := range []struct {
		node   string
		region string
		want   bool
	}{
		{"深港 IEPL 01", "hk", true},
		{"沪日 IEPL 01", "jp", true},
		{"狮城 专线 02", "sg", true},
		{"美西 GIA 01", "us", true},
		{"沪韩 IEPL 01", "kr", true},
		{"深台 01", "tw", true},
		{"深港 IEPL 01", "jp", false},
		{"Casa de Papel", "us", false},
		{"德国 法兰克福", "jp", false},
	} {
		if got := IsNodeInPreferredRegion(tc.node, tc.region); got != tc.want {
			t.Errorf("IsNodeInPreferredRegion(%q, %q) = %v, want %v", tc.node, tc.region, got, tc.want)
		}
	}

	for _, tc := range []struct {
		region string
		colo   string
		want   string
	}{
		{"GB", "", "UK"},
		{"jp", "", "JP"},
		{"AT", "", "AT"},
		{"中国香港", "", "HK"},
		{"英国", "", "UK"},
		{"中国", "", "CN"},
		{"", "NRT", "JP"},
		{"", "LHR", "UK"},
		{"", "HKG", "HK"},
		{"", "MFM", "MO"},
		{"", "SIN", "SG"},
		{"", "FRA", "DE"},
		{"", "LAX", "US"},
		{"", "ZZZ", ""},
	} {
		if got := RegionCodeFromNetwork(tc.region, tc.colo); got != tc.want {
			t.Errorf("RegionCodeFromNetwork(%q, %q) = %q, want %q", tc.region, tc.colo, got, tc.want)
		}
	}
}
