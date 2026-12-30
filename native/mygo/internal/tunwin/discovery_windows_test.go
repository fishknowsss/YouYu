package tunwin

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	"unsafe"

	"github.com/metacubex/gvisor/pkg/tcpip"
	"github.com/metacubex/gvisor/pkg/tcpip/adapters/gonet"
	"github.com/metacubex/gvisor/pkg/tcpip/link/channel"
	"github.com/metacubex/gvisor/pkg/tcpip/link/pipe"
	"github.com/metacubex/gvisor/pkg/tcpip/network/ipv4"
	"github.com/metacubex/gvisor/pkg/tcpip/stack"
	"github.com/metacubex/gvisor/pkg/tcpip/transport/tcp"
	"github.com/metacubex/gvisor/pkg/tcpip/transport/udp"
	"golang.org/x/sys/windows"
)

func discoveryRoute(luid uint64, cidr string) windows.MibIpForwardRow2 {
	ip, network, _ := net.ParseCIDR(cidr)
	bits, _ := network.Mask.Size()
	r := windows.MibIpForwardRow2{InterfaceLuid: luid, Protocol: windows.MIB_IPPROTO_LOCAL, Metric: 256}
	p := &r.DestinationPrefix
	p.PrefixLength = uint8(bits)
	if v4 := ip.To4(); v4 != nil {
		p.Prefix.Family = windows.AF_INET
		copy((*windows.RawSockaddrInet4)(unsafe.Pointer(&p.Prefix)).Addr[:], v4)
	} else {
		p.Prefix.Family = windows.AF_INET6
		copy((*windows.RawSockaddrInet6)(unsafe.Pointer(&p.Prefix)).Addr[:], ip)
	}
	return r
}

func TestDiscoveryRouteOwnership(t *testing.T) {
	rows := []windows.MibIpForwardRow2{
		discoveryRoute(1, "224.0.0.0/4"), discoveryRoute(2, "198.18.0.0/16"), discoveryRoute(2, "0.0.0.0/0"),
		discoveryRoute(2, "224.0.0.0/4"), discoveryRoute(2, "239.255.255.250/32"),
		discoveryRoute(2, "255.255.255.255/32"), discoveryRoute(2, "ff00::/8"), discoveryRoute(2, "224.0.0.0/4"),
	}
	rows[3].Protocol = windows.MIB_IPPROTO_NETMGMT
	var count int
	denied := errors.New("denied")
	if err := lowerDiscoveryPriority(rows, 2, func(r *windows.MibIpForwardRow2) error {
		want := rows[5+count]
		if r.Metric <= want.Metric {
			t.Fatal("did not lower preference")
		}
		want.Metric = r.Metric
		if *r != want {
			t.Fatal("modified unrelated route or field")
		}
		count++
		if count == 1 {
			return denied
		}
		return nil
	}); err != denied || count != 3 {
		t.Fatal(err, count)
	}
}

// Windows route selection is modeled. From the chosen NIC onwards these are
// actual IP packets on two isolated stacks. No host route or socket is used
// for the simulated device.
func TestLANDeviceContinuity(t *testing.T) {
	const lan, tun = 1, 2
	newHost := func() *stack.Stack {
		s := stack.New(stack.Options{
			NetworkProtocols:   []stack.NetworkProtocolFactory{ipv4.NewProtocol},
			TransportProtocols: []stack.TransportProtocolFactory{tcp.NewProtocol, udp.NewProtocol},
		})
		t.Cleanup(s.Destroy)
		return s
	}
	pc, device := newHost(), newHost()
	attach := func(host *stack.Stack, id tcpip.NICID, ep stack.LinkEndpoint, ip [4]byte) tcpip.AddressWithPrefix {
		a := tcpip.AddressWithPrefix{Address: tcpip.AddrFrom4(ip), PrefixLen: 24}
		if err := host.CreateNIC(id, ep); err != nil {
			t.Fatal(err)
		}
		if err := host.AddProtocolAddress(id, tcpip.ProtocolAddress{Protocol: ipv4.ProtocolNumber, AddressWithPrefix: a}, stack.AddressProperties{}); err != nil {
			t.Fatal(err)
		}
		return a
	}
	left, right := pipe.New("", "", 1500)
	local := attach(pc, lan, left, [4]byte{192, 168, 72, 10})
	printer := attach(device, lan, right, [4]byte{192, 168, 72, 90})
	capture := channel.New(16, 1500, "")
	attach(pc, tun, capture, [4]byte{198, 18, 0, 1})
	multi := (tcpip.AddressWithPrefix{Address: tcpip.AddrFrom4([4]byte{224}), PrefixLen: 4}).Subnet()
	setRoutes := func(host *stack.Stack, id tcpip.NICID) {
		routes := []tcpip.Route{{Destination: local.Subnet(), NIC: lan}, {Destination: multi, NIC: id}}
		if host == pc {
			routes = append(routes, tcpip.Route{Destination: (tcpip.AddressWithPrefix{Address: tcpip.AddrFrom4([4]byte{})}).Subnet(), NIC: tun})
		}
		host.SetRouteTable(routes)
	}
	setRoutes(device, lan)
	rows := []windows.MibIpForwardRow2{discoveryRoute(lan, "224.0.0.0/4"), discoveryRoute(tun, "224.0.0.0/4")}
	selectNIC := func() tcpip.NICID {
		if rows[1].Metric+1 < rows[0].Metric+35 {
			return tun
		}
		return lan
	}
	setRoutes(pc, selectNIC())
	group := net.IPv4(239, 255, 255, 250).To4()
	for _, host := range []*stack.Stack{pc, device} {
		if err := host.JoinGroup(ipv4.ProtocolNumber, lan, tcpip.AddrFrom4Slice(group)); err != nil {
			t.Fatal(err)
		}
	}
	listen := func(s *stack.Stack, port uint16) net.PacketConn {
		sock, err := gonet.DialUDP(s, &tcpip.FullAddress{Port: port}, nil, ipv4.ProtocolNumber)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { sock.Close() })
		return sock
	}
	send := func(sock net.PacketConn, addr net.Addr, msg string) {
		if _, err := sock.WriteTo([]byte(msg), addr); err != nil {
			t.Fatal(err)
		}
	}
	receive := func(sock net.PacketConn, msg string) net.Addr {
		sock.SetReadDeadline(time.Now().Add(3 * time.Second))
		var data [512]byte
		n, addr, err := sock.ReadFrom(data[:])
		if err != nil || string(data[:n]) != msg {
			t.Fatalf("discovery %q: %v", data[:n], err)
		}
		return addr
	}
	search := &net.UDPAddr{IP: group, Port: 2021}
	const probe = "M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:2021\r\nST: urn:bambulab-com:device:3dprinter:1\r\n\r\n"
	client, server := listen(pc, 0), listen(device, 2021)
	send(client, search, probe)
	if capture.NumQueued() != 1 {
		t.Fatal("failed to reproduce misrouted multicast")
	}
	capture.Drain()
	if err := lowerDiscoveryPriority(rows, tun, func(r *windows.MibIpForwardRow2) error { rows[1] = *r; return nil }); err != nil {
		t.Fatal(err)
	}
	setRoutes(pc, selectNIC())
	send(client, search, probe)
	from := receive(server, probe)
	if !from.(*net.UDPAddr).IP.Equal(net.IPv4(192, 168, 72, 10)) {
		t.Fatal(from)
	}
	const reply = "HTTP/1.1 200 OK\r\nLocation: 192.168.72.90\r\n\r\n"
	send(server, from, reply)
	receive(client, reply)
	notices := listen(pc, 1990)
	const notify = "NOTIFY * HTTP/1.1\r\nLocation: 192.168.72.90\r\n\r\n"
	send(server, &net.UDPAddr{IP: group, Port: 1990}, notify)
	receive(notices, notify)
	exerciseDeviceTLS(t, pc, device, printer.Address)
	if capture.NumQueued() != 0 {
		t.Fatal("LAN traffic reached TUN")
	}
	send(client, &net.UDPAddr{IP: net.IPv4(203, 0, 113, 10), Port: 443}, "control")
	if capture.NumQueued() != 1 {
		t.Fatal("unrelated traffic bypassed TUN")
	}
	capture.Drain()
}

func exerciseDeviceTLS(t *testing.T, pc, device *stack.Stack, ip tcpip.Address) {
	cert := httptest.NewTLSServer(nil)
	defer cert.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	connect := func(port uint16) (net.Conn, net.Conn) {
		addr := tcpip.FullAddress{Addr: ip, Port: port}
		l, err := gonet.ListenTCP(device, addr, ipv4.ProtocolNumber)
		if err != nil {
			t.Fatal(err)
		}
		defer l.Close()
		raw, err := gonet.DialContextTCP(ctx, pc, addr, ipv4.ProtocolNumber)
		if err != nil {
			t.Fatal(port, err)
		}
		t.Cleanup(func() { raw.Close() })
		peer, err := l.Accept()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { peer.Close() })
		deadline, _ := ctx.Deadline()
		raw.SetDeadline(deadline)
		peer.SetDeadline(deadline)
		cfg := cert.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
		cfg.ServerName = "example.com"
		return tls.Client(raw, cfg), tls.Server(peer, cert.TLS)
	}
	exchange := func(src, dst net.Conn, data []byte) {
		t.Helper()
		done := make(chan error, 1)
		go func() { _, err := src.Write(data); done <- err }()
		got := make([]byte, len(data))
		if _, err := io.ReadFull(dst, got); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil || !bytes.Equal(got, data) {
			t.Fatal("TLS payload", err)
		}
	}
	app, broker := connect(8883)
	exchange(app, broker, []byte("\x10\x0f\x00\x04MQTT\x04\x02\x00\x3c\x00\x03app"))
	exchange(broker, app, []byte{0x20, 2, 0, 0})
	ftp, control := connect(990)
	exchange(ftp, control, []byte("EPSV\r\n"))
	exchange(control, ftp, []byte("229 Entering Extended Passive Mode (|||50000|)\r\n"))
	data, sink := connect(50000)
	exchange(ftp, control, []byte("STOR test.3mf\r\n"))
	exchange(data, sink, bytes.Repeat([]byte("test-layer"), 32768))
	exchange(control, ftp, []byte("226 Transfer complete\r\n"))
	exchange(app, broker, []byte{0xc0, 0})
	exchange(broker, app, []byte{0xd0, 0})
}
