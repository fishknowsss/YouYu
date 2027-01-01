// SPDX-License-Identifier: GPL-3.0-only
package main

import (
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/fishknowsss/YouYu/native/mygo/internal/biz"
)

//go:embed internal/biz/connectivity.json
var nativeProbeJSON []byte
var probeCatalog = sync.OnceValue(func() []biz.ConnectivityResult {
	var rows []biz.ConnectivityResult
	if err := json.Unmarshal(nativeProbeJSON, &rows); err != nil {
		panic(err)
	}
	for i := range rows {
		rows[i].Status = "untested"
		rows[i].StatusText = "—"
	}
	return rows
})

type netContext struct {
	running                                bool
	source                                 string
	epoch, route                           uint64
	port                                   int
	tun, lan, ipv6, dns, fallback, sniffer bool
}

func netContextOf(d *biz.AppSnapshot) netContext {
	f := d.Features
	return netContext{running: d.Status == "running", source: d.ActiveSubscriptionID, epoch: d.TestEpoch, route: d.RouteEpoch,
		port: d.Network.MixedPort, tun: f.TUNEnabled, lan: f.AllowLan, ipv6: f.IPv6Enabled, dns: f.DNSEnhanced, fallback: f.DNSSystemFallback, sniffer: f.SnifferEnabled}
}

type netTask struct {
	biz.TestTask
	stopping, restored bool
}
type nativeNetworkState struct {
	links                     *linkModel
	nextRules                 bool
	context                   netContext
	sites                     map[string]biz.ConnectivityResult
	runs                      map[string]*netTask
	selected                  *ui.Signal[string]
	elapsed                   *ui.Signal[int64]
	readings                  map[string]biz.NodeBandwidthResult
	bandwidth                 *netTask
	sitesChanged, bandChanged *ui.Signal[uint64]
}

func (h *home) routesUI() *nativeNetworkState {
	if h.netUI == nil {
		h.netUI = &nativeNetworkState{
			context: netContextOf(h.data.Peek()),
			sites:   make(map[string]biz.ConnectivityResult), runs: make(map[string]*netTask), selected: ui.NewSignal("steam").OwnedWrite(), elapsed: ui.NewSignal(int64(0)).OwnedWrite(),
			readings:     make(map[string]biz.NodeBandwidthResult),
			sitesChanged: ui.NewSignal(uint64(0)).OwnedWrite(), bandChanged: ui.NewSignal(uint64(0)).OwnedWrite(),
		}
	}
	return h.netUI
}
func (p *nativeNetworkState) siteUpdate() { p.sitesChanged.Set(p.sitesChanged.Peek() + 1) }
func (p *nativeNetworkState) bandUpdate() { p.bandChanged.Set(p.bandChanged.Peek() + 1) }
func (p *nativeNetworkState) reset(scope netContext) {
	if p.context == scope {
		return
	}
	prior := p.context
	prior.route = scope.route
	if !scope.running || prior != scope {
		clear(p.readings)
		p.bandwidth = nil
	} else {
		delete(p.readings, "")
		if p.bandwidth != nil && p.bandwidth.Target == "" {
			p.bandwidth = nil
		}
	}
	clear(p.sites)
	clear(p.runs)
	p.selected.Set("steam")
	p.context = scope
	p.siteUpdate()
	p.bandUpdate()
}

func (h *home) followBandwidth() {
	h.followNetworkSession("bandwidth")
	p, c := h.routesUI(), ui.Current()
	ui.Effect(func() {
		p.bandChanged.Get()
		run := p.bandwidth
		if run == nil || run.stopping || !h.visible.Get() {
			return
		}
		var tick, stop func()
		tick = func() {
			p.elapsed.Set(max(0, time.Now().UnixMilli()-run.StartedAt))
			stop = c.After(200*time.Millisecond, tick)
		}
		tick()
		ui.OnCleanup(func() { stop() })
	})
}
func (h *home) followNetworkSession(kind string) {
	p := h.routesUI()
	c := ui.Current()
	key := ui.NewMemo(func() netContext { return netContextOf(h.data.Get()) })
	ui.Effect(func() {
		scope := key.Get()
		visible := h.visible.Get()
		p.reset(scope)
		if !scope.running || !visible {
			return
		}
		alive := true
		var timer func()
		retry := time.Second
		var load func()
		load = func() {
			if !alive {
				return
			}
			revision := p.sitesChanged.Peek()
			if kind == "bandwidth" {
				revision = p.bandChanged.Peek()
			}
			h.request("getTestSession", func(v any, err error) {
				if !alive || scope != p.context {
					return
				}
				state, ok := v.(biz.TestSession)
				if !ok || err != nil {
					timer = c.After(retry, load)
					retry = min(8*time.Second, retry*2)
					return
				}
				if state.TestEpoch != scope.epoch || state.RouteEpoch != scope.route {
					return
				}
				retry = time.Second
				more := false
				if kind == "bandwidth" {
					if revision != p.bandChanged.Peek() || p.bandwidth != nil && !p.bandwidth.restored {
						return
					}
					p.bandwidth = nil
					if len(state.Running) > 0 {
						p.bandwidth = &netTask{TestTask: state.Running[0], restored: true}
						more = true
					}
					p.readings = state.Bandwidth
					if p.readings == nil {
						p.readings = make(map[string]biz.NodeBandwidthResult)
					}
					p.bandUpdate()
				} else {
					if revision != p.sitesChanged.Peek() {
						more = true
					} else {
						more = p.restoreSites(state)
					}
				}
				if more {
					timer = c.After(450*time.Millisecond, load)
				}
			}, kind)
		}
		timer = c.After(0, load)
		ui.OnCleanup(func() { alive = false; timer() })
	})
}

func (p *nativeNetworkState) restoreSites(state biz.TestSession) bool {
	if all := p.runs[""]; all != nil && !all.restored {
		return false
	}
	for k, t := range p.runs {
		if t.restored {
			delete(p.runs, k)
		}
	}
	next := make(map[string]biz.ConnectivityResult, len(state.Sites))
	for _, r := range state.Sites {
		if p.runs[r.Key] == nil {
			next[r.Key] = r
		}
	}
	for key := range p.runs {
		if result, ok := p.sites[key]; ok {
			next[key] = result
		}
	}
	more := false
	for _, task := range state.Running {
		if p.runs[task.Target] != nil || task.Target == "" && len(p.runs) > 0 {
			continue
		}
		p.runs[task.Target] = &netTask{TestTask: task, restored: true}
		more = true
	}
	p.sites = next
	p.siteUpdate()
	return more
}

func (h *home) connectivityProgress(evt biz.ConnectivityProgress) {
	p := h.netUI
	if p == nil || p.context != netContextOf(h.data.Peek()) {
		return
	}
	run := p.runs[""]
	if run == nil || run.RequestID != evt.RequestID || run.stopping || evt.Result.Key == "" {
		return
	}
	p.sites[evt.Result.Key] = evt.Result
	p.siteUpdate()
}

func newNetTask(target string) *netTask {
	return &netTask{TestTask: biz.TestTask{RequestID: rand.Text(), Target: target, StartedAt: time.Now().UnixMilli()}}
}

func (h *home) siteTest(key string) {
	p := h.routesUI()
	p.reset(netContextOf(h.data.Peek()))
	if !p.context.running {
		return
	}
	if run := p.runs[key]; run != nil {
		if run.stopping {
			return
		}
		run.stopping = true
		p.siteUpdate()
		h.request("cancelOperation", func(_ any, err error) {
			if p.runs[key] != run {
				return
			}
			if err != nil {
				run.stopping = false
				h.notify(err.Error())
			} else {
				delete(p.runs, key)
			}
			p.siteUpdate()
		}, run.RequestID)
		return
	}
	if p.runs[""] != nil || key == "" && len(p.runs) > 0 {
		return
	}
	run := newNetTask(key)
	p.runs[key] = run
	method := "testAllConnectivity"
	var args []any
	if key == "" {
		clear(p.sites)
	} else {
		method = "testConnectivity"
		args = []any{key}
		delete(p.sites, key)
		p.selected.Set(key)
	}
	p.siteUpdate()
	args = append(args, biz.OperationRequest{RequestID: run.RequestID})
	h.request(method, func(v any, err error) {
		if p.runs[key] != run || p.context != netContextOf(h.data.Peek()) {
			return
		}
		delete(p.runs, key)
		if run.stopping {
			p.siteUpdate()
			return
		}
		switch result := v.(type) {
		case []biz.ConnectivityResult:
			for _, r := range result {
				if r.Key != "" {
					p.sites[r.Key] = r
				}
			}
		case biz.ConnectivityResult:
			if result.Key == key {
				p.sites[key] = result
			}
		}
		for _, r := range probeCatalog() {
			if key != "" && r.Key != key {
				continue
			}
			if _, done := p.sites[r.Key]; done {
				continue
			}
			r.Status, r.StatusText, r.Error = "failed", "失败", "未收到测试结果"
			if err != nil {
				r.Error = err.Error()
				lower := strings.ToLower(r.Error)
				if strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline exceeded") || strings.Contains(lower, "超时") {
					r.Status, r.StatusText = "timeout", "超时"
				}
			}
			p.sites[r.Key] = r
		}
		p.siteUpdate()
	}, args...)
}

func manualRoute(d *biz.AppSnapshot) string {
	if d.Mode != "direct" && d.Strategy == "manual" {
		return d.CurrentNode
	}
	return ""
}

func (h *home) nodeBandwidth(name string) {
	p := h.routesUI()
	d := h.data.Peek()
	p.reset(netContextOf(d))
	if !p.context.running {
		h.notify("先启动代理")
		return
	}
	if run := p.bandwidth; run != nil {
		if run.stopping {
			return
		}
		if name != "" && name != run.Target && !(run.Target == "" && name == manualRoute(d)) {
			h.notify("已有带宽测试正在进行")
			return
		}
		run.stopping = true
		p.bandUpdate()
		h.request("cancelOperation", func(_ any, err error) {
			if p.bandwidth != run {
				return
			}
			if err != nil {
				run.stopping = false
				h.notify(err.Error())
			} else {
				p.bandwidth = nil
			}
			p.bandUpdate()
		}, run.RequestID)
		return
	}
	run := newNetTask(name)
	p.bandwidth = run
	p.bandUpdate()
	var arg any
	if name != "" {
		arg = name
	}
	h.request("testNodeBandwidth", func(v any, err error) {
		if p.bandwidth != run {
			return
		}
		p.bandwidth = nil
		p.reset(netContextOf(h.data.Peek()))
		defer p.bandUpdate()
		if run.stopping || p.context.epoch != d.TestEpoch || p.context.source != d.ActiveSubscriptionID || !p.context.running || name == "" && p.context.route != d.RouteEpoch {
			return
		}
		result, _ := v.(biz.NodeBandwidthResult)
		if err != nil {
			result.Error = err.Error()
		}
		if strings.Contains(result.Error, "取消") {
			return
		}
		if result.NodeName == "" {
			result.NodeName = name
		}
		if result.Error == "" && (result.NodeName == "" || result.Mbps <= 0 || math.IsNaN(result.Mbps) || math.IsInf(result.Mbps, 0)) {
			result.Error = "无有效速率"
		}
		if name == "" {
			p.readings[""] = result
		}
		if result.NodeName != "" && result.NodeName != "DIRECT" && (name != "" || result.Error == "") {
			p.readings[result.NodeName] = result
			if name != "" && (p.readings[""].NodeName == result.NodeName || manualRoute(h.data.Peek()) == result.NodeName) {
				delete(p.readings, "")
			}
		}
	}, arg, 4, biz.OperationRequest{RequestID: run.RequestID})
}

func netMbps(mbps float64) string {
	if mbps < .1 {
		return "<0.1 Mbps"
	}
	unit := "Mbps"
	if math.Round(mbps) >= 1000 {
		mbps /= 1000
		unit = "Gbps"
	}
	if math.Round(mbps) >= 100 {
		return fmt.Sprintf("%.0f %s", mbps, unit)
	}
	return fmt.Sprintf("%.1f %s", mbps, unit)
}
func (h *home) bandwidthLabel(name string) string {
	title, _, _ := h.bandwidthView(name)
	if title == "取消" {
		return fmt.Sprintf("取消 %.1fs", float64(h.netUI.elapsed.Get())/1000)
	}
	return title
}
func (h *home) bandwidthView(name string) (string, string, bool) {
	p := h.routesUI()
	p.bandChanged.Get()
	d := h.data.Get()
	current := manualRoute(d)
	if run := p.bandwidth; run != nil && (name == "" || name == run.Target || run.Target == "" && current == name) {
		if run.stopping {
			return "取消中", "正在取消带宽测试", true
		}
		target := run.Target
		if target == "" {
			target = "当前线路"
		}
		return "取消", "取消 " + target + " 带宽测速", false
	}
	result, ok := p.readings[name]
	if err := p.readings[""]; name != "" && current == name && err.NodeName == "" && err.Error != "" {
		result, ok = err, true
	}
	if !ok && name == "" && current != "" {
		result, ok = p.readings[current]
	}
	disabled := p.bandwidth != nil || d.Status != "running"
	if ok {
		if result.Error != "" {
			text := "失败"
			if strings.Contains(result.Error, "启动") {
				text = "未启动"
			}
			return text, result.Error + "，点击重测", disabled
		}
		route := result.NodeName
		if route == "DIRECT" {
			route = "直连"
		}
		tip := route + "  " + netMbps(result.Mbps)
		if result.ShortSample {
			tip += "，采样较短，仅供参考"
		}
		return netMbps(result.Mbps), tip + "，点击重测", disabled
	}
	title := "测带宽"
	if name != "" {
		title = "带宽"
	}
	return title, "测试下载带宽，最多下载 10 MB 正文，建连和 TLS 另有开销", disabled
}
