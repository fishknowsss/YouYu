// SPDX-License-Identifier: GPL-3.0-only
package outboundgroup

import (
	"testing"

	C "github.com/metacubex/mihomo/constant"
	P "github.com/metacubex/mihomo/constant/provider"
	"github.com/metacubex/mihomo/tunnel/statistic"
)

type sessionFixture struct {
	statistic.Tracker
	row statistic.TrackerInfo
}

func (*sessionFixture) ID() string                     { return "stream" }
func (s *sessionFixture) Info() *statistic.TrackerInfo { return &s.row }

type measuredExit struct {
	C.Proxy
	name  string
	delay uint16
	down  bool
}

func (p *measuredExit) Name() string                { return p.name }
func (p *measuredExit) AliveForTestUrl(string) bool { return !p.down }
func (p *measuredExit) LastDelayForTestUrl(string) uint16 {
	if p.down {
		return 65535
	}
	return p.delay
}

type exitList struct {
	P.ProxyProvider
	nodes []C.Proxy
}

func (*exitList) Version() uint32      { return 1 }
func (p *exitList) Proxies() []C.Proxy { return p.nodes }

func TestYouYuActiveSessions(t *testing.T) {
	m := new(statistic.Manager)
	s := &sessionFixture{}
	s.row.Metadata = &C.Metadata{NetWork: C.TCP}
	s.row.Chain = C.Chain{"A", "auto", "AI"}
	s.row.UploadTotal.Store(12)
	m.Join(s)
	if activeStream(m, "auto", "A") {
		t.Fatal("unanswered request pinned a route")
	}
	s.row.DownloadTotal.Store(52)
	if !activeStream(m, "auto", "A") || activeStream(m, "auto", "B") || activeStream(m, "other", "A") {
		t.Fatal("stream leaked across routes")
	}
	s.row.Metadata.NetWork = C.UDP
	if activeStream(m, "auto", "A") {
		t.Fatal("UDP association pinned a route")
	}
	s.row.Metadata.NetWork = C.TCP
	m.Leave(s)
	if activeStream(m, "auto", "A") {
		t.Fatal("disconnected client pinned a route")
	}

	a := &measuredExit{name: "A", delay: 10}
	b := &measuredExit{name: "B", delay: 100}
	list := &exitList{nodes: []C.Proxy{a, b}}
	group, err := NewURLTest(GroupCommonOption{Name: "auto"}, URLTestOption{KeepActive: true}, a, []P.ProxyProvider{list})
	if err != nil || group.Now() != "A" {
		t.Fatal("initial selection", err)
	}
	statistic.DefaultManager.Join(s)
	defer statistic.DefaultManager.Leave(s)
	a.delay = 500
	group.fastSingle.Reset()
	if group.Now() != "A" {
		t.Fatal("latency displaced an active exit")
	}
	if err := group.Set("B"); err != nil || group.Now() != "B" {
		t.Fatal("manual selection blocked", err)
	}
	group.ForceSet("A")
	if group.Now() != "A" {
		t.Fatal("manual selection lost")
	}
	a.down = true
	group.fastSingle.Reset()
	if group.Now() != "B" {
		t.Fatal("stream prevented failover")
	}
	a.down = false
	group.ForceSet("")
	statistic.DefaultManager.Leave(s)
	group.fastNode = a
	if group.Now() != "B" {
		t.Fatal("latency did not take effect after stream stopped")
	}
}
