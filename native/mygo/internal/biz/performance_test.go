package biz

import (
	"fmt"
	"strings"
	"testing"
)

// Parse and render a node-only subscription through the same path as a refresh.
func BenchmarkInlineSubscription(b *testing.B) {
	var data strings.Builder
	data.WriteString("proxies:\n")
	for i := 0; i < 256; i++ {
		fmt.Fprintf(&data, "  - {name: node-%d, type: http, server: 127.0.0.1, port: %d}\n", i, 10000+i)
	}
	input := MihomoConfigInput{Mode: "rule", RuleProfile: "subscription", SubscriptionURL: "https://example.test/sub", SubscriptionConfigText: data.String()}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := BuildMihomoConfig(input); err != nil {
			b.Fatal(err)
		}
	}
}
