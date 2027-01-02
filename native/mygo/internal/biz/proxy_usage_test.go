package biz

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProxyUsageHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "usage.db")
	l := &proxyLedger{path: path}
	now := time.Date(2026, 12, 31, 16, 15, 0, 0, time.UTC)
	h := now.Unix() / 3600
	b := &proxyBatch{ID: newUUID(), Rows: []proxyRecord{
		{Owner: "one", App: "Codex", Domain: "api.example", Node: "A", Hour: h, Up: 100, Down: 500},
		{Owner: "one", App: "Codex", Domain: "api.example", Node: "A", Hour: h - 1, Up: 75, Down: 200},
		{Owner: "two", App: "Safari", Domain: "web.example", Node: "B", Hour: h, Down: 350},
		{Owner: "one", Node: "B", Hour: h - 24*501, Down: 60},
	}}
	if err := l.commit(b); err != nil {
		t.Fatal(err)
	}
	l.close()
	l = &proxyLedger{path: path}
	defer l.close()
	if err := l.commit(b); err != nil {
		t.Fatal(err)
	}
	read := func(owner, period, app string, hour *int) ProxyUsage {
		t.Helper()
		v, err := l.query(t.Context(), UsageQuery{Period: period, Hour: hour, App: app}, owner, now)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	daily := read("one", "2027-01-01", "", new(int(0)))
	if len(daily.Timeline) != 24 || daily.Timeline[0].Upload != 100 || len(daily.Apps) != 1 || daily.Apps[0].Label != "Codex" || daily.Destinations[0].Download != 500 {
		t.Fatal(daily)
	}
	week := read("", "week", "Safari", nil)
	if len(week.Apps) != 2 || week.Apps[0].Upload != 175 || week.Destinations[0].Node != "B" || len(week.Timeline) != 7 {
		t.Fatal(week)
	}
	all := read("one", "all", "未识别应用", nil)
	if len(all.Timeline) != 502 || all.Destinations[0].Download != 60 || all.Apps[0].Download != 700 {
		t.Fatal(all.Apps, all.Destinations)
	}
	var total, sub PersistentTrafficStats
	l.annotate(now, "one", &total, &sub)
	if total.Proxy.TotalDownload != 1110 || sub.Proxy.TotalDownload != 760 || sub.Proxy.TodayDownload != 500 || sub.Proxy.AverageDownload != 28 {
		t.Fatal(total.Proxy, sub.Proxy)
	}
	if len(read("missing", "all", "", nil).Apps) != 0 {
		t.Fatal("leaked another subscription")
	}
}

func TestLiveProxyUsageShortConnections(t *testing.T) {
	s, _ := realCore(t)
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "CONNECT" || r.Host != "usage.example.org:443" {
			w.WriteHeader(400)
			return
		}
		c, rw, e := w.(http.Hijacker).Hijack()
		if e != nil {
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(4 * time.Second))
		fmt.Fprint(c, "HTTP/1.1 200 Connection Established\r\n\r\n")
		if _, e := io.CopyN(io.Discard, rw.Reader, 8192); e == nil {
			c.Write(bytes.Repeat([]byte{9}, 32768))
		}
	}))
	defer peer.Close()
	sub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/data" {
			w.Write(bytes.Repeat([]byte{3}, 16384))
			return
		}
		fmt.Fprintf(w, "proxies:\n  - {name: Remote, type: http, server: 127.0.0.1, port: %d}\n  - {name: Local, type: direct}\nproxy-groups:\n  - {name: 节点选择, type: select, proxies: [Remote, Local]}\nrules: [\"MATCH,节点选择\"]\n", peer.Listener.Addr().(*net.TCPAddr).Port)
	}))
	defer sub.Close()
	st := defaultSettings()
	st.Subscriptions = []SubscriptionProfile{{ID: "test-plan", Name: "test", URL: sub.URL + "/list", Kind: "url"}}
	st.ActiveSubscriptionID = "test-plan"
	st.LocalSubscriptionURL = sub.URL + "/list"
	st.Mode, st.RuleProfile, st.Strategy, st.SelectedNode = "global", "subscription", "manual", "Remote"
	if err := s.settings.save(st); err != nil {
		t.Fatal(err)
	}
	started := callSnapshot(t, s, "start", "[]")
	proxy, _ := url.Parse(s.proxyURL())
	for range 3 {
		c, err := net.DialTimeout("tcp", proxy.Host, 3*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		c.SetDeadline(time.Now().Add(4 * time.Second))
		fmt.Fprint(c, "CONNECT usage.example.org:443 HTTP/1.1\r\nHost: usage.example.org:443\r\n\r\n")
		r := bufio.NewReader(c)
		response, err := http.ReadResponse(r, &http.Request{Method: "CONNECT"})
		if err != nil || response.StatusCode != 200 {
			c.Close()
			t.Fatal(err, response)
		}
		if _, err = c.Write(make([]byte, 8192)); err != nil {
			t.Fatal(err)
		}
		if n, err := io.CopyN(io.Discard, r, 32768); err != nil {
			c.Close()
			t.Fatal(n, err)
		}
		c.Close()
	}
	callSnapshot(t, s, "selectNode", `["Local"]`)
	client := http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}, Timeout: 4 * time.Second}
	resp, err := client.Get(sub.URL + "/data")
	if err != nil {
		t.Fatal(err)
	}
	n, _ := io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if n != 16384 {
		t.Fatal(n)
	}
	if err = s.tracker.Flush(t.Context()); err != nil {
		t.Fatal(err)
	}
	callSnapshot(t, s, "stop", "[]")
	// Process lookup is asynchronous. A socket can close before it resolves.
	// Destinations are scoped to one application, even for an all-time query.
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	read := func(app string) ProxyUsage {
		t.Helper()
		got, err := s.proxyUsage.query(t.Context(), UsageQuery{Period: "all", App: app}, started.ActiveSubscriptionID, now)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	all := read("")
	if len(all.Apps) == 0 || all.SelectedApp != all.Apps[0].Label {
		t.Fatal("missing default application", all)
	}
	expected := map[string]bool{filepath.Base(exe): true, "未识别应用": true}
	var up, down int64
	for _, app := range all.Apps {
		if !expected[app.Label] {
			t.Fatal("unexpected or duplicate application", app)
		}
		delete(expected, app.Label)
		got := all
		if app.Label != all.SelectedApp {
			got = read(app.Label)
		}
		if got.SelectedApp != app.Label || got.DestinationCount != 1 || len(got.Destinations) != 1 {
			t.Fatal("unexpected destinations", app, got)
		}
		dst := got.Destinations[0]
		if dst.Label != "usage.example.org" || dst.Node != "Remote" || dst.Upload != app.Upload || dst.Download != app.Download {
			t.Fatal("incorrect attribution", app, dst)
		}
		up += dst.Upload
		down += dst.Download
	}
	if up != 3*8192 || down != 3*32768 {
		t.Fatal("unexpected proxied totals", up, down, all)
	}
	t.Logf("proxied %+v", all.Apps)
}

func TestProxyUsageLateBatchCannotRewind(t *testing.T) {
	l := &proxyLedger{path: filepath.Join(t.TempDir(), "ledger.db")}
	defer l.close()
	tracker := NewTrafficTracker(nil, nil)
	tracker.ledger = l
	now := time.Now()
	rows := []proxyRecord{{Owner: "test", Hour: now.Unix() / 3600, Node: "via", Down: 400}}
	first := &proxyBatch{ID: newUUID(), Rows: rows}
	second := &proxyBatch{ID: newUUID(), Rows: rows}
	if ok, err := tracker.commitUsage("new", first); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := tracker.commitUsage(first.ID, second); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if ok, err := tracker.commitUsage("new", first); ok || err != nil || tracker.ack != second.ID {
		t.Fatal(ok, err, tracker.ack)
	}
	result, e := l.query(t.Context(), UsageQuery{Period: BeijingDateKey(now.Add(-24 * time.Hour)), Until: BeijingDateKey(now)}, "test", now)
	if e != nil || len(result.Timeline) != 2 || result.Timeline[1].Download != 800 || len(result.Apps) != 1 || result.Apps[0].Download != 800 {
		t.Fatal(result, e)
	}
}

func TestProxyUsageWindowPagingAndSettingsReset(t *testing.T) {
	s := isolatedService(t, t.TempDir())
	s.opts.ApplicationIcon = func(name string) string {
		if name != "Codex" {
			t.Fatalf("looked up an unrecorded application %q", name)
		}
		return "fixture"
	}
	batch := &proxyBatch{ID: newUUID()}
	for i := range 53 {
		batch.Rows = append(batch.Rows, proxyRecord{Owner: "fixture", App: "Codex", Domain: fmt.Sprintf("d%d.example", i), Node: "Local proxy", Hour: time.Now().Unix() / 3600, Down: int64(i + 1)})
	}
	if err := s.proxyUsage.commit(batch); err != nil {
		t.Fatal(err)
	}
	read := func(offset int) ProxyUsage {
		t.Helper()
		args, e := ParseWindowRequest("getProxyUsage", []byte(fmt.Sprintf(`[{"scope":"all","period":"all","app":"missing","offset":%d}]`, offset)))
		if e != nil {
			t.Fatal(e)
		}
		response, e := s.Execute(t.Context(), "getProxyUsage", args)
		if e != nil {
			t.Fatal(e)
		}
		return response.(ProxyUsage)
	}
	first := read(0)
	if first.DestinationCount != 53 || len(first.Destinations) != 50 || first.Destinations[0].Download != 53 || len(first.Apps) != 1 || first.Apps[0].Icon != "fixture" {
		t.Fatal(first)
	}
	callSnapshot(t, s, "resetSettings", "[]")
	last := read(50)
	if len(last.Destinations) != 3 || last.Destinations[0].Download != 3 || last.Apps[0].Download != 53*54/2 {
		t.Fatal(last)
	}
}
