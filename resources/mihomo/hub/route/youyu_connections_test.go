// SPDX-License-Identifier: GPL-3.0-only
package route

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/netip"
	"net/url"
	"path/filepath"
	"sort"
	"testing"
	"testing/synctest"
	"time"

	"github.com/metacubex/http"
	C "github.com/metacubex/mihomo/constant"
	"github.com/metacubex/mihomo/tunnel/statistic"
)

func TestYouYuRelease(t *testing.T) {
	var s connectionSummary
	now := time.Now()
	chain := C.Chain{"first", "节点选择", "YouYu GitHub 下载"}
	md := &C.Metadata{NetWork: C.TCP, Host: "release-assets.githubusercontent.com"}
	s.observeRelease(nil, chain, now, 1)
	s.observeRelease(md, chain[:2], now, 1)
	for _, host := range []string{"github.com", "api.githubcopilot.com", md.Host + ".example.org"} {
		s.observeRelease(&C.Metadata{NetWork: C.TCP, Host: host}, chain, now, 1)
	}
	if s.Release != nil {
		t.Fatal("reported an unrelated connection")
	}
	s.observeRelease(md, chain, now, 1000)
	s.observeRelease(md, C.Chain{"next", chain[2]}, now.Add(time.Second), 2000)
	s.observeRelease(md, chain, now, 3000)
	if s.Release == nil || s.Release.Node != "next" || s.Release.Bytes != 2000 || s.Release.Started != now.Add(time.Second).UnixMilli() {
		t.Fatal("lost the newest release transfer")
	}
}

type desktopTestTracker struct {
	statistic.Tracker
	info   statistic.TrackerInfo
	closed bool
}

func (t *desktopTestTracker) ID() string                   { return t.info.UUID.String() }
func (t *desktopTestTracker) Info() *statistic.TrackerInfo { return &t.info }
func (t *desktopTestTracker) Close() error {
	t.closed = true
	return nil
}

func TestYouYuConnections(t *testing.T) {
	const n = 5000
	var manager statistic.Manager
	md := &C.Metadata{
		NetWork: C.TCP, Type: C.HTTPS, SrcIP: netip.MustParseAddr("127.0.0.1"),
		DstIP: netip.MustParseAddr("2001:db8::2"), DstPort: 443, ProcessPath: filepath.Join("private", "browser"),
	}
	start := time.Now()
	for i := 0; i < n; i++ {
		c := &desktopTestTracker{}
		binary.BigEndian.PutUint64(c.info.UUID[8:], uint64(i))
		c.info.UploadTotal.Store(int64(i % 7))
		c.info.DownloadTotal.Store(int64(10000 + i/7 - i%7))
		c.info.Metadata, c.info.Start = md, start
		manager.Join(c)
	}
	manager.PushUploaded(123)
	manager.PushDownloaded(456)
	all := readDesktopConnections(t.Context(), &manager, false)
	if all.TotalCount != n || len(all.Rows) != n {
		t.Fatal("lost full rows", all.TotalCount, len(all.Rows))
	}
	sort.Slice(all.Rows, func(i, j int) bool {
		a, b := all.Rows[i], all.Rows[j]
		if a.Upload+a.Download == b.Upload+b.Download {
			return a.ID < b.ID
		}
		return a.Upload+a.Download > b.Upload+b.Download
	})
	preview := readDesktopConnections(t.Context(), &manager, true)
	if preview.TotalCount != n || len(preview.Rows) != 24 || preview.Upload != 123 || preview.Download != 456 {
		t.Fatal("invalid preview", preview.TotalCount, len(preview.Rows))
	}
	for i, row := range preview.Rows {
		full := all.Rows[i]
		if row.ID != full.ID || row.Upload != full.Upload || row.Download != full.Download ||
			row.Host != "2001:db8::2" || row.Process != "browser" || row.Chains == nil ||
			row.DestinationIP != "" || row.SourceIP != "" || row.Type != "" || row.Start != "" {
			t.Fatalf("wrong preview at %d: %+v vs %+v", i, row, full)
		}
		if full.DestinationIP != row.Host || full.SourceIP != "127.0.0.1" || full.DestinationPort != "443" ||
			full.Type != "HTTPS" || full.Network != "tcp" || full.Start != start.Format(time.RFC3339Nano) {
			t.Fatal("lost details", full)
		}
	}
}

type testResponseWriter struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func (w *testResponseWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *testResponseWriter) WriteHeader(code int) { w.status = code }

func (w *testResponseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.body.Write(p)
}

func TestYouYuConnectionsDeleteByGroup(t *testing.T) {
	var manager statistic.Manager
	makeTracker := func(id uint64, chain C.Chain) *desktopTestTracker {
		tr := &desktopTestTracker{}
		binary.BigEndian.PutUint64(tr.info.UUID[8:], id)
		tr.info.Chain = chain
		manager.Join(tr)
		return tr
	}
	proxyMatch := makeTracker(1, C.Chain{"JP 01", "自动节点", "节点选择", "AI"})
	otherGroup := makeTracker(2, C.Chain{"SG 02", "自定义出口"})
	directOnly := makeTracker(3, C.Chain{"DIRECT"})
	directViaGroup := makeTracker(4, C.Chain{"DIRECT", "节点选择"})
	rejectViaGroup := makeTracker(5, C.Chain{"REJECT", "节点选择"})
	all := []*desktopTestTracker{proxyMatch, otherGroup, directOnly, directViaGroup, rejectViaGroup}

	handler := deleteConnectionsByGroupHandler(&manager)

	for _, badURL := range []string{"/group", "/group?group=", "/group?group=%20%20"} {
		req, err := http.NewRequest(http.MethodDelete, badURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		w := &testResponseWriter{}
		handler.ServeHTTP(w, req)
		if w.status != http.StatusBadRequest {
			t.Fatalf("%s: status = %d, want 400", badURL, w.status)
		}
	}

	req, err := http.NewRequest(http.MethodDelete, "/group?group="+url.QueryEscape("节点选择"), nil)
	if err != nil {
		t.Fatal(err)
	}
	w := &testResponseWriter{}
	handler.ServeHTTP(w, req)
	if w.status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", w.status, w.body.String())
	}
	var resp struct {
		Closed int `json:"closed"`
	}
	if err := json.Unmarshal(w.body.Bytes(), &resp); err != nil || resp.Closed != 1 {
		t.Fatalf("unexpected response: body=%s err=%v", w.body.String(), err)
	}
	if !proxyMatch.closed || otherGroup.closed || directOnly.closed || directViaGroup.closed || rejectViaGroup.closed {
		t.Fatalf("unexpected closed flags: proxy=%v other=%v direct=%v directGroup=%v rejectGroup=%v",
			proxyMatch.closed, otherGroup.closed, directOnly.closed, directViaGroup.closed, rejectViaGroup.closed)
	}

	for _, tr := range all {
		tr.closed = false
	}
	multiURL := "/group?group=" + url.QueryEscape("节点选择") + "&group=" + url.QueryEscape("自定义出口")
	req, err = http.NewRequest(http.MethodDelete, multiURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	w = &testResponseWriter{}
	handler.ServeHTTP(w, req)
	if w.status != http.StatusOK {
		t.Fatalf("multi status = %d, want 200", w.status)
	}
	if err := json.Unmarshal(w.body.Bytes(), &resp); err != nil || resp.Closed != 2 {
		t.Fatalf("unexpected multi response: body=%s err=%v", w.body.String(), err)
	}
	if !proxyMatch.closed || !otherGroup.closed || directOnly.closed || directViaGroup.closed || rejectViaGroup.closed {
		t.Fatalf("unexpected multi closed flags: proxy=%v other=%v direct=%v directGroup=%v rejectGroup=%v",
			proxyMatch.closed, otherGroup.closed, directOnly.closed, directViaGroup.closed, rejectViaGroup.closed)
	}

	for _, tr := range all {
		tr.closed = false
	}
	req, err = http.NewRequest(http.MethodDelete, "/group?group=DIRECT", nil)
	if err != nil {
		t.Fatal(err)
	}
	w = &testResponseWriter{}
	handler.ServeHTTP(w, req)
	if w.status != http.StatusOK {
		t.Fatalf("DIRECT status = %d, want 200", w.status)
	}
	if err := json.Unmarshal(w.body.Bytes(), &resp); err != nil || resp.Closed != 0 {
		t.Fatalf("unexpected DIRECT response: body=%s err=%v", w.body.String(), err)
	}
	for _, tr := range all {
		if tr.closed {
			t.Fatal("DIRECT target unexpectedly closed a connection")
		}
	}
}

func TestYouYuConnectionsSwitchFreeze(t *testing.T) {
	var manager statistic.Manager
	join := func(id uint64, chain C.Chain) *desktopTestTracker {
		tr := &desktopTestTracker{}
		binary.BigEndian.PutUint64(tr.info.UUID[8:], id)
		tr.info.Chain = chain
		manager.Join(tr)
		return tr
	}
	old := join(1, C.Chain{"direct", "节点选择"})
	direct := join(2, C.Chain{"DIRECT", "节点选择"})
	other := join(3, C.Chain{"B", "reject", "节点选择"})
	snapshot := readSwitchConnections(t.Context(), &manager)
	if snapshot["totalCount"] != 2 {
		t.Fatal("unexpected switch inventory", snapshot)
	}
	newer := join(4, C.Chain{"B", "节点选择"})
	body, err := json.Marshal([]string{old.info.UUID.String(), direct.info.UUID.String(), other.info.UUID.String()})
	if err != nil {
		t.Fatal(err)
	}
	r, err := http.NewRequest(http.MethodDelete, "/group?ids=1", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	w := &testResponseWriter{}
	deleteConnectionsByGroupHandler(&manager).ServeHTTP(w, r)
	if w.status != http.StatusOK || !old.closed || !other.closed || direct.closed || newer.closed {
		t.Fatal("switch affected replacement or direct connection", w.status, old.closed, other.closed, direct.closed, newer.closed)
	}
}

func TestYouYuCursor(t *testing.T) {
	testYouYuCursor(t)
}

func TestYouYuCursorSameTick(t *testing.T) {
	synctest.Test(t, testYouYuCursor)
}

func testYouYuCursor(t *testing.T) {
	var m statistic.Manager
	var c desktopCursor
	add := func(i uint64) *desktopTestTracker {
		tr := &desktopTestTracker{}
		binary.BigEndian.PutUint64(tr.info.UUID[8:], i)
		tr.info.Metadata = &C.Metadata{Host: "example.test"}
		m.Join(tr)
		return tr
	}
	for i := range 10000 {
		add(uint64(i))
	}
	a := c.sample(t.Context(), &m, "")
	if a.Cursor == "" || len(a.Rows) != 10000 {
		t.Fatal("initial frame")
	}
	add(10000)
	b := c.sample(t.Context(), &m, a.Cursor)
	if b.Cursor == "" || b.Cursor == a.Cursor || b.BasedOn != a.Cursor || len(b.Counters) != 10000 || len(b.Rows) != 1 || b.TotalCount != 10001 {
		t.Fatal("bad delta")
	}
	fresh := c.sample(t.Context(), &m, a.Cursor)
	if fresh.BasedOn != "" || len(fresh.Rows) != 10001 {
		t.Fatal("lost reply did not recover")
	}
	full, _ := json.Marshal(fresh)
	delta, _ := json.Marshal(b)
	if len(delta) >= len(full)/2 {
		t.Fatal("metadata included in delta")
	}
	t.Logf("full=%d delta=%d", len(full), len(delta))
}
