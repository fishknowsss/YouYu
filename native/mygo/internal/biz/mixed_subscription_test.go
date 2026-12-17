package biz

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"sync/atomic"
	"testing"
	"time"
)

// Use the actual packaged core. The selected HTTP gateway and subscription
// are loopback-only. No external account or system tunnel is involved.
func TestLiveMixedClientSubscription(t *testing.T) {
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Host != "mixed.invalid:80" {
			http.Error(w, "unexpected destination", http.StatusBadGateway)
			return
		}
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		fmt.Fprint(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
		req, err := http.ReadRequest(rw.Reader)
		if err != nil {
			t.Error(err)
			return
		}
		defer req.Body.Close()
		if req.URL.Path == "/check" {
			fmt.Fprint(conn, "HTTP/1.1 200 OK\r\nConnection: close\r\n\r\nvia local gateway")
		}
	}))
	t.Cleanup(gateway.Close)
	addr, _ := url.Parse(gateway.URL)
	key := func() string {
		b := make([]byte, 32)
		rand.Read(b)
		return base64.StdEncoding.EncodeToString(b)
	}
	private, public := key(), key()
	var refreshed atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/list" {
			return
		}
		ssh := "remote"
		if refreshed.Load() {
			ssh = "changed"
		}
		fmt.Fprintf(w, `proxies:
  - {name: via-http, type: http, server: 127.0.0.1, port: %s}
  - {name: peer, type: wireguard, server: 127.0.0.1, port: 51820, ip: 10.23.0.2, private-key: "%s", public-key: "%s"}
  - {name: mesh, type: tailscale, hostname: youyu-test, control-url: "http://%s"}
  - {name: %s, type: ssh, server: 127.0.0.1, port: 1, username: fixture, password: fixture}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [via-http, peer, mesh, %s]}
rules: ["MATCH,节点选择"]
`, addr.Port(), private, public, r.Host, ssh, ssh)
	}))
	t.Cleanup(server.Close)
	original := delayTargets
	delayTargets = []string{server.URL + "/a", server.URL + "/b"}
	t.Cleanup(func() { delayTargets = original })
	s, _ := realCore(t, server.URL)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = server.URL+"/list", "subscription"
	st.Strategy, st.SelectedNode = "manual", "via-http"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	check := func(action, ssh string) {
		t.Helper()
		snap := callSnapshot(t, s, action, "[]")
		want := []string{"via-http", "peer", "mesh", ssh}
		groups, err := s.mihomo.readGroups(t.Context())
		if err != nil || !slices.Equal(groups["节点选择"].All, want) || snap.CurrentNode != "via-http" || len(snap.Nodes) != len(want) {
			t.Fatal(action, "lost mixed group or manual selection", groups["节点选择"].All, snap.CurrentNode, len(snap.Nodes), err)
		}
		proxy, err := url.Parse(s.proxyURL())
		if err != nil {
			t.Fatal(err)
		}
		client := http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}, Timeout: 5 * time.Second}
		resp, err := client.Get("http://mixed.invalid/check")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil || string(body) != "via local gateway" {
			t.Fatal(action, "selected gateway did not forward", err)
		}
	}
	check("start", "remote")
	refreshed.Store(true)
	check("updateSubscription", "changed")
}

// Mieru and SOCKS5 host-resolution links are understood by the pinned
// Mihomo converter. They must not invalidate the rest of a provider list.
func TestLiveMixedClientLinks(t *testing.T) {
	const links = "socks5://127.0.0.1:1#original\nsocks5h://127.0.0.1:1#resolved\nmierus://user:fixture@127.0.0.1?port=1&protocol=TCP#client"
	encoded := base64.StdEncoding.EncodeToString([]byte(links))
	if !isProviderList([]byte(links)) || !isProviderList([]byte(encoded)) {
		t.Fatal("mixed URI subscription rejected before reaching Mihomo")
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, encoded)
	}))
	t.Cleanup(server.Close)
	s, _ := realCore(t, server.URL)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.RuleProfile = server.URL+"/list", "subscription"
	st.Strategy, st.SelectedNode = "manual", "original"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	snap := callSnapshot(t, s, "start", "[]")
	if snap.CurrentNode != "original" || len(snap.Nodes) != 3 {
		t.Fatal("mixed URI subscription did not load", snap.CurrentNode, len(snap.Nodes))
	}
}
