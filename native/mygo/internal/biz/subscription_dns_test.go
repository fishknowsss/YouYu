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
	"sync"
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
		case "case-folded":
			msg.Questions[0].Name = dnsmessage.MustNewName("ExAmPlE.cOm.")
		case "wrong-type":
			msg.Questions[0].Type = dnsmessage.TypeTXT
		case "wrong-class":
			msg.Questions[0].Class = dnsmessage.ClassCHAOS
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
	for _, mode := range []string{"ok", "ipv6", "mixed-public", "case-folded", "private", "loopback", "virtual", "wrong-host", "wrong-type", "wrong-class", "mixed-private", "redirect", "dns-redirect"} {
		f.mode.Store(mode)
		queries, hits, dials := f.queries.Load(), f.hits.Load(), f.dials.Load()
		r, err := downloadSubscription(t.Context(), fixtureSubscription, "test-etag", "")
		switch mode {
		case "ok", "ipv6", "mixed-public", "case-folded":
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

func TestSubscriptionConnectionErrors(t *testing.T) {
	lookup := subscriptionLookupNetIP
	t.Cleanup(func() { subscriptionLookupNetIP = lookup })
	for _, tc := range []struct {
		err  error
		want string
	}{
		{nil, "解析"},
		{&net.DNSError{Name: "fixture", Err: "not found"}, "解析"},
		{&tls.CertificateVerificationError{Err: errors.New("fixture")}, "证书"},
		{context.DeadlineExceeded, "超时"},
		{errors.New("fixture"), "无法连接"},
	} {
		subscriptionLookupNetIP = func(context.Context, string, string) ([]netip.Addr, error) {
			if tc.err == nil {
				return nil, nil
			}
			return nil, fmt.Errorf("fixture: %w", tc.err)
		}
		_, err := downloadSubscription(t.Context(), fixtureSubscription, "", "")
		if !errors.Is(err, errSubscriptionConnect) || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "fixture") {
			t.Errorf("%T: %v", tc.err, err)
		}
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
	s, _ := realCore(t)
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

func TestFakeIPAndDNSPoisoningFallbackToProxyAndDowngradeShortCircuit(t *testing.T) {
	origAllow := allowLoopbackInTests
	origLookup := subscriptionLookupNetIP
	origEdge := ruleEdgeBaseURL
	origFallback := ruleFallbackBaseURL
	t.Cleanup(func() {
		allowLoopbackInTests = origAllow
		subscriptionLookupNetIP = origLookup
		ruleEdgeBaseURL = origEdge
		ruleFallbackBaseURL = origFallback
	})

	allowLoopbackInTests = false
	subscriptionLookupNetIP = func(_ context.Context, _, host string) ([]netip.Addr, error) {
		switch strings.ToLower(host) {
		case "sub.example.com", "dl.fishknowsss.com":
			return []netip.Addr{netip.MustParseAddr("198.18.0.42")}, nil
		case "poisoned.example.com":
			return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
		default:
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		}
	}

	var proxyMu sync.Mutex
	proxyHosts := map[string]int{}
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyMu.Lock()
		proxyHosts[strings.ToLower(r.Host)]++
		proxyMu.Unlock()
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer proxySrv.Close()
	proxyCount := func(host string) int {
		proxyMu.Lock()
		defer proxyMu.Unlock()
		if host == "" {
			total := 0
			for _, n := range proxyHosts {
				total += n
			}
			return total
		}
		return proxyHosts[strings.ToLower(host)]
	}

	// 1. Literal private/Fake-IP or non-public hostnames must stay hard-blocked and NEVER touch fallbackProxy.
	for _, blocked := range []string{
		"https://127.0.0.1/sub",
		"https://198.18.0.42/sub",
		"https://10.0.0.1/sub",
		"https://router.local/sub",
	} {
		before := proxyCount("")
		if _, err := downloadSubscription(context.Background(), blocked, "", proxySrv.URL); !errors.Is(err, errBlockedSubscriptionAddress) {
			t.Fatalf("expected hard block for %s, got %v", blocked, err)
		}
		if proxyCount("") != before {
			t.Fatalf("hard-blocked target %s leaked to fallbackProxy", blocked)
		}
	}

	// 2. Public HTTPS domain whose local DNS resolves to Fake-IP or DNS-poisoned loopback:
	//    - Direct-only refuses connection and returns errBlockedSubscriptionAddress.
	//    - With fallbackProxy, direct refuses but falls back to proxy (bypassing Fake-IP/poisoning).
	for _, tc := range []struct{ url, host string }{
		{"https://sub.example.com/sub", "sub.example.com:443"},
		{"https://poisoned.example.com/sub", "poisoned.example.com:443"},
	} {
		if _, err := downloadSubscription(context.Background(), tc.url, "", ""); !errors.Is(err, errBlockedSubscriptionAddress) {
			t.Fatalf("direct-only %s expected errBlockedSubscriptionAddress, got %v", tc.url, err)
		}
		before := proxyCount(tc.host)
		_, _ = downloadSubscription(context.Background(), tc.url, "", proxySrv.URL)
		if proxyCount(tc.host) == before {
			t.Fatalf("public domain %s under Fake-IP/DNS poisoning did not fall back to proxy", tc.url)
		}
	}

	// 3. Ruleset edge prefetch (dl.fishknowsss.com) under Fake-IP falls back to proxyURL.
	beforeRuleset := proxyCount("dl.fishknowsss.com:443")
	ruleEdgeBaseURL = "https://dl.fishknowsss.com/rules"
	ruleFallbackBaseURL = "https://127.0.0.1:1/unused"
	m := &MihomoProcess{userDataDir: t.TempDir()}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	transport := newRulesetHTTPTransport(nil)
	defer transport.CloseIdleConnections()
	direct := &http.Client{Transport: transport, CheckRedirect: subscriptionRedirect}
	_, err := fetchRulesetMRSWithClient(ctx, direct, ruleEdgeBaseURL+"/China.mrs", time.Second, false, "domain")
	if !errors.Is(err, errResolvedNonPublicAddress) {
		t.Fatalf("expected errResolvedNonPublicAddress on direct Fake-IP ruleset fetch, got %v", err)
	}
	_ = m.prefetchMissingRulesets(ctx, proxySrv.URL, true)
	if proxyCount("dl.fishknowsss.com:443") == beforeRuleset {
		t.Fatal("dl.fishknowsss.com ruleset prefetch under Fake-IP did not fall back to proxy")
	}

	// 4. HTTPS -> HTTP redirect downgrade must return errInvalidSubscriptionRedirect and short-circuit fallbackProxy.
	origReq, _ := http.NewRequest(http.MethodGet, "https://sub.example.com/start", nil)
	downgradeReq, _ := http.NewRequest(http.MethodGet, "http://sub.example.com/plain", nil)
	if err := subscriptionRedirect(downgradeReq, []*http.Request{origReq}); !errors.Is(err, errInvalidSubscriptionRedirect) {
		t.Fatalf("HTTPS->HTTP downgrade expected errInvalidSubscriptionRedirect, got %v", err)
	}
}
