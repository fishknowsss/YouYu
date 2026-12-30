package biz

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Read only default routes. No DNS query, socket or connectivity probe is made.
func defaultUplink() (name, signature string, err error) {
	var table *windows.MibIpForwardTable2
	if err = windows.GetIpForwardTable2(windows.AF_UNSPEC, &table); err != nil {
		return
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	best := ^uint64(0)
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
		family := route.NextHop.Family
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
		name, best = alias, score
		signature = fmt.Sprintf("%d/%v/%v", route.InterfaceLuid, nic.NetworkGuid, route.NextHop)
	}
	if name == "" {
		return "", "[]", errors.New("请先连接可用的物理网络")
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
	var routes, interfaces windows.Handle
	if err := windows.NotifyRouteChange2(windows.AF_UNSPEC, networkChanged, nil, false, &routes); err != nil {
		return err
	}
	defer windows.CancelMibChangeNotify2(routes)
	if err := windows.NotifyIpInterfaceChange(windows.AF_UNSPEC, networkChanged, nil, false, &interfaces); err != nil {
		return err
	}
	defer windows.CancelMibChangeNotify2(interfaces)
	sample := func() {
		name, signature, err := defaultUplink()
		if err != nil {
			emit("[]")
			return
		}
		emit(fmt.Sprintf(`{"uplink":%q,"route":%q}`, name, signature))
	}
	sample()
	var timer *time.Timer
	var stable <-chan time.Time
	defer func() {
		if timer != nil {
			timer.Stop()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-events:
			if timer == nil {
				timer = time.NewTimer(750 * time.Millisecond)
			} else {
				timer.Reset(750 * time.Millisecond)
			}
			stable = timer.C
		case <-stable:
			stable = nil
			sample()
		}
	}
}
