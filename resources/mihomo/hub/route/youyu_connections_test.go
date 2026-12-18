// SPDX-License-Identifier: GPL-3.0-only
package route

import (
	"net/netip"
	"testing"
	"time"

	C "github.com/metacubex/mihomo/constant"
)

func TestYouYuRelease(t *testing.T) {
	var s connectionSummary
	now := time.Now()
	chain := C.Chain{"first", "节点选择", "YouYu GitHub 下载"}
	md := &C.Metadata{NetWork: C.TCP, Host: "release-assets.githubusercontent.com"}
	s.observeRelease(nil, chain, now, 1)
	s.observeRelease(md, chain[:2], now, 1)
	for _, host := range []string{"github.com", "api.githubcopilot.com", md.Host + ".example.org"} {
		s.observeRelease(&C.Metadata{NetWork: C.TCP, Host: host}, chain, now, 1)
	}
	if s.Release != nil {
		t.Fatal("reported an unrelated connection")
	}
	s.observeRelease(md, chain, now, 1000)
	s.observeRelease(md, C.Chain{"next", chain[2]}, now.Add(time.Second), 2000)
	s.observeRelease(md, chain, now, 3000)
	if s.Release == nil || s.Release.Node != "next" || s.Release.Bytes != 2000 || s.Release.Started != now.Add(time.Second).UnixMilli() {
		t.Fatal("lost the newest release transfer")
	}
}

func TestYouYuPending(t *testing.T) {
	m := C.Metadata{Type: C.HTTPS, Host: "WS.ChatGPT.com.", DstPort: 443, SrcIP: netip.MustParseAddr("127.0.0.1")}
	if !pendingDesktopHTTPS(&m) {
		t.Fatal("missing local HTTPS")
	}
	for _, change := range []func(*C.Metadata){
		func(md *C.Metadata) { md.Type = C.HTTP },
		func(md *C.Metadata) { md.Host = "other.chatgpt.com" },
		func(md *C.Metadata) { md.Host = "chatgpt.com.invalid" },
		func(md *C.Metadata) { md.SrcIP = netip.MustParseAddr("192.0.2.2") },
		func(md *C.Metadata) { md.DstPort = 8443 },
	} {
		copy := m
		change(&copy)
		if pendingDesktopHTTPS(&copy) {
			t.Fatal("unrelated connection exposed")
		}
	}
}
