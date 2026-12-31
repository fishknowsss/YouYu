package biz

import (
	"context"
	"net/netip"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestWindowsUplinkAddressChanges(t *testing.T) {
	address := func(last byte) windows.MibUnicastIpAddressRow {
		row := windows.MibUnicastIpAddressRow{InterfaceLuid: 9, DadState: windows.IpDadStatePreferred, OnLinkPrefixLength: 24}
		*(*windows.RawSockaddrInet4)(unsafe.Pointer(&row.Address)) = windows.RawSockaddrInet4{Family: windows.AF_INET, Addr: [4]byte{192, 168, 1, last}}
		return row
	}
	v4, v6 := address(41), address(42)
	v6.Address = windows.RawSockaddrInet6{Family: windows.AF_INET6, Addr: netip.MustParseAddr("2001:db8:1::7").As16()}
	v6.OnLinkPrefixLength, v6.SuffixOrigin = 64, windows.IpSuffixOriginRandom
	rows := []windows.MibUnicastIpAddressRow{v4, v6}
	before := uplinkAddresses(9, rows)
	if !slices.Equal(before, []string{"192.168.1.41/24", "2001:db8:1::/64"}) {
		t.Fatal(before)
	}
	other, tentative, ignored, rotated := address(1), address(2), address(3), v6
	other.InterfaceLuid = 10
	tentative.DadState = windows.IpDadStateTentative
	ignored.SkipAsSource = 1
	rotated.Address.Addr[15]++
	rows = []windows.MibUnicastIpAddressRow{rotated, other, ignored, tentative, v4}
	if !slices.Equal(before, uplinkAddresses(9, rows)) {
		t.Fatal("unrelated address changes triggered a handoff")
	}
	rows[4] = address(42)
	if slices.Equal(before, uplinkAddresses(9, rows)) {
		t.Fatal("missed a new DHCP address on the same network")
	}
	linkLocal := address(33)
	(*windows.RawSockaddrInet4)(unsafe.Pointer(&linkLocal.Address)).Addr = [4]byte{169, 254, 1, 33}
	rows[4] = linkLocal
	if hasUplinkSource(9, windows.AF_INET, rows) || !hasUplinkSource(9, windows.AF_INET6, rows) || !hasUplinkSource(10, windows.AF_INET, rows) {
		t.Fatal("selected IPv4 egress without a usable source address")
	}
}

func TestWindowsNetworkChangeBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		events := make(chan struct{})
		var samples atomic.Int32
		go sampleNetworkChanges(ctx, events, func() { samples.Add(1) })
		for range 8 {
			events <- struct{}{}
			time.Sleep(450 * time.Millisecond)
		}
		synctest.Wait()
		if got := samples.Load(); got != 1 {
			t.Fatal("continuous changes postponed or repeated sampling", got)
		}
		time.Sleep(400 * time.Millisecond)
		synctest.Wait()
		if got := samples.Load(); got != 2 {
			t.Fatal("missed final stable route", got)
		}
		events <- struct{}{}
		cancel()
		time.Sleep(4 * time.Second)
		synctest.Wait()
		if samples.Load() != 2 {
			t.Fatal("sampled after stop")
		}
	})
}

func TestWindowsNetworkChangeAfterDeadline(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		events := make(chan struct{})
		var samples atomic.Int32
		go sampleNetworkChanges(ctx, events, func() { samples.Add(1) })
		for range 6 {
			events <- struct{}{}
			time.Sleep(500 * time.Millisecond)
		}
		synctest.Wait()
		if samples.Load() != 1 {
			t.Fatal("missed forced route sample")
		}
		time.Sleep(300 * time.Millisecond)
		synctest.Wait()
		if samples.Load() != 2 {
			t.Fatal("missed stable addresses after forced route sample")
		}
	})
}

func TestWindowsUplinkSelection(t *testing.T) {
	nic := windows.MibIfRow2{Type: windows.IF_TYPE_ETHERNET_CSMACD, OperStatus: windows.IfOperStatusUp, InterfaceAndOperStatusFlags: 1}
	allowed := func(a string) bool {
		return eligibleUplink(&nic, a, func(alias string) bool { return alias == "Broadband" })
	}
	if !allowed("Office_WSLab") || !allowed("Wi-Fi @ Home") || allowed("YouYu") || allowed("Wi-Fi\nnext") {
		t.Fatal("hardware alias validation")
	}
	nic.InterfaceAndOperStatusFlags = 0
	if allowed("vEthernet (External)") {
		t.Fatal("unverified external switch")
	}
	copy(nic.Description[:], windows.StringToUTF16("Hyper-V Virtual Ethernet Adapter #2"))
	if !allowed("vEthernet (External)") || allowed("vEthernet (WSL)") || allowed("vEthernet (Default Switch)") {
		t.Fatal("switch classification")
	}
	for _, guest := range []string{"Hyper-V Virtual Ethernet Adapter", "VMware VMXNET3 Ethernet Adapter", "Microsoft Hyper-V Network Adapter"} {
		clear(nic.Description[:])
		copy(nic.Description[:], windows.StringToUTF16(guest))
		if !allowed("Ethernet") {
			t.Errorf("blocked guest NIC %q", guest)
		}
	}
	clear(nic.Description[:])
	copy(nic.Description[:], windows.StringToUTF16("VMware Virtual Ethernet Adapter for VMnet8"))
	if allowed("Ethernet") {
		t.Fatal("host-only virtual network accepted")
	}
	nic.Type = windows.IF_TYPE_PPP
	if allowed("VPN") || !allowed("Broadband") {
		t.Fatal("PPP without active PPPoE")
	}
	a, b := uplinkChoice{luid: 1, cost: 80}, uplinkChoice{luid: 2, cost: 80}
	if a.better(b, 2) || !b.better(a, 2) || !a.better(b, 0) || b.better(a, 0) {
		t.Fatal("unstable tie")
	}
	first, next := a, a
	first.gateway, next.gateway = "10.0.0.1", "10.0.0.2"
	if !first.better(next, a.luid) || next.better(first, a.luid) {
		t.Fatal("gateway selection depends on row order")
	}
	a.cost--
	if !a.better(b, 2) {
		t.Fatal("old binding defeated cheaper route")
	}
}

func TestWindowsMissedNetworkNotification(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var count atomic.Int32
		go sampleNetworkChanges(ctx, nil, func() { count.Add(1) })
		time.Sleep(31 * time.Second)
		if count.Load() != 1 {
			t.Fatal("no background route check")
		}
	})
}
