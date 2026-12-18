// SPDX-License-Identifier: GPL-3.0-only
package tunnel

import (
	C "github.com/metacubex/mihomo/constant"
	"testing"
)

func TestYouYuProcess(t *testing.T) {
	for host, want := range map[string]bool{"api.openai.com": true, "chatgpt.com": true, "WS.ChatGPT.com.": true, "cdn.oaistatic.com": true, "files.oaiusercontent.com": true, "notopenai.com": false, "chatgpt.com.invalid": false, "": false} {
		md := &C.Metadata{NetWork: C.TCP, Type: C.HTTPS, Host: host}
		if desktopNeedsProcess(md) != want {
			t.Fatal(host)
		}
		md.Process = "other"
		if desktopNeedsProcess(md) {
			t.Fatal("duplicate lookup")
		}
		md.Process = ""
		md.NetWork = C.UDP
		if desktopNeedsProcess(md) {
			t.Fatal("udp lookup")
		}
		md.NetWork = C.TCP
		md.Type = C.INNER
		if desktopNeedsProcess(md) {
			t.Fatal("internal lookup")
		}
	}
}
