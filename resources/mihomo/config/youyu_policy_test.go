// SPDX-License-Identifier: GPL-3.0-only
package config

import (
	"bytes"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/metacubex/mihomo/adapter/outbound"
	"github.com/metacubex/mihomo/common/structure"
	"github.com/metacubex/mihomo/common/yaml"
)

func TestYouYuPolicy(t *testing.T) {
	prefix := `{"proxies":[{"name":"` + strings.Repeat("A", 16<<10) + `","type":"http","port":443,"options":[-2,1.5,9007199254740993,18446744073709551615,{"key":"443","flag":true}]}],`
	groups := `"proxy-groups":[{"name":"手选","type":"select","interval":300}],"rules":["MATCH,手选"],"sub-rules":{"default":["MATCH,手选"]},"interface-name":"Ethernet",`
	providers := `"proxy-providers":{"airport":{"interval":3600,"health-check":{"timeout":2000}}},"rule-providers":{"video":{"interval":7200}},`
	runtime := "\n" + `"allow-lan":false,"mixed-port":1234,"external-controller":"127.0.0.1:2000","mode":"rule","dns":{"enable":true,"enhanced-mode":"fake-ip","nameserver":["1.1.1.1"]},"profile":{"store-selected":false}}`
	t.Setenv("YOUYU_MANAGED_STDIN", "1")
	for _, head := range []string{prefix, prefix + groups + providers, "{" + providers + strings.Replace(groups, "手选", strings.Repeat("b", 16<<10), 1)} {
		buf := []byte(head + runtime)
		orig := bytes.Clone(buf)
		want := DefaultRawConfig()
		if err := yaml.Unmarshal(buf, want); err != nil {
			t.Fatal(err)
		}
		if len(desktopRuntime(buf, DefaultRawConfig())) >= len(buf) {
			t.Fatal("missed generated prefix")
		}
		got, err := UnmarshalRawConfig(buf)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, want) || !bytes.Equal(buf, orig) {
			t.Fatal("policy differs from upstream YAML, or input mutated")
		}
	}
	for _, invalid := range []string{prefix + `"future-key":1,` + runtime, prefix + strings.TrimSpace(runtime), prefix + `"rules":3,` + runtime} {
		buf := []byte(invalid)
		dst := DefaultRawConfig()
		if !bytes.Equal(desktopRuntime(buf, dst), buf) || !reflect.DeepEqual(dst, DefaultRawConfig()) {
			t.Fatal("fallback changed input or defaults")
		}
	}
	t.Setenv("YOUYU_MANAGED_STDIN", "")
	buf := []byte(prefix + groups + runtime)
	if !bytes.Equal(desktopRuntime(buf, DefaultRawConfig()), buf) {
		t.Fatal("unmanaged input changed")
	}
}

// A distinct but equivalent replacer selects the upstream general path.
func TestYouYuPolicyProxy(t *testing.T) {
	decode := func(row map[string]any, replacer *strings.Replacer) (outbound.VlessOption, string) {
		dst := outbound.VlessOption{BasicOption: outbound.BasicOption{ProviderName: "fixture"}}
		d := structure.NewDecoder(structure.Option{TagName: "proxy", WeaklyTypedInput: true, KeyReplacer: replacer})
		err := d.Decode(row, &dst)
		return dst, fmt.Sprint(err)
	}
	reference := strings.NewReplacer("_", "-")
	for _, extra := range []map[string]any{
		{"udp": true, "interface-name": "en0", "ws-opts": map[string]any{"path": "/test", "headers": map[string]any{"host": "loop.invalid"}}},
		{"port": "445", "tls": true, "ip-version": "ipv4"},
		{"interface_name": "eth0", "TLS": true, "unknown": true},
		{"provider-name": "changed", "ProviderName": "changed"},
		{"port": map[string]any{}, "udp": []any{}},
		{"port": nil},
		{"port": "10%bad"},
	} {
		row := map[string]any{"type": "vless", "name": "node", "uuid": "test", "server": "127.0.0.1", "port": 443}
		for k, v := range extra {
			row[k] = v
		}
		got, err := decode(row, structure.DefaultKeyReplacer)
		want, refErr := decode(row, reference)
		if err != refErr || !reflect.DeepEqual(got, want) || got.ProviderName != "fixture" {
			t.Fatalf("proxy options differ: %v, %v", err, refErr)
		}
	}
}
