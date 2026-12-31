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
