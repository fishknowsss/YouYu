// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

func TestNativeNetworkUsageQuery(t *testing.T) {
	const today = "2026-08-03"
	var data []biz.UsagePoint
	for i := range 93 {
		data = append(data, biz.UsagePoint{Label: usageDate(today, i-92), Download: int64(i+1) << 20, Upload: 1024})
	}
	bars, scale := usageBuckets(data)
	if len(bars) != 31 || bars[0].down != 6<<20 || bars[30].down != 276<<20 || scale != 300<<20 {
		t.Fatalf("bars=%d scale=%v", len(bars), scale)
	}
	key := usageSelection{period: 3, app: "Music", offset: 50, hour: -1}
	zoom := key.drill(today, bars[0].first, bars[0].last)
	if query := zoom.query("current", today); query.Until != data[2].Label || query.Period != data[0].Label || query.Hour != nil || query.App != "Music" || query.Offset != 0 {
		t.Fatal(query)
	}
	day := zoom.drill(today, data[1].Label, data[1].Label)
	hour := day.drill(today, "08", "08")
	if query := hour.query("", today); query.Until != "" || query.Hour == nil || *query.Hour != 8 || query.Scope != "all" || query.Period != data[1].Label {
		t.Fatal(query)
	}
	if hour.drill(today, "08", "08") != day || day.back() != zoom || zoom.back().query("", today).Period != "all" {
		t.Fatal("did not restore prior detail")
	}
}

func TestNativeNetworkUsage(t *testing.T) {
	d := networkFixture()
	today := biz.BeijingDateKey(time.Now())
	var q biz.UsageQuery
	var calls int
	var archive bool
	apps := []string{"Browser", "Music", "Player", "Editor", "Terminal", "Tools", "Files", "更新服务"}
	n := networkTest(t, &d, func(method string, args []any, done func(any, error)) {
		switch method {
		case "getProxyUsage":
			q = args[0].(biz.UsageQuery)
			calls++
			v := biz.ProxyUsage{Today: today, First: usageDate(today, -84), SelectedApp: q.App, DestinationCount: 61}
			if q.Scope == "current" {
				v.SubscriptionID = d.ActiveSubscriptionID
			}
			if v.SelectedApp == "" {
				v.SelectedApp = apps[0]
			}
			count, byHour := 7, false
			switch q.Period {
			case "week":
			case "month":
				count = 30
			case "all":
				count = 85
			default:
				count = 24
				byHour = true
			}
			for i := range count {
				label := usageDate(today, i+1-count)
				if byHour {
					label = fmt.Sprintf("%02d", i)
				}
				v.Timeline = append(v.Timeline, biz.UsagePoint{Label: label, Download: int64(13+i*37%72) << 24, Upload: int64(11+i*73%64) << 22})
			}
			for i, name := range apps {
				v.Apps = append(v.Apps, biz.UsagePoint{Label: name, Download: int64(1250/(i+1)) << 20, Upload: 155340000 / int64(i+1)})
			}
			for i := q.Offset; i < min(q.Offset+50, 61); i++ {
				v.Destinations = append(v.Destinations, biz.UsagePoint{Label: fmt.Sprintf("site%d.example.org", i), Node: []string{"香港 02", "新加坡 01", "美国 03"}[i%3], Download: int64(400/(i+1)) << 19, Upload: int64(6400000 / (i + 1))})
			}
			done(v, nil)
		case "getTrafficHistory":
			archive = true
			v := biz.TrafficHistory{Today: today}
			if args[0] == "current" {
				v.SubscriptionID = d.ActiveSubscriptionID
			}
			for i := range 12 {
				v.Days = append(v.Days, biz.DailyTraffic{Date: usageDate(today, -i), Download: int64(445+i*23%30) << 20, Upload: int64(i+1) << 23})
			}
			done(v, nil)
		default:
			t.Fatal(method)
		}
	})
	n.click("流量")
	if !n.HasText("site0.example.org") || q.Period != "week" || q.Scope != "current" || calls != 1 {
		t.Fatalf("usage query %+v: %v", q, n.Texts())
	}
	n.shot("traffic")
	n.click("搜索应用")
	n.Type("Music")
	n.Frame()
	for range 4 {
		n.act(func() { next := *n.h.data.Peek(); next.Runtime.SampledAt++; n.h.data.Set(&next) })
	}
	if calls != 1 || !n.Focused("搜索应用") {
		t.Fatal("runtime tick reset search or polled")
	}
	n.click("Music")
	if q.App != "Music" || q.Offset != 0 {
		t.Fatal(q)
	}
	n.click("下一页")
	if q.Offset != 50 || !n.HasText("site50.example.org") {
		t.Fatal(q)
	}
	n.click("全部")
	if q.Scope != "all" || q.Offset != 0 {
		t.Fatal(q)
	}
	n.click("今天")
	if q.Period != today {
		t.Fatal(q)
	}
	n.SetDark(true)
	n.SetScale(1.25)
	n.ClickAt(ui.Point{X: 163 + 235 + 465*8.5/24, Y: 69 + 143})
	n.Advance(100 * time.Millisecond)
	if q.Hour == nil || *q.Hour != 8 {
		t.Fatalf("hour query: %+v %v", q, n.Texts())
	}
	n.shot("traffic-day")
	n.click("查看全天")
	if q.Hour != nil {
		t.Fatal(q)
	}
	n.click("前一天")
	if q.Period != usageDate(today, -1) {
		t.Fatal(q)
	}
	n.click("选择日期")
	n.shot("calendar")
	n.click("关闭")
	n.click("返回")
	if q.Period != today {
		t.Fatal(q)
	}
	n.click("统计内容")
	if err := n.ChooseMenuItem("本机汇总（含直连）"); err != nil {
		t.Fatal(err)
	}
	n.Advance(240 * time.Millisecond)
	if !archive || !n.HasText("表内合计") {
		t.Fatal(n.Texts())
	}
	n.shot("traffic-history")
	n.click("返回流量页")
	n.act(func() { n.h.visible.Set(false) })
	before := calls
	n.Advance(18 * time.Second)
	if calls != before {
		t.Fatal("polled while suspended")
	}
	n.act(func() { n.h.visible.Set(true) })
	if calls != before+1 {
		t.Fatalf("resume calls %d -> %d", before, calls)
	}
}
func TestNativeNetworkUsageScope(t *testing.T) {
	d := networkFixture()
	today := biz.BeijingDateKey(time.Now())
	var pending []func(any, error)
	n := networkTest(t, &d, func(method string, args []any, done func(any, error)) {
		if method != "getProxyUsage" {
			t.Fatal(method)
		}
		pending = append(pending, done)
	})
	n.click("流量")
	n.click("全部")
	if len(pending) != 2 {
		t.Fatal("scope did not reload")
	}
	n.act(func() {
		pending[0](biz.ProxyUsage{SubscriptionID: d.ActiveSubscriptionID, Today: today, Apps: []biz.UsagePoint{{Label: "stale"}}}, nil)
	})
	if n.HasText("stale") {
		t.Fatal("stale record visible across scopes")
	}
	n.act(func() { pending[1](biz.ProxyUsage{SubscriptionID: d.ActiveSubscriptionID, Today: today}, nil) })
	if !n.HasText("未能读取流量记录") {
		t.Fatal(n.Texts())
	}
	n.click("重试")
	n.act(func() { pending[2](biz.ProxyUsage{Today: today}, nil) })
	if !n.HasText("还没有代理流量") {
		t.Fatal(n.Texts())
	}
	n.shot("traffic-empty")
}
