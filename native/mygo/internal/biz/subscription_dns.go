package biz

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
	"golang.org/x/net/idna"
)

var (
	subscriptionDialIP     = (&net.Dialer{Timeout: 8 * time.Second}).DialContext
	errResolvedFakeIP      = fmt.Errorf("虚拟地址: %w", errResolvedNonPublicAddress)
	errSubscriptionConnect = errors.New("无法连接订阅服务")
)

type subscriptionConnectionFailure string

func (e subscriptionConnectionFailure) Error() string { return string(e) }
func (e subscriptionConnectionFailure) Unwrap() error { return errSubscriptionConnect }

type subscriptionAddressBlock string

func (e subscriptionAddressBlock) Error() string { return string(e) }
func (e subscriptionAddressBlock) Unwrap() error { return errBlockedSubscriptionAddress }

const (
	errVirtualDNSUnavailable  subscriptionAddressBlock = "订阅域名仅返回虚拟地址，请暂停其他代理或切换网络后重试"
	errSubscriptionPrivateDNS subscriptionAddressBlock = "订阅域名指向非公网地址，请检查网络和 DNS"
)

func subscriptionFetchError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, errResolvedFakeIP) {
		return errVirtualDNSUnavailable
	}
	if errors.Is(err, errResolvedNonPublicAddress) {
		return errSubscriptionPrivateDNS
	}
	return err
}

// Only used for a public hostname when the system returned exclusively Fake-IP.
// IP-literal HTTPS resolvers don't depend on the affected system DNS.
func lookupSubscriptionPublicIPs(ctx context.Context, network, host string) ([]netip.Addr, error) {
	ascii, err := idna.Lookup.ToASCII(host)
	if err != nil || !isAllowedSubscriptionHostname(ascii, false) {
		return nil, errBlockedSubscriptionAddress
	}
	name, err := dnsmessage.NewName(strings.TrimSuffix(ascii, ".") + ".")
	if err != nil {
		return nil, errBlockedSubscriptionAddress
	}
	types := []dnsmessage.Type{dnsmessage.TypeA, dnsmessage.TypeAAAA}
	if network == "ip4" {
		types = types[:1]
	} else if network == "ip6" {
		types = types[1:]
	}
	client := newDirectHTTPClient(2 * time.Second)
	defer client.CloseIdleConnections()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	for _, endpoint := range ipDirectDoHResolvers {
		if testing.Testing() && !isLoopbackURL(endpoint) {
			continue
		}
		for _, typ := range types {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			ips, err := subscriptionDNSQuery(ctx, client, endpoint, dnsmessage.Question{Name: name, Type: typ, Class: dnsmessage.ClassINET})
			if errors.Is(err, errResolvedNonPublicAddress) {
				return nil, err
			}
			if err != nil {
				break
			}
			if len(ips) > 0 {
				return ips, nil
			}
		}
	}
	return nil, errVirtualDNSUnavailable
}

func subscriptionDNSQuery(ctx context.Context, client *http.Client, endpoint string, q dnsmessage.Question) ([]netip.Addr, error) {
	query := dnsmessage.Message{Header: dnsmessage.Header{RecursionDesired: true}, Questions: []dnsmessage.Question{q}}
	wire, err := query.Pack()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(wire))
	if err != nil {
		return nil, err
	}
	const media = "application/dns-message"
	req.Header.Set("Content-Type", media)
	req.Header.Set("Accept", media)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	contentType, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != http.StatusOK || contentType != media {
		return nil, errVirtualDNSUnavailable
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 65536))
	if err != nil || len(body) > 65535 {
		return nil, errVirtualDNSUnavailable
	}
	var answer dnsmessage.Message
	if answer.Unpack(body) != nil || !answer.Response || answer.ID != query.ID || answer.OpCode != 0 || answer.Truncated || answer.RCode != dnsmessage.RCodeSuccess || len(answer.Questions) != 1 {
		return nil, errVirtualDNSUnavailable
	}
	if echoed := answer.Questions[0]; echoed.Type != q.Type || echoed.Class != q.Class || !strings.EqualFold(echoed.Name.String(), q.Name.String()) {
		return nil, errVirtualDNSUnavailable
	}
	aliases := map[string]string{}
	for _, rr := range answer.Answers {
		if cname, ok := rr.Body.(*dnsmessage.CNAMEResource); ok && rr.Header.Class == q.Class {
			aliases[strings.ToLower(rr.Header.Name.String())] = strings.ToLower(cname.CNAME.String())
		}
	}
	owner := strings.ToLower(q.Name.String())
	for hops := 0; aliases[owner] != ""; hops++ {
		if hops >= 12 {
			return nil, errVirtualDNSUnavailable
		}
		owner = aliases[owner]
	}
	var ips []netip.Addr
	for _, rr := range answer.Answers {
		if rr.Header.Type != q.Type || rr.Header.Class != q.Class || !strings.EqualFold(rr.Header.Name.String(), owner) {
			continue
		}
		var ip netip.Addr
		switch data := rr.Body.(type) {
		case *dnsmessage.AResource:
			ip = netip.AddrFrom4(data.A)
		case *dnsmessage.AAAAResource:
			ip = netip.AddrFrom16(data.AAAA)
		default:
			continue
		}
		if prefixBenchmark4.Contains(ip.Unmap()) {
			return nil, errVirtualDNSUnavailable
		}
		if !isAllowedSubscriptionAddr(ip, false) {
			return nil, errResolvedNonPublicAddress
		}
		ips = append(ips, ip.Unmap())
	}
	return ips, nil
}
