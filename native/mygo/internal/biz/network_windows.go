package biz

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func uplinkSource(row *windows.MibUnicastIpAddressRow) netip.Addr {
	if row.SkipAsSource != 0 || row.DadState != windows.IpDadStatePreferred {
		return netip.Addr{}
	}
	switch row.Address.Family {
	case windows.AF_INET:
		// SOCKADDR_INET is a union exposed as its largest member.
		return netip.AddrFrom4((*windows.RawSockaddrInet4)(unsafe.Pointer(&row.Address)).Addr)
	case windows.AF_INET6:
		return netip.AddrFrom16(row.Address.Addr)
	}
	return netip.Addr{}
}

// A default route can survive an expired DHCP lease or precede address assignment.
func hasUplinkSource(luid uint64, family uint16, rows []windows.MibUnicastIpAddressRow) bool {
	for i := range rows {
		row := &rows[i]
		if row.InterfaceLuid == luid && row.Address.Family == family && uplinkSource(row).IsGlobalUnicast() {
			return true
		}
	}
	return false
}

// A DHCP change can keep the NIC, network GUID and gateway unchanged.
func uplinkAddresses(luid uint64, rows []windows.MibUnicastIpAddressRow) []string {
	var addresses []string
	for i := range rows {
		row := &rows[i]
		if row.InterfaceLuid != luid {
			continue
		}
		ip := uplinkSource(row)
		if !ip.IsGlobalUnicast() {
			continue
		}
		prefix := netip.PrefixFrom(ip, int(row.OnLinkPrefixLength))
		if ip.Is6() && row.SuffixOrigin == windows.IpSuffixOriginRandom {
			// Rotating privacy addresses on the same prefix are not a handoff.
			prefix = prefix.Masked()
		}
		if prefix.IsValid() {
			addresses = append(addresses, prefix.String())
		}
	}
	slices.Sort(addresses)
	return slices.Compact(addresses)
}

type uplinkChoice struct {
	luid, cost     uint64
	gateway        string
	ipv6, software bool
}

func (c uplinkChoice) better(best uplinkChoice, previous uint64) bool {
	if best.luid == 0 {
		return true
	}
	// Keep IPv4-only upstreams reachable with a single binding.
	if c.ipv6 != best.ipv6 {
		return !c.ipv6
	}
	if c.software != best.software {
		return !c.software
	}
	if c.cost != best.cost {
		return c.cost < best.cost
	}
	if c.luid == best.luid {
		return c.gateway < best.gateway
	}
	if c.luid == previous || best.luid == previous {
		return c.luid == previous && best.luid != previous
	}
	return c.luid < best.luid
}

func eligibleUplink(nic *windows.MibIfRow2, alias string, pppoe func(string) bool) bool {
	if nic.OperStatus != windows.IfOperStatusUp || nic.TunnelType != 0 || nic.InterfaceAndOperStatusFlags&2 != 0 {
		return false
	}
	if valid, err := ValidatePhysicalInterface(alias); err != nil || valid != alias {
		return false
	}
	desc := strings.ToLower(windows.UTF16ToString(nic.Description[:]))
	if tunnelIfaceRe.MatchString(desc) || strings.Contains(desc, "tap-windows") {
		return false
	}
	switch nic.Type {
	case windows.IF_TYPE_PPP:
		return pppoe(alias)
	case windows.IF_TYPE_ETHERNET_CSMACD, windows.IF_TYPE_IEEE80211, 243, 244:
		if nic.Type == windows.IF_TYPE_ETHERNET_CSMACD {
			switch {
			case strings.HasPrefix(desc, "hyper-v virtual ethernet adapter"), strings.HasPrefix(desc, "hyper-v 虚拟以太网适配器"):
				lower := strings.ToLower(alias)
				if name, ok := strings.CutPrefix(lower, "vethernet ("); ok {
					return strings.HasSuffix(name, ")") && !strings.Contains(name, "default switch") && !strings.Contains(name, "默认交换机") && !isVirtualLANInterface(name)
				}
				return !isVirtualLANInterface(alias)
			case strings.HasPrefix(desc, "vmware vmxnet3 ethernet adapter"), strings.HasPrefix(desc, "microsoft hyper-v network adapter"):
				return !isVirtualLANInterface(alias)
			}
		}
		if isVirtualLANInterface(desc) {
			return false
		}
		return nic.InterfaceAndOperStatusFlags&1 != 0 || !isVirtualLANInterface(alias)
	}
	return false
}

// RASCONNW through Vista's luid, packed on four-byte boundaries.
type rasConnection struct {
	size       uint32
	handle     [2]uint32
	entry      [257]uint16
	deviceType [17]uint16
	device     [129]uint16
	phonebook  [260]uint16
	subEntry   uint32
	guid       windows.GUID
	flags      uint32
	luid       [2]uint32
}

var rasEnumConnections = windows.NewLazySystemDLL("rasapi32.dll").NewProc("RasEnumConnectionsW")

func activePPPoE(alias string) bool {
	if rasEnumConnections.Find() != nil {
		return false
	}
	entries := make([]rasConnection, 16)
	entries[0].size = uint32(unsafe.Sizeof(entries[0]))
	size := uint32(len(entries)) * entries[0].size
	var count uint32
	code, _, _ := rasEnumConnections.Call(uintptr(unsafe.Pointer(&entries[0])), uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)))
	if code != 0 || count > uint32(len(entries)) {
		return false
	}
	for i := range entries[:count] {
		r := &entries[i]
		if strings.EqualFold(windows.UTF16ToString(r.entry[:]), alias) && strings.EqualFold(windows.UTF16ToString(r.deviceType[:]), "PPPoE") {
			return true
		}
	}
	return false
}

// Read local routing and address tables without a connectivity probe.
func (p *windowsPlatformAdapter) defaultUplink() (name, signature string, err error) {
	var table *windows.MibIpForwardTable2
	if err = windows.GetIpForwardTable2(windows.AF_UNSPEC, &table); err != nil {
		return
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	var addresses *windows.MibUnicastIpAddressTable
	if err = windows.GetUnicastIpAddressTable(windows.AF_UNSPEC, &addresses); err != nil {
		return
	}
	defer windows.FreeMibTable(unsafe.Pointer(addresses))
	rows := unsafe.Slice(&addresses.Table[0], addresses.NumEntries)
	var best uplinkChoice
	previous := atomic.LoadUint64(&p.lastUplink)
	for _, route := range table.Rows() {
		if route.Loopback != 0 || route.DestinationPrefix.PrefixLength != 0 || route.ValidLifetime == 0 {
			continue
		}
		nic := windows.MibIfRow2{InterfaceLuid: route.InterfaceLuid}
		family := route.DestinationPrefix.Prefix.Family
		if !hasUplinkSource(route.InterfaceLuid, family, rows) || windows.GetIfEntry2Ex(windows.MibIfEntryNormalWithoutStatistics, &nic) != nil {
			continue
		}
		alias := windows.UTF16ToString(nic.Alias[:])
		if !eligibleUplink(&nic, alias, activePPPoE) {
			continue
		}
		ip := windows.MibIpInterfaceRow{Family: family, InterfaceLuid: route.InterfaceLuid}
		if windows.GetIpInterfaceEntry(&ip) != nil || ip.Connected == 0 {
			continue
		}
		candidate := uplinkChoice{
			luid:     route.InterfaceLuid,
			gateway:  fmt.Sprint(route.NextHop),
			cost:     uint64(route.Metric) + uint64(ip.Metric),
			ipv6:     family != windows.AF_INET,
			software: nic.InterfaceAndOperStatusFlags&1 == 0 && nic.Type != windows.IF_TYPE_PPP,
		}
		if !candidate.better(best, previous) {
			continue
		}
		name, best = alias, candidate
		signature = fmt.Sprintf("%d/%v/%v", route.InterfaceLuid, nic.NetworkGuid, candidate.gateway)
	}
	if name == "" {
		return "", "[]", errors.New("请先连接可用的物理网络")
	}
	atomic.StoreUint64(&p.lastUplink, best.luid)
	signature += fmt.Sprint(uplinkAddresses(best.luid, rows))
	return
}

// Allocate one callback for the process. Windows callbacks cannot be freed in Go.
var networkListeners sync.Map
var networkChanged = windows.NewCallback(func(_, _, _ uintptr) uintptr {
	networkListeners.Range(func(key, _ any) bool {
		select {
		case key.(chan struct{}) <- struct{}{}:
		default:
		}
		return true
	})
	return 0
})

func (p *windowsPlatformAdapter) WatchNetwork(ctx context.Context, _ string, emit func(string)) error {
	var dns string
	sample := func() {
		name, signature, err := p.defaultUplink()
		if err != nil {
			emit("[]")
			return
		}
		if next, ok := dnsSignature(); ok {
			dns = next
		}
		emit(fmt.Sprintf("{\"uplink\":%q,\"route\":%q,\"dns\":%q}", name, signature, dns))
	}
	registered := false
	defer func() {
		if !registered && ctx.Err() == nil {
			sample()
		}
	}()
	events := make(chan struct{}, 1)
	networkListeners.Store(events, true)
	defer networkListeners.Delete(events)
	var routes, interfaces, addresses windows.Handle
	if err := windows.NotifyRouteChange2(windows.AF_UNSPEC, networkChanged, nil, false, &routes); err != nil {
		return err
	}
	defer windows.CancelMibChangeNotify2(routes)
	if err := windows.NotifyIpInterfaceChange(windows.AF_UNSPEC, networkChanged, nil, false, &interfaces); err != nil {
		return err
	}
	defer windows.CancelMibChangeNotify2(interfaces)
	if err := windows.NotifyUnicastIpAddressChange(windows.AF_UNSPEC, networkChanged, nil, false, &addresses); err != nil {
		return err
	}
	defer windows.CancelMibChangeNotify2(addresses)
	registered = true
	sample()
	sampleNetworkChanges(ctx, events, sample)
	return nil
}

func sampleNetworkChanges(ctx context.Context, events <-chan struct{}, sample func()) {
	// Notifications can be lost during a driver reset or DHCP handoff.
	audit := time.NewTicker(30 * time.Second)
	defer audit.Stop()
	var stable, limit <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-events:
			if limit == nil {
				limit = time.After(3 * time.Second)
			}
			stable = time.After(750 * time.Millisecond)
			continue
		case <-audit.C:
			if stable != nil {
				continue
			}
		case <-stable:
			stable, limit = nil, nil
		case <-limit:
			// The last notification can precede DHCP completion. Keep the
			// final quiet-period reading even after a forced sample.
			limit = nil
		}
		if ctx.Err() == nil {
			sample()
		}
	}
}

// Changing only DNS need not produce a route notification. Match the
// core's server discovery without retaining addresses in the event.
func dnsSignature() (string, bool) {
	const flags = windows.GAA_FLAG_SKIP_UNICAST | windows.GAA_FLAG_SKIP_ANYCAST | windows.GAA_FLAG_SKIP_MULTICAST | windows.GAA_FLAG_SKIP_FRIENDLY_NAME | windows.GAA_FLAG_INCLUDE_GATEWAYS
	size := uint32(15 << 10)
	for i := 0; i < 3 && size > 0 && size <= 4<<20; i++ {
		buf := make([]byte, size)
		head := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, flags, 0, head, &size)
		if errors.Is(err, windows.ERROR_BUFFER_OVERFLOW) {
			continue
		}
		if err != nil {
			return "", false
		}
		var servers []string
		for nic := head; nic != nil; nic = nic.Next {
			if nic.OperStatus != windows.IfOperStatusUp || nic.FirstGatewayAddress == nil {
				continue
			}
			for ns := nic.FirstDnsServerAddress; ns != nil; ns = ns.Next {
				if ns.Address.Sockaddr != nil {
					servers = append(servers, fmt.Sprintf("%d/%s", nic.Luid, ns.Address.IP()))
				}
			}
		}
		slices.Sort(servers)
		return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(servers, ",")))), true
	}
	return "", false
}

var bestRoute = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetBestRoute2")

// Ask the local route table only. Never use a route through the TUN as
// evidence that a proxy server should be dialled through that same TUN.
func (*windowsPlatformAdapter) routeForTarget(ip netip.Addr, bound string) string {
	if !ip.IsValid() || bestRoute.Find() != nil {
		return "路由未知"
	}
	dest := windows.RawSockaddrInet6{Family: windows.AF_INET6, Addr: ip.As16()}
	if ip.Is4() {
		*(*windows.RawSockaddrInet4)(unsafe.Pointer(&dest)) = windows.RawSockaddrInet4{Family: windows.AF_INET, Addr: ip.As4()}
	}
	query := func(index uint32) (windows.MibIpForwardRow2, bool) {
		var route windows.MibIpForwardRow2
		var source windows.RawSockaddrInet6
		code, _, _ := bestRoute.Call(0, uintptr(index), 0, uintptr(unsafe.Pointer(&dest)), 0, uintptr(unsafe.Pointer(&route)), uintptr(unsafe.Pointer(&source)))
		return route, code == 0 && source.Family == dest.Family
	}
	route, ok := query(0)
	if bound == "" {
		if ok {
			return "未绑定，系统有路由"
		}
		return "未绑定，路由未知"
	}
	nic, err := net.InterfaceByName(bound)
	if err != nil {
		return "原绑定网卡不可用"
	}
	if _, valid := query(uint32(nic.Index)); !valid {
		return "绑定网卡未查到该地址族的可用路由"
	}
	if !ok {
		return "绑定网卡有路由，系统首选未知"
	}
	if route.InterfaceIndex == uint32(nic.Index) {
		return "系统目标路由与绑定一致"
	}
	if other, err := net.InterfaceByIndex(int(route.InterfaceIndex)); err == nil && tunnelIfaceRe.MatchString(other.Name) {
		return "系统目标路由指向隧道，绑定网卡另有路由"
	}
	return "系统目标路由与绑定不同，绑定网卡另有路由"
}
