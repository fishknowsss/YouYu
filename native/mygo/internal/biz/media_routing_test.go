package biz

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

// Each synthetic CONNECT gateway terminates the request itself. No target
// hostname is ever resolved or forwarded outside the test.
func mediaGateway(t *testing.T, region string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
		fmt.Fprint(conn, "HTTP/1.1 200 Connection Established\r\n\r\n")
		req, err := http.ReadRequest(rw.Reader)
		if err != nil {
			return
		}
		defer req.Body.Close()
		fmt.Fprintf(conn, "HTTP/1.1 200 OK\r\nContent-Length: %d\r\nConnection: close\r\n\r\n%s", len(region), region)
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	return u.Port()
}

func TestLiveMediaRoute(t *testing.T) {
	s, _ := realCore(t)
	jp, tw := mediaGateway(t, "JP"), mediaGateway(t, "TW")
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `proxies:
  - {name: JP01, type: http, server: 127.0.0.1, port: %s}
  - {name: 台北 02, type: http, server: 127.0.0.1, port: %s}
  - {name: 香港直连, type: direct}
  - {name: 未知, type: http, server: 127.0.0.1, port: %s}
`, jp, tw, jp)
	}))
	t.Cleanup(sub.Close)
	seedLocalRulesets(t, s)
	if err := writeFileAtomic(filepath.Join(s.mihomo.workDir(), "rulesets", "Media.mrs"), domainMRS); err != nil {
		t.Fatal(err)
	}
	st := defaultSettings()
	st.SystemProxyEnabled = false
	st.UserRules = []UserRule{{Type: "DOMAIN", Value: "custom.18comic.vip", Action: "PROXY"}}
	st.LocalSubscriptionURL, st.Strategy, st.SelectedNode = sub.URL, "manual", "JP01"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	snap := callSnapshot(t, s, "start", "[]")
	if snap.CurrentNode != "JP01" || !slices.Contains(snap.Network.Exits, ServiceExit{Service: "地区分流", Node: "台北 02"}) {
		t.Fatal(snap.CurrentNode, snap.Network.Exits)
	}
	proxy, _ := url.Parse(s.proxyURL())
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}}
	expect := func(host, want string) {
		t.Helper()
		resp, err := client.Get("http://" + host + "/route")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, err := io.ReadAll(resp.Body)
		r := checkRule(t, s, host)
		t.Logf("%s -> %s (%v)", host, data, r.Chain)
		if err != nil || string(data) != want || MatchNodeRegion(r.ResolvedNode).Code != want {
			t.Errorf("%s routed to %q, want %s, match %+v, err %v", host, data, want, r, err)
		}
	}
	expect("18comic.vip", "TW")
	expect("img.hanime1.me", "TW")
	expect("cdn.example.org", "TW")
	expect("custom.18comic.vip", "JP")
	expect("18comic.vip.example.net", "JP")
	expect("other.example.net", "JP")
	expect("dmm.co.jp", "JP")
	expect("api.openai.com", "JP")
	callSnapshot(t, s, "saveSettings", `[{"aiExit":"fixed","aiNode":"台北 02"}]`)
	expect("api.openai.com", "TW")
	expect("www.cloudflare.com", "JP")
	expect("api.ipify.org", "JP")
	callSnapshot(t, s, "selectNode", `["台北 02"]`)
	expect("hanime1.me", "TW")
	if r := checkRule(t, s, "hanime1.me"); slices.Contains(r.Chain, mediaBackup) {
		t.Fatal("kept backup", r)
	}
	callSnapshot(t, s, "selectNode", `["JP01"]`)
	expect("www.18comic.vip", "TW")
	callSnapshot(t, s, "saveSettings", `[{"adBlockEnabled":false},"advanced-save"]`)
	expect("hanime1.me", "TW")
	callSnapshot(t, s, "setMode", `["global"]`)
	expect("18comic.vip", "JP")
}

func TestLiveMediaProvider(t *testing.T) {
	s, _ := realCore(t)
	jp, tw := mediaGateway(t, "JP"), mediaGateway(t, "TW")
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/nodes" {
			fmt.Fprintf(w, `proxies:
  - {name: 🇯🇵 01, type: http, server: 127.0.0.1, port: %[1]s}
  - {name: 日本 02, type: http, server: 127.0.0.1, port: %[1]s}
  - {name: JP03, type: http, server: 127.0.0.1, port: %[1]s}
  - {name: NRT-04, type: http, server: 127.0.0.1, port: %[1]s}
  - {name: 其他 05, type: http, server: 127.0.0.1, port: %[1]s}
  - {name: Telegram Channel, type: http, server: 127.0.0.1, port: %[1]s}
  - {name: Official Website, type: http, server: 127.0.0.1, port: %[1]s}
  - {name: 香港 06, type: direct}
  - {name: CN09, type: http, server: 127.0.0.1, port: %[1]s}
  - {name: 上海 07, type: http, server: 127.0.0.1, port: %[1]s}
  - {name: CTS-11, type: http, server: 127.0.0.1, port: %[1]s}
  - {name: TSA-08 CN2, type: http, server: 127.0.0.1, port: %[2]s}
`, jp, tw)
			return
		}
		fmt.Fprintf(w, `proxy-providers:
  remote: {type: http, url: "http://%s/nodes"}
proxy-groups:
  - {name: 节点选择, type: select, use: [remote]}
rules: ["MATCH,节点选择"]`, r.Host)
	}))
	t.Cleanup(sub.Close)
	seedLocalRulesets(t, s)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.Strategy, st.SelectedNode = sub.URL+"/sub", "manual", "🇯🇵 01"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	snap := callSnapshot(t, s, "start", "[]")
	groups, err := s.mihomo.readGroups(t.Context())
	if err != nil || snap.CurrentNode != "🇯🇵 01" || len(groups[mediaBackup].All) != 1 || groups[mediaBackup].Now != "TSA-08 CN2" || groups[mediaSelector].Now != mediaBackup {
		t.Fatal(err, snap.CurrentNode, groups[mediaSelector], groups[mediaBackup])
	}
	if ai := groups[aiFallbackGroupName].All; !slices.Contains(ai, "JP03") || slices.Contains(ai, "Telegram Channel") || slices.Contains(ai, "Official Website") {
		t.Fatal("unexpected AI provider candidates", ai)
	}
}

func TestOfflineMediaRuleAndNoAlternate(t *testing.T) {
	s := isolatedService(t, t.TempDir())
	const jp = "  - {name: 大阪, type: http, server: 127.0.0.1, port: 20001}\n"
	sub := SubscriptionProfileInput{Name: "test", Kind: "yaml", Activate: true, YamlContent: "proxies:\n" + jp + "  - {name: HK01, type: http, server: 127.0.0.1, port: 20002}\n"}
	if _, err := s.saveSubscriptionProfile(t.Context(), sub); err != nil {
		t.Fatal(err)
	}
	st, err := s.settings.Update(AppSettingsInput{Strategy: new("manual"), SelectedNode: NullableString{Set: true, Valid: true, Value: "大阪"}})
	if err != nil {
		t.Fatal(err)
	}
	if r := checkRule(t, s, "https://HANIME1.me/"); !r.Inferred || r.ResolvedNode != "HK01" || !slices.Contains(r.Chain, mediaBackup) {
		t.Fatal(r)
	}
	sub.ID = st.ActiveSubscriptionID
	sub.YamlContent = "proxies:\n" + jp + "  - {name: TW02, type: direct}\n  - {name: Unknown, type: http, server: 127.0.0.1, port: 20003}\n"
	if _, err := s.saveSubscriptionProfile(t.Context(), sub); err != nil {
		t.Fatal(err)
	}
	if r := checkRule(t, s, "18comic.vip"); r.ResolvedNode != "大阪" || !strings.Contains(r.Note, "日本") {
		t.Fatal(r)
	}
}

func TestMediaRuleBoundaries(t *testing.T) {
	const sub = `proxies:
  - {name: JP01, type: http, server: 127.0.0.1, port: 20001}
  - {name: TW01, type: http, server: 127.0.0.1, port: 20002}
  - {name: SG01, type: http, server: 127.0.0.1, port: 20003}
proxy-groups:
  - {name: 主线路, type: select, proxies: [JP01,TW01,SG01]}
rules: ["DOMAIN,18comic.vip,REJECT","MATCH,主线路"]`
	in := MihomoConfigInput{RuleProfile: "ruleset", FavoriteNodes: []string{"JP01", "SG01"}}
	get := func(in MihomoConfigInput, source string) ruleConfiguration {
		t.Helper()
		raw, _, err := renderConfig(in, parseSubscription([]byte(source)))
		var cfg ruleConfiguration
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &cfg); err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	cfg := get(in, sub)
	groups := cfg.offlineGroups(AppSettings{RuleProfile: "ruleset"}, nil)
	if !slices.Equal(groups[mediaBackup].All, []string{"SG01"}) || !slices.Equal(groups[mediaSelector].All, []string{"主线路", mediaBackup}) {
		t.Fatal(groups)
	}
	in.FavoriteNodes = []string{"JP01"}
	cfg = get(in, sub)
	if !slices.Contains(cfg.Rules, "DOMAIN-SUFFIX,18comic.vip,主线路") {
		t.Fatal("escaped favorite allowlist")
	}
	in.FavoriteNodes = nil
	cfg = get(in, strings.Replace(sub, "proxy-groups:", "proxy-groups:\n  - {name: "+mediaSelector+", type: select, proxies: [REJECT]}", 1))
	if !slices.Contains(cfg.Rules, "RULE-SET,Media,主线路") {
		t.Fatal("used subscription's same-named group")
	}
	in.RuleProfile = "subscription"
	cfg = get(in, sub)
	if !slices.Contains(cfg.Rules, "DOMAIN,18comic.vip,REJECT") || slices.ContainsFunc(cfg.Rules, func(r string) bool { return strings.Contains(r, mediaSelector) }) {
		t.Fatal("changed subscription policy")
	}
}

// Local response codes distinguish resolvers without sending public DNS traffic.
func TestLiveSmartDNSRules(t *testing.T) {
	s, _ := realCore(t)
	seedLocalRulesets(t, s)
	local, overseas := ipDirectDoHResolvers, stableProxyDoH
	t.Cleanup(func() { ipDirectDoHResolvers, stableProxyDoH = local, overseas })
	ipDirectDoHResolvers = []string{"rcode://success"}
	stableProxyDoH = []string{"rcode://name_error"}
	for _, name := range []string{"AI-Global", "Google", "GitHub"} {
		if err := writeFileAtomic(filepath.Join(s.mihomo.workDir(), "rulesets", name+".mrs"), domainMRS); err != nil {
			t.Fatal(err)
		}
	}
	// The smaller China fixture contains just only.example.net. This host
	// also belongs to the AI fixture, unlike api.example.org.
	overlap, err := base64.StdEncoding.DecodeString("KLUv/QQAbQEAtAFNUlMBAAGqqqqqEHRlbi5lbHBtYXhlLnlsbm8GADRTW1ro1EBzAJYJcJ0WN2wL9w==")
	if err != nil {
		t.Fatal(err)
	}
	if err = writeFileAtomic(filepath.Join(s.mihomo.workDir(), "rulesets", "China.mrs"), overlap); err != nil {
		t.Fatal(err)
	}
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "proxies: [{name: JP, type: http, server: 127.0.0.1, port: 20001}]")
	}))
	t.Cleanup(sub.Close)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.DNSEnhanced, st.DNSSystemFallback = sub.URL, false, false
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, s, "start", "[]")
	if r := checkRule(t, s, "api.example.org"); r.RulePayload != "AI-Global" || r.Policy != aiGroupName {
		t.Fatal("parent platform intercepted AI traffic", r)
	}
	if r := checkRule(t, s, "only.example.net"); r.RulePayload != "China" || r.Policy != "DIRECT" || r.Inferred {
		t.Fatal("overlapping domestic rule", r)
	}
	conn, err := net.Dial("udp", fmt.Sprintf("127.0.0.1:%d", s.mihomo.Ports().DNSPort))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
	for host, want := range map[string]dnsmessage.RCode{
		"only.example.net.": dnsmessage.RCodeSuccess,
		"www.baidu.com.":    dnsmessage.RCodeSuccess,
		"18comic.vip.":      dnsmessage.RCodeNameError,
		"api.example.org.":  dnsmessage.RCodeNameError,
	} {
		q := dnsmessage.Message{Header: dnsmessage.Header{ID: 1, RecursionDesired: true}, Questions: []dnsmessage.Question{{Name: dnsmessage.MustNewName(host), Class: dnsmessage.ClassINET, Type: dnsmessage.TypeA}}}
		data, err := q.Pack()
		if err != nil {
			t.Fatal(err)
		}
		if _, err = conn.Write(data); err != nil {
			t.Fatal(err)
		}
		var response dnsmessage.Message
		var buf [1500]byte
		n, err := conn.Read(buf[:])
		if err != nil || response.Unpack(buf[:n]) != nil || response.RCode != want {
			t.Fatalf("%s: got %v, want %v, err=%v", host, response.RCode, want, err)
		}
	}
}

// A manual-only subscription has no health check for HK. The imported
// selector must not cause a hidden media group to sweep it on startup.
func TestLiveMediaNoDuplicateSweep(t *testing.T) {
	s, _ := realCore(t)
	seedLocalRulesets(t, s)
	var checks atomic.Int32
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		checks.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	t.Cleanup(gw.Close)
	hk, _ := url.Parse(gw.URL)
	jp := mediaGateway(t, "JP")
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `proxies:
  - {name: JP01, type: http, server: 127.0.0.1, port: %s}
  - {name: HK01, type: http, server: 127.0.0.1, port: %s}
proxy-groups:
  - {name: 节点选择, type: select, proxies: [JP01,HK01]}
rules: ["MATCH,节点选择"]`, jp, hk.Port())
	}))
	t.Cleanup(sub.Close)
	st := defaultSettings()
	st.LocalSubscriptionURL, st.Strategy, st.SelectedNode = sub.URL, "manual", "JP01"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, s, "start", "[]")
	if r := checkRule(t, s, "18comic.vip"); r.ResolvedNode != "HK01" {
		t.Fatal(r)
	}
	callSnapshot(t, s, "stop", "[]")
	if n := checks.Load(); n != 0 {
		t.Fatalf("sent %d unsolicited checks to the backup", n)
	}
}
