package biz

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

const fixtureSubscription = "https://example.com/isolated-feed?token=fixture"
const fixtureYAML = "proxies:\n  - {name: Local, type: direct}\nproxy-groups:\n  - {name: 节点选择, type: select, proxies: [Local]}\nrules: [\"MATCH,节点选择\"]\n"

type fakeDNSFixture struct {
	queries, hits, dials atomic.Int32
	mode                 atomic.Value
	server               *httptest.Server
	started              chan struct{}
	canceled             chan struct{}
}

func setupFakeDNS(t *testing.T) *fakeDNSFixture {
	t.Helper()
	f := &fakeDNSFixture{started: make(chan struct{}, 1), canceled: make(chan struct{}, 1)}
	f.mode.Store("ok")
	f.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		if r.TLS.ServerName != "example.com" || r.Host != "example.com" || r.RequestURI != "/isolated-feed?token=fixture" {
			t.Error("changed subscription origin or request")
		}
		switch f.mode.Load() {
		case "redirect":
			http.Redirect(w, r, "https://127.0.0.1/not-allowed", http.StatusFound)
		case "unauthorized":
			w.WriteHeader(http.StatusUnauthorized)
		default:
			w.Header().Set("Subscription-Userinfo", "upload=1; download=2; total=50")
			fmt.Fprint(w, fixtureYAML)
		}
	}))
	t.Cleanup(f.server.Close)
	resolver := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.queries.Add(1)
		raw, _ := io.ReadAll(r.Body)
		var msg dnsmessage.Message
		if r.Method != "POST" || r.RequestURI != "/dns-query" || r.Header.Get("Content-Type") != "application/dns-message" || r.Referer() != "" || r.Header.Get("If-None-Match") != "" || strings.Contains(string(raw), "fixture") || msg.Unpack(raw) != nil || len(msg.Questions) != 1 || msg.Questions[0].Name.String() != "example.com." {
			t.Error("unexpected DNS request or leaked credentials")
			w.WriteHeader(400)
			return
		}
		q := msg.Questions[0]
		alias := dnsmessage.MustNewName("cdn.example.com.")
		msg.Response = true
		record := func(a [4]byte) dnsmessage.Resource {
			return dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: alias, Class: q.Class}, Body: &dnsmessage.AResource{A: a}}
		}
		msg.Answers = []dnsmessage.Resource{
			{Header: dnsmessage.ResourceHeader{Name: q.Name, Class: q.Class}, Body: &dnsmessage.CNAMEResource{CNAME: alias}},
			record([4]byte{93, 184, 216, 34}),
		}
		switch f.mode.Load() {
		case "private":
			msg.Answers = append(msg.Answers, record([4]byte{10, 0, 0, 1}))
		case "loopback":
			msg.Answers[1] = record([4]byte{127, 0, 0, 1})
		case "virtual":
			msg.Answers[1] = record([4]byte{198, 18, 1, 1})
		case "wrong-host":
			msg.Questions[0].Name = alias
		case "dns-redirect":
			http.Redirect(w, r, f.server.URL, http.StatusTemporaryRedirect)
			return
		case "ipv6":
			msg.Answers = msg.Answers[:1]
			if q.Type == dnsmessage.TypeAAAA {
				msg.Answers = append(msg.Answers, dnsmessage.Resource{Header: dnsmessage.ResourceHeader{Name: alias, Class: q.Class}, Body: &dnsmessage.AAAAResource{AAAA: netip.MustParseAddr("2606:4700:4700::1111").As16()}})
			}
		case "cancel":
			f.started <- struct{}{}
			select {
			case <-r.Context().Done():
				f.canceled <- struct{}{}
			case <-time.After(3 * time.Second):
			}
			return
		}
		data, err := msg.Pack()
		if err != nil {
			t.Error(err)
		}
		w.Header().Set("Content-Type", "application/dns-message")
		_, _ = w.Write(data)
	}))
	t.Cleanup(resolver.Close)
	ca := filepath.Join(t.TempDir(), "loopback.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.server.Certificate().Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SSL_CERT_FILE", ca)
	oldLookup, oldDial, oldResolvers, oldAllow := subscriptionLookupNetIP, subscriptionDialIP, ipDirectDoHResolvers, allowLoopbackInTests
	t.Cleanup(func() {
		subscriptionLookupNetIP, subscriptionDialIP, ipDirectDoHResolvers, allowLoopbackInTests = oldLookup, oldDial, oldResolvers, oldAllow
	})
	allowLoopbackInTests = false
	ipDirectDoHResolvers = []string{resolver.URL + "/dns-query"}
	subscriptionLookupNetIP = func(_ context.Context, _, host string) ([]netip.Addr, error) {
		if host != "example.com" {
			return nil, errors.New("unexpected hostname")
		}
		fake := netip.MustParseAddr("198.18.0.42")
		if f.mode.Load() == "mixed-private" {
			return []netip.Addr{fake, netip.MustParseAddr("192.168.1.1")}, nil
		}
		if f.mode.Load() == "mixed-public" {
			return []netip.Addr{fake, netip.MustParseAddr("93.184.216.34")}, nil
		}
		return []netip.Addr{fake}, nil
	}
	subscriptionDialIP = func(ctx context.Context, network, addr string) (net.Conn, error) {
		f.dials.Add(1)
		if addr != "93.184.216.34:443" && addr != "[2606:4700:4700::1111]:443" {
			t.Errorf("unvalidated address %q", addr)
			return nil, errors.New("wrong address")
		}
		return oldDial(ctx, network, f.server.Listener.Addr().String())
	}
	return f
}

func TestSubscriptionVirtualDNS(t *testing.T) {
	f := setupFakeDNS(t)
	for _, mode := range []string{"ok", "ipv6", "mixed-public", "private", "loopback", "virtual", "wrong-host", "mixed-private", "redirect", "dns-redirect"} {
		f.mode.Store(mode)
		queries, hits, dials := f.queries.Load(), f.hits.Load(), f.dials.Load()
		r, err := downloadSubscription(t.Context(), fixtureSubscription, "test-etag", "")
		switch mode {
		case "ok", "ipv6", "mixed-public":
			if err != nil || r == nil || string(r.body) != fixtureYAML || f.hits.Load() != hits+1 {
				t.Fatalf("%s: %v", mode, err)
			}
		case "redirect":
			if !errors.Is(err, errInvalidSubscriptionRedirect) || f.hits.Load() != hits+1 {
				t.Fatal("redirect not blocked", err)
			}
		default:
			if !errors.Is(err, errBlockedSubscriptionAddress) || f.hits.Load() != hits || f.dials.Load() != dials || strings.Contains(err.Error(), "fixture") {
				t.Fatalf("%s: %v", mode, err)
			}
		}
		if strings.HasPrefix(mode, "mixed-") && queries != f.queries.Load() {
			t.Fatal("mixed answers must not trigger DoH")
		}
	}
	f.mode.Store("cancel")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := downloadSubscription(ctx, fixtureSubscription, "", ""); done <- err }()
	select {
	case <-f.started:
	case <-time.After(3 * time.Second):
		t.Fatal("DNS query not started")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	select {
	case <-f.canceled:
	case <-time.After(time.Second):
		t.Fatal("DNS request outlived cancellation")
	}
}

func TestSubscriptionVirtualDNSProxyPriority(t *testing.T) {
	f := setupFakeDNS(t)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || r.Host != "example.com:443" {
			t.Error("unexpected proxy request")
			return
		}
		if f.mode.Load() == "offline" {
			w.WriteHeader(502)
			return
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
		fmt.Fprint(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
		encrypted := tls.Server(conn, f.server.TLS.Clone())
		defer encrypted.Close()
		if err := encrypted.Handshake(); err != nil {
			t.Error(err)
			return
		}
		req, err := http.ReadRequest(bufio.NewReader(encrypted))
		if err != nil {
			t.Error(err)
			return
		}
		defer req.Body.Close()
		if req.Host != "example.com" || req.RequestURI != "/isolated-feed?token=fixture" {
			t.Error("unexpected proxied subscription request")
			return
		}
		if f.mode.Load() == "unauthorized" {
			fmt.Fprint(encrypted, "HTTP/1.1 401 Unauthorized\r\nConnection: close\r\n\r\n")
			return
		}
		fmt.Fprint(encrypted, "HTTP/1.1 200 OK\r\nConnection: close\r\n\r\n", fixtureYAML)
	}))
	defer proxy.Close()
	for _, mode := range []string{"ok", "unauthorized", "offline"} {
		f.mode.Store(mode)
		r, err := downloadSubscription(t.Context(), fixtureSubscription, "", proxy.URL)
		if mode == "unauthorized" {
			if err == nil || !strings.Contains(err.Error(), "401") {
				t.Fatal("HTTP refusal masked", err)
			}
		} else if err != nil || string(r.body) != fixtureYAML {
			t.Fatal(mode, err)
		}
		if (mode == "offline") != (f.queries.Load() > 0) {
			t.Fatalf("wrong resolver priority %s", mode)
		}
	}
}

func TestLiveVirtualDNSSubscriptionLifecycle(t *testing.T) {
	f := setupFakeDNS(t)
	s, _ := realCore(t, "")
	st := defaultSettings()
	st.RuleProfile = "subscription"
	st.SystemProxyEnabled = false
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, s, "saveSubscriptionProfile", fmt.Sprintf(`[{"name":"Legacy","kind":"url","url":%q,"activate":true}]`, fixtureSubscription))
	snap := callSnapshot(t, s, "start", "[]")
	if snap.Status != "running" || snap.SubscriptionUserinfo == nil || snap.Subscriptions[0].AllowLocal || f.hits.Load() != 1 {
		t.Fatal("initial HTTPS subscription not admitted")
	}
	callSnapshot(t, s, "stop", "[]")
	f.mode.Store("private")
	if _, err := s.Dispatch(t.Context(), "updateSubscription", []byte("[]")); !errors.Is(err, errBlockedSubscriptionAddress) {
		t.Fatal("unsafe replacement", err)
	}
	f.mode.Store("ok")
	snap = callSnapshot(t, s, "repair", "[]")
	if snap.Diagnostics.LastError != "" || snap.Status != "stopped" || f.hits.Load() != 2 {
		t.Fatal("repair failed", snap.Diagnostics.LastError)
	}
}
