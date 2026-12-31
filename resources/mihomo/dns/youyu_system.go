// SPDX-License-Identifier: GPL-3.0-only
package dns

import (
	"context"
	"strings"
	"sync"
	"time"

	D "github.com/miekg/dns"
)

type directSystem struct {
	primary dnsClient
	backup  []dnsClient
}

func directClients(servers []NameServer, clients []dnsClient) []dnsClient {
	if len(clients) < 2 || len(servers) == 0 || servers[0].Net != "system" {
		return clients
	}
	return []dnsClient{directSystem{clients[0], clients[1:]}}
}

func (d directSystem) Address() string { return "system-first" }
func (d directSystem) ResetConnection() {
	d.primary.ResetConnection()
	for _, c := range d.backup {
		c.ResetConnection()
	}
}

func localName(domain string) bool {
	domain = strings.ToLower(domain)
	if !strings.Contains(domain, ".") {
		return true
	}
	for _, suffix := range []string{".lan", ".local", ".localhost", ".localdomain", ".home.arpa", ".internal", ".intranet", ".corp", ".arpa"} {
		if strings.HasSuffix(domain, suffix) {
			return true
		}
	}
	return false
}

func (d directSystem) ExchangeContext(ctx context.Context, m *D.Msg) (*D.Msg, error) {
	if localName(msgToDomain(m)) {
		return d.primary.ExchangeContext(ctx, m)
	}
	budget := 1200 * time.Millisecond
	if deadline, ok := ctx.Deadline(); ok {
		budget = min(budget, time.Until(deadline)/2)
	}
	first, cancel := context.WithTimeout(ctx, budget)
	reply, err := d.primary.ExchangeContext(first, m)
	cancel()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	// A negative answer is conclusive. Transport failure, refusal and
	// SERVFAIL leave a bounded opportunity for the configured backup.
	if err == nil && reply != nil && reply.Rcode != D.RcodeRefused && reply.Rcode != D.RcodeServerFailure {
		return reply, nil
	}
	reply, _, err = batchExchange(ctx, d.backup, m)
	return reply, err
}

type cacheEpoch struct {
	sync.Mutex
	value uint64
}

func (r *Resolver) clearNetworkCache() {
	r.epoch.Lock()
	defer r.epoch.Unlock()
	r.epoch.value++
	for _, c := range r.main {
		if d, ok := c.(directSystem); ok {
			c = d.primary
		}
		if sys, ok := c.(*systemClient); ok {
			sys.mu.Lock()
			sys.lastFlush = time.Time{}
			clear(sys.dnsClients)
			sys.mu.Unlock()
		}
	}
	r.cache.Clear()
}
