// SPDX-License-Identifier: GPL-3.0-only
package route

import (
	"encoding/binary"
	"net/netip"
	"path/filepath"
	"sort"
	"testing"
	"time"

	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/tunnel/statistic"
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

type desktopTestTracker struct {
	statistic.Tracker
	info statistic.TrackerInfo
}

func (t *desktopTestTracker) ID() string                   { return t.info.UUID.String() }
func (t *desktopTestTracker) Info() *statistic.TrackerInfo { return &t.info }

func TestYouYuConnections(t *testing.T) {
	const n = 5000
	var manager statistic.Manager
	md := &C.Metadata{
		NetWork: C.TCP, Type: C.HTTPS, SrcIP: netip.MustParseAddr("127.0.0.1"),
		DstIP: netip.MustParseAddr("2001:db8::2"), DstPort: 443, ProcessPath: filepath.Join("private", "browser"),
	}
	start := time.Now()
	for i := 0; i < n; i++ {
		c := &desktopTestTracker{}
		binary.BigEndian.PutUint64(c.info.UUID[8:], uint64(i))
		c.info.UploadTotal.Store(int64(i % 7))
		c.info.DownloadTotal.Store(int64(10000 + i/7 - i%7))
		c.info.Metadata, c.info.Start = md, start
		manager.Join(c)
	}
	manager.PushUploaded(123)
	manager.PushDownloaded(456)
	all := readDesktopConnections(t.Context(), &manager, false)
	if all.TotalCount != n || len(all.Rows) != n {
		t.Fatal("lost full rows", all.TotalCount, len(all.Rows))
	}
	sort.Slice(all.Rows, func(i, j int) bool {
		a, b := all.Rows[i], all.Rows[j]
		if a.Upload+a.Download == b.Upload+b.Download {
			return a.ID < b.ID
		}
		return a.Upload+a.Download > b.Upload+b.Download
	})
	preview := readDesktopConnections(t.Context(), &manager, true)
	if preview.TotalCount != n || len(preview.Rows) != 24 || preview.Upload != 123 || preview.Download != 456 {
		t.Fatal("invalid preview", preview.TotalCount, len(preview.Rows))
	}
	for i, row := range preview.Rows {
		full := all.Rows[i]
		if row.ID != full.ID || row.Upload != full.Upload || row.Download != full.Download ||
			row.Host != "2001:db8::2" || row.Process != "browser" || row.Chains == nil ||
			row.DestinationIP != "" || row.SourceIP != "" || row.Type != "" || row.Start != "" {
			t.Fatalf("wrong preview at %d: %+v vs %+v", i, row, full)
		}
		if full.DestinationIP != row.Host || full.SourceIP != "127.0.0.1" || full.DestinationPort != "443" ||
			full.Type != "HTTPS" || full.Network != "tcp" || full.Start != start.Format(time.RFC3339Nano) {
			t.Fatal("lost details", full)
		}
	}
}
