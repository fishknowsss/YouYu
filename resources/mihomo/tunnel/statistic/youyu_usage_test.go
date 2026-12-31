// SPDX-License-Identifier: GPL-3.0-only
package statistic

import (
	C "github.com/metacubex/mihomo/constant"
	"testing"
)

type measuredOutbound struct {
	C.Connection
	proxy bool
}

func (o measuredOutbound) YouYuProxied() bool { return o.proxy }
func (o measuredOutbound) Chains() C.Chain    { return C.Chain{"named", "group"} }
func TestYouYuTraffic(t *testing.T) {
	md := &C.Metadata{YouYuOwner: "a", Host: "Api.Example.org.", ProcessPath: "/Applications/Codex.app/Contents/Helpers/Other.app/Contents/MacOS/agent"}
	if newDesktopMeter(measuredOutbound{}, md) != nil {
		t.Fatal("direct alias counted")
	}
	track := &TrackerInfo{usage: newDesktopMeter(measuredOutbound{proxy: true}, md)}
	var l desktopLedger
	track.UploadTotal.Add(20)
	l.count(track, 1)
	track.UploadTotal.Add(5)
	l.count(track, 1)
	a := l.batch("new")
	if len(a.Rows) != 1 || a.Rows[0].Up != 25 || a.Rows[0].App != "Codex" || a.Rows[0].Domain != "api.example.org" {
		t.Fatal(a)
	}
	track.DownloadTotal.Add(30)
	l.count(track, 2)
	l.count(track, 2)
	retry := l.batch("new")
	if !retry.More || retry.ID != a.ID {
		t.Fatal(retry)
	}
	b := l.batch(a.ID)
	if b.Rows[0].Hour != 2 || b.Rows[0].Up != 0 || b.Rows[0].Down != 30 || l.batch(b.ID) != nil {
		t.Fatal(b)
	}
}
