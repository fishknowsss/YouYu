package biz

import (
	_ "embed"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

//go:embed region-catalog.json
var regionCatalogJSON []byte

type RegionGroup struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

type RegionMatch struct {
	Code         string
	MenuCode     string
	Group        string
	Label        string
	PreferredKey string
}

type regionCatalogDef struct {
	Code             string   `json:"code"`
	MenuCode         string   `json:"menuCode"`
	Label            string   `json:"label"`
	Group            string   `json:"group"`
	PreferredKey     string   `json:"preferredKey"`
	HasFlag          *bool    `json:"hasFlag"`
	CJK              []string `json:"cjk"`
	Names            []string `json:"names"`
	Airports         []string `json:"airports"`
	NameTokens       []string `json:"nameTokens"`
	Codes            []string `json:"codes"`
	NumberedCodes    []string `json:"numberedCodes"`
	StrictUpperCodes []string `json:"strictUpperCodes"`
}

type regionCatalogFile struct {
	RelayPattern    string             `json:"relayPattern"`
	Groups          []RegionGroup      `json:"groups"`
	StrategyGroups  []string           `json:"strategyGroups"`
	NonRegionGroups []string           `json:"nonRegionGroups"`
	Regions         []regionCatalogDef `json:"regions"`
}

type compiledRegion struct {
	match   RegionMatch
	pass1Re *regexp.Regexp
	pass2Re *regexp.Regexp
}

var (
	regionGroups      []RegionGroup
	strategyGroupSet  map[string]bool
	nonRegionGroupSet map[string]bool
	compiledRegions   []compiledRegion
	regionByCode      map[string]RegionMatch
	airportMenuCode   map[string]string
	relayRegions      = map[string]RegionMatch{}
	relayName         *regexp.Regexp
)

func init() {
	var raw regionCatalogFile
	if err := json.Unmarshal(regionCatalogJSON, &raw); err != nil {
		panic(err)
	}
	relayName = regexp.MustCompile(raw.RelayPattern)
	regionGroups = raw.Groups
	strategyGroupSet = make(map[string]bool, len(raw.StrategyGroups))
	nonRegionGroupSet = make(map[string]bool, len(raw.NonRegionGroups)+len(raw.StrategyGroups))
	for _, name := range raw.StrategyGroups {
		trimmed := strings.TrimSpace(name)
		if trimmed != "" {
			strategyGroupSet[trimmed] = true
			nonRegionGroupSet[strings.ToLower(trimmed)] = true
		}
	}
	for _, name := range raw.NonRegionGroups {
		if trimmed := strings.ToLower(strings.TrimSpace(name)); trimmed != "" {
			nonRegionGroupSet[trimmed] = true
		}
	}

	compiledRegions = make([]compiledRegion, 0, len(raw.Regions))
	regionByCode = make(map[string]RegionMatch, len(raw.Regions))
	airportMenuCode = make(map[string]string, len(raw.Regions)*3)
	for _, def := range raw.Regions {
		code := strings.ToUpper(strings.TrimSpace(def.Code))
		menuCode := strings.ToUpper(strings.TrimSpace(def.MenuCode))
		if menuCode == "" {
			menuCode = code
		}
		group := strings.TrimSpace(def.Group)
		if group == "" {
			group = "other"
		}
		match := RegionMatch{
			Code:         code,
			MenuCode:     menuCode,
			Group:        group,
			Label:        def.Label,
			PreferredKey: strings.ToLower(strings.TrimSpace(def.PreferredKey)),
		}
		compiledRegions = append(compiledRegions, compiledRegion{
			match:   match,
			pass1Re: compileRegionPass1(def),
			pass2Re: compileRegionPass2(def),
		})
		regionByCode[code] = match
		relayRegions[code], relayRegions[menuCode], relayRegions[def.Label] = match, match, match
		for _, alias := range def.CJK {
			relayRegions[alias] = match
		}
		for _, airport := range def.Airports {
			if a := strings.ToUpper(strings.TrimSpace(airport)); a != "" {
				airportMenuCode[a] = menuCode
			}
		}
	}
}

func compileRegionPass1(def regionCatalogDef) *regexp.Regexp {
	var parts []string
	for _, kw := range def.CJK {
		if kw != "" {
			parts = append(parts, regexp.QuoteMeta(kw))
		}
	}
	if len(def.Names) > 0 {
		nameParts := make([]string, 0, len(def.Names))
		for _, name := range def.Names {
			fields := strings.Fields(name)
			if len(fields) == 0 {
				continue
			}
			for i, f := range fields {
				fields[i] = regexp.QuoteMeta(f)
			}
			nameParts = append(nameParts, strings.Join(fields, `\s*`))
		}
		if len(nameParts) > 0 {
			parts = append(parts, `(?i:`+strings.Join(nameParts, "|")+`)`)
		}
	}
	if len(def.NameTokens) > 0 {
		tokens := make([]string, 0, len(def.NameTokens))
		for _, tok := range def.NameTokens {
			if tok != "" {
				tokens = append(tokens, regexp.QuoteMeta(tok))
			}
		}
		if len(tokens) > 0 {
			parts = append(parts, `(?:^|[^A-Za-z])(?i:`+strings.Join(tokens, "|")+`)(?:[^A-Za-z]|$)`)
		}
	}
	var upper3 []string
	for _, code := range def.StrictUpperCodes {
		if len(code) >= 3 {
			upper3 = append(upper3, regexp.QuoteMeta(strings.ToUpper(code)))
		}
	}
	if len(upper3) > 0 {
		parts = append(parts, `(?:^|[^A-Za-z])(?:`+strings.Join(upper3, "|")+`)(?:[^A-Za-z]|$)`)
	}
	if len(parts) == 0 {
		return nil
	}
	return regexp.MustCompile(strings.Join(parts, "|"))
}

func compileRegionPass2(def regionCatalogDef) *regexp.Regexp {
	var parts []string
	if len(def.Codes) > 0 {
		codes := make([]string, 0, len(def.Codes))
		for _, code := range def.Codes {
			if code != "" {
				codes = append(codes, regexp.QuoteMeta(code))
			}
		}
		if len(codes) > 0 {
			parts = append(parts, `(?:^|[^A-Za-z])(?i:`+strings.Join(codes, "|")+`)(?:[^A-Za-z]|$)`)
		}
	}
	for _, code := range def.NumberedCodes {
		if code == "" {
			continue
		}
		upper := regexp.QuoteMeta(strings.ToUpper(code))
		lower := regexp.QuoteMeta(strings.ToLower(code))
		parts = append(parts, `(?:^|[^A-Za-z])(?:`+upper+`(?:[^A-Za-z]|$)|`+lower+`(?:[-_\d]|\s+\d))`)
	}
	var upper2 []string
	for _, code := range def.StrictUpperCodes {
		if len(code) == 2 {
			upper2 = append(upper2, regexp.QuoteMeta(strings.ToUpper(code)))
		}
	}
	if len(upper2) > 0 {
		parts = append(parts, `(?:^|[^A-Za-z])(?:`+strings.Join(upper2, "|")+`)(?:[^A-Za-z]|$)`)
	}
	if len(parts) == 0 {
		return nil
	}
	return regexp.MustCompile(strings.Join(parts, "|"))
}

func RegionGroups() []RegionGroup {
	return slices.Clone(regionGroups)
}

func IsStrategyGroupName(name string) bool {
	return strategyGroupSet[strings.TrimSpace(name)]
}

func decodeFlagEmojiRegion(s string) (RegionMatch, bool) {
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r >= 0x1F1E6 && r <= 0x1F1FF && i+1 < len(runes) {
			next := runes[i+1]
			if next >= 0x1F1E6 && next <= 0x1F1FF {
				code := string([]byte{byte(r - 0x1F1E6 + 'A'), byte(next - 0x1F1E6 + 'A')})
				if code == "UK" {
					code = "GB"
				}
				if match, ok := regionByCode[code]; ok {
					return match, true
				}
				i++
				continue
			}
		}
		if r == 0x1F3F4 {
			j := i + 1
			var tag []byte
			for j < len(runes) && runes[j] >= 0xE0020 && runes[j] <= 0xE007E {
				tag = append(tag, byte(runes[j]-0xE0000))
				j++
			}
			if j < len(runes) && runes[j] == 0xE007F && len(tag) >= 2 {
				decoded := strings.ToUpper(string(tag))
				code := decoded[:2]
				if strings.HasPrefix(decoded, "GB") {
					code = "GB"
				}
				if match, ok := regionByCode[code]; ok {
					return match, true
				}
				i = j
			}
		}
	}
	return RegionMatch{}, false
}

func MatchNodeRegion(name string) RegionMatch {
	trimmed := strings.TrimSpace(name)
	if trimmed == "" || nonRegionGroupSet[strings.ToLower(trimmed)] {
		return RegionMatch{Group: "other"}
	}
	if match, ok := decodeFlagEmojiRegion(trimmed); ok {
		return match
	}
	// Require two exact labels. CN2 is a carrier, not a numbered destination.
	if strings.Contains(trimmed, "中") && !strings.Contains(trimmed, "CN2") {
		if pair := relayName.FindStringSubmatch(trimmed); pair != nil {
			if exit, ok := relayRegions[pair[2]]; ok && relayRegions[pair[1]].Code != "" {
				return exit
			}
		}
	}
	for i := range compiledRegions {
		if re := compiledRegions[i].pass1Re; re != nil && re.MatchString(trimmed) {
			return compiledRegions[i].match
		}
	}
	for i := range compiledRegions {
		if re := compiledRegions[i].pass2Re; re != nil && re.MatchString(trimmed) {
			return compiledRegions[i].match
		}
	}
	return RegionMatch{Group: "other"}
}

func validAutoRegion(key string) bool {
	if key == "" {
		return true
	}
	for _, region := range regionByCode {
		if region.PreferredKey == key {
			return true
		}
	}
	return false
}

func IsNodeInPreferredRegion(name, region string) bool {
	target := strings.ToLower(strings.TrimSpace(region))
	if target == "" || target == "auto" {
		return true
	}
	m := MatchNodeRegion(name)
	return m.PreferredKey != "" && m.PreferredKey == target
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

func RegionCodeFromNetwork(region, colo string) string {
	if r := strings.TrimSpace(region); r != "" {
		if len(r) == 2 && isASCIIAlpha(r[0]) && isASCIIAlpha(r[1]) {
			code := strings.ToUpper(r)
			if code == "GB" {
				return "UK"
			}
			if match, ok := regionByCode[code]; ok {
				return match.MenuCode
			}
			return code
		}
		if r == "中国" {
			return "CN"
		}
		if match := MatchNodeRegion(r); match.MenuCode != "" {
			return match.MenuCode
		}
	}
	if c := strings.ToUpper(strings.TrimSpace(colo)); c != "" {
		return airportMenuCode[c]
	}
	return ""
}
