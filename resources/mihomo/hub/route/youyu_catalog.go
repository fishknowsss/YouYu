// SPDX-License-Identifier: GPL-3.0-only
// One authenticated reading for the desktop. Do not serialize every proxy,
// health-check history and subscription metadata just to render the node list.
package route

import (
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"slices"
	"strconv"

	"github.com/metacubex/chi/render"
	"github.com/metacubex/http"
	"github.com/metacubex/mihomo/adapter"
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
	if len(history) == 0 {
		return 0
	}
	if d := history[len(history)-1].Delay; d < limit {
		return d
	}
	return 0
}

// URLTest records health even for a manual probe. Use the same outbound
// with isolated history so a partial batch cannot steer live URLTest groups.
func desktopProbeProxy(proxy C.Proxy, version string) C.Proxy {
	if _, group := proxy.Adapter().(outboundgroup.ProxyGroup); group {
		return nil
	}
	if version != "" && version != strconv.FormatUint(desktopProviderVersion(tunnel.ReadDesktopRoutes().Providers), 10) {
		return nil
	}
	return adapter.NewProxy(proxy.Adapter())
}

// Within a loaded configuration the provider set is fixed and setProxies
// only increments each source version. Summing in uint64 avoids traversing
// all nodes or hashing the list. A config replacement invalidates the app's
// entire catalog independently. Zero means no external providers.
func desktopProviderVersion(sources map[string]P.ProxyProvider) uint64 {
	var version uint64
	for name, source := range sources {
		if name != "default" && source.VehicleType() != P.Compatible {
			version += 1 + uint64(source.Version())
		}
	}
	return version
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
	routes := tunnel.ReadDesktopRoutes()
	// A selection with pins needs the full groups and old traffic totals
	// together, but not a second copy of the providers or node history.
	if query.Get("groups") == "1" {
		result["groups"] = routes.Groups
		render.JSON(w, r, result)
		return
	}
	sources := routes.Providers
	var revision uint64
	stateOnly := query.Get("state") == "1"
	if !stateOnly {
		// Read before serializing membership. A concurrent update invalidates
		// this stamp on the next request, never the other way round.
		revision = desktopProviderVersion(sources)
		if revision != 0 {
			result["providerVersion"] = revision
			stateOnly = query.Get("ifProviders") == strconv.FormatUint(revision, 10)
		}
	}
	if stateOnly {
		// Reuse membership only, never selection or automatic group state.
		state := make(map[string]desktopGroupState)
		for name, proxy := range routes.Groups {
			if group, ok := proxy.Adapter().(outboundgroup.ProxyGroup); ok {
				state[name] = desktopGroupState{Now: group.Now(), Delay: desktopDelay(proxy, uint16(limit))}
			}
		}
		if revision != 0 {
			if after := desktopProviderVersion(sources); after != revision {
				result["providerVersion"] = after
				state = nil
			}
		}
		if state != nil {
			result["groups"] = state
			render.JSON(w, r, result)
			return
		}
	}
	groups := make(map[string]C.Proxy)
	delays := make(map[string]uint16)
	recordDelay := func(proxy C.Proxy) {
		if d := desktopDelay(proxy, uint16(limit)); d > 0 {
			delays[proxy.Name()] = d
		}
	}
	proxies := routes.Proxies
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
	providers := make([]entry, 0, len(sources))
	// Only the full catalog carries a provider-set digest. Never export
	// upstream addresses or credentials to the desktop.
	identity := sha256.New()
	seen := make(map[string]bool)
	for _, name := range slices.Sorted(maps.Keys(sources)) {
		if name == "default" {
			continue
		}
		source := sources[name]
		// Options such as TLS can change without changing a node's name or address.
		if fetched, ok := source.(interface{ DesktopContentHash() []byte }); ok {
			identity.Write([]byte(name + "\x00"))
			identity.Write(fetched.DesktopContentHash())
		}
		nodes := source.Proxies()
		names := make([]string, 0, len(nodes))
		for _, proxy := range nodes {
			key := proxy.Name()
			// A top-level proxy wins a name collision, then the first
			// provider in stable name order. All probe types use this rule.
			if _, exists := proxies[key]; exists || seen[key] {
				continue
			}
			identity.Write([]byte(name + "\x00" + key + "\x00" + proxy.Type().String() + "\x00" + proxy.Addr() + "\x00"))
			names = append(names, key)
			seen[key] = true
			recordDelay(proxy)
		}
		if len(names) != 0 {
			providers = append(providers, entry{name, names})
		}
	}
	if revision != 0 {
		result["providerIdentity"] = hex.EncodeToString(identity.Sum(nil))
	}
	result["groups"], result["delays"], result["providers"] = groups, delays, providers
	render.JSON(w, r, result)
}

func getDesktopHTTPProviders(w http.ResponseWriter, r *http.Request) {
	var names []string
	for name, source := range tunnel.ReadDesktopRoutes().Providers {
		if name != "default" && source.VehicleType() == P.HTTP {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	render.JSON(w, r, render.M{"names": names})
}
