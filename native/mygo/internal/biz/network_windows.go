package biz

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"sync"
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

// Read local routing and address tables without a connectivity probe.
func defaultUplink() (name, signature string, err error) {
	var table *windows.MibIpForwardTable2
	if err = windows.GetIpForwardTable2(windows.AF_UNSPEC, &table); err != nil {
		return
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	var addresses *windows.MibUnicastIpAddressTable
	var rows []windows.MibUnicastIpAddressRow
	if windows.GetUnicastIpAddressTable(windows.AF_UNSPEC, &addresses) == nil {
		defer windows.FreeMibTable(unsafe.Pointer(addresses))
		rows = unsafe.Slice(&addresses.Table[0], addresses.NumEntries)
	}
	best := ^uint64(0)
	var luid uint64
	for _, route := range table.Rows() {
		if route.Loopback != 0 || route.DestinationPrefix.PrefixLength != 0 || route.ValidLifetime == 0 {
			continue
		}
		nic := windows.MibIfRow2{InterfaceLuid: route.InterfaceLuid}
		if windows.GetIfEntry2Ex(windows.MibIfEntryNormalWithoutStatistics, &nic) != nil || nic.OperStatus != windows.IfOperStatusUp {
			continue
		}
		if nic.TunnelType != 0 || nic.InterfaceAndOperStatusFlags&0x02 != 0 {
			continue
		}
		switch nic.Type {
		case windows.IF_TYPE_ETHERNET_CSMACD, windows.IF_TYPE_IEEE80211, 243, 244: // Ethernet, Wi-Fi, WWAN
		default:
			continue
		}
		alias := windows.UTF16ToString(nic.Alias[:])
		if isVirtualLANInterface(alias) {
			continue
		}
		if _, invalid := ValidatePhysicalInterface(alias); invalid != nil {
			continue
		}
		family := route.DestinationPrefix.Prefix.Family
		if rows != nil && !hasUplinkSource(route.InterfaceLuid, family, rows) {
			continue
		}
		ip := windows.MibIpInterfaceRow{Family: family, InterfaceLuid: route.InterfaceLuid}
		if windows.GetIpInterfaceEntry(&ip) != nil || ip.Connected == 0 {
			continue
		}
		score := uint64(route.Metric) + uint64(ip.Metric)
		if nic.InterfaceAndOperStatusFlags&0x01 == 0 { // prefer hardware NICs over software virtual adapters
			score += 1 << 44
		}
		if family != windows.AF_INET {
			score += 1 << 40
		}
		if score >= best {
			continue
		}
		name, best, luid = alias, score, route.InterfaceLuid
		signature = fmt.Sprintf("%d/%v/%v", route.InterfaceLuid, nic.NetworkGuid, route.NextHop)
	}
	if name == "" {
		return "", "[]", errors.New("请先连接可用的物理网络")
	}
	if rows != nil {
		signature += fmt.Sprint(uplinkAddresses(luid, rows))
	}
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

func (*windowsPlatformAdapter) WatchNetwork(ctx context.Context, _ string, emit func(string)) error {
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
	sample := func() {
		name, signature, err := defaultUplink()
		if err != nil {
			emit("[]")
			return
		}
		emit(fmt.Sprintf(`{"uplink":%q,"route":%q}`, name, signature))
	}
	sample()
	sampleNetworkChanges(ctx, events, sample)
	return nil
}

func sampleNetworkChanges(ctx context.Context, events <-chan struct{}, sample func()) {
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
