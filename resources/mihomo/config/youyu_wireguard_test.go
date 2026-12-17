// SPDX-License-Identifier: GPL-3.0-only
package config

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net"
	"net/netip"
	"testing"
	"time"

	"github.com/metacubex/mihomo/adapter/outbound"
	N "github.com/metacubex/mihomo/common/net"
	C "github.com/metacubex/mihomo/constant"
)

// Both sockets must be reserved before either outbound knows its peer port.
// Only the outer socket is supplied. Mihomo handles the real WireGuard
// handshake, encryption and both userspace network stacks.
type loopbackPeer struct {
	*net.UDPConn
	remote *net.UDPAddr
}

func (p loopbackPeer) RemoteAddr() net.Addr        { return p.remote }
func (p loopbackPeer) Write(b []byte) (int, error) { return p.WriteToUDP(b, p.remote) }

func (p loopbackPeer) DialContext(_ context.Context, network, address string) (net.Conn, error) {
	if network != "udp" || address != p.remote.String() {
		return nil, errors.New("unexpected WireGuard endpoint")
	}
	return p, nil
}

func (loopbackPeer) ListenPacket(context.Context, string, string, netip.AddrPort) (net.PacketConn, error) {
	return nil, errors.New("unexpected listener")
}

func TestYouYuWireGuard(t *testing.T) {
	var sockets [2]*net.UDPConn
	var keys [2]*ecdh.PrivateKey
	for i := range sockets {
		sock, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		defer sock.Close()
		sockets[i] = sock
		keys[i], err = ecdh.X25519().GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
	}
	ips := [2]string{"10.23.0.1", "10.23.0.2"}
	var inner [2]C.PacketConn
	for i, sock := range sockets {
		other := 1 - i
		peer := sockets[other].LocalAddr().(*net.UDPAddr)
		client, err := outbound.NewWireGuard(outbound.WireGuardOption{
			BasicOption: outbound.BasicOption{DialerForAPI: loopbackPeer{sock, peer}},
			WireGuardPeerOption: outbound.WireGuardPeerOption{
				Server: peer.IP.String(), Port: peer.Port, PublicKey: base64.StdEncoding.EncodeToString(keys[other].PublicKey().Bytes()),
			},
			Name: ips[i], Ip: ips[i], UDP: true, Workers: 1, PrivateKey: base64.StdEncoding.EncodeToString(keys[i].Bytes()),
		})
		if err != nil {
			t.Fatal(err)
		}
		defer client.Close()
		pc, err := client.ListenPacketContext(t.Context(), &C.Metadata{NetWork: C.UDP, DstIP: netip.MustParseAddr(ips[other]), DstPort: 1234})
		if err != nil {
			t.Fatal(err)
		}
		defer pc.Close()
		if err := pc.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		inner[i] = pc
	}
	// Send immediately on the last-created outbound. Waiting or sending a
	// warm-up packet would hide the asynchronous device startup race.
	for i, msg := range []string{"request", "reply"} {
		from, to := inner[1-i], inner[i]
		if _, err := from.WriteTo([]byte(msg), to.LocalAddr().(N.CustomAddr).RawAddr()); err != nil {
			t.Fatal(err)
		}
		var buf [64]byte
		n, addr, err := to.ReadFrom(buf[:])
		if err != nil || addr.String() != from.LocalAddr().(N.CustomAddr).RawAddr().String() || string(buf[:n]) != msg {
			t.Fatal("WireGuard round trip failed", i, err)
		}
	}
}
