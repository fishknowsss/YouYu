// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

func sampleProbes() []biz.ConnectivityResult {
	rows := append([]biz.ConnectivityResult(nil), probeCatalog()...)
	for i := range rows {
		r := &rows[i]
		ms, status := 25+i*11, 200
		r.Status, r.StatusText = "available", "可用"
		if i%4 == 3 {
			r.Status, r.StatusText, status = "blocked", "地区受限", 403
		}
		if i == 4 {
			r.Status, r.StatusText, r.Error, status = "timeout", "超时", "连接超时", 0
		}
		r.Timings.TotalMs = &ms
		if status != 0 {
			r.HTTPCode = &status
		}
		r.IP, r.Region, r.Chains = "192.0.2.10", "新加坡", []string{"新加坡 01", "自动节点"}
		r.Rule, r.RulePayload = "RuleSet", "example-service"
	}
	return rows
}
func TestNativeNetworkTests(t *testing.T) {
	d := networkFixture()
	var count int
	var batch, band func(any, error)
	var request, canceled string
	singles := make(map[string]func(any, error))
	rows := sampleProbes()
	n := networkTest(t, &d, func(method string, args []any, done func(any, error)) {
		switch method {
		case "getTestSession":
			count++
			done(biz.TestSession{TestEpoch: d.TestEpoch, RouteEpoch: d.RouteEpoch}, nil)
		case "testAllConnectivity":
			batch = done
			request = args[0].(biz.OperationRequest).RequestID
		case "testConnectivity":
			singles[args[0].(string)] = done
		case "testNodeBandwidth":
			band = done
		case "cancelOperation":
			canceled = args[0].(string)
			done(true, nil)
		default:
			t.Fatal(method)
		}
	})
	n.click("测试")
	if count != 2 || !n.HasText(rows[len(rows)-1].Name) {
		t.Fatal(n.Texts())
	}
	n.shot("test")
	for range 4 {
		n.act(func() { next := *n.h.data.Peek(); next.Runtime.SampledAt++; n.h.data.Set(&next) })
	}
	if count != 2 {
		t.Fatal("session polled on runtime tick")
	}
	n.click("测全部")
	n.act(func() {
		for _, r := range rows[:3] {
			n.h.connectivityProgress(biz.ConnectivityProgress{RequestID: request, Result: r})
		}
		n.h.connectivityProgress(biz.ConnectivityProgress{RequestID: "inactive", Result: rows[3]})
	})
	if !n.HasText(fmt.Sprintf("已测 3/%d", len(rows))) {
		t.Fatal(n.Texts())
	}
	n.shot("test-progress")
	n.click("停止")
	if request == "" || request != canceled {
		t.Fatal("canceled wrong task")
	}
	n.act(func() { batch(rows, nil) })
	if len(n.h.netUI.sites) != 3 {
		t.Fatal("late results overwrote canceled state")
	}
	for _, r := range rows[:2] {
		n.click("重新测试 " + r.Name)
	}
	if len(singles) != 2 || len(n.h.netUI.runs) != 2 {
		t.Fatal("concurrent single probes")
	}
	n.click("取消测试 " + rows[0].Name)
	n.act(func() { singles[rows[1].Key](rows[1], nil); singles[rows[0].Key](rows[0], nil) })
	if _, ok := n.h.netUI.sites[rows[0].Key]; ok || n.h.netUI.sites[rows[1].Key].Status != "available" {
		t.Fatal("single cancellation crossed probes")
	}
	n.click("测全部")
	n.act(func() { batch(rows, nil) })
	n.shot("test-results")
	n.click("异常")
	if n.HasExactText(rows[0].Name) || !n.HasExactText(rows[3].Name) {
		t.Fatal(n.Texts())
	}
	n.click("复制摘要")
	var clip string
	n.act(func() { clip = n.ctx.Clipboard().Text() })
	if !strings.Contains(clip, rows[0].Name) || !strings.Contains(clip, rows[3].Name) {
		t.Fatal("filtered out summary rows")
	}
	n.click("测带宽")
	n.act(func() { band(biz.NodeBandwidthResult{NodeName: d.CurrentNode, Mbps: 113.4}, nil) })
	if !n.HasText("113 Mbps") {
		t.Fatal(n.Texts())
	}
	n.act(func() { n.h.nodeBandwidth("香港 02") })
	n.act(func() { band(biz.NodeBandwidthResult{NodeName: "香港 02", Mbps: 80.2}, nil) })
	if n.h.netUI.readings["香港 02"].Mbps != 80.2 || n.h.netUI.readings[""].Mbps != 113.4 {
		t.Fatal("single-node measurement replaced route")
	}
	n.act(func() { n.h.nodeBandwidth("") })
	stale := band
	n.act(func() { d.RouteEpoch++; next := d; n.h.data.Set(&next) })
	n.act(func() { stale(biz.NodeBandwidthResult{NodeName: d.CurrentNode, Mbps: 50.3}, nil) })
	if _, ok := n.h.netUI.readings[""]; ok || len(n.h.netUI.sites) != 0 {
		t.Fatal("stale route populated measurements")
	}
}
func TestNativeNetworkRestore(t *testing.T) {
	d := networkFixture()
	rows := sampleProbes()
	restoring := true
	var polls int
	n := networkTest(t, &d, func(method string, args []any, done func(any, error)) {
		if method != "getTestSession" {
			t.Fatal(method)
		}
		polls++
		s := biz.TestSession{TestEpoch: d.TestEpoch, RouteEpoch: d.RouteEpoch}
		if args[0] == "sites" {
			if restoring {
				s.Running = []biz.TestTask{{RequestID: "restore-probe"}}
				s.Sites = rows[:4]
			} else {
				s.Sites = rows
			}
		} else {
			if restoring {
				s.Running = []biz.TestTask{{RequestID: "restore-bandwidth", Target: d.CurrentNode}}
			} else {
				s.Bandwidth = map[string]biz.NodeBandwidthResult{d.CurrentNode: {NodeName: d.CurrentNode, Mbps: 19.3}}
			}
		}
		done(s, nil)
	})
	n.click("测试")
	if !n.HasText("已测 4/") || n.h.netUI.bandwidth == nil {
		t.Fatal(n.Texts())
	}
	n.act(func() { n.h.visible.Set(false) })
	before := polls
	n.Advance(3 * time.Second)
	if polls != before {
		t.Fatal("polling during suspension")
	}
	restoring = false
	n.act(func() { n.h.visible.Set(true) })
	if !n.HasText("19.3 Mbps") || len(n.h.netUI.runs) != 0 || len(n.h.netUI.sites) != len(rows) {
		t.Fatal(n.Texts())
	}
	before = polls
	n.Advance(time.Second)
	if polls != before {
		t.Fatal("polling after final result")
	}
	n.SetScale(1.5)
	n.SetDark(true)
	n.shot("test-restored")
}
