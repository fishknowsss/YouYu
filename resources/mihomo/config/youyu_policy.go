// SPDX-License-Identifier: GPL-3.0-only
package config

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"strconv"
	"strings"
)

// YouYu writes these fields on one JSON line. Do not decode the entire
// RawConfig as JSON. Some tags differ (notably rules) and the runtime options
// rely on the upstream YAML hooks for DNS, TUN, modes and other typed values.
type desktopPolicy struct {
	Proxy         []map[string]any          `json:"proxies"`
	ProxyGroup    []map[string]any          `json:"proxy-groups"`
	ProxyProvider map[string]map[string]any `json:"proxy-providers"`
	RuleProvider  map[string]map[string]any `json:"rule-providers"`
	Rule          []string                  `json:"rules"`
	SubRules      map[string][]string       `json:"sub-rules"`
	Interface     string                    `json:"interface-name"`
}

// Fixed-first-field struct matching mihomoRuntimeOptions so tail detection
// relies on struct field order rather than alphabetical JSON map sorting.
type desktopRuntimeHead struct {
	AllowLan bool `json:"allow-lan"`
}

var desktopRuntimeKeyPrefix = func() []byte {
	raw, err := json.Marshal(desktopRuntimeHead{})
	if err == nil {
		if colon := bytes.IndexByte(raw, ':'); colon > 1 {
			return raw[1 : colon+1]
		}
	}
	return []byte(`"allow-lan":`)
}()

// Return the part that still needs YAML decoding. On any other input,
// preserve all defaults and pass the original bytes to the upstream parser.
func desktopRuntime(buf []byte, dst *RawConfig) []byte {
	if len(buf) < 16<<10 || buf[0] != '{' || os.Getenv("YOUYU_MANAGED_STDIN") != "1" {
		return buf
	}
	n := bytes.IndexByte(buf, '\n')
	if n < 2 || buf[n-1] != ',' || !bytes.HasPrefix(buf[n+1:], desktopRuntimeKeyPrefix) {
		return buf
	}
	p := desktopPolicy{Proxy: dst.Proxy, ProxyGroup: dst.ProxyGroup, Rule: dst.Rule}
	d := json.NewDecoder(io.MultiReader(bytes.NewReader(buf[:n-1]), strings.NewReader("}")))
	d.UseNumber()
	d.DisallowUnknownFields()
	if err := d.Decode(&p); err != nil || d.InputOffset() != int64(n) {
		return buf
	}
	for _, row := range p.Proxy {
		restorePolicyNumbers(row)
	}
	for _, row := range p.ProxyGroup {
		restorePolicyNumbers(row)
	}
	for _, row := range p.ProxyProvider {
		restorePolicyNumbers(row)
	}
	for _, row := range p.RuleProvider {
		restorePolicyNumbers(row)
	}
	dst.Proxy, dst.ProxyGroup, dst.ProxyProvider = p.Proxy, p.ProxyGroup, p.ProxyProvider
	dst.Rule, dst.SubRules, dst.RuleProvider = p.Rule, p.SubRules, p.RuleProvider
	dst.Interface = p.Interface
	tail := make([]byte, len(buf)-n)
	tail[0] = '{'
	copy(tail[1:], buf[n+1:])
	return tail
}

// Preserve YAML scalar types for nested outbound options, including
// identifiers above the exact integer range of float64 on both 64-bit targets.
func restorePolicyNumbers(v any) any {
	switch x := v.(type) {
	case json.Number:
		if n, e := strconv.Atoi(string(x)); e == nil {
			return n
		}
		if n, e := strconv.ParseUint(string(x), 10, 64); e == nil {
			return n
		}
		if f, e := x.Float64(); e == nil {
			return f
		}
		return string(x)
	case map[string]any:
		for k, z := range x {
			x[k] = restorePolicyNumbers(z)
		}
	case []any:
		for i, z := range x {
			x[i] = restorePolicyNumbers(z)
		}
	}
	return v
}
