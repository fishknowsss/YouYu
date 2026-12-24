// SPDX-License-Identifier: GPL-3.0-only
// Compact, authenticated desktop readings without exporting every open socket.
package route

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/metacubex/chi"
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

type desktopConnections struct {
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
	row.Process = strings.TrimSpace(md.Process)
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

func desktopConnectionHandler(preview bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		result := readDesktopConnections(r.Context(), statistic.DefaultManager, preview)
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
		w.Header().Set("YouYu-Connection-Rows", strconv.Itoa(len(result.Rows)))
		_, _ = w.Write(body)
	}
}

type waitingConnection struct {
	ID       string    `json:"id"`
	Start    time.Time `json:"start"`
	Upload   int64     `json:"upload"`
	Download int64     `json:"download"`
	Metadata struct {
		Host         string    `json:"host"`
		Network      C.NetWork `json:"network"`
		Process      string    `json:"process"`
		PendingHTTPS bool      `json:"pendingHTTPS,omitempty"`
	} `json:"metadata"`
}

type connectionSummary struct {
	Rates       []statistic.RateSample `json:"rates,omitempty"`
	SampledAt   int64                  `json:"sampledAt"`
	Release     *releaseTransfer       `json:"release,omitempty"`
	FailedGroup string                 `json:"failedGroup,omitempty"`
	FailedAt    int64                  `json:"failedAt,omitempty"`
	Upload      int64                  `json:"uploadTotal"`
	Download    int64                  `json:"downloadTotal"`
	Active      int                    `json:"activeConnections"`
	Waiting     []waitingConnection    `json:"waiting,omitempty"`
	Selected    map[string]string      `json:"selected,omitempty"`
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

// The desktop needs only the count for its UI. Its periodic traffic sample
// also observes established TCP streams still waiting for a first reply.
func getConnectionSummary(w http.ResponseWriter, r *http.Request) {
	sample := r.URL.Query().Get("sample")
	result := readDesktopUsage(sample == "1")
	switch sample {
	case "rates":
		result.Rates = statistic.DefaultManager.RecentRates(result.SampledAt)
	case "final":
		result.readSelection()
	}
	render.JSON(w, r, result)
}

func closePendingConnection(w http.ResponseWriter, r *http.Request) {
	upload, err := strconv.ParseInt(r.URL.Query().Get("upload"), 10, 64)
	if err != nil || upload <= 0 || upload > 8192 {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	t := statistic.DefaultManager.Get(chi.URLParam(r, "id"))
	if t == nil || t.Info().UploadTotal.Load() != upload || t.Info().DownloadTotal.Load() != 0 {
		w.WriteHeader(http.StatusConflict)
		return
	}
	if err := t.Close(); err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// On some systems the originating PID is unavailable even for local
// clients. Never export arbitrary unidentified destinations as a result.
func pendingDesktopHTTPS(md *C.Metadata) bool {
	if md.Type != C.HTTPS || !md.SrcIP.IsLoopback() || md.DstPort != 443 {
		return false
	}
	switch strings.ToLower(strings.TrimSuffix(md.Host, ".")) {
	case "chatgpt.com", "ws.chatgpt.com", "api.openai.com":
		return true
	}
	return false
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
			return true
		}
		md := info.Metadata
		if md == nil || md.NetWork != C.TCP || md.Host == "" || (md.Process == "" && !pendingDesktopHTTPS(md)) {
			return true
		}
		row := waitingConnection{ID: t.ID(), Start: info.Start, Upload: info.UploadTotal.Load()}
		row.Metadata.PendingHTTPS = md.Process == ""
		row.Metadata.Host, row.Metadata.Network, row.Metadata.Process = md.Host, md.NetWork, md.Process
		result.Waiting = append(result.Waiting, row)
		return true
	})
	result.Upload, result.Download = manager.Total()
	result.SampledAt = time.Now().UnixMilli()
	result.FailedGroup, result.FailedAt = tunnel.RecentDialFailure()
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
