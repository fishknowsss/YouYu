// SPDX-License-Identifier: GPL-3.0-only
package tunnel

import (
	C "github.com/metacubex/mihomo/constant"
	P "github.com/metacubex/mihomo/constant/provider"
)

// Top-level maps are replaced, never edited in place. A reader needs a
// consistent generation but must not hold configMux while consulting live
// providers or selecting the current member of an automatic group.
type DesktopRoutes struct {
	Proxies, Groups map[string]C.Proxy
	Providers       map[string]P.ProxyProvider
}

var desktopGroups map[string]C.Proxy
var desktopOwner string

func DesktopOwner() string { configMux.RLock(); defer configMux.RUnlock(); return desktopOwner }

func ReadDesktopRoutes() DesktopRoutes {
	configMux.RLock()
	defer configMux.RUnlock()
	return DesktopRoutes{Proxies: proxies, Groups: desktopGroups, Providers: providers}
}

// outboundgroup itself imports tunnel. Index candidates here and retain
// the controller's full ProxyGroup type check on the much smaller set.
func indexDesktopGroups(all map[string]C.Proxy) map[string]C.Proxy {
	groups := make(map[string]C.Proxy)
	for name, proxy := range all {
		if _, ok := proxy.Adapter().(interface{ Now() string }); ok {
			groups[name] = proxy
		}
	}
	return groups
}
