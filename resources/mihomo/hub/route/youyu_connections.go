// SPDX-License-Identifier: GPL-3.0-only
// Compact, authenticated desktop readings without exporting every open socket.
package route

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"
	"github.com/metacubex/mihomo/adapter/outboundgroup"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/tunnel"
	"github.com/metacubex/mihomo/tunnel/statistic"
)

const connectionPreviewLimit = 24

type desktopConnection struct {
	ID              string  `json:"id"`
	Host            string  `json:"host"`
	DestinationIP   string  `json:"destinationIP,omitempty"`
	DestinationPort string  `json:"destinationPort"`
	SourceIP        string  `json:"sourceIP,omitempty"`
	Network         string  `json:"network"`
	Type            string  `json:"type,omitempty"`
	Process         string  `json:"process,omitempty"`
	Rule            string  `json:"rule"`
	RulePayload     string  `json:"rulePayload,omitempty"`
	Chains          C.Chain `json:"chains"`
	Upload          int64   `json:"upload"`
	Download        int64   `json:"download"`
	Start           string  `json:"start"`
}

type desktopCounters struct {
	ID       string `json:"id"`
	Upload   int64  `json:"up"`
	Download int64  `json:"down"`
}

type desktopConnections struct {
	Cursor     string              `json:"cursor,omitempty"`
	BasedOn    string              `json:"basedOn,omitempty"`
	Counters   []desktopCounters   `json:"counters,omitempty"`
	TotalCount int                 `json:"totalCount"`
	Upload     int64               `json:"uploadTotal"`
	Download   int64               `json:"downloadTotal"`
	Rows       []desktopConnection `json:"connections"`
}

type measuredConnection struct {
	info     *statistic.TrackerInfo
	up, down int64
}

func (c measuredConnection) before(other measuredConnection) bool {
	total := uint64(c.up) + uint64(c.down)
	if n := uint64(other.up) + uint64(other.down); total != n {
		return total > n
	}
	return bytes.Compare(c.info.UUID[:], other.info.UUID[:]) < 0
}

func (c measuredConnection) row(preview bool) desktopConnection {
	info := c.info
	row := desktopConnection{
		ID: info.UUID.String(), Chains: info.Chain, Upload: c.up, Download: c.down,
		Rule: strings.TrimSpace(info.Rule), RulePayload: strings.TrimSpace(info.RulePayload),
	}
	if row.Chains == nil {
		row.Chains = C.Chain{}
	}
	if !preview {
		row.Start = info.Start.Format(time.RFC3339Nano)
	}
	md := info.Metadata
	if md == nil {
		return row
	}
	row.Network = md.NetWork.String()
	row.DestinationPort = strconv.Itoa(int(md.DstPort))
	row.Host = strings.TrimSpace(md.Host)
	if md.DstIP.IsValid() && (!preview || row.Host == "") {
		ip := md.DstIP.String()
		if !preview {
			row.DestinationIP = ip
		}
		if row.Host == "" {
			row.Host = ip
		}
	}
	row.Process = info.DesktopApp()
	if row.Process == "" {
		row.Process = strings.TrimSpace(md.Process)
	}
	if row.Process == "" {
		if path := strings.TrimSpace(md.ProcessPath); path != "" {
			row.Process = filepath.Base(path)
		}
	}
	if !preview {
		row.Type = md.Type.String()
		if md.SrcIP.IsValid() {
			row.SourceIP = md.SrcIP.String()
		}
	}
	return row
}

func readDesktopConnections(ctx context.Context, manager *statistic.Manager, preview bool) desktopConnections {
	capacity := connectionPreviewLimit
	if !preview {
		capacity = manager.ActiveCount()
	}
	result := desktopConnections{Rows: make([]desktopConnection, 0, capacity)}
	top := make([]measuredConnection, 0, connectionPreviewLimit)
	manager.Range(func(t statistic.Tracker) bool {
		if result.TotalCount%64 == 0 && ctx.Err() != nil {
			return false
		}
		result.TotalCount++
		info := t.Info()
		c := measuredConnection{info, info.UploadTotal.Load(), info.DownloadTotal.Load()}
		if !preview {
			result.Rows = append(result.Rows, c.row(false))
			return true
		}
		// Freeze both counters once. Only the winners need addresses, names or formatted UUIDs.
		if len(top) == cap(top) && !c.before(top[len(top)-1]) {
			return true
		}
		i := sort.Search(len(top), func(i int) bool { return c.before(top[i]) })
		if len(top) < cap(top) {
			top = top[:len(top)+1]
		}
		copy(top[i+1:], top[i:])
		top[i] = c
		return true
	})
	for _, c := range top {
		result.Rows = append(result.Rows, c.row(true))
	}
	result.Upload, result.Download = manager.Total()
	return result
}

// Only connection IDs survive a poll. Membership and counters are sampled
// together, so a dropped reply or another reader always falls back to a keyframe.
type desktopCursor struct {
	mu     sync.Mutex
	id     string
	known  map[[16]byte]bool
	expire *time.Timer
}

func (d *desktopCursor) sample(ctx context.Context, m *statistic.Manager, base string) desktopConnections {
	n := m.ActiveCount()
	if n < 256 || n > 100000 {
		return readDesktopConnections(ctx, m, false)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	prev := d.known
	if base == "" || base != d.id {
		prev = nil
	}
	next := make(map[[16]byte]bool, n)
	result := desktopConnections{Rows: make([]desktopConnection, 0, max(0, n-len(prev)))}
	if prev != nil {
		result.BasedOn = base
		result.Counters = make([]desktopCounters, 0, len(prev))
	}
	m.Range(func(t statistic.Tracker) bool {
		if result.TotalCount%64 == 0 && ctx.Err() != nil {
			return false
		}
		info := t.Info()
		// Send metadata once more when asynchronous attribution completes.
		next[info.UUID] = info.DesktopApp() != ""
		result.TotalCount++
		up, down := info.UploadTotal.Load(), info.DownloadTotal.Load()
		if had, ok := prev[info.UUID]; ok && had == next[info.UUID] {
			result.Counters = append(result.Counters, desktopCounters{info.UUID.String(), up, down})
		} else {
			result.Rows = append(result.Rows, (measuredConnection{info, up, down}).row(false))
		}
		return true
	})
	result.Upload, result.Download = m.Total()
	if ctx.Err() != nil {
		return result
	}
	// Two samples can share a clock tick. A missed reply must invalidate its base.
	id := "conn-" + rand.Text()
	d.id, d.known = id, next
	result.Cursor = id
	if d.expire != nil {
		d.expire.Stop()
	}
	d.expire = time.AfterFunc(12*time.Second, func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.id == id {
			d.id = ""
			d.known = nil
		}
	})
	return result
}

func desktopConnectionHandler(preview bool) http.HandlerFunc {
	var cursor desktopCursor
	return func(w http.ResponseWriter, r *http.Request) {
		if !preview && r.URL.Query().Get("switch") == "1" {
			render.JSON(w, r, readSwitchConnections(r.Context(), statistic.DefaultManager))
			return
		}
		var result desktopConnections
		if preview {
			result = readDesktopConnections(r.Context(), statistic.DefaultManager, true)
		} else {
			result = cursor.sample(r.Context(), statistic.DefaultManager, r.URL.Query().Get("cursor"))
		}
		if r.Context().Err() != nil {
			return
		}
		body, err := json.Marshal(result)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", strconv.Itoa(len(body)))
		w.Header().Set("YouYu-Connection-Rows", strconv.Itoa(len(result.Rows)+len(result.Counters)))
		_, _ = w.Write(body)
	}
}

type connectionSummary struct {
	Usage       *statistic.DesktopBatch             `json:"usage,omitempty"`
	Dials       map[string]tunnel.DesktopDialTotals `json:"dials,omitempty"`
	FailedLeaf  string                              `json:"failedLeaf,omitempty"`
	Rates       []statistic.RateSample              `json:"rates,omitempty"`
	SampledAt   int64                               `json:"sampledAt"`
	Release     *releaseTransfer                    `json:"release,omitempty"`
	FailedGroup string                              `json:"failedGroup,omitempty"`
	FailedAt    int64                               `json:"failedAt,omitempty"`
	FailedCount int                                 `json:"failedCount,omitempty"`
	FailedTotal int                                 `json:"failedTotal,omitempty"`
	FailedBurst bool                                `json:"failedBurst,omitempty"`
	Upload      int64                               `json:"uploadTotal"`
	Download    int64                               `json:"downloadTotal"`
	Active      int                                 `json:"activeConnections"`
	Selected    map[string]string                   `json:"selected,omitempty"`
}

// Keep only the newest transfer on the managed release route. Never send
// the destination, URL, process or connection identifier to the desktop.
type releaseTransfer struct {
	Node    string `json:"node"`
	Started int64  `json:"started"`
	Bytes   int64  `json:"bytes"`
}

func (s *connectionSummary) observeRelease(md *C.Metadata, chain C.Chain, start time.Time, downloaded int64) {
	if len(chain) < 2 || chain[len(chain)-1] != "YouYu GitHub 下载" || md == nil ||
		md.NetWork != C.TCP || md.Host != "release-assets.githubusercontent.com" {
		return
	}
	if s.Release == nil || start.UnixMilli() > s.Release.Started {
		s.Release = &releaseTransfer{Node: chain[0], Started: start.UnixMilli(), Bytes: downloaded}
	}
}

func getConnectionSummary(w http.ResponseWriter, r *http.Request) {
	sample := r.URL.Query().Get("sample")
	result := readDesktopUsage(sample == "1")
	if ack := r.URL.Query().Get("usage"); ack != "" && (sample == "1" || sample == "final") {
		result.Usage = statistic.DefaultManager.DesktopUsage(ack)
	}
	switch sample {
	case "rates":
		result.Rates = statistic.DefaultManager.RecentRates(result.SampledAt)
	case "final":
		result.Dials = tunnel.ReadDesktopDials()
		result.readSelection()
	}
	render.JSON(w, r, result)
}

func readDesktopUsage(sample bool) connectionSummary {
	manager := statistic.DefaultManager
	var result connectionSummary
	if !sample {
		result.Active = manager.ActiveCount()
		result.Upload, result.Download = manager.Total()
		result.SampledAt = time.Now().UnixMilli()
		return result
	}
	manager.Range(func(t statistic.Tracker) bool {
		result.Active++
		info := t.Info()
		if downloaded := info.DownloadTotal.Load(); downloaded != 0 {
			result.observeRelease(info.Metadata, info.Chain, info.Start, downloaded)
		}
		return true
	})
	result.Upload, result.Download = manager.Total()
	result.SampledAt = time.Now().UnixMilli()
	health := tunnel.RecentDialHealth()
	result.Dials = tunnel.ReadDesktopDials()
	result.FailedLeaf = health.Leaf
	result.FailedGroup = health.Group
	result.FailedAt = health.At
	result.FailedCount = health.RecentFails
	result.FailedTotal = health.RecentTotal
	result.FailedBurst = health.Burst
	result.readSelection()
	return result
}

func (result *connectionSummary) readSelection() {
	groups := tunnel.ReadDesktopRoutes().Groups
	result.Selected = make(map[string]string, len(groups))
	for name, proxy := range groups {
		if group, ok := proxy.Adapter().(outboundgroup.ProxyGroup); ok {
			result.Selected[name] = group.Now()
		}
	}
}

// Resolve just the route used by the desktop's own loopback HTTP probe. The
// local source port distinguishes overlapping requests to the same website.
func getProbeRoute(w http.ResponseWriter, r *http.Request) {
	port, err := strconv.ParseUint(r.URL.Query().Get("port"), 10, 16)
	if err != nil || port == 0 {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		return
	}
	var result struct {
		Chains  C.Chain `json:"chains"`
		Rule    string  `json:"rule"`
		Payload string  `json:"rulePayload"`
	}
	statistic.DefaultManager.Range(func(t statistic.Tracker) bool {
		info := t.Info()
		md := info.Metadata
		if md == nil || md.SrcPort != uint16(port) || md.NetWork != C.TCP || !md.SrcIP.IsLoopback() || (md.Type != C.HTTPS && md.Type != C.HTTP) {
			return true
		}
		result.Chains, result.Rule, result.Payload = info.Chain, info.Rule, info.RulePayload
		return false
	})
	render.JSON(w, r, result)
}

func isDirectOrBuiltInChain(chain C.Chain) bool {
	if len(chain) == 0 {
		return true
	}
	switch chain[0] {
	case "DIRECT", "REJECT", "REJECT-DROP", "COMPATIBLE", "PASS":
		return true
	}
	return false
}

func closeConnectionsByGroup(manager *statistic.Manager, groups []string) int {
	targets := make(map[string]bool, len(groups))
	for _, g := range groups {
		if trimmed := strings.TrimSpace(g); trimmed != "" && !strings.EqualFold(trimmed, "DIRECT") {
			targets[trimmed] = true
		}
	}
	if len(targets) == 0 {
		return 0
	}
	var matched []statistic.Tracker
	manager.Range(func(t statistic.Tracker) bool {
		info := t.Info()
		if info == nil || isDirectOrBuiltInChain(info.Chain) {
			return true
		}
		for _, item := range info.Chain {
			if targets[item] {
				matched = append(matched, t)
				break
			}
		}
		return true
	})
	for _, t := range matched {
		_ = t.Close()
	}
	return len(matched)
}

// Capture identifiers before any selector changes. No addresses, counters or
// other destination metadata cross the process boundary during a switch.
func readSwitchConnections(ctx context.Context, manager *statistic.Manager) render.M {
	type route struct {
		ID     string  `json:"id"`
		Chains C.Chain `json:"chains"`
	}
	rows := make([]route, 0, manager.ActiveCount())
	manager.Range(func(t statistic.Tracker) bool {
		info := t.Info()
		if info != nil && len(info.Chain) > 1 && !isDirectOrBuiltInChain(info.Chain) {
			rows = append(rows, route{info.UUID.String(), info.Chain})
		}
		return ctx.Err() == nil
	})
	return render.M{"connections": rows, "totalCount": len(rows)}
}

func closeSwitchConnections(manager *statistic.Manager, ids []string) int {
	chosen := make(map[string]bool, len(ids))
	for _, id := range ids {
		chosen[id] = true
	}
	var matched []statistic.Tracker
	manager.Range(func(t statistic.Tracker) bool {
		info := t.Info()
		if info != nil && chosen[info.UUID.String()] && !isDirectOrBuiltInChain(info.Chain) {
			matched = append(matched, t)
		}
		return true
	})
	for _, t := range matched {
		_ = t.Close()
	}
	return len(matched)
}

func deleteConnectionsByGroupHandler(manager *statistic.Manager) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("ids") == "1" {
			var ids []string
			if r.Body == nil || json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&ids) != nil || len(ids) == 0 {
				render.Status(r, http.StatusBadRequest)
				render.JSON(w, r, ErrBadRequest)
				return
			}
			render.JSON(w, r, render.M{"closed": closeSwitchConnections(manager, ids)})
			return
		}
		var groups []string
		for _, raw := range r.URL.Query()["group"] {
			if trimmed := strings.TrimSpace(raw); trimmed != "" {
				groups = append(groups, trimmed)
			}
		}
		if len(groups) == 0 {
			render.Status(r, http.StatusBadRequest)
			render.JSON(w, r, ErrBadRequest)
			return
		}
		closed := closeConnectionsByGroup(manager, groups)
		render.JSON(w, r, render.M{"closed": closed})
	}
}

func deleteConnectionsByGroup(w http.ResponseWriter, r *http.Request) {
	deleteConnectionsByGroupHandler(statistic.DefaultManager)(w, r)
}
