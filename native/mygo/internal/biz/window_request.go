package biz

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// The renderer only receives these operations. OS events, exit and update
// preparation enter the service directly and must never be forwarded from JS.
var (
	operationID         = regexp.MustCompile("^[a-zA-Z0-9-]{8,80}$")
	connectionIDPattern = regexp.MustCompile("^[A-Za-z0-9._:-]{1,128}$")
	profileIDPattern    = regexp.MustCompile("^[A-Za-z0-9._-]{1,80}$")
)

const (
	maxWindowRequestBytes       = 256 << 10
	maxSubscriptionRequestBytes = 2 << 20
	maxManualLinksRunes         = 200 << 10
	maxYamlContentRunes         = 1536 << 10
)

var errWindowArgs = errors.New("请求参数无效")

// ParseWindowRequest keeps the same bounded arguments for validation and execution.
func ParseWindowRequest(method string, arguments json.RawMessage) ([]json.RawMessage, error) {
	maxBytes := maxWindowRequestBytes
	if method == "saveSubscriptionProfile" || method == "testAllNodes" {
		maxBytes = maxSubscriptionRequestBytes
	}
	if len(method) > 48 || len(arguments) > maxBytes || len(arguments) < 2 || arguments[0] != '[' || !utf8.Valid(arguments) {
		return nil, errWindowArgs
	}
	var a []json.RawMessage
	if len(arguments) != 2 || arguments[1] != ']' {
		if json.Unmarshal(arguments, &a) != nil || len(a) > 3 {
			return nil, errWindowArgs
		}
	}
	if err := validateWindowArgs(method, a); err != nil {
		return nil, err
	}
	return a, nil
}

func validateWindowArgs(method string, a []json.RawMessage) error {
	op := func(i int) bool {
		if len(a) == i {
			return true
		}
		if len(a) != i+1 {
			return false
		}
		if string(a[i]) == "null" {
			return true
		} // undefined optional argument in a JS array
		return checkFields(a[i], func(k string, v json.RawMessage) bool {
			return k == "requestId" && operationID.MatchString(stringArg(v))
		}) == 1
	}
	name := func() bool { return len(a) == 1 && boundedText(a[0], 256, true) }
	switch method {
	case "getTestSession":
		if len(a) == 1 && oneOf(stringArg(a[0]), "sites", "bandwidth", "delays") {
			return nil
		}
	case "getRuleDomain":
		if name() && isValidRuleDomain(stringArg(a[0])) {
			return nil
		}
	case "getProxyUsage":
		if len(a) == 1 {
			var q UsageQuery
			if json.Unmarshal(a[0], &q) != nil || !oneOf(q.Scope, "current", "all") || q.Offset < 0 || q.Offset > 10000000 {
				break
			}
			first, dateErr := time.Parse(time.DateOnly, q.Period)
			if q.Until != "" {
				last, e := time.Parse(time.DateOnly, q.Until)
				if dateErr != nil || e != nil || first.Year() < 1970 || last.Before(first) || last.Sub(first) > 366*24*time.Hour || q.Hour != nil {
					break
				}
			}
			if dateErr != nil && !oneOf(q.Period, "week", "month", "all") || q.Hour != nil && (dateErr != nil || *q.Hour < 0 || *q.Hour > 23) {
				break
			}
			if checkFields(a[0], func(k string, v json.RawMessage) bool {
				switch k {
				case "app":
					return boundedText(v, 256, true)
				case "scope", "period", "until":
					return boundedText(v, 16, true)
				case "hour", "offset":
					return validJSONNonNegativeUint64(v)
				}
				return false
			}) >= 2 {
				return nil
			}
		}
	case "getTrafficHistory":
		if len(a) == 1 && oneOf(stringArg(a[0]), "current", "all") {
			return nil
		}
	case "getConnections":
		if len(a) == 1 && operationID.MatchString(stringArg(a[0])) && strings.HasPrefix(stringArg(a[0]), "conn-") {
			return nil
		}
		if len(a) == 0 || len(a) == 1 && stringArg(a[0]) == "preview" {
			return nil
		}
	case "exportDiagnostics":
		if len(a) == 0 || len(a) == 1 && stringArg(a[0]) == "connections" {
			return nil
		}
	case "getRuntimeLogs", "getRepairProgress", "getSnapshot", "getThroughput", "cancelNodeTests", "closeConnections", "checkForUpdates", "installUpdate":
		if len(a) == 0 {
			return nil
		}
	case "updateSubscription":
		if len(a) == 2 && stringArg(a[1]) == "start" {
			a = a[:1]
		}
		fallthrough
	case "start", "stop", "repair", "selectBestAutoNode", "testAllConnectivity", "resetSettings":
		if op(0) {
			return nil
		}
	case "testAllNodes":
		if len(a) == 2 {
			var names []json.RawMessage
			if json.Unmarshal(a[1], &names) != nil || len(names) == 0 || len(names) > 50000 {
				return errWindowArgs
			}
			seen := make(map[string]bool, len(names))
			for _, raw := range names {
				n := stringArg(raw)
				if !boundedText(raw, 256, true) || seen[n] {
					return errWindowArgs
				}
				seen[n] = true
			}
			a = a[:1]
		}
		if op(0) {
			return nil
		}
	case "testNode":
		if len(a) > 0 && boundedText(a[0], 256, true) && op(1) {
			return nil
		}
	case "selectNode", "toggleFavoriteNode":
		if name() {
			return nil
		}
	case "closeConnection":
		if len(a) == 1 && boundedText(a[0], 128, true) && connectionIDPattern.MatchString(stringArg(a[0])) {
			return nil
		}
	case "testNodeBandwidth":
		if len(a) > 0 && (string(a[0]) == "null" || boundedText(a[0], 256, true)) &&
			(len(a) == 1 || oneOf(string(a[1]), "3", "4", "5", "null") && op(2)) {
			return nil
		}
	case "testConnectivity":
		if len(a) > 0 && op(1) {
			if _, ok := findConnectivityService(stringArg(a[0])); ok {
				return nil
			}
		}
	case "selectStrategy":
		if name() && oneOf(stringArg(a[0]), "manual", "auto", "fallback", "load-balance", "direct") {
			return nil
		}
	case "setMode":
		if name() && oneOf(stringArg(a[0]), "rule", "global", "direct") {
			return nil
		}
	case "cancelOperation":
		if name() && operationID.MatchString(stringArg(a[0])) {
			return nil
		}
	case "previewBackup":
		if len(a) == 2 && oneOf(string(a[1]), "true", "false") {
			a = a[:1]
		}
		fallthrough
	case "exportBackup":
		if len(a) == 1 && boundedText(a[0], 256, true) && utf8.RuneCountInString(stringArg(a[0])) >= 10 {
			return nil
		}
	case "restoreBackup":
		if len(a) == 1 && operationID.MatchString(stringArg(a[0])) {
			return nil
		}
	case "recordDiagnostics", "setOpenAtLogin":
		if len(a) == 1 && oneOf(string(a[0]), "true", "false") {
			return nil
		}
	case "saveSubscriptionProfile":
		if len(a) >= 1 && op(1) && validSubscriptionProfileInput(a[0]) {
			return nil
		}
	case "selectSubscriptionProfile", "restoreSubscription":
		if len(a) >= 1 && op(1) && boundedText(a[0], 80, true) && profileIDPattern.MatchString(stringArg(a[0])) {
			return nil
		}
	case "deleteSubscriptionProfile":
		if len(a) == 1 && boundedText(a[0], 80, true) && profileIDPattern.MatchString(stringArg(a[0])) {
			return nil
		}
	case "addUserRule":
		if len(a) == 1 && validUserRuleInput(a[0]) {
			return nil
		}
	case "removeUserRule":
		if len(a) == 1 && boundedText(a[0], 80, true) && profileIDPattern.MatchString(stringArg(a[0])) {
			return nil
		}
	case "getKernelLogs":
		if len(a) == 0 || (len(a) == 1 && (string(a[0]) == "null" || validJSONNonNegativeUint64(a[0]))) {
			return nil
		}
	case "setKernelLogLevel":
		if name() && oneOf(stringArg(a[0]), "warning", "info", "debug") {
			return nil
		}
	case "testRuleMatch":
		if len(a) == 1 && validRuleMatchInput(a[0]) {
			return nil
		}
	case "saveSettings":
		if len(a) >= 2 && op(2) && oneOf(stringArg(a[1]), "advanced-save", "easy-start") && checkFields(a[0], localField) >= 0 {
			return nil
		}
	}
	return errWindowArgs
}

func stringArg(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) != nil {
		return ""
	}
	return text
}

func oneOf(s string, values ...string) bool {
	for _, v := range values {
		if s == v {
			return true
		}
	}
	return false
}

func boundedText(v json.RawMessage, max int, required bool) bool {
	if len(v) == 0 || v[0] != '"' {
		return false
	}
	s := stringArg(v)
	return (!required || strings.TrimSpace(s) != "") && utf8.RuneCountInString(s) <= max && strings.IndexFunc(s, unicode.IsControl) < 0
}

func boundedMultilineText(v json.RawMessage, max int) bool {
	if len(v) == 0 || v[0] != '"' {
		return false
	}
	var s string
	if json.Unmarshal(v, &s) != nil || utf8.RuneCountInString(s) > max {
		return false
	}
	for _, r := range s {
		if (r < 0x20 && r != '\n' && r != '\r' && r != '\t') || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			return false
		}
	}
	return true
}

// encoding/json accepts duplicate keys and case-insensitive field names.
// Validate exact names before decoding into the business types.
func checkFields(v json.RawMessage, valid func(string, json.RawMessage) bool) int {
	dec := json.NewDecoder(bytes.NewReader(v))
	first, err := dec.Token()
	if err != nil || first != json.Delim('{') {
		return -1
	}
	seen := map[string]bool{}
	for dec.More() {
		token, err := dec.Token()
		k, ok := token.(string)
		var value json.RawMessage
		if err != nil || !ok || seen[k] || dec.Decode(&value) != nil || !valid(k, value) {
			return -1
		}
		seen[k] = true
	}
	return len(seen)
}

func validSubscriptionProfileInput(raw json.RawMessage) bool {
	var hasName, hasKind bool
	count := checkFields(raw, func(k string, v json.RawMessage) bool {
		switch k {
		case "id":
			if !boundedText(v, 80, false) {
				return false
			}
			id := strings.TrimSpace(stringArg(v))
			return id == "" || profileIDPattern.MatchString(id)
		case "name":
			hasName = boundedText(v, 80, true)
			return hasName
		case "kind":
			hasKind = len(v) > 0 && v[0] == '"' && oneOf(stringArg(v), "url", "manual", "yaml")
			return hasKind
		case "url":
			return boundedText(v, 8192, false)
		case "allowLocal":
			return oneOf(string(v), "true", "false")
		case "nodeLinks":
			return boundedMultilineText(v, maxManualLinksRunes)
		case "yamlContent":
			return boundedMultilineText(v, maxYamlContentRunes)
		case "activate":
			return oneOf(string(v), "true", "false")
		}
		return false
	})
	return count >= 2 && hasName && hasKind
}

func validUserRuleInput(raw json.RawMessage) bool {
	var hasType, hasValue, hasAction bool
	var ruleType, ruleValue string
	count := checkFields(raw, func(k string, v json.RawMessage) bool {
		switch k {
		case "type":
			if len(v) == 0 || v[0] != '"' {
				return false
			}
			ruleType = stringArg(v)
			hasType = oneOf(ruleType, "DOMAIN", "DOMAIN-SUFFIX", "DOMAIN-KEYWORD", "IP-CIDR", "PROCESS-NAME", "PROCESS-PATH")
			return hasType
		case "value":
			if !boundedText(v, 256, true) {
				return false
			}
			ruleValue = stringArg(v)
			hasValue = true
			return true
		case "action":
			if len(v) == 0 || v[0] != '"' {
				return false
			}
			hasAction = oneOf(stringArg(v), "DIRECT", "PROXY", "REJECT")
			return hasAction
		}
		return false
	})
	if count != 3 || !hasType || !hasValue || !hasAction {
		return false
	}
	_, err := normalizeUserRuleValue(ruleType, ruleValue)
	return err == nil
}

func validRuleMatchInput(raw json.RawMessage) bool {
	var hasTarget, nonempty bool
	count := checkFields(raw, func(k string, v json.RawMessage) bool {
		nonempty = nonempty || strings.TrimSpace(stringArg(v)) != ""
		switch k {
		case "target":
			hasTarget = true
			return boundedText(v, 2048, false)
		case "process":
			return boundedText(v, 256, false)
		case "processPath":
			return boundedText(v, 512, false)
		}
		return false
	})
	return count >= 1 && hasTarget && nonempty
}

func validJSONNonNegativeUint64(v json.RawMessage) bool {
	if len(v) == 0 || v[0] < '0' || v[0] > '9' {
		return false
	}
	var n uint64
	return json.Unmarshal(v, &n) == nil
}

func validJSONCustomPort(v json.RawMessage) bool {
	if len(v) == 0 || v[0] < '0' || v[0] > '9' {
		return false
	}
	var n int
	return json.Unmarshal(v, &n) == nil && validCustomPort(n)
}

func localField(k string, v json.RawMessage) bool {
	switch k {
	case "aiExit":
		return oneOf(stringArg(v), "auto", "follow", "fixed")
	case "aiNode":
		return boundedText(v, 256, false)
	case "autoRegion":
		return boundedText(v, 64, false) && validAutoRegion(stringArg(v))
	case "autoFavoritesOnly", "autoFailover", "systemProxyEnabled", "adBlockEnabled", "dnsEnhanced", "dnsSystemFallback", "snifferEnabled", "ipv6Enabled", "allowLan", "tunEnabled", "closeConnectionsOnNodeSwitch", "updateProxyOnly", "autoConnectOnLaunch", "desktopPetEnabled":
		return oneOf(string(v), "true", "false")
	case "customMixedPort":
		return validJSONCustomPort(v)
	case "closeBehavior":
		return len(v) > 0 && v[0] == '"' && oneOf(stringArg(v), "tray", "quit")
	case "menuBarDisplay":
		return len(v) > 0 && v[0] == '"' && oneOf(stringArg(v), "icon", "speed", "region")
	case "themePreference":
		return len(v) > 0 && v[0] == '"' && oneOf(stringArg(v), "system", "light", "dark")
	case "subscriptionRefreshIntervalHours":
		return oneOf(string(v), "0", "6", "12", "24")
	case "delayTestTarget":
		return len(v) > 0 && v[0] == '"' && oneOf(stringArg(v), "auto", "gstatic", "cloudflare")
	case "delayTestTimeoutMs":
		return oneOf(string(v), "1500", "2000", "3000", "5000")
	case "mode":
		return len(v) > 0 && v[0] == '"' && oneOf(stringArg(v), "rule", "global", "direct")
	case "strategy":
		return len(v) > 0 && v[0] == '"' && oneOf(stringArg(v), "manual", "auto", "fallback", "load-balance", "direct")
	case "selectedNode":
		return string(v) == "null" || boundedText(v, 256, false)
	case "subscriptionUrl":
		return boundedText(v, 8192, false)
	case "ruleProfile":
		return len(v) > 0 && v[0] == '"' && oneOf(stringArg(v), "ruleset", "subscription")
	}
	return false
}
