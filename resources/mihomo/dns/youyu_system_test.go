// SPDX-License-Identifier: GPL-3.0-only
package dns

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	D "github.com/miekg/dns"
)

type testSystemDNS struct {
	code  int
	delay time.Duration
	calls atomic.Int32
}

func (*testSystemDNS) Address() string  { return "fixture" }
func (*testSystemDNS) ResetConnection() {}
func (c *testSystemDNS) ExchangeContext(ctx context.Context, q *D.Msg) (*D.Msg, error) {
	c.calls.Add(1)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(c.delay):
	}
	if c.code < 0 {
		return nil, errors.New("unreachable")
	}
	return new(D.Msg).SetRcode(q, c.code), nil
}

func TestYouYuDirectSystemPriority(t *testing.T) {
	for _, tc := range []struct {
		domain               string
		system, public, want int
		calls                int32
	}{
		{"slow.example.", 0, 3, 0, 0},
		{"negative.example.", 3, 0, 3, 0},
		{"refused.example.", 5, 0, 0, 1},
		{"down.example.", -1, 0, 0, 1},
		{"intranet.corp.", -1, 0, -1, 0},
		{"printer.", -1, 0, -1, 0},
	} {
		t.Run(tc.domain, func(t *testing.T) {
			primary := &testSystemDNS{code: tc.system, delay: 25 * time.Millisecond}
			backup := &testSystemDNS{code: tc.public}
			clients := directClients([]NameServer{{Net: "system"}, {Net: "https"}}, []dnsClient{primary, backup})
			reply, _, err := batchExchange(t.Context(), clients, new(D.Msg).SetQuestion(tc.domain, D.TypeA))
			if (err != nil) != (tc.want < 0) || tc.want >= 0 && (reply == nil || reply.Rcode != tc.want) || backup.calls.Load() != tc.calls {
				t.Fatalf("reply %v, err %v, public calls %d", reply, err, backup.calls.Load())
			}
		})
	}
}

func TestYouYuNetworkDNSFlush(t *testing.T) {
	sys := newSystemClient()
	sys.lastFlush = time.Now()
	sys.dnsClients["192.0.2.1"] = &systemDnsClient{}
	r := NewResolverFromClient(directSystem{sys, nil})
	r.ClearCache()
	if !sys.lastFlush.IsZero() || len(sys.dnsClients) != 0 {
		t.Fatal("stale DNS servers retained")
	}
}

func TestYouYuSystemTimeout(t *testing.T) {
	rs := NewResolver(Config{DirectServer: []NameServer{{Net: "system"}, {Net: "udp", Addr: "127.0.0.1:1"}}})
	if _, ok := rs.DirectResolver.main[0].(directSystem); !ok || len(rs.DirectResolver.main) != 1 {
		t.Fatal("unprioritized direct resolver")
	}
	primary := &testSystemDNS{delay: time.Minute}
	backup := &testSystemDNS{}
	d := directSystem{primary, []dnsClient{backup}}
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	if _, err := d.ExchangeContext(ctx, new(D.Msg).SetQuestion("delayed.example.", D.TypeAAAA)); err != nil || backup.calls.Load() != 1 {
		t.Fatal("no remaining budget for fallback", err)
	}
}

type changingDNS struct {
	testSystemDNS
	entered, release chan struct{}
}

func (c *changingDNS) ExchangeContext(ctx context.Context, q *D.Msg) (*D.Msg, error) {
	n := c.calls.Add(1)
	if n == 1 {
		close(c.entered)
		select {
		case <-c.release:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	reply := new(D.Msg).SetReply(q)
	reply.Answer = []D.RR{&D.A{Hdr: D.RR_Header{Name: q.Question[0].Name, Rrtype: D.TypeA, Class: D.ClassINET, Ttl: 120}, A: net.IPv4(192, 0, 2, byte(n))}}
	return reply, nil
}

func TestYouYuInFlightAnswerAfterNetworkChange(t *testing.T) {
	c := &changingDNS{entered: make(chan struct{}), release: make(chan struct{})}
	r := NewResolverFromClient(c)
	lookup := func() byte {
		reply, err := r.ExchangeContext(t.Context(), new(D.Msg).SetQuestion("network.example.", D.TypeA))
		if err != nil || len(reply.Answer) != 1 {
			return 0
		}
		return reply.Answer[0].(*D.A).A.To4()[3]
	}
	old := make(chan byte, 1)
	go func() { old <- lookup() }()
	select {
	case <-c.entered:
	case <-time.After(2 * time.Second):
		t.Fatal("old request missing")
	}
	r.ClearCache()
	fresh := lookup()
	close(c.release)
	if <-old != 1 || fresh != 2 || lookup() != 2 || c.calls.Load() != 2 {
		t.Fatal("cross-network singleflight or stale cache")
	}
}
