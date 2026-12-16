// SPDX-License-Identifier: GPL-3.0-only
// One authenticated reading for the desktop. Do not serialize every proxy,
// health-check history and subscription metadata just to render the node list.
package route

import (
	"maps"
	"slices"
	"strconv"

	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"
	"github.com/metacubex/mihomo/adapter/outboundgroup"
	C "github.com/metacubex/mihomo/constant"
	P "github.com/metacubex/mihomo/constant/provider"
	"github.com/metacubex/mihomo/tunnel"
)

type desktopGroupState struct {
	Now   string `json:"now,omitempty"`
	Delay uint16 `json:"delay,omitempty"`
}

func desktopDelay(proxy C.Proxy, limit uint16) uint16 {
	history := proxy.DelayHistory()
	for i := len(history) - 1; i >= 0; i-- {
		if d := history[i].Delay; d > 0 && d < limit {
			return d
		}
	}
	return 0
}

func getDesktopCatalog(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	limit, err := strconv.ParseUint(query.Get("maxDelay"), 10, 16)
	if err != nil || limit == 0 {
		render.Status(r, http.StatusBadRequest)
		render.JSON(w, r, ErrBadRequest)
		return
	}
	result := render.M{}
	if query.Get("runtime") == "1" {
		result["runtime"] = readDesktopUsage(false)
	}
	if query.Get("state") == "1" {
		// Static membership belongs to the loaded profile. Return the live
		// selection, including changes made by automatic groups, on every read.
		state := make(map[string]desktopGroupState)
		for name, proxy := range tunnel.Proxies() {
			if group, ok := proxy.Adapter().(outboundgroup.ProxyGroup); ok {
				state[name] = desktopGroupState{Now: group.Now(), Delay: desktopDelay(proxy, uint16(limit))}
			}
		}
		result["groups"] = state
		render.JSON(w, r, result)
		return
	}
	groups := make(map[string]C.Proxy)
	delays := make(map[string]uint16)
	recordDelay := func(proxy C.Proxy) {
		if d := desktopDelay(proxy, uint16(limit)); d > 0 {
			delays[proxy.Name()] = d
		}
	}
	proxies := tunnel.Proxies()
	for name, proxy := range proxies {
		if _, ok := proxy.Adapter().(outboundgroup.ProxyGroup); ok {
			groups[name] = proxy
		} else {
			recordDelay(proxy)
		}
	}
	type entry struct {
		Name  string   `json:"name"`
		Nodes []string `json:"nodes"`
	}
	sources := tunnel.Providers()
	providers := make([]entry, 0, len(sources))
	seen := make(map[string]bool)
	for _, name := range slices.Sorted(maps.Keys(sources)) {
		if name == "default" {
			continue
		}
		source := sources[name]
		nodes := source.Proxies()
		names := make([]string, 0, len(nodes))
		for _, proxy := range nodes {
			key := proxy.Name()
			// A top-level proxy wins a name collision, then the first
			// provider in stable name order. All probe types use this rule.
			if _, exists := proxies[key]; exists || seen[key] {
				continue
			}
			names = append(names, key)
			seen[key] = true
			recordDelay(proxy)
		}
		if len(names) != 0 {
			providers = append(providers, entry{name, names})
		}
	}
	result["groups"], result["delays"], result["providers"] = groups, delays, providers
	render.JSON(w, r, result)
}

func getDesktopHTTPProviders(w http.ResponseWriter, r *http.Request) {
	var names []string
	for name, source := range tunnel.Providers() {
		if name != "default" && source.VehicleType() == P.HTTP {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	render.JSON(w, r, render.M{"names": names})
}
