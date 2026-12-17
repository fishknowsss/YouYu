// SPDX-License-Identifier: GPL-3.0-only
// Compact, authenticated desktop readings without exporting every open socket.
package route

import (
	"strconv"
	"time"

	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"
	"github.com/metacubex/mihomo/adapter/outboundgroup"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/tunnel"
	"github.com/metacubex/mihomo/tunnel/statistic"
)

type waitingConnection struct {
	ID       string    `json:"id"`
	Start    time.Time `json:"start"`
	Upload   int64     `json:"upload"`
	Download int64     `json:"download"`
	Metadata struct {
		Host    string    `json:"host"`
		Network C.NetWork `json:"network"`
		Process string    `json:"process"`
	} `json:"metadata"`
}

type connectionSummary struct {
	FailedGroup string              `json:"failedGroup,omitempty"`
	FailedAt    int64               `json:"failedAt,omitempty"`
	Upload      int64               `json:"uploadTotal"`
	Download    int64               `json:"downloadTotal"`
	Active      int                 `json:"activeConnections"`
	Waiting     []waitingConnection `json:"waiting,omitempty"`
	Selected    map[string]string   `json:"selected,omitempty"`
}

// The desktop needs only the count for its UI. Its periodic traffic sample
// also observes established TCP streams still waiting for a first reply.
func getConnectionSummary(w http.ResponseWriter, r *http.Request) {
	render.JSON(w, r, readDesktopUsage(r.URL.Query().Get("sample") == "1"))
}

func readDesktopUsage(sample bool) connectionSummary {
	manager := statistic.DefaultManager
	var result connectionSummary
	if !sample {
		result.Active = manager.ActiveCount()
		result.Upload, result.Download = manager.Total()
		return result
	}
	manager.Range(func(t statistic.Tracker) bool {
		result.Active++
		info := t.Info()
		if info.DownloadTotal.Load() != 0 {
			return true
		}
		md := info.Metadata
		if md == nil || md.NetWork != C.TCP || md.Process == "" || md.Host == "" {
			return true
		}
		row := waitingConnection{ID: t.ID(), Start: info.Start, Upload: info.UploadTotal.Load()}
		row.Metadata.Host, row.Metadata.Network, row.Metadata.Process = md.Host, md.NetWork, md.Process
		result.Waiting = append(result.Waiting, row)
		return true
	})
	result.Upload, result.Download = manager.Total()
	result.FailedGroup, result.FailedAt = tunnel.RecentDialFailure()
	groups := tunnel.ReadDesktopRoutes().Groups
	result.Selected = make(map[string]string, len(groups))
	for name, proxy := range groups {
		if group, ok := proxy.Adapter().(outboundgroup.ProxyGroup); ok {
			result.Selected[name] = group.Now()
		}
	}
	return result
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
