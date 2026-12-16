package biz

import (
	"bytes"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The renderer only receives these operations. OS events, exit and update
// preparation enter the service directly and must never be forwarded from JS.
var operationID = regexp.MustCompile("^[a-zA-Z0-9-]{8,80}$")

var errWindowArgs = errors.New("请求参数无效")

// ParseWindowRequest keeps the same bounded arguments for validation and execution.
func ParseWindowRequest(method string, arguments json.RawMessage) ([]json.RawMessage, error) {
	if len(method) > 48 || len(arguments) > 64<<10 || len(arguments) < 2 || arguments[0] != '[' || !utf8.Valid(arguments) {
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
	case "getSnapshot", "wakeRemoteConfig", "cancelNodeTests", "closeConnections", "exportDiagnostics", "checkForUpdates", "installUpdate":
		if len(a) == 0 {
			return nil
		}
	case "updateSubscription":
		if len(a) == 2 && stringArg(a[1]) == "start" {
			a = a[:1]
		}
		fallthrough
	case "start", "stop", "repair", "selectBestAutoNode", "testAllNodes", "testAllConnectivity", "syncRemoteConfig":
		if op(0) {
			return nil
		}
	case "selectNode", "testNode":
		if name() {
			return nil
		}
	case "testNodeBandwidth":
		if name() || len(a) == 2 && boundedText(a[0], 256, true) && oneOf(string(a[1]), "3", "4", "5") {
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
	case "acknowledgeUserNotice":
		var rev int64
		if len(a) == 1 && json.Unmarshal(a[0], &rev) == nil && rev > 0 && rev <= 1<<53-1 {
			return nil
		}
	case "setCloudEnabled":
		if len(a) == 1 && oneOf(string(a[0]), "true", "false") {
			return nil
		}
	case "registerTrafficIdentity":
		if len(a) == 1 && validRegistration(a[0]) {
			return nil
		}
	case "saveCloudConfig":
		if len(a) >= 1 && op(1) && checkFields(a[0], cloudField) > 0 {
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

func validRegistration(raw json.RawMessage) bool {
	var name, pass bool
	count := checkFields(raw, func(k string, v json.RawMessage) bool {
		switch k {
		case "name":
			name = boundedText(v, 80, true)
			return name
		case "passphrase":
			pass = boundedText(v, 512, true)
			return pass
		case "deviceName":
			return boundedText(v, 80, false)
		}
		return false
	})
	return count >= 2 && name && pass
}

func cloudField(k string, v json.RawMessage) bool {
	switch k {
	case "subscriptionUrl":
		return boundedText(v, 8192, false)
	case "ruleProfile":
		return oneOf(stringArg(v), "ruleset", "subscription")
	}
	return false
}

func localField(k string, v json.RawMessage) bool {
	switch k {
	case "systemProxyEnabled", "dnsEnhanced", "snifferEnabled", "strictRouteEnabled":
		return string(v) == "true"
	case "allowLan":
		return string(v) == "false"
	case "tunEnabled":
		return oneOf(string(v), "true", "false")
	case "subscriptionRefreshIntervalHours":
		return oneOf(string(v), "0", "6", "12", "24")
	case "mode":
		return oneOf(stringArg(v), "rule", "global", "direct")
	case "strategy":
		return oneOf(stringArg(v), "manual", "auto", "fallback", "load-balance", "direct")
	case "selectedNode":
		return string(v) == "null" || boundedText(v, 256, false)
	case "petWindow":
		if string(v) == "null" {
			return true
		}
		return checkFields(v, func(field string, r json.RawMessage) bool {
			var n int
			return (field == "x" || field == "y") && string(r) != "null" && json.Unmarshal(r, &n) == nil && n >= -1000000 && n <= 1000000
		}) == 2
	}
	return cloudField(k, v)
}
